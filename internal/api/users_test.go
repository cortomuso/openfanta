package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/getkin/kin-openapi/routers/legacy"

	"github.com/openfanta/openfanta/internal/api"
	"github.com/openfanta/openfanta/internal/app"
	"github.com/openfanta/openfanta/internal/auth"
	"github.com/openfanta/openfanta/internal/auth/authtest"
	"github.com/openfanta/openfanta/internal/store/storetest"
)

// setupAuth is an API on an empty database that trusts one fake issuer for client "web".
func setupAuth(t *testing.T) (*fixture, *authtest.Issuer) {
	t.Helper()
	st, _ := storetest.New(t)
	is := authtest.New(t)
	spec, err := api.GetSwagger()
	if err != nil {
		t.Fatal(err)
	}
	spec.Servers = nil
	router, err := legacy.NewRouter(spec)
	if err != nil {
		t.Fatal(err)
	}
	tokens := auth.New([]auth.Issuer{{URL: is.URL, Audiences: []string{"web"}}})
	return &fixture{t: t, h: api.NewHandler(api.NewServer(app.New(st), tokens), quiet), router: router}, is
}

func (f *fixture) getAs(authorization, path string) *httptest.ResponseRecorder {
	f.t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	f.validate(req, rec)
	return rec
}

func TestMeSignsInWithAnIDToken(t *testing.T) {
	f, is := setupAuth(t)
	claims := is.Claims("web", "user-1")
	claims["name"] = "Mario Rossi"
	bearer := "Bearer " + is.Token(t, claims)

	var first, second api.User
	for _, out := range []*api.User{&first, &second} {
		rec := f.getAs(bearer, "/v1/me")
		if rec.Code != http.StatusOK {
			t.Fatalf("me = %d %s", rec.Code, rec.Body)
		}
		if cc, vary := rec.Header().Get("Cache-Control"), rec.Header().Get("Vary"); cc != "private, no-cache" || vary != "Authorization" {
			t.Errorf("Cache-Control %q, Vary %q", cc, vary)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
	if first.Id != second.Id || first.DisplayName == nil || *first.DisplayName != "Mario Rossi" {
		t.Errorf("me = %+v then %+v", first, second)
	}

	rec := f.getAs("bearer "+is.Token(t, is.Claims("web", "user-2")), "/v1/me")
	var other api.User
	if err := json.Unmarshal(rec.Body.Bytes(), &other); err != nil || other.Id == first.Id {
		t.Errorf("another subject = %+v, %v", other, err)
	}
}

func TestRequestsWithoutAValidTokenAreRejected(t *testing.T) {
	f, is := setupAuth(t)
	cases := []struct{ authorization, path, challenge string }{
		{"", "/v1/me", "Bearer"},
		{"Bearer not-a-token", "/v1/me", `Bearer error="invalid_token"`},
		{"Bearer " + is.Token(t, is.Claims("android", "u")), "/v1/seasons", `Bearer error="invalid_token"`},
		{"Basic dXNlcjpwYXNz", "/v1/seasons", `Bearer error="invalid_request"`},
		{"Bearer ", "/v1/seasons", `Bearer error="invalid_request"`},
	}
	for _, c := range cases {
		rec := f.getAs(c.authorization, c.path)
		if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") != c.challenge ||
			rec.Header().Get("Content-Type") != "application/problem+json" {
			t.Errorf("%q %s = %d %v", c.authorization, c.path, rec.Code, rec.Header())
		}
	}
	if rec := f.getAs("", "/v1/seasons"); rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "public, max-age=60" {
		t.Errorf("anonymous catalog = %d %v", rec.Code, rec.Header())
	}
}

func TestAnUnreachableIssuerIsUnavailableNotUnauthorized(t *testing.T) {
	f, is := setupAuth(t)
	bearer := "Bearer " + is.Token(t, is.Claims("web", "u"))
	is.Close()
	if rec := f.getAs(bearer, "/v1/me"); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("me = %d %s", rec.Code, rec.Body)
	}
}
