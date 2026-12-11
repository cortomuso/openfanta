package auth_test

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/openfanta/openfanta/internal/auth"
	"github.com/openfanta/openfanta/internal/auth/authtest"
)

var ctx = context.Background()

func TestVerifyAcceptsATokenForAConfiguredClient(t *testing.T) {
	is := authtest.New(t)
	v := auth.New([]auth.Issuer{{URL: is.URL, Audiences: []string{"web", "ios"}}})
	claims := is.Claims("ios", "user-1")
	claims["name"] = "Mario Rossi"
	id, err := v.Verify(ctx, is.Token(t, claims))
	if err != nil {
		t.Fatal(err)
	}
	if id != (auth.Identity{Issuer: is.URL, Subject: "user-1", Name: "Mario Rossi"}) {
		t.Errorf("identity = %+v", id)
	}
}

func TestVerifyRejectsBadTokens(t *testing.T) {
	is, other := authtest.New(t), authtest.New(t)
	v := auth.New([]auth.Issuer{{URL: is.URL, Audiences: []string{"web"}}})

	expired := is.Claims("web", "u")
	expired["exp"] = time.Now().Add(-time.Minute).Unix()
	noSubject := is.Claims("web", "")
	forged := is.Claims("web", "u") // claims is.URL but signed with other's key
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	body := base64.RawURLEncoding.EncodeToString([]byte(`{"iss":"` + is.URL + `","aud":"web","sub":"u","exp":9999999999}`))

	cases := map[string]string{
		"garbage":          "not-a-token",
		"too long":         strings.Repeat("a", 20000),
		"other audience":   is.Token(t, is.Claims("android", "u")),
		"expired":          is.Token(t, expired),
		"no subject":       is.Token(t, noSubject),
		"untrusted issuer": other.Token(t, other.Claims("web", "u")),
		"forged signature": other.Token(t, forged),
		"unsigned":         header + "." + body + ".",
		"tampered payload": tamper(is.Token(t, is.Claims("web", "u")), body),
	}
	for name, raw := range cases {
		if _, err := v.Verify(ctx, raw); !errors.Is(err, auth.ErrInvalidToken) {
			t.Errorf("%s: err = %v, want ErrInvalidToken", name, err)
		}
	}
	if _, err := auth.New(nil).Verify(ctx, is.Token(t, is.Claims("web", "u"))); !errors.Is(err, auth.ErrInvalidToken) {
		t.Errorf("no issuers configured: err = %v", err)
	}
}

// tamper swaps the payload of a signed token.
func tamper(raw, payload string) string {
	parts := strings.Split(raw, ".")
	return parts[0] + "." + payload + "." + parts[2]
}

func TestVerifyReportsAnUnreachableIssuer(t *testing.T) {
	is := authtest.New(t)
	v := auth.New([]auth.Issuer{{URL: is.URL, Audiences: []string{"web"}}})
	raw := is.Token(t, is.Claims("web", "u"))
	is.Close()
	for range 2 { // the second attempt waits out the retry delay without calling the issuer
		if _, err := v.Verify(ctx, raw); !errors.Is(err, auth.ErrUnavailable) {
			t.Fatalf("err = %v, want ErrUnavailable", err)
		}
	}
}

func TestParseIssuers(t *testing.T) {
	got, err := auth.ParseIssuers(" https://accounts.google.com=a|b , http://127.0.0.1:9000=c,")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].URL != "https://accounts.google.com" || strings.Join(got[0].Audiences, ",") != "a,b" ||
		got[1].URL != "http://127.0.0.1:9000" {
		t.Errorf("issuers = %+v", got)
	}
	if got, err := auth.ParseIssuers(""); err != nil || got != nil {
		t.Errorf("empty = %v, %v", got, err)
	}
	for _, bad := range []string{
		"https://accounts.google.com",             // no client id
		"https://accounts.google.com=",            // no client id
		"http://issuer.example.com=a",             // not https
		"issuer.example.com=a",                    // not a URL
		"https://a.example=x,https://a.example=y", // twice
	} {
		if _, err := auth.ParseIssuers(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
