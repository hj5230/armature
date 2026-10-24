package deploy

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/hj5230/armature/internal/config"
)

// Executor abstracts remote SSH execution vs local on-host execution (and unit test mocks).
type Executor interface {
	Run(ctx context.Context, script string, stdin io.Reader) (string, error)
}

// SSHExecutor runs scripts over SSH (or locally via bash when LocalExec is true).
type SSHExecutor struct {
	Host      string
	SSHKey    string
	LocalExec bool
}

func (e *SSHExecutor) Run(ctx context.Context, script string, stdin io.Reader) (string, error) {
	var cmd *exec.Cmd
	if e.LocalExec {
		cmd = exec.CommandContext(ctx, "bash", "-c", script)
	} else {
		args := []string{"-o", "BatchMode=yes", "-o", "ConnectTimeout=10", "-o", "ServerAliveInterval=15"}
		if e.SSHKey != "" {
			args = append([]string{"-i", config.ExpandHome(e.SSHKey)}, args...)
		}
		args = append(args, e.Host, script)
		cmd = exec.CommandContext(ctx, "ssh", args...)
	}
	cmd.Stdin = stdin
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return out.String(), err
}

// Artifact is one staged local directory ready to ship into releases/<Name>/<ReleaseID>/.
type Artifact struct {
	Name     string
	LocalDir string
	Unit     string // optional systemd unit to restart
}

// Deployer performs atomic symlink releases and rollbacks on a target Linux host.
type Deployer struct {
	Cfg       *config.Config
	Exec      Executor
	LocalExec bool
}

// NewDeployer constructs a Deployer from cfg.
func NewDeployer(cfg *config.Config, localExec bool) *Deployer {
	return &Deployer{
		Cfg:       cfg,
		LocalExec: localExec,
		Exec: &SSHExecutor{
			Host:      cfg.Deploy.Host,
			SSHKey:    cfg.Deploy.SSHKey,
			LocalExec: localExec,
		},
	}
}

// BuildDeployScript generates the atomic release + 4-gate verify + auto-rollback script.
func (d *Deployer) BuildDeployScript(releaseID string, comps, units []string, hasInfra bool) string {
	domains := strings.Join(d.Cfg.Deploy.Domains, " ")
	gwAddr := d.Cfg.Gateway.Listen
	if gwAddr == "" {
		gwAddr = config.DefaultListenAddr
	}
	return fmt.Sprintf(`set -euo pipefail
BASE=%q
REL_ID=%q
KEEP=%d
COMPS=%q
UNITS=%q
HAS_INFRA=%t
DOMAINS=%q
GW_ADDR=%q

TMP=$(mktemp -d /tmp/armature-deploy-XXXXXX)
trap 'rm -rf "$TMP"' EXIT
tar -xzf - -C "$TMP"

mkdir -p "$BASE/releases" "$BASE/current" "$BASE/maintenance"

PREV_FILE="$TMP/prev.tsv"
: > "$PREV_FILE"
for c in $COMPS; do
  if [ -L "$BASE/current/$c" ]; then
    echo "$c|$(readlink "$BASE/current/$c")" >> "$PREV_FILE"
  fi
done

rollback_all() {
  echo "[ROLLBACK] Post-Deploy Gate failed — reverting symlinks..."
  while IFS='|' read -r c target; do
    [ -n "$c" ] && [ -n "$target" ] && ln -sfn "$target" "$BASE/current/$c"
  done < "$PREV_FILE"
  for u in $UNITS; do
    systemctl restart "$u" || true
  done
}

if [ "$HAS_INFRA" = "true" ] && [ -d "$TMP/infra" ]; then
  [ -f "$TMP/infra/Caddyfile" ] && cp "$TMP/infra/Caddyfile" /etc/caddy/Caddyfile
  [ -f "$TMP/infra/cloudflared.yml" ] && cp "$TMP/infra/cloudflared.yml" /etc/cloudflared/config.yml
  for svc in "$TMP/infra"/*.service; do
    [ -f "$svc" ] && cp "$svc" /etc/systemd/system/
  done
  touch /var/lib/caddy/access.jsonl
  chown caddy:caddy /var/lib/caddy/access.jsonl
  chmod 640 /var/lib/caddy/access.jsonl
  runuser -u caddy -- caddy validate --config /etc/caddy/Caddyfile
  systemctl daemon-reload
fi

for c in $COMPS; do
  mkdir -p "$BASE/releases/$c"
  rm -rf "$BASE/releases/$c/$REL_ID"
  mv "$TMP/releases/$c/$REL_ID" "$BASE/releases/$c/$REL_ID"
  ln -sfn "$BASE/releases/$c/$REL_ID" "$BASE/current/$c"
  echo "[SWITCH] current/$c -> $REL_ID"
done

for u in $UNITS; do
  echo "[RESTART] $u"
  systemctl restart "$u"
done

gate_ok=true

echo "[GATE 1/4] Checking public TCP ports (only :22 allowed)..."
BAD_PORTS=$(ss -tlnp | awk 'NR>1 {print $4}' | grep -Ev '^(127\.|\[::1\]|0\.0\.0\.0:22$|\[::\]:22$|\*:22$)' || true)
if [ -n "$BAD_PORTS" ]; then
  echo "[FAIL] Unexpected public listeners: $BAD_PORTS"
  gate_ok=false
fi

echo "[GATE 2/4] Checking systemd services..."
for u in $UNITS; do
  if ! systemctl is-active --quiet "$u"; then
    echo "[FAIL] Service $u is not active"
    gate_ok=false
  fi
done

echo "[GATE 3/4] Checking loopback gateway /healthz..."
if ! curl -fsS --max-time 4 "http://$GW_ADDR/healthz" >/dev/null; then
  echo "[FAIL] gateway /healthz failed"
  gate_ok=false
fi

echo "[GATE 4/4] Checking edge Zero-Trust gate..."
for dom in $DOMAINS; do
  CODE=$(curl -s -o /dev/null -w '%%{http_code}' --max-time 6 "https://$dom/" || true)
  if [ "$CODE" != "302" ] && [ "$CODE" != "401" ] && [ "$CODE" != "403" ]; then
    echo "[FAIL] https://$dom/ returned HTTP $CODE (expected 302/401/403 auth gate)"
    gate_ok=false
  fi
done

if [ "$gate_ok" != "true" ]; then
  rollback_all
  exit 1
fi

for c in $COMPS; do
  cd "$BASE/releases/$c"
  ls -1t | tail -n +$((KEEP + 1)) | while read -r old; do
    [ -n "$old" ] && [ "$old" != "$REL_ID" ] && rm -rf "$old"
  done
done
echo "[DONE] Release $REL_ID passed all 4 gates."
`, d.Cfg.Deploy.BaseDir, releaseID, d.Cfg.Deploy.KeepReleases, strings.Join(comps, " "), strings.Join(units, " "), hasInfra, domains, gwAddr)
}

