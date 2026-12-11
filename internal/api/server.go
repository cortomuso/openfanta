package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/openfanta/openfanta/internal/app"
	"github.com/openfanta/openfanta/internal/auth"
)

// Server implements StrictServerInterface on top of the application's use cases.
type Server struct {
	app    *app.App
	tokens *auth.Verifier
}

var _ StrictServerInterface = (*Server)(nil)

// NewServer returns a Server that signs callers in with the ID tokens that tokens verifies.
func NewServer(a *app.App, tokens *auth.Verifier) *Server {
	return &Server{app: a, tokens: tokens}
}

// NewHandler builds the complete HTTP handler: routes, error mapping and middleware.
func NewHandler(s *Server, log *slog.Logger) http.Handler {
	strict := NewStrictHandlerWithOptions(s, nil, StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			writeProblem(w, http.StatusBadRequest, err.Error())
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			log.ErrorContext(r.Context(), "request failed", "path", r.URL.Path, "error", err)
			writeProblem(w, http.StatusInternalServerError, "internal error")
		},
	})
	h := HandlerWithOptions(strict, StdHTTPServerOptions{
		ErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			writeProblem(w, http.StatusBadRequest, err.Error())
		},
	})
	return chain(h, recoverer(log), requestLogger(log), timeout(10*time.Second), etag, authenticate(s, log))
}

func problem(status int, detail string) Problem {
	return Problem{Type: "about:blank", Title: http.StatusText(status), Status: status, Detail: &detail}
}

// notFound returns the 404 problem for an app.NotFoundError.
func notFound(err error) (Problem, bool) {
	var nf app.NotFoundError
	if !errors.As(err, &nf) {
		return Problem{}, false
	}
	return problem(http.StatusNotFound, nf.Error()), true
}

func badRequest(err error) Problem {
	return problem(http.StatusBadRequest, err.Error())
}

func writeProblem(w http.ResponseWriter, status int, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(problem(status, detail))
}

// GetHealth implements StrictServerInterface.
func (s *Server) GetHealth(context.Context, GetHealthRequestObject) (GetHealthResponseObject, error) {
	return GetHealth200JSONResponse{Status: "ok"}, nil
}

// GetReady implements StrictServerInterface.
func (s *Server) GetReady(ctx context.Context, _ GetReadyRequestObject) (GetReadyResponseObject, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := s.app.Ready(ctx); err != nil {
		return GetReady503ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse(
			problem(http.StatusServiceUnavailable, "database unavailable"),
		)}, nil
	}
	return GetReady200JSONResponse{Status: "ok"}, nil
}
