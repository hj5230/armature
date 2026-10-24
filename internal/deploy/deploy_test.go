package deploy

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hj5230/armature/internal/config"
)

func sampleConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.Parse([]byte(`
project: acme
gateway:
  listen: 127.0.0.1:8090
deploy:
  host: root@203.0.113.10
  tunnel_id: 11111111-2222-3333-4444-555555555555
  domains:
    - api.example.com
    - ops.example.com
services:
  search:
    lang: go
    memory_max: 64M
    command: ./search
  pdf:
    lang: python
    lifecycle: on-demand
    command: python3 server.py
  web:
    kind: static
    mount_path: /apps/web
`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return cfg
}

func TestRenderInfraConfigs(t *testing.T) {
	cfg := sampleConfig(t)

	caddy := RenderCaddyfile(cfg)
	if !strings.Contains(caddy, "bind 127.0.0.1") || !strings.Contains(caddy, "handle_path /apps/web/*") || !strings.Contains(caddy, "flush_interval -1") {
		t.Fatalf("unexpected Caddyfile:\n%s", caddy)
	}

	cf := RenderCloudflared(cfg)
	if !strings.Contains(cf, "hostname: api.example.com") || !strings.Contains(cf, "hostname: ops.example.com") {
		t.Fatalf("unexpected cloudflared.yml:\n%s", cf)
	}

	units := RenderSystemdUnits(cfg)
	if _, ok := units["acme-gateway.service"]; !ok {
		t.Fatalf("missing gateway systemd unit")
	}
	if _, ok := units["acme-search.service"]; !ok {
		t.Fatalf("missing always-on search systemd unit")
	}
	if _, ok := units["acme-pdf.service"]; ok {
		t.Fatalf("on-demand service must not get a standalone always-on systemd unit")
	}
	if !strings.Contains(units["acme-search.service"], "MemoryMax=64M") {
		t.Fatalf("missing MemoryMax=64M in search unit")
	}

	plists := RenderLaunchdPlists(cfg)
	if _, ok := plists["com.acme.search.plist"]; !ok {
		t.Fatalf("missing macOS launchd plist for search")
	}
}

type mockExec struct {
	lastScript string
	stdinBytes int
}

func (m *mockExec) Run(_ context.Context, script string, stdin io.Reader) (string, error) {
	m.lastScript = script
	if stdin != nil {
		b, _ := io.ReadAll(stdin)
		m.stdinBytes = len(b)
	}
	return "[DONE] mock deploy ok", nil
}

func TestDeployBatchAndRollbackScripts(t *testing.T) {
	cfg := sampleConfig(t)
	mx := &mockExec{}
	dep := &Deployer{Cfg: cfg, Exec: mx}

	artDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(artDir, "search"), []byte("bin"), 0o755)
	infraDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(infraDir, "Caddyfile"), []byte(RenderCaddyfile(cfg)), 0o644)

	out, err := dep.DeployBatch(context.Background(), "20261024-120000-abc1234", []Artifact{
		{Name: "search", LocalDir: artDir, Unit: "acme-search"},
	}, infraDir)
	if err != nil || !strings.Contains(out, "mock deploy ok") {
		t.Fatalf("DeployBatch: out=%q err=%v", out, err)
	}
	if mx.stdinBytes == 0 {
		t.Fatalf("expected non-empty tar stream on stdin")
	}
	for _, want := range []string{"GATE 1/4", "GATE 2/4", "GATE 3/4", "GATE 4/4", "rollback_all"} {
		if !strings.Contains(mx.lastScript, want) {
			t.Fatalf("deploy script missing %q", want)
		}
	}

	rb := dep.BuildRollbackScript("search", "acme-search", "20261020-000000-old")
	if !strings.Contains(rb, "ROLLED_BACK_TO=") {
		t.Fatalf("rollback script missing marker:\n%s", rb)
	}
	if !strings.Contains(mx.lastScript, "runuser -u caddy -- caddy validate") {
		t.Fatalf("expected caddy validation under caddy user")
	}

	selfDep := &Deployer{Cfg: cfg, LocalExec: true}
	selfRB := selfDep.BuildRollbackScript("armature", "acme-gateway", "20261020-000000-old")
	if !strings.Contains(selfRB, "SELF_RESTART=true") || !strings.Contains(selfRB, "systemd-run --on-active=1") {
		t.Fatalf("expected detached self-restart guard in rollback script:\n%s", selfRB)
	}
}
