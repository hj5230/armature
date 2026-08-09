package gateway

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/hj5230/armature/internal/auth"
	"github.com/hj5230/armature/internal/config"
)

type captureObserver struct {
	events []RequestEvent
}

func (o *captureObserver) Record(ev RequestEvent) {
	o.events = append(o.events, ev)
}

func portOf(t *testing.T, srv *httptest.Server) int {
	t.Helper()
	parts := strings.Split(srv.Listener.Addr().String(), ":")
	p, err := strconv.Atoi(parts[len(parts)-1])
	if err != nil {
		t.Fatalf("parse test server port: %v", err)
	}
	return p
}

func TestGatewayUnaryAndHeaderAllowlist(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"path":    r.URL.Path,
			"email":   r.Header.Get(auth.HeaderEmail),
			"custom":  r.Header.Get("X-Custom-Allowed"),
			"dropped": r.Header.Get("X-Secret-Should-Drop"),
		})
	}))
	defer upstream.Close()

	cfg, err := config.Parse([]byte(`
project: demo
services:
  echo:
    port: ` + strconv.Itoa(portOf(t, upstream)) + `
    pass_headers:
      - X-Custom-Allowed
`))
	if err != nil {
		t.Fatalf("parse cfg: %v", err)
	}

	obs := &captureObserver{}
	gw := New(cfg, nil, obs)

	req := httptest.NewRequest(http.MethodPost, "/api/rpc/echo/echo.v1.EchoService/Say", bytes.NewBufferString(`{"msg":"hi"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(auth.HeaderEmail, "alice@example.com")
	req.Header.Set("X-Custom-Allowed", "yes")
	req.Header.Set("X-Secret-Should-Drop", "no")
	rec := httptest.NewRecorder()
	gw.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("got HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode resp: %v", err)
	}
	if body["path"] != "/echo.v1.EchoService/Say" || body["email"] != "alice@example.com" || body["custom"] != "yes" || body["dropped"] != "" {
		t.Fatalf("unexpected upstream view: %+v", body)
	}
	if len(obs.events) != 1 || obs.events[0].Service != "echo" || obs.events[0].Procedure != "echo.v1.EchoService/Say" {
		t.Fatalf("unexpected telemetry events: %+v", obs.events)
	}
}

func TestGatewayRateLimit(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer upstream.Close()

	cfg, err := config.Parse([]byte(`
project: demo
services:
  limited:
    port: ` + strconv.Itoa(portOf(t, upstream)) + `
    rate_limit_rps: 0.5
`))
	if err != nil {
		t.Fatalf("parse cfg: %v", err)
	}
	gw := New(cfg, nil, nil)

	// Burst is 1 when rps=0.5 -> first succeeds, second hits 429.
	for i, want := range []int{http.StatusOK, http.StatusTooManyRequests} {
		req := httptest.NewRequest(http.MethodPost, "/rpc/limited/Ping", bytes.NewBufferString(`{}`))
		rec := httptest.NewRecorder()
		gw.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("call %d: got HTTP %d, want %d", i, rec.Code, want)
		}
	}
}

func TestGatewaySSEAndRangeStreaming(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/events":
			w.Header().Set("Content-Type", "text/event-stream")
			fl, _ := w.(http.Flusher)
			_, _ = w.Write([]byte("event: token\ndata: hello\n\n"))
			if fl != nil {
				fl.Flush()
			}
			_, _ = w.Write([]byte("event: done\ndata: ok\n\n"))
			if fl != nil {
				fl.Flush()
			}
		case "/media/clip.mp4":
			if r.Header.Get("Range") != "bytes=0-3" {
				t.Errorf("missing Range header: %q", r.Header.Get("Range"))
			}
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Accept-Ranges", "bytes")
			w.Header().Set("Content-Range", "bytes 0-3/10")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte("0123"))
		}
	}))
	defer upstream.Close()

	cfg, err := config.Parse([]byte("project: demo\nservices:\n  media:\n    port: " + strconv.Itoa(portOf(t, upstream)) + "\n"))
	if err != nil {
		t.Fatalf("parse cfg: %v", err)
	}
	gw := New(cfg, nil, nil)

	// Verify SSE streaming lane.
	sseReq := httptest.NewRequest(http.MethodGet, "/rpc/media/events", nil)
	sseRec := httptest.NewRecorder()
	gw.ServeHTTP(sseRec, sseReq)
	if sseRec.Code != http.StatusOK || sseRec.Header().Get("X-Accel-Buffering") != "no" {
		t.Fatalf("SSE headers unexpected: HTTP %d x-accel=%q", sseRec.Code, sseRec.Header().Get("X-Accel-Buffering"))
	}
	if !strings.Contains(sseRec.Body.String(), "event: token") || !strings.Contains(sseRec.Body.String(), "event: done") {
		t.Fatalf("SSE body unexpected: %q", sseRec.Body.String())
	}

	// Verify 206 Range media lane.
	rngReq := httptest.NewRequest(http.MethodGet, "/rpc/media/media/clip.mp4", nil)
	rngReq.Header.Set("Range", "bytes=0-3")
	rngRec := httptest.NewRecorder()
	gw.ServeHTTP(rngRec, rngReq)
	if rngRec.Code != http.StatusPartialContent || rngRec.Header().Get("Content-Range") != "bytes 0-3/10" || rngRec.Body.String() != "0123" {
		t.Fatalf("Range response unexpected: HTTP %d cr=%q body=%q", rngRec.Code, rngRec.Header().Get("Content-Range"), rngRec.Body.String())
	}
}
