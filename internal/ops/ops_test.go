package ops

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hj5230/armature/internal/config"
	"github.com/hj5230/armature/internal/gateway"
	"github.com/hj5230/armature/internal/supervisor"
	"github.com/hj5230/armature/internal/telemetry"
)

func TestOpsOverviewMetricsAndAIBrief(t *testing.T) {
	cfg, err := config.Parse([]byte(`
project: demo
services:
  echo:
    lang: go
    lifecycle: on-demand
`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	sup := supervisor.New(cfg)
	tel := telemetry.NewCollector(nil)
	tel.Record(gateway.RequestEvent{
		Service: "echo", Procedure: "echo.v1.EchoService/Say",
		Status: 200, DurationMS: 3.4, Bytes: 64, UserEmail: "alice@example.com",
	})

	srv := New(Options{Config: cfg, Sup: sup, Telemetry: tel, Mode: "local", BuildSHA: "abc1234"})

	// Overview JSON
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/overview", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"project":"demo"`) {
		t.Fatalf("overview unexpected: HTTP %d body=%s", rec.Code, rec.Body.String())
	}

	// Plain-text /ai/status & /ai/metrics
	aiRec := httptest.NewRecorder()
	srv.ServeHTTP(aiRec, httptest.NewRequest(http.MethodGet, "/ai/status", nil))
	if aiRec.Code != http.StatusOK || !strings.Contains(aiRec.Body.String(), "sleeping") {
		t.Fatalf("/ai/status unexpected: HTTP %d body=%s", aiRec.Code, aiRec.Body.String())
	}

	mRec := httptest.NewRecorder()
	srv.ServeHTTP(mRec, httptest.NewRequest(http.MethodGet, "/ai/metrics", nil))
	if mRec.Code != http.StatusOK || !strings.Contains(mRec.Body.String(), "echo/echo.v1.EchoService/Say") {
		t.Fatalf("/ai/metrics unexpected: HTTP %d body=%s", mRec.Code, mRec.Body.String())
	}

	// Critical stop protection
	cfg.Services["echo"].Critical = true
	actRec := httptest.NewRecorder()
	srv.ServeHTTP(actRec, httptest.NewRequest(http.MethodPost, "/api/service-action", bytes.NewBufferString(`{"service":"echo","action":"stop"}`)))
	if actRec.Code != http.StatusPreconditionFailed {
		t.Fatalf("expected 412 for unconfirmed critical stop, got %d", actRec.Code)
	}

	// Embedded UI index.html serves cleanly without external build steps.
	uiRec := httptest.NewRecorder()
	srv.ServeHTTP(uiRec, httptest.NewRequest(http.MethodGet, "/", nil))
	if uiRec.Code != http.StatusOK || !strings.Contains(uiRec.Body.String(), "Armature · Ops Control Plane") {
		t.Fatalf("embedded UI unexpected: HTTP %d", uiRec.Code)
	}
}
