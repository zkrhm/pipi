package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	"github.com/zkrhm/pipi/internal/api"
	"github.com/zkrhm/pipi/internal/gen/pipi/v1/pipiv1connect"
	"github.com/zkrhm/pipi/internal/guide"
	"github.com/zkrhm/pipi/internal/rpc"
)

// tailnetRanges are the addresses Tailscale hands out: the CGNAT block for
// IPv4 and Tailscale's ULA prefix for IPv6. `pipi rpc` is reachable only from
// them, or from loopback, because the tailnet is the only thing standing
// between a caller and a write.
var tailnetRanges = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("fd7a:115c:a1e0::/48"),
}

func inTailnet(ip netip.Addr) bool {
	ip = ip.Unmap()
	for _, p := range tailnetRanges {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// allowedPeer says whether a request may reach the write API.
func allowedPeer(ip netip.Addr) bool {
	return ip.IsLoopback() || inTailnet(ip)
}

// tailnetAddr finds this machine's Tailscale address, which is what the
// service binds when no --host is given.
func tailnetAddr() (string, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return "", err
	}
	var v6 string
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(n.IP)
		if !ok || !inTailnet(ip) {
			continue
		}
		if ip.Unmap().Is4() {
			return ip.Unmap().String(), nil
		}
		if v6 == "" {
			v6 = ip.String()
		}
	}
	if v6 != "" {
		return v6, nil
	}
	return "", fmt.Errorf("no Tailscale address on this machine; pass --host, or --insecure-bind-any to bind every interface")
}

// resolveBind decides what to listen on: the tailnet address by default, and
// otherwise only an address that is itself loopback or on the tailnet, unless
// the caller insists with --insecure-bind-any.
func resolveBind(host string, bindAny bool) (string, error) {
	if bindAny {
		if host == "" {
			host = "0.0.0.0"
		}
		return host, nil
	}
	if host == "" {
		return tailnetAddr()
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		// A name: let the listener resolve it, but keep the per-request guard.
		return host, nil
	}
	if ip.IsUnspecified() {
		return "", fmt.Errorf("refusing to bind %s: that exposes the write API to every network; pass --insecure-bind-any if you really mean it", host)
	}
	if !allowedPeer(ip) {
		return "", fmt.Errorf("refusing to bind %s: it is neither loopback nor a Tailscale address; pass --insecure-bind-any to override", host)
	}
	return host, nil
}

// rpcHandler mounts the Connect service, the MCP façade and a plain-text index
// behind the peer guard.
func rpcHandler(a *api.API, bindAny bool) http.Handler {
	mux := http.NewServeMux()
	path, h := pipiv1connect.NewPipiServiceHandler(rpc.NewService(a))
	mux.Handle(path, h)
	mux.Handle("/mcp", rpc.NewMCP(a))
	mux.HandleFunc("GET /guide", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		fmt.Fprint(w, guide.Cards)
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintf(w, "pipi rpc — workspace %s\n\n", a.Root())
		fmt.Fprintf(w, "Connect/gRPC  POST %s<Method>\n", path)
		fmt.Fprint(w, "MCP           POST /mcp\n")
		fmt.Fprint(w, "guide         GET  /guide\n")
		fmt.Fprint(w, "health        GET  /healthz\n\nMethods: ")
		fmt.Fprint(w, "Check GetWorkspace ListCards GetCard WriteCard PatchCard CreateCard DeleteCard GetPage WritePage GetGuide\n")
	})
	return peerGuard(mux, bindAny)
}

// peerGuard refuses anything that is not loopback or on the tailnet. The bind
// address usually settles this already; this is the second lock, for the case
// where something forwards a port.
func peerGuard(next http.Handler, allowAll bool) http.Handler {
	if allowAll {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		ip, err := netip.ParseAddr(strings.Trim(host, "[]"))
		if err != nil || !allowedPeer(ip) {
			http.Error(w, "pipi rpc only answers loopback and Tailscale addresses", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// serveRPC runs the write API. h2c is in the chain so a gRPC client can reach
// it over cleartext inside the tailnet, which is already encrypted.
func serveRPC(root, host, port string, bindAny bool, stdout, stderr io.Writer) int {
	bind, err := resolveBind(host, bindAny)
	if err != nil {
		fmt.Fprintf(stderr, "pipi rpc: %v\n", err)
		return exitUsage
	}
	addr := net.JoinHostPort(bind, port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintf(stderr, "pipi rpc: %v\n", err)
		return exitUsage
	}
	a := api.New(root)
	fmt.Fprintf(stdout, "pipi rpc: http://%s/ (workspace %s)\n", ln.Addr(), root)
	fmt.Fprintf(stdout, "pipi rpc: Connect and gRPC at /pipi.v1.PipiService/, MCP at /mcp\n")
	if bindAny {
		fmt.Fprint(stdout, "pipi rpc: WARNING --insecure-bind-any: the peer check is off and writes are unauthenticated\n")
	}
	srv := &http.Server{Handler: h2c.NewHandler(rpcHandler(a, bindAny), &http2.Server{})}
	if err := srv.Serve(ln); err != nil {
		fmt.Fprintf(stderr, "pipi rpc: %v\n", err)
		return exitInvalid
	}
	return exitOK
}
