package telemetry

import (
	"path/filepath"
	"testing"

	"github.com/hj5230/armature/internal/gateway"
	"github.com/hj5230/armature/internal/store"
)

func TestCollectorPercentilesAndFlush(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "telemetry.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	col := NewCollector(st)
	latencies := []float64{2.0, 4.0, 6.0, 8.0, 10.0, 50.0}
	for i, ms := range latencies {
		status := 200
		if i == len(latencies)-1 {
			status = 500
		}
		col.Record(gateway.RequestEvent{
			Service:    "billing",
			Procedure:  "billing.v1.BillingService/Charge",
			Method:     "POST",
			Status:     status,
			DurationMS: ms,
			Bytes:      128,
			UserEmail:  "alice@example.com",
		})
	}

	snap := col.Snapshot()
	if snap.TotalRequests != 6 || snap.TotalErrors != 1 || len(snap.Methods) != 1 {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	if snap.Methods[0].P50MS != 6.0 || snap.Methods[0].P95MS != 50.0 {
		t.Fatalf("percentiles got p50=%.1f p95=%.1f, want 6.0 / 50.0", snap.Methods[0].P50MS, snap.Methods[0].P95MS)
	}
	if len(snap.Callers) != 1 || snap.Callers[0].Email != "alice@example.com" {
		t.Fatalf("unexpected callers: %+v", snap.Callers)
	}

	if err := col.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	rows, err := st.QueryMethodStats(24)
	if err != nil || len(rows) != 1 || rows[0].Requests != 6 {
		t.Fatalf("persisted method stats: %+v err=%v", rows, err)
	}

	hm := SampleHost()
	if hm.TS == "" || hm.DiskAvailGB <= 0 {
		t.Fatalf("SampleHost returned incomplete metric: %+v", hm)
	}
}
