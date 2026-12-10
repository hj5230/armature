# Armature

**The structural skeleton for polyglot Protobuf/ConnectRPC micro-meshes on a $4 VPS.**

Armature is a single pure-Go binary that unifies a **zero-code configurable BFF gateway**, **Zero-Trust identity header downshift**, **scale-to-zero process supervision**, **auto-exposed MCP tools from Protobuf descriptors**, **atomic single-SSH bare-metal deployment**, and an **embedded `/_ops` control plane** — with **zero runtime SDK lock-in** for your microservices.

> **Why "Armature"?** In architecture and sculpture, an armature is the lightweight structural frame that holds up a skyscraper or statue without dictating its exterior skin. Every service behind Armature stays a plain Connect/HTTP process in Go, TypeScript, Python, or Rust.

---

## Architecture

```mermaid
flowchart LR
  Client["Browser / CLI / AI Agent"] --> Edge["Caddy / Cloudflare Tunnel"]
  Edge --> Auth["Zero-Trust Auth & Header Downshift"]

  subgraph Armature["Single Go Binary (armature)"]
    Auth --> GW["Zero-Code BFF Gateway (/api/rpc/*)"]
    Auth --> MCP["Auto-MCP Bridge (POST /mcp)"]
    Auth --> OPS["Embedded /_ops UI & /_ops/ai/*"]
    GW --> SUP["Scale-to-Zero Supervisor"]
    MCP --> SUP
    GW --> TEL["Per-RPC APM + SQLite Store"]
    OPS --> TEL
    OPS --> SUP
  end

  SUP --> S1["Go Service (127.0.0.1:18100 · always)"]
  SUP --> S2["Python Service (127.0.0.1:18102 · on-demand)"]
  SUP --> S3["Node/TS Service (127.0.0.1:18101 · always)"]
```

## Key Capabilities

- **One Manifest (`armature.yaml`)**: Declare RPC services, static frontends, Zero-Trust auth, MCP allowlists, and bare-metal deploy targets in one file. Loopback ports are deterministically assigned (`18100+`).
- **Zero-Code BFF Gateway**: Proxies `/api/rpc/<service>/<package.Service>/<Method>` with full support for Connect/HTTP, Server-Sent Events (SSE), multipart uploads, HTTP 206 Range streaming, CORS, per-service rate limits, and timeouts.
- **Zero-Trust Auth & Header Downshift**: Supports Cloudflare Access (JWKS RS256 JWT validation, including JSON-array `aud` claims), static Bearer/API-key auth, and `dev-bypass`. Inbound `X-Access-*` headers are unconditionally stripped before auth and re-stamped from verified claims.
- **Scale-to-Zero on Bare Metal**: Services marked `lifecycle: on-demand` sleep at 0 MB RAM until the first matching RPC or MCP call arrives, wake transparently with single-flight deduplication, and get reaped cleanly after `idle_timeout`.
- **Protobuf Descriptors → Auto-MCP**: Load a compiled `FileDescriptorSet`, run wire breaking-change checks in CI, and automatically expose allowlisted unary RPCs as JSON-RPC 2.0 MCP tools (`POST /mcp`, named `<service>__<Method>`).
- **Embedded `/_ops` & Agent-Readable `/_ops/ai/*`**: Zero-dependency Web UI embedded via `//go:embed` with live service controls, per-RPC p50/p95/p99 APM, SSE log tailing, release ledger, interactive Proto/MCP tester, and plain-text `/_ops/ai/status` briefs for coding agents.
- **Single-Stream SSH Atomic Release**: Generates `Caddyfile`, `cloudflared.yml`, `systemd` units, and `launchd` plists; ships releases over one SSH tarball stream with atomic symlink swap and 4-gate health verification + automatic rollback.

---

## How Armature Compares

| Dimension | Armature | Kubernetes + Istio/Dapr | Coolify / Dokploy | Kamal | tRPC / Monolith |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **Minimum Host** | **$4 VPS (512 MB RAM)** | Multi-node / 4+ GB RAM | 2+ GB RAM + Docker | 1+ GB RAM + Docker | 512 MB RAM |
| **Container Runtime Required** | **No (native processes / systemd)** | Yes | Yes | Yes | No |
| **Polyglot Services** | **Go, TS, Python, Rust, any binary** | Yes | Yes | Yes | Single language |
| **Service SDK Lock-In** | **Zero (plain HTTP + `/healthz`)** | Sidecar / SDK | None | None | Framework-bound |
| **Scale-to-Zero Idle Reaping** | **Built-in (`on-demand`)** | Requires Knative/KEDA | No | No | No |
| **Protobuf → MCP Bridge** | **Built-in (`POST /mcp`)** | DIY | No | No | No |
| **Embedded Ops + AI Brief** | **Built-in (`/_ops`, `/_ops/ai/*`)** | External stack | Separate dashboard | CLI only | DIY |

