package ops

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/hj5230/armature/internal/telemetry"
)

const aiBrief = `armature /_ops/ai — token-efficient plain-text operational brief for coding agents.

Endpoints:
  GET /_ops/ai                                    this guide
  GET /_ops/ai/status                             project, host RAM/disk, service states & scale-to-zero status
  GET /_ops/ai/metrics                            per-procedure RPC QPS, errors, P50/P95 latency
  GET /_ops/ai/runs[?limit=15]                    recent build/ship/rollback workflow runs
  GET /_ops/ai/logs?service=<name>[&n=80&grep=..] recent log lines from a managed service
  GET /_ops/ai/catalog                            discovered Protobuf RPCs and auto-exposed MCP tools
`

func (s *Server) handleAIUsage(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(aiBrief))
}

func (s *Server) handleAIStatus(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	hm := telemetry.SampleHost()
	var b strings.Builder
	fmt.Fprintf(&b, "# Armature Status: %s (mode=%s build=%s)\n", s.cfg.Project, s.mode, s.buildSHA)
	fmt.Fprintf(&b, "host: load=%.2f ram=%d/%dMB (avail=%dMB) disk=%d%% (%.2fGB free)\n",
		hm.CPULoad1, hm.MemUsedMB, hm.MemTotalMB, hm.MemAvailMB, hm.DiskUsedPct, hm.DiskAvailGB)
	b.WriteString("\n## Services\n")
	if s.sup != nil {
		for _, st := range s.sup.Status() {
			fmt.Fprintf(&b, "  %-16s port=%-5d lifecycle=%-9s state=%-9s pid=%-6d restarts=%d\n",
				st.Name, st.Port, st.Lifecycle, st.State, st.PID, st.RestartCnt)
		}
	}
	_, _ = w.Write([]byte(b.String()))
}

func (s *Server) handleAIMetrics(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	var b strings.Builder
	b.WriteString("# RPC Method Telemetry\n")
	if s.tel != nil {
		snap := s.tel.Snapshot()
		fmt.Fprintf(&b, "total_requests=%d total_errors=%d total_bytes=%d\n",
			snap.TotalRequests, snap.TotalErrors, snap.TotalBytes)
		for _, m := range snap.Methods {
			fmt.Fprintf(&b, "  %4d reqs (err=%d p50=%.1fms p95=%.1fms) %s/%s\n",
				m.Requests, m.Errors, m.P50MS, m.P95MS, m.Service, m.Procedure)
		}
	}
	_, _ = w.Write([]byte(b.String()))
}

func (s *Server) handleAIRuns(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	var b strings.Builder
	b.WriteString("# Recent Runs\n")
	if s.st != nil {
		runs, _ := s.st.ListRuns(limit)
		for _, run := range runs {
			fmt.Fprintf(&b, "  %s %-9s %-8s env=%-5s comps=[%s] %s\n",
				run.ID, run.Status, run.Kind, run.TargetEnv, strings.Join(run.Components, ","), run.Summary)
		}
	}
	_, _ = w.Write([]byte(b.String()))
}

func (s *Server) handleAILogs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	svc := r.URL.Query().Get("service")
	if svc == "" {
		http.Error(w, "service query param required", http.StatusBadRequest)
		return
	}
	n, _ := strconv.Atoi(r.URL.Query().Get("n"))
	if s.sup == nil {
		return
	}
	lines, err := s.sup.ReadLogs(svc, n, r.URL.Query().Get("grep"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	_, _ = w.Write([]byte(strings.Join(lines, "\n") + "\n"))
}

func (s *Server) handleAICatalog(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	var b strings.Builder
	b.WriteString("# Protobuf RPC Catalog\n")
	if s.cat != nil {
		for _, m := range s.cat.Methods {
			fmt.Fprintf(&b, "  %s (%s -> %s) %s\n", m.Procedure, m.InputName, m.OutputName, m.Description)
		}
	}
	b.WriteString("\n# Auto-Exposed MCP Tools\n")
	if s.mcpSrv != nil {
		for _, t := range s.mcpSrv.Tools() {
			fmt.Fprintf(&b, "  %-28s -> %s/%s : %s\n", t.Name, t.ServiceName, t.Procedure, t.Description)
		}
	}
	_, _ = w.Write([]byte(b.String()))
}
