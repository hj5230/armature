# Armature

Structural skeleton for polyglot Protobuf/ConnectRPC micro-meshes on a single bare-metal VPS.

## Status (`v0.2.0`)

- [x] Declarative `armature.yaml` manifest & deterministic loopback port allocation (`18100+`)
- [x] Pluggable Zero-Trust auth (`cloudflare-access`, `bearer`, `dev-bypass`) & anti-spoofing header downshift
- [x] Zero-code Connect/HTTP BFF gateway (`/api/rpc/<service>/<package.Service>/<Method>`)
- [x] Pure-Go SQLite persistence (`modernc.org/sqlite`) & per-procedure p50/p95 APM telemetry
- [x] Local process supervisor with `on-demand` scale-to-zero cold wake and idle reaping
- [ ] Protobuf `FileDescriptorSet` breaking-change check & Auto-MCP (`POST /mcp`)
- [ ] Single-SSH bare-metal deployment, `/_ops` UI, and unified CLI

## Development

```bash
make vet test
```

## License

MIT
