package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/hj5230/armature/internal/auth"
	"github.com/hj5230/armature/internal/config"
	"github.com/hj5230/armature/internal/descriptor"
	"github.com/hj5230/armature/internal/gateway"
)

const protocolVersion = "2024-11-05"

// Tool describes one auto-generated MCP tool backed by a Protobuf RPC method.
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`

	ServiceName string `json:"-"`
	Procedure   string `json:"-"`
}

// Server exposes allowlisted Protobuf unary RPC methods as a JSON-RPC 2.0 MCP endpoint.
type Server struct {
	serverName string
	tools      []Tool
	byName     map[string]Tool
	resolver   gateway.Resolver
	client     *http.Client
}

// New builds an MCP Server from the service manifest, compiled Protobuf catalog, and gateway resolver.
func New(cfg *config.Config, cat *descriptor.Catalog, resolver gateway.Resolver) *Server {
	if resolver == nil {
		resolver = &gateway.StaticResolver{Cfg: cfg}
	}
	pkgToSvc := map[string]string{}
	for _, svc := range cfg.RPCServices() {
		if svc.Package != "" {
			pkgToSvc[svc.Package] = svc.Name
		}
	}

	s := &Server{
		serverName: cfg.Project + "-armature",
		byName:     map[string]Tool{},
		resolver:   resolver,
		client:     &http.Client{Timeout: 30 * time.Second},
	}

	if cat == nil {
		return s
	}
	allow := cfg.MCP.Allow
	if len(allow) == 0 {
		allow = []string{"*"}
	}

	for _, m := range cat.Methods {
		if m.ClientStreaming || m.ServerStreaming {
			continue
		}
		if !matchesAny(m.Procedure, allow) {
			continue
		}
		svcName := pkgToSvc[m.Package]
		if svcName == "" {
			// Fall back to first segment of package name if matching a registered service.
			first := strings.Split(m.Package, ".")[0]
			if _, ok := cfg.Services[first]; ok {
				svcName = first
			}
		}
		if svcName == "" {
			continue
		}
		desc := m.Description
		if desc == "" {
			desc = fmt.Sprintf("Invoke %s on service %s", m.Procedure, svcName)
		}
		toolName := svcName + "__" + m.Method
		t := Tool{
			Name:        toolName,
			Description: desc,
			InputSchema: m.InputSchema,
			ServiceName: svcName,
			Procedure:   m.Procedure,
		}
		s.tools = append(s.tools, t)
		s.byName[toolName] = t
	}
	return s
}

// Tools returns the list of exposed MCP tools.
func (s *Server) Tools() []Tool {
	if s == nil {
		return nil
	}
	out := make([]Tool, len(s.tools))
	copy(out, s.tools)
	return out
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req rpcRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
		writeRPC(w, rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "parse error"}})
		return
	}

	switch req.Method {
	case "initialize":
		writeRPC(w, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": protocolVersion,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]string{"name": s.serverName, "version": "0.1.0"},
			},
		})
	case "notifications/initialized":
		w.WriteHeader(http.StatusAccepted)
	case "ping":
		writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}})
	case "tools/list":
		writeRPC(w, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": s.tools},
		})
	case "tools/call":
		s.handleToolCall(w, r, req)
	default:
		writeRPC(w, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: "method not found: " + req.Method},
		})
	}
}

func (s *Server) handleToolCall(w http.ResponseWriter, r *http.Request, req rpcRequest) {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil || params.Name == "" {
		writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "invalid params"}})
		return
	}
	tool, ok := s.byName[params.Name]
	if !ok {
		writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "unknown tool: " + params.Name}})
		return
	}
	addr, _, err := s.resolver.Resolve(r.Context(), tool.ServiceName)
	if err != nil {
		writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32000, Message: err.Error()}})
		return
	}

	payload := params.Arguments
	if len(bytes.TrimSpace(payload)) == 0 {
		payload = []byte("{}")
	}
	targetURL := fmt.Sprintf("http://%s/%s", addr, tool.Procedure)
	upReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, targetURL, bytes.NewReader(payload))
	if err != nil {
		writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32000, Message: err.Error()}})
		return
	}
	upReq.Header.Set("Content-Type", "application/json")
	for _, h := range []string{auth.HeaderSub, auth.HeaderEmail, auth.HeaderClient, auth.HeaderAuth} {
		if v := r.Header.Get(h); v != "" {
			upReq.Header.Set(h, v)
		}
	}

	resp, err := s.client.Do(upReq)
	if err != nil {
		writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32000, Message: err.Error()}})
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))

	writeRPC(w, rpcResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result: map[string]any{
			"isError": resp.StatusCode >= 400,
			"content": []map[string]string{
				{"type": "text", "text": string(body)},
			},
		},
	})
}

func writeRPC(w http.ResponseWriter, resp rpcResponse) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func matchesAny(procedure string, patterns []string) bool {
	for _, pat := range patterns {
		pat = strings.TrimSpace(pat)
		if pat == "*" || pat == procedure {
			return true
		}
		if strings.HasSuffix(pat, "*") {
			prefix := strings.TrimSuffix(pat, "*")
			if strings.HasPrefix(procedure, prefix) {
				return true
			}
		}
	}
	return false
}
