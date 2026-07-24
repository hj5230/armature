package auth

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func signJWT(t *testing.T, priv *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	hdrRaw, _ := json.Marshal(map[string]string{"alg": "RS256", "kid": kid, "typ": "JWT"})
	payRaw, _ := json.Marshal(claims)
	input := base64.RawURLEncoding.EncodeToString(hdrRaw) + "." + base64.RawURLEncoding.EncodeToString(payRaw)
	sum := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatalf("sign jwt: %v", err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func startMockJWKS(t *testing.T, priv *rsa.PrivateKey, kid string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		eBytes := big.NewInt(int64(priv.PublicKey.E)).Bytes()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]string{{
				"kid": kid,
				"kty": "RSA",
				"n":   base64.RawURLEncoding.EncodeToString(priv.PublicKey.N.Bytes()),
				"e":   base64.RawURLEncoding.EncodeToString(eBytes),
			}},
		})
	}))
}

func TestMiddlewareStripsSpoofedHeadersAndEnforcesBearer(t *testing.T) {
	v := NewBearerVerifier("secret-token-123")
	var gotEmail, gotSub string
	h := Middleware(v, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotEmail = r.Header.Get(HeaderEmail)
		gotSub = r.Header.Get(HeaderSub)
		w.WriteHeader(http.StatusOK)
	}))

	// Unauthenticated request with spoofed headers is rejected.
	req := httptest.NewRequest(http.MethodGet, "/api/rpc/echo/Ping", nil)
	req.Header.Set(HeaderEmail, "spoofed@example.com")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got HTTP %d, want 401", rec.Code)
	}

	// Authenticated request strips spoofed email and injects verified sub.
	req2 := httptest.NewRequest(http.MethodGet, "/api/rpc/echo/Ping", nil)
	req2.Header.Set("Authorization", "Bearer secret-token-123")
	req2.Header.Set(HeaderEmail, "spoofed@example.com")
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("got HTTP %d, want 200", rec2.Code)
	}
	if gotEmail != "" || gotSub != "bearer-client" {
		t.Fatalf("unexpected forwarded headers: email=%q sub=%q", gotEmail, gotSub)
	}

	// /healthz bypasses auth while still stripping spoofed headers.
	req3 := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req3.Header.Set(HeaderEmail, "spoofed@example.com")
	rec3 := httptest.NewRecorder()
	h.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK || gotEmail != "" {
		t.Fatalf("healthz got HTTP %d email=%q", rec3.Code, gotEmail)
	}
}

func TestCloudflareAccessVerifier(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	const kid = "kid-2026-a"
	const team = "acme.cloudflareaccess.com"
	const aud = "aud-tag-alpha"

	jwks := startMockJWKS(t, priv, kid)
	defer jwks.Close()

	v := NewCloudflareAccessVerifier(team, []string{aud}, jwks.URL)
	var seenEmail string
	h := Middleware(v, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenEmail = r.Header.Get(HeaderEmail)
		w.WriteHeader(http.StatusOK)
	}))

	validTok := signJWT(t, priv, kid, map[string]any{
		"iss":   "https://" + team,
		"aud":   aud,
		"sub":   "usr-42",
		"email": "alice@example.com",
		"exp":   time.Now().Add(10 * time.Minute).Unix(),
	})

	req := httptest.NewRequest(http.MethodPost, "/api/rpc/echo/Say", nil)
	req.Header.Set("Cf-Access-Jwt-Assertion", validTok)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || seenEmail != "alice@example.com" {
		t.Fatalf("valid header jwt: HTTP %d email=%q", rec.Code, seenEmail)
	}

	// Cookie fallback (for browser EventSource SSE).
	reqCookie := httptest.NewRequest(http.MethodGet, "/_ops/api/logs/stream", nil)
	reqCookie.AddCookie(&http.Cookie{Name: "CF_Authorization", Value: validTok})
	recCookie := httptest.NewRecorder()
	h.ServeHTTP(recCookie, reqCookie)
	if recCookie.Code != http.StatusOK {
		t.Fatalf("valid cookie jwt: HTTP %d", recCookie.Code)
	}

	// Expired JWT rejected.
	expTok := signJWT(t, priv, kid, map[string]any{
		"iss": "https://" + team,
		"aud": aud,
		"exp": time.Now().Add(-5 * time.Minute).Unix(),
	})
	reqExp := httptest.NewRequest(http.MethodGet, "/api/rpc/echo/Say", nil)
	reqExp.Header.Set("Cf-Access-Jwt-Assertion", expTok)
	recExp := httptest.NewRecorder()
	h.ServeHTTP(recExp, reqExp)
	if recExp.Code != http.StatusUnauthorized {
		t.Fatalf("expired jwt: got HTTP %d, want 401", recExp.Code)
	}
}

func TestCloudflareAccessArrayAudience(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	const kid = "kid-array-1"
	const team = "acme.cloudflareaccess.com"
	jwks := startMockJWKS(t, priv, kid)
	defer jwks.Close()

	v := NewCloudflareAccessVerifier(team, []string{"aud-api", "aud-ops"}, jwks.URL)
	tok := signJWT(t, priv, kid, map[string]any{
		"iss":   "https://" + team,
		"aud":   []string{"aud-ops"},
		"sub":   "usr-99",
		"email": "bob@example.com",
		"exp":   time.Now().Add(10 * time.Minute).Unix(),
	})
	id, err := v.VerifyToken(t.Context(), tok, time.Now())
	if err != nil || id.Email != "bob@example.com" {
		t.Fatalf("array aud verification failed: id=%+v err=%v", id, err)
	}

	wrongTok := signJWT(t, priv, kid, map[string]any{
		"iss": "https://" + team,
		"aud": []string{"aud-other"},
		"exp": time.Now().Add(10 * time.Minute).Unix(),
	})
	if _, err := v.VerifyToken(t.Context(), wrongTok, time.Now()); err == nil {
		t.Fatalf("expected mismatch error for unknown array audience")
	}
}
