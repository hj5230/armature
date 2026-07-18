package config

import (
	"strings"
	"testing"
	"time"
)

func TestParseDefaultsAndDeterministicPorts(t *testing.T) {
	raw := []byte(`
project: demo-mesh
auth:
  provider: dev-bypass
ops:
  enabled: true
services:
  zeta:
    lang: python
    lifecycle: on-demand
    idle_timeout: 3m
  alpha:
    lang: go
    port: 18100
  beta:
    lang: ts
  web:
    kind: static
    dist_dir: dist
`)
	cfg, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if cfg.Gateway.Listen != DefaultListenAddr {
		t.Fatalf("listen = %q, want %q", cfg.Gateway.Listen, DefaultListenAddr)
	}
	if cfg.Services["alpha"].Port != 18100 {
		t.Fatalf("alpha port = %d, want 18100", cfg.Services["alpha"].Port)
	}
	// beta comes before zeta alphabetically, and 18100 is already taken by alpha.
	if cfg.Services["beta"].Port != 18101 {
		t.Fatalf("beta port = %d, want 18101", cfg.Services["beta"].Port)
	}
	if cfg.Services["zeta"].Port != 18102 {
		t.Fatalf("zeta port = %d, want 18102", cfg.Services["zeta"].Port)
	}
	if cfg.Services["zeta"].IdleDuration != 3*time.Minute {
		t.Fatalf("zeta idle duration = %v, want 3m", cfg.Services["zeta"].IdleDuration)
	}
	if cfg.Services["web"].MountPath != "/apps/web" {
		t.Fatalf("web mount_path = %q, want /apps/web", cfg.Services["web"].MountPath)
	}
}

func TestParseValidationErrors(t *testing.T) {
	cases := []struct {
		name    string
		yaml    string
		wantErr string
	}{
		{
			name:    "missing project",
			yaml:    "services: {}",
			wantErr: "project name is required",
		},
		{
			name:    "duplicate ports",
			yaml:    "project: demo\nservices:\n  a:\n    port: 9001\n  b:\n    port: 9001\n",
			wantErr: "duplicate port",
		},
		{
			name:    "invalid lifecycle",
			yaml:    "project: demo\nservices:\n  a:\n    lifecycle: serverless\n",
			wantErr: "invalid lifecycle",
		},
		{
			name:    "invalid auth provider",
			yaml:    "project: demo\nauth:\n  provider: magic\n",
			wantErr: "unsupported auth.provider",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.yaml))
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("got err %v, want containing %q", err, tc.wantErr)
			}
		})
	}
}
