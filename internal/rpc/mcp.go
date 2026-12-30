package rpc

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/zkrhm/pipi/internal/api"
)

// MCP serves the Model Context Protocol over HTTP POST, so an agent on another
// machine can edit records as tool calls. Only the tools capability is
// advertised; there are no resources or prompts yet.
//
// The protocol is JSON-RPC 2.0 framed in single HTTP requests. Streaming over
// SSE is not implemented: every method here answers in one response.
type MCP struct {
	a     *api.API
	tools []tool
}

// mcpVersion is the protocol revision this façade implements. A client asking
// for another revision still gets this one, which is what the spec prescribes
// when the server cannot speak the requested version.
const mcpVersion = "2025-06-18"

const serverVersion = "0.1.0"

func NewMCP(a *api.API) *MCP {
	m := &MCP{a: a}
	m.tools = m.toolTable()
	return m
}

// ---------- JSON-RPC envelope ----------

type jsonrpcReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type jsonrpcResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcErr         `json:"error,omitempty"`
}

type rpcErr struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

const (
	codeParse        = -32700
	codeInvalidReq   = -32600
	codeNoSuchMethod = -32601
	codeBadParams    = -32602
	codeInternal     = -32603
)

func (m *MCP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "the pipi MCP endpoint takes JSON-RPC over POST", http.StatusMethodNotAllowed)
		return
	}
	var raw json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		writeJSON(w, jsonrpcResp{JSONRPC: "2.0", Error: &rpcErr{codeParse, "invalid JSON: " + err.Error()}})
		return
	}
	// A batch is still accepted, since clients on the older revision send them.
	if trimmed := strings.TrimSpace(string(raw)); strings.HasPrefix(trimmed, "[") {
		var batch []jsonrpcReq
		if err := json.Unmarshal(raw, &batch); err != nil {
			writeJSON(w, jsonrpcResp{JSONRPC: "2.0", Error: &rpcErr{codeParse, err.Error()}})
			return
		}
		var out []jsonrpcResp
		for _, req := range batch {
			if resp, ok := m.dispatch(req); ok {
				out = append(out, resp)
			}
		}
		if len(out) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		writeJSON(w, out)
		return
	}
	var req jsonrpcReq
	if err := json.Unmarshal(raw, &req); err != nil {
		writeJSON(w, jsonrpcResp{JSONRPC: "2.0", Error: &rpcErr{codeInvalidReq, err.Error()}})
		return
	}
	resp, ok := m.dispatch(req)
	if !ok { // a notification: acknowledged, nothing to answer
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeJSON(w, resp)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// dispatch answers one JSON-RPC message. ok is false for notifications, which
// take no response.
func (m *MCP) dispatch(req jsonrpcReq) (jsonrpcResp, bool) {
	out := jsonrpcResp{JSONRPC: "2.0", ID: req.ID}
	notification := len(req.ID) == 0

	switch req.Method {
	case "initialize":
		out.Result = map[string]any{
			"protocolVersion": mcpVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "pipi", "version": serverVersion},
			"instructions": "pipi keeps polished HTML pages from Markdown records. " +
				"Before writing a card, call pipi_workspace for the sites, pages and the theme vocabulary a card must use, " +
				"and pipi_guide for what each kind of card must contain. " +
				"Every write is validated: if it would introduce a pipi check error it is reverted and the " +
				"result comes back ok=false with the diagnostics that caused the refusal.",
		}
	case "notifications/initialized", "notifications/cancelled":
		return out, false
	case "ping":
		out.Result = map[string]any{}
	case "tools/list":
		var list []map[string]any
		for _, t := range m.tools {
			list = append(list, map[string]any{
				"name": t.name, "description": t.desc, "inputSchema": t.schema,
			})
		}
		out.Result = map[string]any{"tools": list}
	case "tools/call":
		var p struct {
			Name      string                     `json:"name"`
			Arguments map[string]json.RawMessage `json:"arguments"`
		}
		if len(req.Params) > 0 {
			if err := json.Unmarshal(req.Params, &p); err != nil {
				out.Error = &rpcErr{codeBadParams, err.Error()}
				return out, !notification
			}
		}
		t := m.tool(p.Name)
		if t == nil {
			out.Error = &rpcErr{codeBadParams, fmt.Sprintf("no tool named %q", p.Name)}
			return out, !notification
		}
		res, err := t.call(p.Arguments)
		if err != nil {
			// A tool that fails reports through the result, so the model can
			// read the reason and try again, per the MCP spec.
			out.Result = toolText(errorText(err), true)
			return out, !notification
		}
		if md, ok := res.(markdown); ok {
			out.Result = toolText(string(md), false)
			return out, !notification
		}
		out.Result = toolText(jsonText(res), false)
	default:
		out.Error = &rpcErr{codeNoSuchMethod, fmt.Sprintf("unknown method %q", req.Method)}
	}
	return out, !notification
}

func (m *MCP) tool(name string) *tool {
	for i := range m.tools {
		if m.tools[i].name == name {
			return &m.tools[i]
		}
	}
	return nil
}

func toolText(text string, isErr bool) map[string]any {
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
		"isError": isErr,
	}
}

func jsonText(v any) string {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}

// errorText names the kind of failure, so a model can tell a conflict it should
// retry from a mistake it should not.
func errorText(err error) string {
	kind := "error"
	switch {
	case errors.Is(err, api.ErrNotFound):
		kind = "not_found"
	case errors.Is(err, api.ErrConflict):
		kind = "conflict"
	case errors.Is(err, api.ErrExists):
		kind = "already_exists"
	case errors.Is(err, api.ErrAmbiguous):
		kind = "ambiguous"
	case errors.Is(err, api.ErrInvalid):
		kind = "invalid_argument"
	}
	return jsonText(map[string]string{"error": kind, "message": err.Error()})
}
