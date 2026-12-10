# Security Policy

## Threat Model & Security Guarantees

Armature is designed to sit at the edge of a private or zero-trust microservice mesh on a single host:

1. **Fail-Closed Zero-Trust Authentication**: When an auth provider (`cloudflare-access` or `bearer`) is configured, all gateway routes (`/api/rpc/*`, `/rpc/*`), the MCP endpoint (`/mcp`), and the embedded control plane (`/_ops/*`) require verified credentials. Only `/healthz` and `/meta` bypass authentication for liveness probes.
2. **Identity Header Downshift (Anti-Spoofing)**: `internal/auth.Middleware` unconditionally strips inbound `X-Access-Sub`, `X-Access-Email`, `X-Access-Client`, and `X-Armature-Auth` headers *before* verifying credentials, and only re-stamps them from verified JWT/token claims. Downstream services bound to `127.0.0.1` can trust these headers without duplicating auth logic.
3. **Loopback Isolation**: Managed microservices bind exclusively to `127.0.0.1:$PORT` and are never exposed directly to the public network.
4. **Origin-Checked Cross-Frame Transport**: `@armature/xframe` validates `MessageEvent.origin` and channel identifiers on every `postMessage` frame and rejects wildcard origins in strict mode.

## Reporting a Vulnerability

Please **do not** open a public GitHub issue for security vulnerabilities.

Instead, report suspected vulnerabilities privately via GitHub Security Advisories on this repository, including:

- Affected component or package (`internal/auth`, `internal/gateway`, `packages/xframe`, etc.)
- Steps to reproduce or minimal proof of concept
- Suggested remediation if known

We aim to acknowledge reports within 72 hours and publish a fix and advisory promptly once verified.
