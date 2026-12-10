# Bare-Metal Deployment & 4-Gate Rollback

Armature deploys polyglot microservice meshes onto a single Linux VPS (or macOS host) with no Docker daemon and no external orchestrator.

## 1. Generate Host Infrastructure Configs

```bash
armature gen -config armature.yaml -out build/infra
```

This renders deterministic, inspectable files into `build/infra/`:

- `Caddyfile` — Reverse proxy routes for your declared domains and static assets.
- `cloudflared.yml` — Cloudflare Tunnel ingress rules pointing to Caddy / Armature.
- `armature-*.service` — Hardened `systemd` units with `MemoryMax`, loopback binding, and `Restart=on-failure`.
- `dev.armature.*.plist` — Equivalent `launchd` plists for macOS hosts.

## 2. Single-Stream SSH Atomic Release

```bash
# Preview the release plan without touching the remote host
armature ship -config armature.yaml --dry-run

# Ship atomically
armature ship -config armature.yaml
```

`armature ship` packs artifacts and rendered configs into a single tarball stream over one SSH connection and executes an atomic release script on the host:

1. Extracts into `<base_dir>/releases/<release-id>/`.
2. **Gate 1 — Config Validation**: Validates the rendered `Caddyfile` as the `caddy` user (`sudo -u caddy caddy validate`) before touching any live symlink.
3. **Gate 2 — Atomic Symlink Swap & Reload**: Flips `<base_dir>/current` atomically and reloads `systemd` / Caddy while guarding against self-restart races when `armature` updates itself.
4. **Gate 3 — Process Liveness**: Verifies every `always` service unit is active and passes `GET /healthz`.
5. **Gate 4 — Smoke Checks**: Executes any `deploy.smoke_checks` declared in `armature.yaml`.

If any gate fails, the deployer automatically restores the previous `<base_dir>/current` symlink, reloads units, and exits non-zero.

## 3. Instant Rollback & Agent Status

```bash
# Roll back a service to its previous release (or a specific --release ID)
armature rollback greeter

# Inspect live host health and recent releases in plain text
armature status -url https://app.example.com/_ops
```
