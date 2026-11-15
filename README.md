# Armature

**The structural skeleton for polyglot Protobuf/ConnectRPC micro-meshes on a $4 VPS.**

Armature compiles a zero-code BFF gateway, Zero-Trust auth & header downshift, scale-to-zero process supervision, Protobuf-driven Auto-MCP (`POST /mcp`), single-SSH bare-metal deployment, and an embedded `/_ops` control plane into one pure-Go binary.

## Quickstart (`v0.3.0`)

```bash
go build -o bin/armature ./cmd/armature
./bin/armature init my-mesh
./bin/armature add service greeter --lang go
./bin/armature add service summarizer --lang python --on-demand
./bin/armature dev
```

Open `http://127.0.0.1:8080/_ops/` for the embedded console or fetch `http://127.0.0.1:8080/_ops/ai/status` for the plain-text agent brief.

## Zero-Lock-In Service Contract

Every microservice listens on `127.0.0.1:$PORT`, serves `GET /healthz`, and exposes standard Connect/HTTP RPC routes — zero Armature SDK imports required.

## Development

```bash
make vet test build
```

## License

MIT
