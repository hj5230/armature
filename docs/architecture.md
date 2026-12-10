# Architecture

Armature collapses the typical microservices control plane (API gateway, auth proxy, process supervisor, telemetry collector, MCP server, and ops dashboard) into a single pure-Go binary while keeping every business microservice completely decoupled.

## Request Lifecycle

1. **Edge Ingress**: Caddy (or Cloudflare Tunnel + Caddy) terminates TLS and forwards traffic to `armature` on `gateway.listen` (default `127.0.0.1:8080`).
2. **Zero-Trust Auth & Header Downshift (`internal/auth`)**:
   - Unconditionally strips inbound `X-Access-Sub`, `X-Access-Email`, `X-Access-Client`, and `X-Armature-Auth` headers to prevent spoofing.
   - Bypasses auth only for `/healthz` and `/meta`.
   - Verifies caller credentials via the configured provider (`cloudflare-access`, `bearer`, or `dev-bypass`) and stamps verified identity headers onto the request.
3. **Routing**:
   - `/api/rpc/<service>/<package.Service>/<Method>` and `/rpc/<service>/<package.Service>/<Method>` → `internal/gateway`
   - `POST /mcp` → `internal/mcp` (JSON-RPC 2.0 bridge to allowlisted Protobuf unary RPCs)
   - `/_ops/*` → `internal/ops` (JSON control-plane API, SSE log tail, `/_ops/ai/*` plain-text agent briefs, and `//go:embed` Web UI)
   - Static mounts declared in `armature.yaml` → `http.FileServer`
4. **Scale-to-Zero Supervision (`internal/supervisor`)**:
   - Resolves `<service>` to its deterministic loopback port (`127.0.0.1:18100+`).
   - If the service has `lifecycle: on-demand` and is currently `sleeping`, `ensureAwake` spawns the process under a single-flight lock, waits for `GET /healthz` to return `200`, and forwards the waiting request transparently.
   - A background reaper periodically checks `lastActive` and sends `SIGTERM` to idle `on-demand` services once `idle_timeout` elapses, returning them to `sleeping`.
5. **Telemetry & Persistence (`internal/telemetry`, `internal/store`)**:
   - Every proxied RPC emits a `RequestEvent` (service, procedure, status, latency ms, bytes, caller email).
   - In-memory rolling windows compute per-procedure `p50`/`p95`/`p99` latency and status buckets, flushed periodically to pure-Go SQLite (`modernc.org/sqlite`).

## Protobuf Descriptors & Auto-MCP

`internal/descriptor` parses standard `protoc --descriptor_set_out` (`FileDescriptorSet`) binaries:

- **Wire Compatibility Checker**: Compares an old and new `FileDescriptorSet` to catch breaking changes (removed services/methods, deleted fields, changed field types or wire numbers) before deployment.
- **Auto-MCP Server (`internal/mcp`)**: Converts each allowlisted unary RPC method into a JSON-RPC 2.0 MCP tool named `<service>__<Method>` with a JSON Schema derived directly from the Protobuf request message. Calling `tools/call` goes through the same `supervisor.Resolve` path (waking `on-demand` services automatically) and forwards verified `X-Access-*` headers.
