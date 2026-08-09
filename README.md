# Armature

Structural skeleton for polyglot Protobuf/ConnectRPC micro-meshes on a single bare-metal VPS.

## Status (`v0.1.0`)

- [x] Declarative `armature.yaml` manifest & deterministic loopback port allocation (`18100+`)
- [x] Pluggable Zero-Trust auth (`cloudflare-access` JWKS RS256, `bearer`, `dev-bypass`) with inbound `X-Access-*` header downshift
- [x] Zero-code Connect/HTTP BFF gateway (`/api/rpc/<service>/<package.Service>/<Method>`) with SSE, multipart, HTTP 206 Range, CORS, and per-service rate limiting
- [ ] Embedded SQLite APM & scale-to-zero process supervisor
- [ ] Protobuf `FileDescriptorSet` → Auto-MCP bridge & `/_ops` console

## Development

```bash
make vet test
```

## License

MIT
