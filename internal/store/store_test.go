package store

import (
	"path/filepath"
	"testing"
	"time"
)

func TestStoreLifecycleAndMetrics(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "armature.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	now := time.Now().UTC()
	if err := st.CreateRun(WorkflowRun{
		ID:         "run-001",
		Trigger:    "cli",
		Kind:       "ship",
		TargetEnv:  "cloud",
		Components: []string{"echo", "web"},
		Status:     "running",
		GitSHA:     "abc1234",
		StartedAt:  now.Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	if err := st.UpsertStep(WorkflowStep{
		RunID:     "run-001",
		Seq:       1,
		Component: "echo",
		Phase:     "build",
		Status:    "succeeded",
		StartedAt: now.Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("UpsertStep: %v", err)
	}
	if _, err := st.AppendLog("run-001", 1, "stdout", "built echo binary"); err != nil {
		t.Fatalf("AppendLog: %v", err)
	}
	if err := st.FinishRun("run-001", "succeeded", "all gates passed"); err != nil {
		t.Fatalf("FinishRun: %v", err)
	}

	run, logs, err := st.GetRun("run-001")
	if err != nil || run.Status != "succeeded" || len(run.Steps) != 1 || len(logs) != 1 {
		t.Fatalf("GetRun unexpected: run=%+v logs=%d err=%v", run, len(logs), err)
	}

	if err := st.RecordRelease(ReleaseRecord{
		ID: "20260819-120000-abc1234", Service: "echo", Env: "cloud",
		GitSHA: "abc1234", Status: "active", CreatedAt: now.Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("RecordRelease: %v", err)
	}
	rels, err := st.ListReleases("echo", 10)
	if err != nil || len(rels) != 1 {
		t.Fatalf("ListReleases: %+v err=%v", rels, err)
	}

	bucket := now.Format("2006-01-02T15:04Z")
	if err := st.UpsertMethodMetric(MethodMetricRow{
		Bucket: bucket, Service: "echo", Procedure: "echo.v1.EchoService/Say",
		Requests: 12, Errors: 1, Bytes: 4096, P50MS: 4.2, P95MS: 18.5, LastCaller: "alice@example.com",
	}); err != nil {
		t.Fatalf("UpsertMethodMetric: %v", err)
	}
	stats, err := st.QueryMethodStats(24)
	if err != nil || len(stats) != 1 || stats[0].Requests != 12 || stats[0].Errors != 1 {
		t.Fatalf("QueryMethodStats: %+v err=%v", stats, err)
	}

	if err := st.InsertHostMetric(HostMetric{
		TS: now.Format(time.RFC3339), CPULoad1: 0.25, MemUsedMB: 180, MemAvailMB: 273, MemTotalMB: 453,
		DiskUsedPct: 62, DiskAvailGB: 3.1, ServiceRSSMB: map[string]float64{"echo": 14.5},
	}); err != nil {
		t.Fatalf("InsertHostMetric: %v", err)
	}
	hm, err := st.QueryHostMetrics(24)
	if err != nil || len(hm) != 1 || hm[0].MemTotalMB != 453 {
		t.Fatalf("QueryHostMetrics: %+v err=%v", hm, err)
	}
}
