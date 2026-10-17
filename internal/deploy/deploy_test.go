package deploy

import (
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
