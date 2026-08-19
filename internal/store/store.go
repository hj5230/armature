package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// Store persists workflow runs, step logs, release records, per-method RPC APM,
// and host metrics in a single embedded pure-Go SQLite database.
type Store struct {
	db   *sql.DB
	path string
}

type WorkflowRun struct {
	ID         string         `json:"id"`
	Trigger    string         `json:"trigger"`
	Kind       string         `json:"kind"`
	TargetEnv  string         `json:"target_env"`
	Components []string       `json:"components"`
	Status     string         `json:"status"`
	GitSHA     string         `json:"git_sha,omitempty"`
	StartedAt  string         `json:"started_at"`
	FinishedAt string         `json:"finished_at,omitempty"`
	Summary    string         `json:"summary,omitempty"`
	Steps      []WorkflowStep `json:"steps,omitempty"`
}

type WorkflowStep struct {
	RunID      string `json:"run_id"`
	Seq        int    `json:"seq"`
	Component  string `json:"component"`
	Phase      string `json:"phase"`
	Command    string `json:"command,omitempty"`
	Status     string `json:"status"`
	ExitCode   int    `json:"exit_code"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
}

type LogEntry struct {
	ID      int64  `json:"id"`
	RunID   string `json:"run_id"`
	StepSeq int    `json:"step_seq"`
	TS      string `json:"ts"`
	Stream  string `json:"stream"`
	Line    string `json:"line"`
}

type ReleaseRecord struct {
	ID        string `json:"id"`
	Service   string `json:"service"`
	Env       string `json:"env"`
	GitSHA    string `json:"git_sha,omitempty"`
	Status    string `json:"status"`
	CreatedAt string `json:"created_at"`
	Notes     string `json:"notes,omitempty"`
}

type MethodMetricRow struct {
	Bucket     string  `json:"bucket"` // YYYY-MM-DDTHH:MMZ
	Service    string  `json:"service"`
	Procedure  string  `json:"procedure"`
	Requests   int64   `json:"requests"`
	Errors     int64   `json:"errors"`
	Bytes      int64   `json:"bytes"`
	P50MS      float64 `json:"p50_ms"`
	P95MS      float64 `json:"p95_ms"`
	LastCaller string  `json:"last_caller,omitempty"`
}

type MethodSummary struct {
	Service   string  `json:"service"`
	Procedure string  `json:"procedure"`
	Requests  int64   `json:"requests"`
	Errors    int64   `json:"errors"`
	Bytes     int64   `json:"bytes"`
	P50MS     float64 `json:"p50_ms"`
	P95MS     float64 `json:"p95_ms"`
}

type HostMetric struct {
	TS           string             `json:"ts"`
	CPULoad1     float64            `json:"cpu_load1"`
	MemUsedMB    int                `json:"mem_used_mb"`
	MemAvailMB   int                `json:"mem_avail_mb"`
	MemTotalMB   int                `json:"mem_total_mb"`
	SwapUsedMB   int                `json:"swap_used_mb"`
	DiskUsedPct  int                `json:"disk_used_pct"`
	DiskAvailGB  float64            `json:"disk_avail_gb"`
	ServiceRSSMB map[string]float64 `json:"service_rss_mb,omitempty"`
}

const schemaSQL = `
CREATE TABLE IF NOT EXISTS workflow_runs (
	id TEXT PRIMARY KEY,
	trigger TEXT NOT NULL,
	kind TEXT NOT NULL,
	target_env TEXT NOT NULL,
	components_json TEXT NOT NULL,
	status TEXT NOT NULL,
	git_sha TEXT NOT NULL DEFAULT '',
	started_at TEXT NOT NULL,
	finished_at TEXT NOT NULL DEFAULT '',
	summary TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS workflow_steps (
	run_id TEXT NOT NULL,
	seq INTEGER NOT NULL,
	component TEXT NOT NULL,
	phase TEXT NOT NULL,
	command TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	exit_code INTEGER NOT NULL DEFAULT 0,
	started_at TEXT NOT NULL,
	finished_at TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (run_id, seq)
);
CREATE TABLE IF NOT EXISTS run_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	run_id TEXT NOT NULL,
	step_seq INTEGER NOT NULL,
	ts TEXT NOT NULL,
	stream TEXT NOT NULL,
	line TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_run_logs_run ON run_logs(run_id, id);
CREATE TABLE IF NOT EXISTS releases (
	id TEXT NOT NULL,
	service TEXT NOT NULL,
	env TEXT NOT NULL,
	git_sha TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	created_at TEXT NOT NULL,
	notes TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (id, service, env)
);
CREATE TABLE IF NOT EXISTS rpc_metrics (
	bucket TEXT NOT NULL,
	service TEXT NOT NULL,
	procedure TEXT NOT NULL,
	requests INTEGER NOT NULL,
	errors INTEGER NOT NULL,
	bytes INTEGER NOT NULL,
	p50_ms REAL NOT NULL,
	p95_ms REAL NOT NULL,
	last_caller TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (bucket, service, procedure)
);
CREATE INDEX IF NOT EXISTS idx_rpc_metrics_bucket ON rpc_metrics(bucket);
CREATE TABLE IF NOT EXISTS host_metrics (
	ts TEXT PRIMARY KEY,
	cpu_load1 REAL NOT NULL,
	mem_used_mb INTEGER NOT NULL,
	mem_avail_mb INTEGER NOT NULL,
	mem_total_mb INTEGER NOT NULL,
	swap_used_mb INTEGER NOT NULL,
	disk_used_pct INTEGER NOT NULL,
	disk_avail_gb REAL NOT NULL,
	service_rss_json TEXT NOT NULL DEFAULT '{}'
);
`

// Open initializes the SQLite database at path (creating parent directories as needed).
func Open(path string) (*Store, error) {
	if path == "" {
		path = ":memory:"
	}
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;`); err != nil {
		db.Close()
		return nil, fmt.Errorf("sqlite pragmas: %w", err)
	}
	if _, err := db.Exec(schemaSQL); err != nil {
		db.Close()
		return nil, fmt.Errorf("init schema: %w", err)
	}
	return &Store{db: db, path: path}, nil
}

