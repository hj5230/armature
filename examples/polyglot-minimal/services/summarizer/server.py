#!/usr/bin/env python3
"""Scale-to-zero Python Connect-JSON microservice with zero framework lock-in."""

import json
import os
from http.server import BaseHTTPRequestHandler, HTTPServer


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path == "/healthz":
            self.send_response(200)
            self.end_headers()
            self.wfile.write(b"ok\n")
            return
        self.send_error(404)

    def do_POST(self):
        if self.path != "/summarizer.v1.SummarizerService/Summarize":
            self.send_error(404)
            return
        length = int(self.headers.get("Content-Length", "0"))
        raw = self.rfile.read(length) if length > 0 else b"{}"
        try:
            body = json.loads(raw.decode("utf-8"))
        except json.JSONDecodeError:
            body = {}
        text = str(body.get("text", "")).strip()
        words = text.split()
        summary = " ".join(words[:12]) + ("..." if len(words) > 12 else "")
        payload = json.dumps(
            {
                "summary": summary or "(empty input)",
                "wordCount": len(words),
                "caller": self.headers.get("X-Access-Email", ""),
            }
        ).encode("utf-8")
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)

    def log_message(self, fmt, *args):
        print(f"summarizer: {fmt % args}", flush=True)


if __name__ == "__main__":
    port = int(os.environ.get("PORT", "18102"))
    server = HTTPServer(("127.0.0.1", port), Handler)
    print(f"summarizer listening on http://127.0.0.1:{port}", flush=True)
    server.serve_forever()
