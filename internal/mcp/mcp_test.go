package mcp

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/hj5230/armature/internal/auth"
	"github.com/hj5230/armature/internal/config"
	"github.com/hj5230/armature/internal/descriptor"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
)

func testCatalog(t *testing.T) *descriptor.Catalog {
	t.Helper()
	fds := &descriptorpb.FileDescriptorSet{
		File: []*descriptorpb.FileDescriptorProto{
			{
				Name:    proto.String("echo/v1/echo.proto"),
				Package: proto.String("echo.v1"),
				Syntax:  proto.String("proto3"),
				MessageType: []*descriptorpb.DescriptorProto{
					{
						Name: proto.String("SayRequest"),
						Field: []*descriptorpb.FieldDescriptorProto{
							{
								Name:     proto.String("text"),
								JsonName: proto.String("text"),
								Number:   proto.Int32(1),
								Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
								Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
							},
						},
					},
					{Name: proto.String("SayResponse")},
				},
				Service: []*descriptorpb.ServiceDescriptorProto{
					{
						Name: proto.String("EchoService"),
						Method: []*descriptorpb.MethodDescriptorProto{
							{
								Name:       proto.String("Say"),
								InputType:  proto.String(".echo.v1.SayRequest"),
								OutputType: proto.String(".echo.v1.SayResponse"),
							},
						},
					},
				},
			},
		},
	}
	cat, err := descriptor.FromFDS(fds)
	if err != nil {
		t.Fatalf("FromFDS: %v", err)
	}
	return cat
}

func TestMCPListAndCallTool(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"echo":  in["text"],
			"email": r.Header.Get(auth.HeaderEmail),
		})
	}))
	defer upstream.Close()
	parts := strings.Split(upstream.Listener.Addr().String(), ":")
	port, _ := strconv.Atoi(parts[len(parts)-1])

	cfg, err := config.Parse([]byte(`
project: demo
mcp:
  enabled: true
  allow:
    - "echo.v1.*"
services:
  echo:
    package: echo.v1
    port: ` + strconv.Itoa(port) + `
`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	srv := New(cfg, testCatalog(t), nil)

	// 1. tools/list
	listReq := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	listRec := httptest.NewRecorder()
	srv.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK || !strings.Contains(listRec.Body.String(), `"echo__Say"`) {
		t.Fatalf("tools/list unexpected: HTTP %d body=%s", listRec.Code, listRec.Body.String())
	}

	// 2. tools/call forwards verified identity and returns JSON result.
	callReq := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewBufferString(
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"echo__Say","arguments":{"text":"hello mcp"}}}`,
	))
	callReq.Header.Set(auth.HeaderEmail, "alice@example.com")
	callRec := httptest.NewRecorder()
	srv.ServeHTTP(callRec, callReq)
	if callRec.Code != http.StatusOK {
		t.Fatalf("tools/call HTTP %d: %s", callRec.Code, callRec.Body.String())
	}
	if !strings.Contains(callRec.Body.String(), "hello mcp") || !strings.Contains(callRec.Body.String(), "alice@example.com") {
		t.Fatalf("tools/call missing expected content: %s", callRec.Body.String())
	}
}