func (s *Store) Path() string { return s.path }
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) CreateRun(r WorkflowRun) error {
	comps, _ := json.Marshal(r.Components)
	_, err := s.db.Exec(
		`INSERT INTO workflow_runs(id, trigger, kind, target_env, components_json, status, git_sha, started_at, finished_at, summary)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.Trigger, r.Kind, r.TargetEnv, string(comps), r.Status, r.GitSHA, r.StartedAt, r.FinishedAt, r.Summary,
	)
	return err
}

func (s *Store) FinishRun(runID, status, summary string) error {
	_, err := s.db.Exec(
		`UPDATE workflow_runs SET status=?, summary=?, finished_at=? WHERE id=?`,
		status, summary, time.Now().UTC().Format(time.RFC3339), runID,
	)
	return err
}

func (s *Store) UpsertStep(st WorkflowStep) error {
	_, err := s.db.Exec(
		`INSERT INTO workflow_steps(run_id, seq, component, phase, command, status, exit_code, started_at, finished_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(run_id, seq) DO UPDATE SET status=excluded.status, exit_code=excluded.exit_code, finished_at=excluded.finished_at`,
		st.RunID, st.Seq, st.Component, st.Phase, st.Command, st.Status, st.ExitCode, st.StartedAt, st.FinishedAt,
	)
	return err
}

func (s *Store) AppendLog(runID string, stepSeq int, stream, line string) (LogEntry, error) {
	ts := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.Exec(
		`INSERT INTO run_logs(run_id, step_seq, ts, stream, line) VALUES(?, ?, ?, ?, ?)`,
		runID, stepSeq, ts, stream, line,
	)
	if err != nil {
		return LogEntry{}, err
	}
	id, _ := res.LastInsertId()
	return LogEntry{ID: id, RunID: runID, StepSeq: stepSeq, TS: ts, Stream: stream, Line: line}, nil
}

func (s *Store) ListRuns(limit int) ([]WorkflowRun, error) {
	if limit <= 0 {
		limit = 30
	}
	rows, err := s.db.Query(
		`SELECT id, trigger, kind, target_env, components_json, status, git_sha, started_at, finished_at, summary
		 FROM workflow_runs ORDER BY started_at DESC LIMIT ?`, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WorkflowRun
	for rows.Next() {
		var r WorkflowRun
		var cj string
		if err := rows.Scan(&r.ID, &r.Trigger, &r.Kind, &r.TargetEnv, &cj, &r.Status, &r.GitSHA, &r.StartedAt, &r.FinishedAt, &r.Summary); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(cj), &r.Components)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) GetRun(runID string) (WorkflowRun, []LogEntry, error) {
	var r WorkflowRun
	var cj string
	err := s.db.QueryRow(
		`SELECT id, trigger, kind, target_env, components_json, status, git_sha, started_at, finished_at, summary
		 FROM workflow_runs WHERE id=?`, runID,
	).Scan(&r.ID, &r.Trigger, &r.Kind, &r.TargetEnv, &cj, &r.Status, &r.GitSHA, &r.StartedAt, &r.FinishedAt, &r.Summary)
	if err != nil {
		return r, nil, err
	}
	_ = json.Unmarshal([]byte(cj), &r.Components)

	sRows, err := s.db.Query(
		`SELECT run_id, seq, component, phase, command, status, exit_code, started_at, finished_at
		 FROM workflow_steps WHERE run_id=? ORDER BY seq ASC`, runID,
	)
	if err == nil {
		defer sRows.Close()
		for sRows.Next() {
			var st WorkflowStep
			if err := sRows.Scan(&st.RunID, &st.Seq, &st.Component, &st.Phase, &st.Command, &st.Status, &st.ExitCode, &st.StartedAt, &st.FinishedAt); err == nil {
				r.Steps = append(r.Steps, st)
			}
		}
	}

	lRows, err := s.db.Query(
		`SELECT id, run_id, step_seq, ts, stream, line FROM run_logs WHERE run_id=? ORDER BY id ASC`, runID,
	)
	var logs []LogEntry
	if err == nil {
		defer lRows.Close()
		for lRows.Next() {
			var le LogEntry
			if err := lRows.Scan(&le.ID, &le.RunID, &le.StepSeq, &le.TS, &le.Stream, &le.Line); err == nil {
				logs = append(logs, le)
			}
		}
	}
	return r, logs, nil
}

func (s *Store) RecordRelease(rec ReleaseRecord) error {
	_, err := s.db.Exec(
		`INSERT INTO releases(id, service, env, git_sha, status, created_at, notes)
		 VALUES(?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id, service, env) DO UPDATE SET status=excluded.status, notes=excluded.notes`,
		rec.ID, rec.Service, rec.Env, rec.GitSHA, rec.Status, rec.CreatedAt, rec.Notes,
	)
	return err
}

func (s *Store) ListReleases(service string, limit int) ([]ReleaseRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	var rows *sql.Rows
	var err error
	if service != "" {
		rows, err = s.db.Query(
			`SELECT id, service, env, git_sha, status, created_at, notes FROM releases WHERE service=? ORDER BY created_at DESC LIMIT ?`,
			service, limit,
		)
	} else {
		rows, err = s.db.Query(
			`SELECT id, service, env, git_sha, status, created_at, notes FROM releases ORDER BY created_at DESC LIMIT ?`,
			limit,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ReleaseRecord
	for rows.Next() {
		var r ReleaseRecord
		if err := rows.Scan(&r.ID, &r.Service, &r.Env, &r.GitSHA, &r.Status, &r.CreatedAt, &r.Notes); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) UpsertMethodMetric(row MethodMetricRow) error {
	_, err := s.db.Exec(
		`INSERT INTO rpc_metrics(bucket, service, procedure, requests, errors, bytes, p50_ms, p95_ms, last_caller)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(bucket, service, procedure) DO UPDATE SET
		   requests = rpc_metrics.requests + excluded.requests,
		   errors   = rpc_metrics.errors + excluded.errors,
		   bytes    = rpc_metrics.bytes + excluded.bytes,
		   p50_ms   = excluded.p50_ms,
		   p95_ms   = MAX(rpc_metrics.p95_ms, excluded.p95_ms),
		   last_caller = CASE WHEN excluded.last_caller != '' THEN excluded.last_caller ELSE rpc_metrics.last_caller END`,
		row.Bucket, row.Service, row.Procedure, row.Requests, row.Errors, row.Bytes, row.P50MS, row.P95MS, row.LastCaller,
	)
	return err
}

func (s *Store) QueryMethodStats(hours int) ([]MethodSummary, error) {
	if hours <= 0 {
		hours = 24
	}
	cutoff := time.Now().UTC().Add(-time.Duration(hours) * time.Hour).Format("2006-01-02T15:04Z")
	rows, err := s.db.Query(
		`SELECT service, procedure, SUM(requests), SUM(errors), SUM(bytes), AVG(p50_ms), MAX(p95_ms)
		 FROM rpc_metrics WHERE bucket >= ? GROUP BY service, procedure ORDER BY SUM(requests) DESC`, cutoff,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MethodSummary
	for rows.Next() {
		var m MethodSummary
		if err := rows.Scan(&m.Service, &m.Procedure, &m.Requests, &m.Errors, &m.Bytes, &m.P50MS, &m.P95MS); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) InsertHostMetric(m HostMetric) error {
	rss, _ := json.Marshal(m.ServiceRSSMB)
	_, err := s.db.Exec(
		`INSERT OR REPLACE INTO host_metrics(ts, cpu_load1, mem_used_mb, mem_avail_mb, mem_total_mb, swap_used_mb, disk_used_pct, disk_avail_gb, service_rss_json)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.TS, m.CPULoad1, m.MemUsedMB, m.MemAvailMB, m.MemTotalMB, m.SwapUsedMB, m.DiskUsedPct, m.DiskAvailGB, string(rss),
	)
	return err
}

func (s *Store) QueryHostMetrics(hours int) ([]HostMetric, error) {
	if hours <= 0 {
		hours = 24
	}
	cutoff := time.Now().UTC().Add(-time.Duration(hours) * time.Hour).Format(time.RFC3339)
	rows, err := s.db.Query(
		`SELECT ts, cpu_load1, mem_used_mb, mem_avail_mb, mem_total_mb, swap_used_mb, disk_used_pct, disk_avail_gb, service_rss_json
		 FROM host_metrics WHERE ts >= ? ORDER BY ts ASC`, cutoff,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HostMetric
	for rows.Next() {
		var m HostMetric
		var rss string
		if err := rows.Scan(&m.TS, &m.CPULoad1, &m.MemUsedMB, &m.MemAvailMB, &m.MemTotalMB, &m.SwapUsedMB, &m.DiskUsedPct, &m.DiskAvailGB, &rss); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(rss), &m.ServiceRSSMB)
		out = append(out, m)
	}
	return out, rows.Err()
}
