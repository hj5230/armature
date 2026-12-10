# Configuration Reference (`armature.yaml`)

`armature.yaml` is the single declarative manifest for local development, gateway routing, Zero-Trust auth, MCP exposure, and production deployment.

## Minimal Example

```yaml
version: 1
project: my-mesh

gateway:
  listen: 127.0.0.1:8080
  cors_origins:
    - https://app.example.com

auth:
  provider: cloudflare-access # cloudflare-access | bearer | dev-bypass | ""
  team_domain: myteam.cloudflareaccess.com
  audiences:
    - <cloudflare-access-aud-tag>

ops:
  enabled: true
  path: /_ops
  db_path: .armature/ops.db

mcp:
  enabled: true
  descriptor_set: build/descriptors.pb
  allow:
    - greeter.v1.GreeterService/*

deploy:
  driver: ssh-systemd
  host: ubuntu@vps.example.com
  base_dir: /opt/armature
  keep_releases: 5
  domains:
    - app.example.com

services:
  greeter:
    kind: rpc
    lang: go
    dir: services/greeter
    proto: contracts/greeter/v1/greeter.proto
    package: greeter.v1
    command: ./greeter
    lifecycle: always
    memory_max: 64M

  summarizer:
    kind: rpc
    lang: python
    dir: services/summarizer
    package: summarizer.v1
    command: python3 server.py
    lifecycle: on-demand
    idle_timeout: 5m
    startup_timeout: 5s
    memory_max: 128M

  web:
    kind: static
    dir: apps/web
    dist_dir: dist
    mount_path: /app
```

## Key Fields

### `auth`
- `provider`:
  - `cloudflare-access`: Validates `Cf-Access-Jwt-Assertion` header or `CF_Authorization` cookie against `https://<team_domain>/cdn-cgi/access/certs` (JWKS RS256). Accepts both string and JSON-array `aud` claims.
  - `bearer`: Validates `Authorization: Bearer <token>` or `X-API-Key: <token>` against the env var named by `token_env` (default `ARMATURE_AUTH_TOKEN`) using constant-time comparison.
  - `dev-bypass`: Local development only; injects `X-Access-Sub: dev-local` and `X-Access-Email: dev@example.com`.
  - `""` (empty): Auth disabled.

### `services.<name>`
- `kind`: `rpc` (default) or `static`.
- `port`: Optional explicit loopback port. When omitted, Armature assigns a deterministic port starting at `18100` in sorted service-name order.
- `lifecycle`: `always` (default) or `on-demand` (scale-to-zero).
- `idle_timeout`: Duration before an idle `on-demand` service is stopped (default `10m`).
- `startup_timeout`: Maximum wait for `/healthz` on wake (default `5s`).
- `rate_limit_rps`: Optional token-bucket requests-per-second cap per service.
- `max_body_mb`: Optional maximum request body size in MiB (default `16`).
- `timeout`: Per-request upstream proxy timeout (default `30s`).
- `pass_headers`: Additional inbound request headers to forward to the upstream service.
