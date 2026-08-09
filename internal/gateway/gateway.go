package gateway

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/hj5230/armature/internal/auth"
	"github.com/hj5230/armature/internal/config"
)

// Resolver maps a service name to a ready loopback host:port (and optionally
// wakes an on-demand service before returning).
type Resolver interface {
	Resolve(ctx context.Context, service string) (addr string, svc *config.Service, err error)
}

// StaticResolver resolves services directly from a parsed Config without process management.
type StaticResolver struct {
	Cfg *config.Config
}

func (r *StaticResolver) Resolve(_ context.Context, service string) (string, *config.Service, error) {
	if r == nil || r.Cfg == nil {
		return "", nil, fmt.Errorf("unknown service %q", service)
	}
	svc, ok := r.Cfg.Services[service]
	if !ok || svc == nil || svc.Kind != "rpc" {
		return "", nil, fmt.Errorf("unknown service %q", service)
	}
	return svc.Addr(), svc, nil
}

// RequestEvent is emitted to an optional Observer after each proxied RPC finishes.
type RequestEvent struct {
	Service    string
	Procedure  string
	Method     string
	Status     int
	DurationMS float64
	Bytes      int64
	UserEmail  string
}

// Observer receives per-procedure telemetry events from the gateway.
type Observer interface {
	Record(ev RequestEvent)
}

// Gateway is a zero-code, configuration-driven Connect/HTTP reverse proxy.
type Gateway struct {
	cfg      *config.Config
	resolver Resolver
	observer Observer
	client   *http.Client

	mu       sync.Mutex
	limiters map[string]*tokenBucket
}

// New constructs a Gateway for the given config and resolver.
func New(cfg *config.Config, resolver Resolver, observer Observer) *Gateway {
	if resolver == nil {
		resolver = &StaticResolver{Cfg: cfg}
	}
	return &Gateway{
		cfg:      cfg,
		resolver: resolver,
		observer: observer,
		client:   &http.Client{},
		limiters: map[string]*tokenBucket{},
	}
}

var baseForwardReqHeaders = []string{
	"Content-Type",
	"Accept",
	"Range",
	"If-Range",
	"If-None-Match",
	"If-Modified-Since",
	"X-Tenant-Id",
	"X-Client-Context",
	auth.HeaderSub,
	auth.HeaderEmail,
	auth.HeaderClient,
	auth.HeaderAuth,
}

var baseForwardRespHeaders = []string{
	"Content-Type",
	"Cache-Control",
	"ETag",
	"Accept-Ranges",
	"Content-Range",
	"Content-Length",
	"Last-Modified",
	"Content-Disposition",
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if g.handleCORS(w, r) {
		return
	}

	service, procedure, ok := splitRPCPath(r.URL.Path)
	if !ok {
		http.Error(w, `{"code":404,"message":"malformed rpc path"}`, http.StatusNotFound)
		return
	}

	addr, svc, err := g.resolver.Resolve(r.Context(), service)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"code":404,"message":%q}`, err.Error()), http.StatusNotFound)
		return
	}

	if svc != nil && svc.RateLimitRPS > 0 {
		if !g.limiterFor(service, svc.RateLimitRPS).Allow() {
			http.Error(w, `{"code":429,"message":"rate limit exceeded"}`, http.StatusTooManyRequests)
			return
		}
	}

	if svc != nil && svc.MaxBodyMB > 0 && r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, int64(svc.MaxBodyMB)<<20)
	}

	reqCtx := r.Context()
	if svc != nil && svc.RequestTimeout > 0 {
		var cancel context.CancelFunc
		reqCtx, cancel = context.WithTimeout(reqCtx, svc.RequestTimeout)
		defer cancel()
	}

	targetURL := fmt.Sprintf("http://%s/%s", addr, procedure)
	if r.URL.RawQuery != "" {
		targetURL += "?" + r.URL.RawQuery
	}

	upReq, err := http.NewRequestWithContext(reqCtx, r.Method, targetURL, r.Body)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"code":500,"message":%q}`, err.Error()), http.StatusInternalServerError)
		return
	}
	copyRequestHeaders(upReq.Header, r.Header, svc)
	if upReq.Header.Get("Content-Type") == "" && r.Method != http.MethodGet && r.Method != http.MethodHead {
		upReq.Header.Set("Content-Type", "application/json")
	}

	start := time.Now()
	resp, err := g.client.Do(upReq)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		g.record(service, procedure, r.Method, http.StatusBadGateway, start, 0, r.Header.Get(auth.HeaderEmail))
		http.Error(w, fmt.Sprintf(`{"code":502,"message":"service %s unreachable"}`, service), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	copyResponseHeaders(w.Header(), resp.Header)

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	isSSE := strings.HasPrefix(ct, "text/event-stream")
	if isSSE {
		w.Header().Set("X-Accel-Buffering", "no")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(resp.StatusCode)
		n := streamSSE(w, resp.Body)
		g.record(service, procedure, r.Method, resp.StatusCode, start, n, r.Header.Get(auth.HeaderEmail))
		return
	}

	// Stream all non-JSON payloads (video/audio 206 Range, images, binary downloads)
	// directly without buffering the whole payload in gateway RAM.
	w.WriteHeader(resp.StatusCode)
	n, _ := io.Copy(w, resp.Body)
	g.record(service, procedure, r.Method, resp.StatusCode, start, n, r.Header.Get(auth.HeaderEmail))
}

