package auth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
)

// CloudflareAccessVerifier verifies Cloudflare Access RS256 JWT assertions
// against the team's published JWKS endpoint with in-memory key caching.
type CloudflareAccessVerifier struct {
	teamDomain string
	issuer     string
	certsURL   string
	audiences  map[string]bool
	httpClient *http.Client

	mu          sync.RWMutex
	keys        map[string]*rsa.PublicKey
	lastFetch   time.Time
	lastRefresh time.Time
}

// NewCloudflareAccessVerifier creates a verifier for a Cloudflare Access team.
// Pass an empty certsURL to use the default https://<teamDomain>/cdn-cgi/access/certs.
func NewCloudflareAccessVerifier(teamDomain string, audiences []string, certsURL string) *CloudflareAccessVerifier {
	teamDomain = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(teamDomain, "https://"), "http://"))
	teamDomain = strings.TrimRight(teamDomain, "/")
	audSet := make(map[string]bool, len(audiences))
	for _, a := range audiences {
		if s := strings.TrimSpace(a); s != "" {
			audSet[s] = true
		}
	}
	issuer := ""
	if teamDomain != "" {
		issuer = "https://" + teamDomain
		if certsURL == "" {
			certsURL = issuer + "/cdn-cgi/access/certs"
		}
	}
	return &CloudflareAccessVerifier{
		teamDomain: teamDomain,
		issuer:     issuer,
		certsURL:   certsURL,
		audiences:  audSet,
		httpClient: &http.Client{Timeout: 8 * time.Second},
		keys:       map[string]*rsa.PublicKey{},
	}
}

func (v *CloudflareAccessVerifier) Enabled() bool {
	return v != nil && v.teamDomain != "" && len(v.audiences) > 0
}

func (v *CloudflareAccessVerifier) Provider() string { return "cloudflare-access" }

func (v *CloudflareAccessVerifier) VerifyRequest(ctx context.Context, r *http.Request) (*Identity, error) {
	tok := strings.TrimSpace(r.Header.Get("Cf-Access-Jwt-Assertion"))
	if tok == "" {
		if c, err := r.Cookie("CF_Authorization"); err == nil {
			tok = strings.TrimSpace(c.Value)
		}
	}
	if tok == "" {
		return nil, errors.New("missing Cloudflare Access assertion")
	}
	return v.VerifyToken(ctx, tok, time.Now())
}

func (v *CloudflareAccessVerifier) VerifyToken(ctx context.Context, token string, now time.Time) (*Identity, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.New("malformed jwt")
	}
	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, errors.New("invalid jwt header encoding")
	}
	var hdr struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil {
		return nil, errors.New("invalid jwt header json")
	}
	if hdr.Alg != "RS256" || hdr.Kid == "" {
		return nil, fmt.Errorf("unsupported jwt alg=%q kid=%q", hdr.Alg, hdr.Kid)
	}

	pub, err := v.getKey(ctx, hdr.Kid)
	if err != nil {
		return nil, err
	}

	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, errors.New("invalid jwt signature encoding")
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig); err != nil {
		return nil, errors.New("invalid jwt signature")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("invalid jwt payload encoding")
	}
	var claims struct {
		Iss        string          `json:"iss"`
		Aud        json.RawMessage `json:"aud"`
		Sub        string          `json:"sub"`
		Email      string          `json:"email"`
		CommonName string          `json:"common_name"`
		Exp        int64           `json:"exp"`
		Nbf        int64           `json:"nbf"`
	}
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, errors.New("invalid jwt claims json")
	}
	if claims.Iss != v.issuer {
		return nil, fmt.Errorf("unexpected issuer %q", claims.Iss)
	}
	const skew = int64(60)
	nowSec := now.Unix()
	if claims.Exp == 0 || nowSec > claims.Exp+skew {
		return nil, errors.New("jwt expired")
	}
	if claims.Nbf != 0 && nowSec+skew < claims.Nbf {
		return nil, errors.New("jwt not yet valid")
	}
	if !v.matchAudience(claims.Aud) {
		return nil, errors.New("jwt audience mismatch")
	}
	return &Identity{
		Sub:    claims.Sub,
		Email:  claims.Email,
		Client: claims.CommonName,
	}, nil
}

func (v *CloudflareAccessVerifier) matchAudience(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		return v.audiences[single]
	}
	var multi []string
	if err := json.Unmarshal(raw, &multi); err == nil {
		for _, a := range multi {
			if v.audiences[a] {
				return true
			}
		}
	}
	return false
}

func (v *CloudflareAccessVerifier) getKey(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	v.mu.RLock()
	pub := v.keys[kid]
	stale := time.Since(v.lastFetch) > time.Hour
	v.mu.RUnlock()
	if pub != nil && !stale {
		return pub, nil
	}

	if err := v.refreshKeys(ctx, pub == nil); err != nil {
		if pub != nil {
			return pub, nil
		}
		return nil, err
	}

	v.mu.RLock()
	pub = v.keys[kid]
	v.mu.RUnlock()
	if pub == nil {
		return nil, fmt.Errorf("unknown jwks kid %q", kid)
	}
	return pub, nil
}

func (v *CloudflareAccessVerifier) refreshKeys(ctx context.Context, forceOnMissing bool) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !forceOnMissing && time.Since(v.lastFetch) <= time.Hour {
		return nil
	}
	if forceOnMissing && time.Since(v.lastRefresh) < 30*time.Second && len(v.keys) > 0 {
		return nil
	}
	v.lastRefresh = time.Now()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.certsURL, nil)
	if err != nil {
		return err
	}
	resp, err := v.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("fetch jwks: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("fetch jwks HTTP %d", resp.StatusCode)
	}
	var jwks struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&jwks); err != nil {
		return fmt.Errorf("decode jwks: %w", err)
	}
	parsed := make(map[string]*rsa.PublicKey, len(jwks.Keys))
	for _, k := range jwks.Keys {
		if k.Kty != "RSA" || k.Kid == "" || k.N == "" || k.E == "" {
			continue
		}
		nBytes, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil {
			continue
		}
		eBytes, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil {
			continue
		}
		eVal := 0
		for _, b := range eBytes {
			eVal = (eVal << 8) | int(b)
		}
		if eVal <= 0 {
			continue
		}
		parsed[k.Kid] = &rsa.PublicKey{
			N: new(big.Int).SetBytes(nBytes),
			E: eVal,
		}
	}
	if len(parsed) == 0 {
		return errors.New("jwks contained no RSA keys")
	}
	v.keys = parsed
	v.lastFetch = time.Now()
	return nil
}
