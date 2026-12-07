package internal_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"

	"github.com/hj5230/armature/internal/auth"
	"github.com/hj5230/armature/internal/config"
	"github.com/hj5230/armature/internal/descriptor"
	"github.com/hj5230/armature/internal/gateway"
	"github.com/hj5230/armature/internal/mcp"
	"github.com/hj5230/armature/internal/ops"
	"github.com/hj5230/armature/internal/store"
	"github.com/hj5230/armature/internal/supervisor"
	"github.com/hj5230/armature/internal/telemetry"
)

// TestHelperProcess acts as a real loopback Connect-JSON microservice spawned
// by the supervisor during TestEndToEndStack.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("ARMATURE_E2E_HELPER") != "1" {
		return
	}
	port := os.Getenv("PORT")
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("/greeter.v1.GreeterService/SayHello", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name string `json:"name"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Name == "" {
			req.Name = "world"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"message": "hello " + req.Name,
			"caller":  r.Header.Get(auth.HeaderEmail),
			"sub":     r.Header.Get(auth.HeaderSub),
		})
	})
	if err := http.ListenAndServe("127.0.0.1:"+port, mux); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func freeLocalPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen ephemeral port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func buildGreeterCatalog(t *testing.T) *descriptor.Catalog {
	t.Helper()
	fds := &descriptorpb.FileDescriptorSet{
		File: []*descriptorpb.FileDescriptorProto{
			{
				Name:    proto.String("greeter/v1/greeter.proto"),
				Package: proto.String("greeter.v1"),
				Syntax:  proto.String("proto3"),
				MessageType: []*descriptorpb.DescriptorProto{
					{
						Name: proto.String("SayHelloRequest"),
						Field: []*descriptorpb.FieldDescriptorProto{
							{
								Name:     proto.String("name"),
								Number:   proto.Int32(1),
								Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
								Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
								JsonName: proto.String("name"),
							},
						},
					},
					{
						Name: proto.String("SayHelloResponse"),
						Field: []*descriptorpb.FieldDescriptorProto{
							{
								Name:     proto.String("message"),
								Number:   proto.Int32(1),
								Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
								Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
								JsonName: proto.String("message"),
							},
						},
					},
				},
				Service: []*descriptorpb.ServiceDescriptorProto{
					{
						Name: proto.String("GreeterService"),
						Method: []*descriptorpb.MethodDescriptorProto{
							{
								Name:       proto.String("SayHello"),
								InputType:  proto.String(".greeter.v1.SayHelloRequest"),
								OutputType: proto.String(".greeter.v1.SayHelloResponse"),
							},
						},
					},
				},
			},
		},
	}
	raw, err := proto.Marshal(fds)
	if err != nil {
		t.Fatalf("marshal fds: %v", err)
	}
	cat, err := descriptor.LoadBytes(raw)
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	return cat
}

func TestEndToEndStack(t *testing.T) {
	port := freeLocalPort(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}

	const secretToken = "e2e-test-secret-token"
	t.Setenv("E2E_ARMATURE_TOKEN", secretToken)

	yamlCfg := fmt.Sprintf(`
version: 1
project: e2e-mesh
gateway:
  listen: 127.0.0.1:0
auth:
  provider: bearer
  token_env: E2E_ARMATURE_TOKEN
ops:
  enabled: true
  path: /_ops
mcp:
  enabled: true
  allow:
    - greeter.v1.GreeterService/*
services:
  greeter:
    kind: rpc
    lang: go
    package: greeter.v1
    port: %d
    command: "ARMATURE_E2E_HELPER=1 %s -test.run=^TestHelperProcess$"
    lifecycle: on-demand
    idle_timeout: 220ms
    startup_timeout: 4s
`, port, exe)

	cfg, err := config.Parse([]byte(yamlCfg))
	if err != nil {
		t.Fatalf("config.Parse: %v", err)
	}
	cfg.RootDir = t.TempDir()

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sup := supervisor.New(cfg)
	defer sup.Shutdown(context.Background())
	sup.StartReaper(ctx, 60*time.Millisecond)

	tel := telemetry.NewCollector(st)
	cat := buildGreeterCatalog(t)
	gw := gateway.New(cfg, sup, tel)
	mcpSrv := mcp.New(cfg, cat, sup)
	opsSrv := ops.New(ops.Options{
		Config:    cfg,
		Store:     st,
		Sup:       sup,
		Telemetry: tel,
		Catalog:   cat,
		MCP:       mcpSrv,
		Mode:      "e2e",
		BuildSHA:  "e2e0001",
	})
	verifier := auth.FromConfig(cfg.Auth)

	mux := http.NewServeMux()
	mux.Handle("/api/rpc/", gw)
	mux.Handle("/mcp", mcpSrv)
	mux.Handle("/_ops/", http.StripPrefix("/_ops", opsSrv))

	srv := httptest.NewServer(auth.Middleware(verifier, mux))
	defer srv.Close()

	// 1. Unauthenticated call must fail closed (401) even if spoofed headers are sent.
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/rpc/greeter/greeter.v1.GreeterService/SayHello", strings.NewReader(`{"name":"intruder"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(auth.HeaderEmail, "spoofed@example.com")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("unauth request failed: %v", err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated RPC, got %d", res.StatusCode)
	}

	// Verify greeter is still sleeping before any authenticated traffic.
	if states := sup.Status(); len(states) != 1 || states[0].State != "sleeping" {
		t.Fatalf("expected greeter sleeping before wake, got %+v", states)
	}

	// 2. First authenticated RPC wakes on-demand greeter and strips spoofed email header.
	req, _ = http.NewRequest(http.MethodPost, srv.URL+"/api/rpc/greeter/greeter.v1.GreeterService/SayHello", strings.NewReader(`{"name":"armature"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+secretToken)
	req.Header.Set(auth.HeaderEmail, "spoofed@example.com")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("authenticated RPC failed: %v", err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on wake RPC, got %d: %s", res.StatusCode, string(body))
	}
	var rpcResp map[string]string
	if err := json.Unmarshal(body, &rpcResp); err != nil {
		t.Fatalf("decode RPC response: %v", err)
	}
	if rpcResp["message"] != "hello armature" {
		t.Fatalf("unexpected RPC message: %+v", rpcResp)
	}
	if rpcResp["caller"] != "" || rpcResp["sub"] != "bearer-client" {
		t.Fatalf("identity downshift failed: %+v", rpcResp)
	}

	// 3. Authenticated MCP tools/list & tools/call bridge directly to the running service.
	mcpListBody := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	req, _ = http.NewRequest(http.MethodPost, srv.URL+"/mcp", bytes.NewBufferString(mcpListBody))
	req.Header.Set("Authorization", "Bearer "+secretToken)
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("mcp tools/list failed: %v", err)
	}
	body, _ = io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.Contains(string(body), "greeter__SayHello") {
		t.Fatalf("unexpected mcp tools/list (%d): %s", res.StatusCode, string(body))
	}

	mcpCallBody := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"greeter__SayHello","arguments":{"name":"agent"}}}`
	req, _ = http.NewRequest(http.MethodPost, srv.URL+"/mcp", bytes.NewBufferString(mcpCallBody))
	req.Header.Set("Authorization", "Bearer "+secretToken)
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("mcp tools/call failed: %v", err)
	}
	body, _ = io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.Contains(string(body), "hello agent") {
		t.Fatalf("unexpected mcp tools/call (%d): %s", res.StatusCode, string(body))
	}

	// 4. Embedded /_ops UI, JSON overview, and plain-text /_ops/ai/status brief.
	for _, tc := range []struct {
		path   string
		substr string
	}{
		{"/_ops/", "Ops Control Plane"},
		{"/_ops/ai/status", "greeter"},
		{"/_ops/api/overview", "e2e-mesh"},
	} {
		req, _ = http.NewRequest(http.MethodGet, srv.URL+tc.path, nil)
		req.Header.Set("Authorization", "Bearer "+secretToken)
		res, err = http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s failed: %v", tc.path, err)
		}
		body, _ = io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != http.StatusOK || !strings.Contains(string(body), tc.substr) {
			t.Fatalf("GET %s expected 200 containing %q, got %d: %s", tc.path, tc.substr, res.StatusCode, string(body))
		}
	}

	// 5. Idle reaper scales greeter back to sleeping after idle_timeout.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if states := sup.Status(); len(states) == 1 && states[0].State == "sleeping" {
			return
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatalf("expected greeter to scale back to sleeping, still: %+v", sup.Status())
}
