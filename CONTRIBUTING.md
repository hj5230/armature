# Contributing to Armature

Thank you for your interest in contributing to **Armature**.

## Design Principles

Before opening a pull request, please keep Armature's core invariants in mind:

1. **Zero Lock-In for Microservices**: Downstream services must remain plain Connect/HTTP servers listening on `127.0.0.1:$PORT` with a `/healthz` endpoint. Never require user services to import an Armature runtime SDK.
2. **Single-Binary Core**: Keep `cmd/armature` pure Go (`CGO_ENABLED=0` compatible via `modernc.org/sqlite`) with the `/_ops` UI embedded via `//go:embed`.
3. **Decoupled Optional Frontend Ecosystem**: Packages under `packages/` (`@armature/xframe`, `@armature/xframe-shell`, `@armature/mf-screwer`, `@armature/mf-sticker`) are optional and must remain framework- and UI-library agnostic.
4. **Low-Cost Bare-Metal First**: Optimize for single-host VPS deployments ($4–$10/mo), deterministic loopback ports, and scale-to-zero idle reaping rather than multi-cluster orchestration.

## Repository Layout

```text
cmd/armature/        Unified CLI entrypoint (init, add, dev, serve, gen, ship, rollback, status)
internal/
  auth/              Zero-trust verifiers (Cloudflare Access, Bearer, dev-bypass) & header downshift
  config/            armature.yaml parser, validation, deterministic loopback port assignment
  deploy/            Caddy/cloudflared/systemd/launchd renderers + single-stream SSH atomic deploy
  descriptor/        Protobuf FileDescriptorSet loader & wire breaking-change checker
  gateway/           Zero-code Connect/HTTP reverse proxy (SSE, Range, multipart, rate-limit)
  mcp/               Auto-exposed JSON-RPC 2.0 MCP server from allowlisted Protobuf RPCs
  ops/               Control-plane JSON API, SSE log tail, /_ops/ai brief, and embedded Web UI
  scaffold/          Zero-lock-in Go / TypeScript / Python / Rust service scaffolder
  store/             Pure-Go SQLite persistence (runs, releases, telemetry rollups)
  supervisor/        Local process supervisor, health probes, and scale-to-zero idle reaper
  telemetry/         Per-procedure latency percentiles (p50/p95/p99) and status buckets
packages/            Optional browser micro-app transport, headless shell, and MF presets
examples/            Runnable showcase workspaces
docs/                Architecture, configuration, deployment, and micro-app guides
```

## Local Verification

Run the full verification suite before submitting a PR:

```bash
make vet test test-web hygiene
```

## Commit Style

Armature follows [Conventional Commits](https://www.conventionalcommits.org/):

- `feat(scope): ...` — new user-facing capability
- `fix(scope): ...` — bug fix
- `docs(scope): ...` — documentation or examples
- `ci: ...` / `chore: ...` — tooling, CI, or maintenance

Keep commits atomic and independently revertable, with passing tests at every commit.
