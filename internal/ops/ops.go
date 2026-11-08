package ops

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hj5230/armature/internal/auth"
	"github.com/hj5230/armature/internal/config"
	"github.com/hj5230/armature/internal/descriptor"
	"github.com/hj5230/armature/internal/mcp"
	"github.com/hj5230/armature/internal/store"
	"github.com/hj5230/armature/internal/supervisor"
	"github.com/hj5230/armature/internal/telemetry"
)

//go:embed ui/*
var embeddedUI embed.FS

// Server exposes the embedded control plane JSON API, SSE streams, and agent-first /ai/* brief.
type Server struct {
	cfg        *config.Config
	st         *store.Store
	sup        *supervisor.Supervisor
	tel        *telemetry.Collector
	cat        *descriptor.Catalog
	mcpSrv     *mcp.Server
	startedAt  time.Time
	mode       string
	buildSHA   string
	httpClient *http.Client
	mux        *http.ServeMux
}

// Options wires the runtime dependencies of the ops control plane.
type Options struct {
	Config    *config.Config
	Store     *store.Store
	Sup       *supervisor.Supervisor
	Telemetry *telemetry.Collector
	Catalog   *descriptor.Catalog
	MCP       *mcp.Server
	Mode      string
	BuildSHA  string
}

// New creates a new ops Server mounted under a prefix (typically "/_ops").
func New(opts Options) *Server {
	mode := opts.Mode
	if mode == "" {
		mode = "local"
	}
	s := &Server{
		cfg:        opts.Config,
		st:         opts.Store,
		sup:        opts.Sup,
		tel:        opts.Telemetry,
		cat:        opts.Catalog,
		mcpSrv:     opts.MCP,
		startedAt:  time.Now().UTC(),
		mode:       mode,
		buildSHA:   opts.BuildSHA,
		httpClient: &http.Client{Timeout: 15 * time.Second},
		mux:        http.NewServeMux(),
	}
	s.registerRoutes()
	return s
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("/api/overview", s.handleOverview)
	s.mux.HandleFunc("/api/metrics", s.handleMetrics)
	s.mux.HandleFunc("/api/runs", s.handleRuns)
	s.mux.HandleFunc("/api/runs/", s.handleRunDetail)
	s.mux.HandleFunc("/api/releases", s.handleReleases)
	s.mux.HandleFunc("/api/service-action", s.handleServiceAction)
	s.mux.HandleFunc("/api/logs", s.handleLogs)
	s.mux.HandleFunc("/api/logs/stream", s.handleLogStream)
	s.mux.HandleFunc("/api/catalog", s.handleCatalog)
	s.mux.HandleFunc("/api/invoke", s.handleInvoke)

	// Agent-first plain-text endpoints.
	s.mux.HandleFunc("/ai", s.handleAIUsage)
	s.mux.HandleFunc("/ai/", s.handleAIUsage)
	s.mux.HandleFunc("/ai/status", s.handleAIStatus)
	s.mux.HandleFunc("/ai/metrics", s.handleAIMetrics)
	s.mux.HandleFunc("/ai/runs", s.handleAIRuns)
	s.mux.HandleFunc("/ai/logs", s.handleAILogs)
	s.mux.HandleFunc("/ai/catalog", s.handleAICatalog)

	// Embedded zero-dependency Web Console at "/".
	uiSub, err := fs.Sub(embeddedUI, "ui")
	if err == nil {
		s.mux.Handle("/", http.FileServer(http.FS(uiSub)))
	}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) handleOverview(w http.ResponseWriter, _ *http.Request) {
	var services []supervisor.ServiceState
	if s.sup != nil {
		services = s.sup.Status()
	}
	var traffic telemetry.Snapshot
	if s.tel != nil {
		traffic = s.tel.Snapshot()
	}
	var mcpCount int
	if s.mcpSrv != nil {
		mcpCount = len(s.mcpSrv.Tools())
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"project":    s.cfg.Project,
		"mode":       s.mode,
		"build_sha":  s.buildSHA,
		"started_at": s.startedAt.Format(time.RFC3339),
		"host":       telemetry.SampleHost(),
		"services":   services,
		"static":     s.cfg.StaticServices(),
		"traffic":    traffic,
		"mcp_tools":  mcpCount,
	})
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	hours, _ := strconv.Atoi(r.URL.Query().Get("hours"))
	if hours <= 0 {
		hours = 24
	}
	var hostHistory []store.HostMetric
	var persistedMethods []store.MethodSummary
	if s.st != nil {
		hostHistory, _ = s.st.QueryHostMetrics(hours)
		persistedMethods, _ = s.st.QueryMethodStats(hours)
	}
	var live telemetry.Snapshot
	if s.tel != nil {
		live = s.tel.Snapshot()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"hours":             hours,
		"host_history":      hostHistory,
		"live_traffic":      live,
		"persisted_methods": persistedMethods,
	})
}