---

## 60-Second Quickstart

```bash
# 1. Install the single Go binary
go install github.com/hj5230/armature/cmd/armature@latest

# 2. Scaffold a new polyglot workspace
mkdir my-mesh && cd my-mesh
armature init my-mesh
armature add service greeter --lang go
armature add service summarizer --lang python --on-demand

# 3. Run locally (gateway + supervisor + /_ops + /mcp)
armature dev
```

Or run the included polyglot showcase directly from this repository:

```bash
go run ./cmd/armature dev -config examples/polyglot-minimal/armature.yaml
```

Then invoke a service or inspect the ops console:

```bash
# Call Go greeter via the zero-code BFF gateway
curl -s -X POST http://127.0.0.1:8080/api/rpc/greeter/greeter.v1.GreeterService/SayHello \
  -H 'Content-Type: application/json' \
  -d '{"name":"Armature"}'

# Wake the on-demand Python summarizer transparently
curl -s -X POST http://127.0.0.1:8080/api/rpc/summarizer/summarizer.v1.SummarizerService/Summarize \
  -H 'Content-Type: application/json' \
  -d '{"text":"Armature keeps every microservice small, polyglot, and free of framework lock-in."}'

# Read the plain-text agent brief or open http://127.0.0.1:8080/_ops/
curl -s http://127.0.0.1:8080/_ops/ai/status
```

---

## Zero-Lock-In Service Contract

Armature never asks your microservices to import a Go, Node, or Python SDK. To participate in the mesh, a service only needs three standard conventions:

1. Read `PORT` from the environment and listen on `127.0.0.1:$PORT`.
2. Serve `GET /healthz` returning HTTP `200`.
3. Serve Connect/HTTP RPC routes (e.g. `POST /greeter.v1.GreeterService/SayHello`) and optionally read the gateway-verified `X-Access-Email` / `X-Access-Sub` headers.

Delete `armature.yaml` tomorrow and every single microservice still compiles and runs unchanged.

---

## Optional Frontend Micro-App Ecosystem (`packages/`)

Armature's Go core has **zero dependency** on Node.js or any frontend framework. For teams composing independent web apps behind the same gateway, `packages/` ships four lightweight, decoupled ESM packages:

- **`@armature/xframe`** — Zero-dependency typed `postMessage` transport (`IframeController` / `IframeGuest`) with strict origin checks and request/response correlation.
- **`@armature/xframe-shell`** — Framework-agnostic and UI-library-agnostic headless workspace shell (`WorkspaceHost`, `WorkspaceGuest`) plus an optional zero-dependency `<armature-shell>` Custom Element.
- **`@armature/mf-screwer`** — Optional Module Federation shared-dependency & remote-origin helper preset.
- **`@armature/mf-sticker`** — Optional keyboard shortcut parser, formatter, and registry preset.

See [docs/micro-apps.md](docs/micro-apps.md) for usage and integration details.

---

## Documentation

- [Architecture & Request Lifecycle](docs/architecture.md)
- [Configuration Reference (`armature.yaml`)](docs/configuration.md)
- [Bare-Metal Deployment & 4-Gate Rollback](docs/deployment.md)
- [Optional Micro-App Frontend Ecosystem](docs/micro-apps.md)
- [Contributing](CONTRIBUTING.md) · [Security Policy](SECURITY.md)

## Explicit Non-Goals

- **Not a multi-node cluster orchestrator**: If you need cross-region scheduling or 50-node Raft consensus, use Kubernetes or Nomad. Armature is purpose-built to make a single $4–$10 VPS feel effortless.
- **No Docker daemon required**: Armature runs native binaries/runtimes under `systemd` (Linux) or `launchd` (macOS) with cgroup memory caps and atomic symlinks.
- **No proprietary wire protocol**: Everything on the wire is standard Connect/HTTP JSON or Protobuf, JSON-RPC 2.0 MCP, and standard `postMessage`.

## License

MIT © 2026 Armature Contributors
