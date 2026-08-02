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
