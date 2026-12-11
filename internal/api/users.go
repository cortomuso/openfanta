package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/openfanta/openfanta/internal/app"
	"github.com/openfanta/openfanta/internal/auth"
)

type callerKey struct{}

// caller is who signed the request in; anonymous without a token.
func caller(ctx context.Context) app.Caller {
	c, _ := ctx.Value(callerKey{}).(app.Caller)
	return c
}

// authenticate signs in the caller of a request that carries a bearer token. A request without
// one goes on anonymous; a token that does not verify is answered 401 whatever the route.
func authenticate(s *Server, log *slog.Logger) middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			header := r.Header.Get("Authorization")
			if header == "" {
				next.ServeHTTP(w, r)
				return
			}
			scheme, token, _ := strings.Cut(header, " ")
			if !strings.EqualFold(scheme, "Bearer") || token == "" || strings.ContainsAny(token, " \t") {
				unauthorized(w, `Bearer error="invalid_request"`, "authorization must be a bearer token")
				return
			}
			id, err := s.tokens.Verify(r.Context(), token)
			switch {
			case errors.Is(err, auth.ErrUnavailable):
				log.WarnContext(r.Context(), "token not verified", "error", err)
				writeProblem(w, http.StatusServiceUnavailable, "identity provider unavailable")
				return
			case err != nil:
				log.DebugContext(r.Context(), "token rejected", "error", err)
				unauthorized(w, `Bearer error="invalid_token"`, "invalid or expired token")
				return
			}
			c, err := s.app.SignIn(r.Context(), app.Identity{Issuer: id.Issuer, Subject: id.Subject, Name: id.Name})
			if err != nil {
				log.ErrorContext(r.Context(), "sign in failed", "error", err)
				writeProblem(w, http.StatusInternalServerError, "internal error")
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), callerKey{}, c)))
		})
	}
}

func unauthorized(w http.ResponseWriter, challenge, detail string) {
	w.Header().Set("WWW-Authenticate", challenge)
	writeProblem(w, http.StatusUnauthorized, detail)
}

// GetMe implements StrictServerInterface.
func (s *Server) GetMe(ctx context.Context, _ GetMeRequestObject) (GetMeResponseObject, error) {
	u, err := s.app.Me(ctx, caller(ctx))
	if errors.Is(err, app.ErrUnauthenticated) {
		challenge := "Bearer"
		return GetMe401ApplicationProblemPlusJSONResponse{UnauthorizedApplicationProblemPlusJSONResponse{
			Body:    problem(http.StatusUnauthorized, "sign in with a bearer token"),
			Headers: UnauthorizedResponseHeaders{WWWAuthenticate: &challenge},
		}}, nil
	}
	if err != nil {
		return nil, err
	}
	return GetMe200JSONResponse{Body: User{Id: u.ID, DisplayName: u.DisplayName}}, nil
}
