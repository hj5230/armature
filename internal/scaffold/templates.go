package scaffold

import "fmt"

const bufYAMLTemplate = `version: v2
lint:
  use:
    - STANDARD
breaking:
  use:
    - FILE
`

const bufGenYAMLTemplate = `version: v2
clean: true
plugins:
  - remote: buf.build/bufbuild/es
    out: gen/ts
    opt: target=ts
  - remote: buf.build/protocolbuffers/go
    out: gen/go
    opt: paths=source_relative
  - remote: buf.build/connectrpc/go:v1.18.1
    out: gen/go
    opt: paths=source_relative
`

const projectGitignoreTemplate = `dist/
dist-dev/
dist-cloud/
build/
node_modules/
*.db
*.db-wal
*.db-shm
*.env
.DS_Store
`

func renderArmatureYAML(project string) string {
	return fmt.Sprintf(`version: 1
project: %s

gateway:
  listen: 127.0.0.1:8080

auth:
  provider: dev-bypass

ops:
  enabled: true
  path: /_ops
  db_path: .armature/ops.db

mcp:
  enabled: true
  descriptor_set: contracts/descriptors.binpb
  allow:
    - "*"

deploy:
  driver: ssh-systemd
  host: root@203.0.113.10
  ssh_key: ~/.ssh/id_ed25519
  base_dir: /opt/%s
  keep_releases: 5
  domains:
    - api.example.com

services:
`, project, project)
}

func renderProto(name string) string {
	svc := pascalCase(name) + "Service"
	return fmt.Sprintf(`syntax = "proto3";

package %s.v1;

// %s handles %s domain RPCs.
service %s {
  // Ping returns a greeting along with the authenticated caller identity.
  rpc Ping(PingRequest) returns (PingResponse);
}

message PingRequest {
  // Optional message echoed back by the service.
  string message = 1;
}

message PingResponse {
  string reply = 1;
  string caller = 2;
}
`, name, svc, name, svc)
}

func renderGoService(name string) string {
	svc := pascalCase(name) + "Service"
	return fmt.Sprintf(`package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
)

// Zero-lock-in microservice: standard net/http only, no framework SDK required.
func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "18100"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/%s.v1.%s/Ping", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Message string `+"`json:\"message\"`"+`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"reply":  fmt.Sprintf("%s: %%s", req.Message),
			"caller": r.Header.Get("X-Access-Email"),
		})
	})
	addr := "127.0.0.1:" + port
	log.Printf("%s listening on http://%%s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}
`, name, svc, name, name)
}

func renderTSService(name string) string {
	svc := pascalCase(name) + "Service"
	return fmt.Sprintf(`import http from 'node:http';

const port = Number(process.env.PORT || 18101);

const server = http.createServer((req, res) => {
  if (req.url === '/healthz') {
    res.writeHead(200, { 'Content-Type': 'text/plain' });
    res.end('ok');
    return;
  }
  if (req.url === '/%s.v1.%s/Ping' && req.method === 'POST') {
    let body = '';
    req.on('data', (c) => { body += c; });
    req.on('end', () => {
      const parsed = body ? JSON.parse(body) : {};
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify({
        reply: '%s: ' + (parsed.message || 'pong'),
        caller: req.headers['x-access-email'] || '',
      }));
    });
    return;
  }
  res.writeHead(404);
  res.end('not found');
});

server.listen(port, '127.0.0.1', () => {
  console.log('%s listening on http://127.0.0.1:' + port);
});
`, name, svc, name, name)
}

func renderPythonService(name string) string {
	svc := pascalCase(name) + "Service"
	return fmt.Sprintf(`import json
import os
from http.server import BaseHTTPRequestHandler, HTTPServer


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path == "/healthz":
            self.send_response(200)
            self.end_headers()
            self.wfile.write(b"ok")
            return
        self.send_response(404)
        self.end_headers()

    def do_POST(self):
        if self.path == "/%s.v1.%s/Ping":
            length = int(self.headers.get("Content-Length", "0"))
            raw = self.rfile.read(length) if length > 0 else b"{}"
            data = json.loads(raw.decode("utf-8") or "{}")
            resp = {
                "reply": f"%s: {data.get('message', 'pong')}",
                "caller": self.headers.get("X-Access-Email", ""),
            }
            out = json.dumps(resp).encode("utf-8")
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(out)))
            self.end_headers()
            self.wfile.write(out)
            return
        self.send_response(404)
        self.end_headers()


if __name__ == "__main__":
    port = int(os.environ.get("PORT", "18102"))
    print(f"%s listening on http://127.0.0.1:{port}", flush=True)
    HTTPServer(("127.0.0.1", port), Handler).serve_forever()
`, name, svc, name, name)
}

func renderRustCargo(name string) string {
	return fmt.Sprintf(`[package]
name = "%s"
version = "0.1.0"
edition = "2021"
`, name)
}

func renderRustService(name string) string {
	svc := pascalCase(name) + "Service"
	return fmt.Sprintf(`use std::io::{Read, Write};
use std::net::TcpListener;

fn main() {
    let port = std::env::var("PORT").unwrap_or_else(|_| "18103".to_string());
    let addr = format!("127.0.0.1:{}", port);
    let listener = TcpListener::bind(&addr).expect("bind loopback");
    println!("%s listening on http://{}", addr);

    for stream in listener.incoming().flatten() {
        let mut s = stream;
        let mut buf = [0u8; 4096];
        let n = s.read(&mut buf).unwrap_or(0);
        let req = String::from_utf8_lossy(&buf[..n]);
        let resp = if req.starts_with("GET /healthz") {
            "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok".to_string()
        } else if req.starts_with("POST /%s.v1.%s/Ping") {
            let body = r#"{"reply":"%s: pong"}"#;
            format!("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: {}\r\n\r\n{}", body.len(), body)
        } else {
            "HTTP/1.1 404 Not Found\r\nContent-Length: 9\r\n\r\nnot found".to_string()
        };
        let _ = s.write_all(resp.as_bytes());
    }
}
`, name, name, svc, name)
}