func (s *Server) handleRuns(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if s.st == nil {
		writeJSON(w, http.StatusOK, []store.WorkflowRun{})
		return
	}
	runs, err := s.st.ListRuns(limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, runs)
}

func (s *Server) handleRunDetail(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/runs/")
	if id == "" || s.st == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "run not found"})
		return
	}
	run, logs, err := s.st.GetRun(id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": run, "logs": logs})
}

func (s *Server) handleReleases(w http.ResponseWriter, r *http.Request) {
	svc := r.URL.Query().Get("service")
	if s.st == nil {
		writeJSON(w, http.StatusOK, []store.ReleaseRecord{})
		return
	}
	rels, err := s.st.ListReleases(svc, 60)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rels)
}

func (s *Server) handleServiceAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	var req struct {
		Service string `json:"service"`
		Action  string `json:"action"` // start | stop | restart | wake | sleep
		Confirm bool   `json:"confirm"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if s.sup == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "supervisor not attached"})
		return
	}
	if svc, ok := s.cfg.Services[req.Service]; ok && svc.Critical && req.Action == "stop" && !req.Confirm {
		writeJSON(w, http.StatusPreconditionFailed, map[string]string{"error": "stopping critical service requires confirm=true"})
		return
	}
	var err error
	switch req.Action {
	case "start":
		err = s.sup.Start(r.Context(), req.Service)
	case "stop":
		err = s.sup.Stop(req.Service)
	case "restart":
		err = s.sup.Restart(r.Context(), req.Service)
	case "wake":
		err = s.sup.Wake(r.Context(), req.Service)
	case "sleep":
		err = s.sup.Sleep(req.Service)
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported action"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "service": req.Service, "action": req.Action})
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	svc := r.URL.Query().Get("service")
	grep := r.URL.Query().Get("grep")
	n, _ := strconv.Atoi(r.URL.Query().Get("n"))
	if s.sup == nil {
		writeJSON(w, http.StatusOK, map[string]any{"lines": []string{}})
		return
	}
	lines, err := s.sup.ReadLogs(svc, n, grep)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"service": svc, "lines": lines})
}

func (s *Server) handleLogStream(w http.ResponseWriter, r *http.Request) {
	svc := r.URL.Query().Get("service")
	if svc == "" || s.sup == nil {
		http.Error(w, "service query param required", http.StatusBadRequest)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	ch, unsub, err := s.sup.SubscribeLogs(svc)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	defer unsub()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher.Flush()

	grep := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("grep")))
	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepalive.C:
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case line := <-ch:
			if grep != "" && !strings.Contains(strings.ToLower(line), grep) {
				continue
			}
			b, _ := json.Marshal(map[string]string{"line": line})
			fmt.Fprintf(w, "event: line\ndata: %s\n\n", b)
			flusher.Flush()
		}
	}
}

func (s *Server) handleCatalog(w http.ResponseWriter, _ *http.Request) {
	var methods []descriptor.MethodInfo
	if s.cat != nil {
		methods = s.cat.Methods
	}
	var tools []mcp.Tool
	if s.mcpSrv != nil {
		tools = s.mcpSrv.Tools()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"services":  s.cfg.RPCServices(),
		"methods":   methods,
		"mcp_tools": tools,
	})
}

func (s *Server) handleInvoke(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	var req struct {
		Service   string `json:"service"`
		Procedure string `json:"procedure"`
		BodyJSON  string `json:"body_json"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	var addr string
	var err error
	if s.sup != nil {
		addr, _, err = s.sup.Resolve(r.Context(), req.Service)
	} else if svc, ok := s.cfg.Services[req.Service]; ok {
		addr = svc.Addr()
	} else {
		err = fmt.Errorf("unknown service %q", req.Service)
	}
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}

	body := strings.TrimSpace(req.BodyJSON)
	if body == "" {
		body = "{}"
	}
	target := fmt.Sprintf("http://%s/%s", addr, strings.TrimLeft(req.Procedure, "/"))
	upReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, target, bytes.NewBufferString(body))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	upReq.Header.Set("Content-Type", "application/json")
	for _, h := range []string{auth.HeaderSub, auth.HeaderEmail, auth.HeaderClient, auth.HeaderAuth} {
		if v := r.Header.Get(h); v != "" {
			upReq.Header.Set(h, v)
		}
	}

	start := time.Now()
	resp, err := s.httpClient.Do(upReq)
	durMS := float64(time.Since(start).Microseconds()) / 1000.0
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": 502, "duration_ms": durMS, "error": err.Error()})
		return
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	writeJSON(w, http.StatusOK, map[string]any{
		"status":      resp.StatusCode,
		"duration_ms": durMS,
		"body":        string(raw),
	})
}
