# Armature

Structural skeleton for polyglot Protobuf/ConnectRPC micro-meshes on a single bare-metal VPS.

> Early work in progress — starting with the declarative manifest (`armature.yaml`), Zero-Trust auth middleware, and zero-code BFF reverse proxy.

## Goals

- Zero SDK lock-in: every service stays a standard Connect/HTTP process on `127.0.0.1:$PORT`.
- Single pure-Go binary control plane.
- Low-cost deployment on a $4–$10 VPS with no Docker daemon required.

## License

MIT
