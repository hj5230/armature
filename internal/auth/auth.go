package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/hj5230/armature/internal/config"
)

// Trusted identity headers stamped by the gateway after verifying the caller.
// Any inbound occurrence of these headers is stripped BEFORE authentication so
// external callers can never spoof a downstream identity.
const (
	HeaderSub    = "X-Access-Sub"
	HeaderEmail  = "X-Access-Email"
	HeaderClient = "X-Access-Client"
	HeaderAuth   = "X-Armature-Auth"
)

// Identity represents a verified caller forwarded to loopback microservices.
type Identity struct {
	Sub    string `json:"sub,omitempty"`
	Email  string `json:"email,omitempty"`
	Client string `json:"client,omitempty"`
}

// Verifier validates an incoming HTTP request and returns its verified Identity.
type Verifier interface {
	Enabled() bool
	Provider() string
	VerifyRequest(ctx context.Context, r *http.Request) (*Identity, error)
}

// FromConfig builds the configured Verifier.
func FromConfig(cfg config.AuthConfig) Verifier {
	switch cfg.Provider {
	case "cloudflare-access":
		team := strings.TrimSpace(cfg.TeamDomain)
		if team == "" {
			team = strings.TrimSpace(os.Getenv("ACCESS_TEAM_DOMAIN"))
		}
		auds := cfg.Audiences
		if len(auds) == 0 {
			for _, part := range strings.Split(os.Getenv("ACCESS_AUD"), ",") {
				if s := strings.TrimSpace(part); s != "" {
					auds = append(auds, s)
				}
			}
		}
		return NewCloudflareAccessVerifier(team, auds, "")
	case "bearer":
		envKey := cfg.TokenEnv
		if envKey == "" {
			envKey = "ARMATURE_AUTH_TOKEN"
		}
		return NewBearerVerifier(os.Getenv(envKey))
	case "dev-bypass":
		return &devBypassVerifier{}
	default:
		return &noopVerifier{}
	}
}

// Middleware strips spoofable identity headers, bypasses unauthenticated
// liveness probes (/healthz, /meta), verifies credentials, and stamps verified
// X-Access-* headers for downstream services.
func Middleware(v Verifier, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Del(HeaderSub)
		r.Header.Del(HeaderEmail)
		r.Header.Del(HeaderClient)
		r.Header.Del(HeaderAuth)

		if v == nil || !v.Enabled() {
			next.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == "/healthz" || r.URL.Path == "/meta" {
			next.ServeHTTP(w, r)
			return
		}
		id, err := v.VerifyRequest(r.Context(), r)
		if err != nil || id == nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if id.Sub != "" {
			r.Header.Set(HeaderSub, id.Sub)
		}
		if id.Email != "" {
			r.Header.Set(HeaderEmail, id.Email)
		}
		if id.Client != "" {
			r.Header.Set(HeaderClient, id.Client)
		}
		r.Header.Set(HeaderAuth, v.Provider())
		next.ServeHTTP(w, r)
	})
}

type noopVerifier struct{}

func (*noopVerifier) Enabled() bool                                          { return false }
func (*noopVerifier) Provider() string                                       { return "none" }
func (*noopVerifier) VerifyRequest(context.Context, *http.Request) (*Identity, error) { return nil, nil }

type devBypassVerifier struct{}

func (*devBypassVerifier) Enabled() bool    { return true }
func (*devBypassVerifier) Provider() string { return "dev-bypass" }
func (*devBypassVerifier) VerifyRequest(context.Context, *http.Request) (*Identity, error) {
	return &Identity{Sub: "dev-local", Email: "dev@example.com"}, nil
}

// BearerVerifier validates a static bearer token or X-API-Key header in constant time.
type BearerVerifier struct {
	token []byte
}

func NewBearerVerifier(token string) *BearerVerifier {
	return &BearerVerifier{token: []byte(strings.TrimSpace(token))}
}

func (b *BearerVerifier) Enabled() bool    { return len(b.token) > 0 }
func (b *BearerVerifier) Provider() string { return "bearer" }

func (b *BearerVerifier) VerifyRequest(_ context.Context, r *http.Request) (*Identity, error) {
	if !b.Enabled() {
		return nil, errors.New("bearer token not configured")
	}
	candidate := ""
	if hdr := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(hdr, "Bearer ") {
		candidate = strings.TrimSpace(strings.TrimPrefix(hdr, "Bearer "))
	} else if key := strings.TrimSpace(r.Header.Get("X-API-Key")); key != "" {
		candidate = key
	}
	if len(candidate) == 0 || subtle.ConstantTimeCompare([]byte(candidate), b.token) != 1 {
		return nil, errors.New("invalid bearer token")
	}
	return &Identity{Sub: "bearer-client", Client: "api-token"}, nil
}