// DeployBatch streams all staged artifacts in a single tar-over-SSH invocation.
func (d *Deployer) DeployBatch(ctx context.Context, releaseID string, artifacts []Artifact, infraDir string) (string, error) {
	stageRoot, err := os.MkdirTemp("", "armature-batch-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stageRoot)

	var comps, units []string
	seenUnit := map[string]bool{}
	hasInfra := infraDir != ""
	if hasInfra {
		if err := copyTree(infraDir, filepath.Join(stageRoot, "infra")); err != nil {
			return "", fmt.Errorf("stage infra: %w", err)
		}
		for _, u := range []string{"caddy", "cloudflared"} {
			seenUnit[u] = true
			units = append(units, u)
		}
	}
	for _, art := range artifacts {
		comps = append(comps, art.Name)
		dst := filepath.Join(stageRoot, "releases", art.Name, releaseID)
		if err := copyTree(art.LocalDir, dst); err != nil {
			return "", fmt.Errorf("stage %s: %w", art.Name, err)
		}
		if art.Unit != "" && !seenUnit[art.Unit] {
			seenUnit[art.Unit] = true
			units = append(units, art.Unit)
		}
	}

	tarPath := filepath.Join(stageRoot, "batch.tgz")
	cmd := exec.CommandContext(ctx, "tar", "-czf", tarPath, "-C", stageRoot, "--exclude=batch.tgz", ".")
	cmd.Env = append(os.Environ(), "COPYFILE_DISABLE=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("pack release tarball: %w (%s)", err, string(out))
	}
	f, err := os.Open(tarPath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	script := d.BuildDeployScript(releaseID, comps, units, hasInfra)
	return d.Exec.Run(ctx, script, f)
}

// BuildRollbackScript generates an instant symlink rollback script for one service.
// When running on-host (LocalExec) and rolling back the gateway itself, it schedules
// a detached 1-second delayed restart so the in-flight ops HTTP response flushes first.
func (d *Deployer) BuildRollbackScript(service, unit, releaseID string) string {
	selfRestart := d.LocalExec && (service == "armature" || strings.HasSuffix(unit, "-gateway"))
	return fmt.Sprintf(`set -euo pipefail
BASE=%q
COMP=%q
UNIT=%q
TARGET=%q
SELF_RESTART=%t

if [ -z "$TARGET" ]; then
  CUR=""
  [ -L "$BASE/current/$COMP" ] && CUR=$(basename "$(readlink "$BASE/current/$COMP")")
  TARGET=$(ls -1t "$BASE/releases/$COMP" | grep -v "^$CUR$" | head -n 1 || true)
fi
if [ -z "$TARGET" ] || [ ! -d "$BASE/releases/$COMP/$TARGET" ]; then
  echo "target release not found for $COMP: $TARGET" >&2
  exit 1
fi
ln -sfn "$BASE/releases/$COMP/$TARGET" "$BASE/current/$COMP"
if [ -n "$UNIT" ]; then
  if [ "$SELF_RESTART" = "true" ]; then
    (systemd-run --on-active=1 --unit="armature-self-restart-$(date +%%s)" /bin/systemctl restart "$UNIT" >/dev/null 2>&1 || nohup sh -c "sleep 1; systemctl restart '$UNIT'" >/dev/null 2>&1 &)
  else
    systemctl restart "$UNIT"
    sleep 2
    systemctl is-active --quiet "$UNIT"
  fi
fi
echo "ROLLED_BACK_TO=$TARGET"
`, d.Cfg.Deploy.BaseDir, service, unit, releaseID, selfRestart)
}

// Rollback switches current/<service> to releaseID (or the previous release if empty).
func (d *Deployer) Rollback(ctx context.Context, service, unit, releaseID string) (string, error) {
	return d.Exec.Run(ctx, d.BuildRollbackScript(service, unit, releaseID), nil)
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode())
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode())
	})
}
