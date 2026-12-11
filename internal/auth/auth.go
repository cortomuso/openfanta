// Package auth verifies OpenID Connect ID tokens from the issuers an operator trusts.
package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

var (
	// ErrInvalidToken rejects a token: malformed, unsigned by its issuer, expired, for another
	// audience or from an issuer not trusted.
	ErrInvalidToken = errors.New("invalid or expired token")
	// ErrUnavailable means the issuer's keys could not be fetched; the token may be good.
	ErrUnavailable = errors.New("identity provider unavailable")
)

const (
	maxTokenBytes = 16 << 10
	// retryAfter spaces discovery attempts against an issuer that failed.
	retryAfter = 30 * time.Second
	// googleNoScheme is the issuer Google sometimes puts in its tokens for https://accounts.google.com.
	googleNoScheme = "accounts.google.com"
)

// Issuer is a trusted OpenID provider and the client IDs its tokens must be issued to.
type Issuer struct {
	URL       string
	Audiences []string
}

// Identity is who a verified token names. Issuer is the configured URL, whatever form the
// token used, so a person always maps to the same issuer and subject.
type Identity struct {
	Issuer  string
	Subject string
	Name    string // the name claim; empty when the token has none
}

// ParseIssuers reads "issuer=client-id|client-id,issuer=client-id". Issuers must use https,
// except on a loopback host.
func ParseIssuers(v string) ([]Issuer, error) {
	var out []Issuer
	for _, entry := range strings.Split(v, ",") {
		if entry = strings.TrimSpace(entry); entry == "" {
			continue
		}
		raw, auds, ok := strings.Cut(entry, "=")
		if !ok {
			return nil, fmt.Errorf("issuer %q: want issuer=client-id[|client-id]", entry)
		}
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" || !secure(u) {
			return nil, fmt.Errorf("issuer %q: must be an https URL", raw)
		}
		is := Issuer{URL: raw}
		for _, a := range strings.Split(auds, "|") {
			if a = strings.TrimSpace(a); a != "" {
				is.Audiences = append(is.Audiences, a)
			}
		}
		if len(is.Audiences) == 0 {
			return nil, fmt.Errorf("issuer %q: no client id", raw)
		}
		if slices.ContainsFunc(out, func(o Issuer) bool { return o.URL == raw }) {
			return nil, fmt.Errorf("issuer %q: listed twice", raw)
		}
		out = append(out, is)
	}
	return out, nil
}

// secure reports whether tokens may be trusted from u: https, or plain http to this machine.
func secure(u *url.URL) bool {
	return u.Scheme == "https" || (u.Scheme == "http" && loopback(u.Hostname()))
}

func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Verifier checks ID tokens. Each issuer's discovery document is fetched on first use.
type Verifier struct {
	issuers map[string]*issuer
	client  *http.Client
	now     func() time.Time
}

type issuer struct {
	Issuer
	mu       sync.Mutex
	verifier *oidc.IDTokenVerifier
	failedAt time.Time
}

// New returns a Verifier trusting issuers. With none, every token is invalid.
func New(issuers []Issuer) *Verifier {
	v := &Verifier{issuers: map[string]*issuer{}, client: &http.Client{Timeout: 10 * time.Second}, now: time.Now}
	for _, is := range issuers {
		v.issuers[is.URL] = &issuer{Issuer: is}
	}
	return v
}

// Verify checks a raw ID token and returns who it names.
func (v *Verifier) Verify(ctx context.Context, raw string) (Identity, error) {
	if len(raw) > maxTokenBytes {
		return Identity{}, fmt.Errorf("%w: too long", ErrInvalidToken)
	}
	iss, err := claimedIssuer(raw)
	if err != nil {
		return Identity{}, err
	}
	is, ok := v.issuers[iss]
	if !ok && iss == googleNoScheme {
		is, ok = v.issuers["https://"+googleNoScheme]
	}
	if !ok {
		return Identity{}, fmt.Errorf("%w: issuer %q is not trusted", ErrInvalidToken, iss)
	}
	verifier, err := v.verifierFor(ctx, is)
	if err != nil {
		return Identity{}, err
	}
	tok, err := verifier.Verify(ctx, raw)
	if err != nil {
		return Identity{}, fmt.Errorf("%w: %w", ErrInvalidToken, err)
	}
	if !slices.ContainsFunc(tok.Audience, func(a string) bool { return slices.Contains(is.Audiences, a) }) {
		return Identity{}, fmt.Errorf("%w: audience %v", ErrInvalidToken, tok.Audience)
	}
	if tok.Subject == "" {
		return Identity{}, fmt.Errorf("%w: no subject", ErrInvalidToken)
	}
	var claims struct {
		Name string `json:"name"`
	}
	if err := tok.Claims(&claims); err != nil {
		return Identity{}, fmt.Errorf("%w: %w", ErrInvalidToken, err)
	}
	return Identity{Issuer: is.URL, Subject: tok.Subject, Name: claims.Name}, nil
}

// verifierFor discovers the issuer once, waiting retryAfter before trying again after a failure.
func (v *Verifier) verifierFor(ctx context.Context, is *issuer) (*oidc.IDTokenVerifier, error) {
	is.mu.Lock()
	defer is.mu.Unlock()
	if is.verifier != nil {
		return is.verifier, nil
	}
	if !is.failedAt.IsZero() && v.now().Sub(is.failedAt) < retryAfter {
		return nil, ErrUnavailable
	}
	p, err := oidc.NewProvider(oidc.ClientContext(ctx, v.client), is.URL)
	if err != nil {
		is.failedAt = v.now()
		return nil, fmt.Errorf("%w: %s: %w", ErrUnavailable, is.URL, err)
	}
	// The audience is checked against every configured client ID after verification.
	is.verifier = p.Verifier(&oidc.Config{
		SkipClientIDCheck:    true,
		SupportedSigningAlgs: []string{oidc.RS256, oidc.ES256},
		Now:                  v.now,
	})
	return is.verifier, nil
}

// claimedIssuer reads the iss claim of an unverified token, only to pick the issuer that
// must verify it.
func claimedIssuer(raw string) (string, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return "", fmt.Errorf("%w: not a JWT", ErrInvalidToken)
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", fmt.Errorf("%w: payload: %w", ErrInvalidToken, err)
	}
	var claims struct {
		Iss string `json:"iss"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil || claims.Iss == "" {
		return "", fmt.Errorf("%w: no issuer", ErrInvalidToken)
	}
	return claims.Iss, nil
}
