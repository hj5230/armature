package scaffold

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hj5230/armature/internal/config"
)

func TestInitAndAddPolyglotServices(t *testing.T) {
	dir := t.TempDir()
	if err := InitProject(dir, "sample-grid"); err != nil {
		t.Fatalf("InitProject: %v", err)
	}

	langs := []struct {
		name     string
		lang     string
		onDemand bool
		expect   string
	}{
		{"billing", "go", false, "services/billing/main.go"},
		{"notes", "ts", false, "services/notes/server.mjs"},
		{"pdf", "python", true, "services/pdf/server.py"},
		{"media", "rust", true, "services/media/src/main.rs"},
	}

	for _, tc := range langs {
		if err := AddService(dir, tc.name, tc.lang, tc.onDemand); err != nil {
			t.Fatalf("AddService(%s): %v", tc.name, err)
		}
		if _, err := os.Stat(filepath.Join(dir, tc.expect)); err != nil {
			t.Fatalf("expected generated file %s: %v", tc.expect, err)
		}
	}

	// Generated armature.yaml must parse cleanly with deterministic ports.
	cfg, err := config.Load(filepath.Join(dir, "armature.yaml"))
	if err != nil {
		t.Fatalf("Load generated armature.yaml: %v", err)
	}
	if len(cfg.RPCServices()) != 4 {
		t.Fatalf("expected 4 services, got %d", len(cfg.RPCServices()))
	}
	if cfg.Services["pdf"].Lifecycle != "on-demand" {
		t.Fatalf("expected pdf lifecycle on-demand, got %q", cfg.Services["pdf"].Lifecycle)
	}
}