func streamSSE(w http.ResponseWriter, body io.Reader) int64 {
	flusher, canFlush := w.(http.Flusher)
	if canFlush {
		flusher.Flush()
	}
	buf := make([]byte, 4096)
	var total int64
	for {
		n, err := body.Read(buf)
		if n > 0 {
			written, wErr := w.Write(buf[:n])
			total += int64(written)
			if canFlush {
				flusher.Flush()
			}
			if wErr != nil {
				return total
			}
		}
		if err != nil {
			return total
		}
	}
}

func (g *Gateway) handleCORS(w http.ResponseWriter, r *http.Request) bool {
	if g.cfg == nil || len(g.cfg.Gateway.CORSOrigins) == 0 {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	allowed := false
	for _, o := range g.cfg.Gateway.CORSOrigins {
		if o == "*" || o == origin {
			allowed = true
			break
		}
	}
	if !allowed {
		return false
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Vary", "Origin")
	w.Header().Set("Access-Control-Allow-Credentials", "true")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Tenant-Id, Connect-Protocol-Version")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	return false
}

func (g *Gateway) limiterFor(service string, rps float64) *tokenBucket {
	g.mu.Lock()
	defer g.mu.Unlock()
	if b, ok := g.limiters[service]; ok {
		return b
	}
	b := newTokenBucket(rps)
	g.limiters[service] = b
	return b
}

func (g *Gateway) record(service, procedure, method string, status int, start time.Time, n int64, email string) {
	if g.observer == nil {
		return
	}
	dur := float64(time.Since(start).Microseconds()) / 1000.0
	g.observer.Record(RequestEvent{
		Service:    service,
		Procedure:  procedure,
		Method:     method,
		Status:     status,
		DurationMS: dur,
		Bytes:      n,
		UserEmail:  email,
	})
}

func splitRPCPath(path string) (service, procedure string, ok bool) {
	trimmed := ""
	switch {
	case strings.HasPrefix(path, "/api/rpc/"):
		trimmed = strings.TrimPrefix(path, "/api/rpc/")
	case strings.HasPrefix(path, "/rpc/"):
		trimmed = strings.TrimPrefix(path, "/rpc/")
	default:
		return "", "", false
	}
	svc, proc, found := strings.Cut(trimmed, "/")
	if !found || svc == "" || proc == "" {
		return "", "", false
	}
	return svc, proc, true
}

func copyRequestHeaders(dst, src http.Header, svc *config.Service) {
	for _, k := range baseForwardReqHeaders {
		if v := src.Get(k); v != "" {
			dst.Set(k, v)
		}
	}
	for k, vals := range src {
		lk := strings.ToLower(k)
		if strings.HasPrefix(lk, "connect-") || strings.HasPrefix(lk, "grpc-") {
			for _, v := range vals {
				dst.Add(k, v)
			}
		}
	}
	if svc != nil {
		for _, h := range svc.PassHeaders {
			if v := src.Get(h); v != "" {
				dst.Set(h, v)
			}
		}
	}
}

func copyResponseHeaders(dst, src http.Header) {
	for _, k := range baseForwardRespHeaders {
		if v := src.Get(k); v != "" {
			dst.Set(k, v)
		}
	}
	for k, vals := range src {
		if strings.HasPrefix(strings.ToLower(k), "connect-") {
			for _, v := range vals {
				dst.Add(k, v)
			}
		}
	}
}
