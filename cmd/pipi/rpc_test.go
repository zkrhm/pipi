package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	"github.com/zkrhm/pipi/internal/api"
	pipiv1 "github.com/zkrhm/pipi/internal/gen/pipi/v1"
	"github.com/zkrhm/pipi/internal/gen/pipi/v1/pipiv1connect"
	"github.com/zkrhm/pipi/internal/guide"
)

func TestResolveBindRefusesPublicAddresses(t *testing.T) {
	for _, host := range []string{"0.0.0.0", "::", "8.8.8.8", "192.168.1.10"} {
		if got, err := resolveBind(host, false); err == nil {
			t.Errorf("resolveBind(%q) bound %q, want a refusal", host, got)
		}
	}
	for _, host := range []string{"127.0.0.1", "::1", "100.100.1.1", "100.64.0.1"} {
		if _, err := resolveBind(host, false); err != nil {
			t.Errorf("resolveBind(%q): %v", host, err)
		}
	}
	// --insecure-bind-any is the only way to reach every interface.
	if got, err := resolveBind("", true); err != nil || got != "0.0.0.0" {
		t.Errorf("bindAny: %q %v", got, err)
	}
	if _, err := resolveBind("8.8.8.8", true); err != nil {
		t.Errorf("bindAny with a host: %v", err)
	}
}

func TestInTailnet(t *testing.T) {
	for _, s := range []string{"100.64.0.1", "100.127.255.254", "fd7a:115c:a1e0::1"} {
		if !mustAddr(t, s) {
			t.Errorf("%s should be on the tailnet", s)
		}
	}
	for _, s := range []string{"100.63.255.255", "100.128.0.0", "10.0.0.1", "8.8.8.8", "fd00::1"} {
		if mustAddr(t, s) {
			t.Errorf("%s should not be on the tailnet", s)
		}
	}
}

func mustAddr(t *testing.T, s string) bool {
	t.Helper()
	ip, err := netip.ParseAddr(s)
	if err != nil {
		t.Fatalf("parse %s: %v", s, err)
	}
	return inTailnet(ip)
}

func TestPeerGuard(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("reached")) })
	guarded := peerGuard(ok, false)

	for _, remote := range []string{"203.0.113.9:1234", "192.168.1.5:1234", "10.1.2.3:9"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/mcp", nil)
		req.RemoteAddr = remote
		guarded.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("peer %s got %d, want 403", remote, rec.Code)
		}
	}
	for _, remote := range []string{"127.0.0.1:5000", "[::1]:5000", "100.101.102.103:5000"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/mcp", nil)
		req.RemoteAddr = remote
		guarded.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("peer %s got %d, want 200", remote, rec.Code)
		}
	}
	// With the guard off, a stranger gets through: that is what the flag says.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/mcp", nil)
	req.RemoteAddr = "203.0.113.9:1234"
	peerGuard(ok, true).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("bindAny peer got %d", rec.Code)
	}
}

func TestRPCHandlerRoutes(t *testing.T) {
	root, _ := filepath.Abs(fixture)
	h := rpcHandler(api.New(root), false)

	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "127.0.0.1:1"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "/pipi.v1.PipiService/") || !strings.Contains(body, "/mcp") {
		t.Fatalf("index: %d\n%s", rec.Code, body)
	}

	req = httptest.NewRequest("GET", "/guide", nil)
	req.RemoteAddr = "127.0.0.1:1"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Body.String() != guide.Cards || rec.Header().Get("Content-Type") != "text/markdown; charset=utf-8" {
		t.Errorf("guide: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	// The guide sits behind the same peer guard as the write API.
	req = httptest.NewRequest("GET", "/guide", nil)
	req.RemoteAddr = "8.8.8.8:1"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Errorf("guide from a public address: %d, want 403", rec.Code)
	}

	req = httptest.NewRequest("GET", "/healthz", nil)
	req.RemoteAddr = "127.0.0.1:1"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "ok" {
		t.Errorf("healthz: %d %q", rec.Code, rec.Body.String())
	}

	// The MCP endpoint answers a handshake through the real mux.
	req = httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`))
	req.RemoteAddr = "127.0.0.1:1"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "protocolVersion") {
		t.Errorf("mcp: %d\n%s", rec.Code, rec.Body.String())
	}

	// A Connect unary call over HTTP/1.1 with JSON, the shape curl would send.
	req = httptest.NewRequest("POST", "/pipi.v1.PipiService/Check", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "127.0.0.1:1"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "summary") {
		t.Errorf("connect Check: %d\n%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest("GET", "/nope", nil)
	req.RemoteAddr = "127.0.0.1:1"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 404 {
		t.Errorf("unknown path: %d", rec.Code)
	}
}

func TestRPCUsageErrors(t *testing.T) {
	wd, _ := filepath.Abs(fixture)
	var out, errb bytes.Buffer
	if code := run([]string{"rpc", "--json"}, wd, &out, &errb); code != exitUsage {
		t.Errorf("rpc --json: %d", code)
	}
	errb.Reset()
	if code := run([]string{"serve", "--insecure-bind-any"}, wd, &out, &errb); code != exitUsage {
		t.Errorf("serve --insecure-bind-any: %d", code)
	}
	if !strings.Contains(errb.String(), "only for pipi rpc") {
		t.Errorf("stderr = %q", errb.String())
	}
	errb.Reset()
	if code := run([]string{"rpc", "a", "b"}, wd, &out, &errb); code != exitUsage {
		t.Errorf("rpc with two workspaces: %d", code)
	}
}

func TestUsageListsRPC(t *testing.T) {
	if !strings.Contains(usage, "pipi rpc") {
		t.Error("usage does not mention pipi rpc")
	}
}

// The write API must answer real gRPC framing, not only the Connect protocol:
// that is what h2c is in the chain for, since a tailnet is already encrypted
// and there is no TLS to carry HTTP/2 negotiation.
func TestRPCServesGRPCOverH2C(t *testing.T) {
	root, _ := filepath.Abs(fixture)
	srv := httptest.NewUnstartedServer(h2c.NewHandler(rpcHandler(api.New(root), false), &http2.Server{}))
	srv.Start()
	defer srv.Close()

	// An HTTP/2 client that speaks cleartext, the way a gRPC client does.
	h2 := &http.Client{Transport: &http2.Transport{
		AllowHTTP: true,
		DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
	}}
	c := pipiv1connect.NewPipiServiceClient(h2, srv.URL, connect.WithGRPC())

	res, err := c.Check(context.Background(), connect.NewRequest(&pipiv1.CheckRequest{}))
	if err != nil {
		t.Fatalf("gRPC Check: %v", err)
	}
	if res.Msg.GetErrors() != 0 || !strings.Contains(res.Msg.GetSummary(), "21 cards") {
		t.Errorf("summary = %q, errors = %d", res.Msg.GetSummary(), res.Msg.GetErrors())
	}

	// And the binary protobuf path, which is the point of choosing gRPC.
	g, err := c.GetCard(context.Background(), connect.NewRequest(&pipiv1.GetCardRequest{Id: "PBPH-A43"}))
	if err != nil {
		t.Fatalf("gRPC GetCard: %v", err)
	}
	if g.Msg.GetMeta().GetId() != "PBPH-A43" || g.Msg.GetRevision() == "" {
		t.Errorf("card = %+v", g.Msg.GetMeta())
	}
}
