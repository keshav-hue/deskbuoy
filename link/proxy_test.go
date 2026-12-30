package main

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"tailscale.com/ipn"
)

// funnelListener makes connections look exactly like the ones Tailscale hands over.
type funnelListener struct {
	net.Listener
	config *tls.Config
	src    netip.AddrPort
}

func (l funnelListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return tls.Server(&ipn.FunnelConn{Conn: conn, Src: l.src}, l.config), nil
}

// start runs the proxy in front of a small server and returns a connection to it.
func start(t *testing.T, src netip.AddrPort) net.Conn {
	t.Helper()
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Upgrade") == "websocket" {
			conn, rw, _ := w.(http.Hijacker).Hijack()
			defer conn.Close()
			fmt.Fprint(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
			line, _ := rw.ReadString('\n')
			fmt.Fprint(conn, "echo "+line)
			return
		}
		fmt.Fprintf(w, "host=%s for=%q forwarded=%q origin=%s cookie=%s", r.Host,
			r.Header.Values("X-Forwarded-For"), r.Header.Values("Forwarded"), r.Header.Get("Origin"), r.Header.Get("Cookie"))
	}))
	t.Cleanup(backend.Close)
	certs := httptest.NewTLSServer(nil)
	t.Cleanup(certs.Close)
	plain, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := newServer(strings.TrimPrefix(backend.URL, "http://"))
	go server.Serve(funnelListener{plain, &tls.Config{Certificates: certs.TLS.Certificates}, src})
	t.Cleanup(func() { server.Close() })
	conn, err := tls.Dial("tcp", plain.Addr().String(), &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

var visitor = netip.MustParseAddrPort("203.0.113.7:5555")

func ask(t *testing.T, conn net.Conn, headers string) (int, string) {
	t.Helper()
	fmt.Fprintf(conn, "GET / HTTP/1.1\r\nHost: desk.example.ts.net\r\n%s\r\n", headers)
	response, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	return response.StatusCode, string(body)
}

func TestVisitorAddressCannotBeFaked(t *testing.T) {
	_, body := ask(t, start(t, visitor), "X-Forwarded-For: 1.1.1.1\r\nx-forwarded-for: 2.2.2.2\r\nForwarded: for=3.3.3.3\r\n")
	if !strings.Contains(body, `for=["203.0.113.7"] forwarded=[]`) {
		t.Fatal(body)
	}
}

func TestVisitorCannotRemoveAddress(t *testing.T) {
	_, body := ask(t, start(t, visitor), "Connection: X-Forwarded-For\r\n")
	if !strings.Contains(body, `for=["203.0.113.7"]`) {
		t.Fatal(body)
	}
}

func TestHostOriginAndCookieAreKept(t *testing.T) {
	_, body := ask(t, start(t, visitor), "Origin: https://desk.example.ts.net\r\nCookie: __Host-sa=abc\r\n")
	for _, want := range []string{"host=desk.example.ts.net ", "origin=https://desk.example.ts.net ", "cookie=__Host-sa=abc"} {
		if !strings.Contains(body, want) {
			t.Fatalf("%q is missing from %q", want, body)
		}
	}
}

func TestUnknownVisitorIsRefused(t *testing.T) {
	if code, _ := ask(t, start(t, netip.AddrPort{}), ""); code != http.StatusForbidden {
		t.Fatal(code)
	}
}

func TestWebSocketPassesThrough(t *testing.T) {
	conn := start(t, visitor)
	fmt.Fprint(conn, "GET /ws HTTP/1.1\r\nHost: desk.example.ts.net\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
	in := bufio.NewReader(conn)
	response, err := http.ReadResponse(in, nil)
	if err != nil || response.StatusCode != http.StatusSwitchingProtocols {
		t.Fatal(response, err)
	}
	fmt.Fprint(conn, "hello\n")
	if line, _ := in.ReadString('\n'); line != "echo hello\n" {
		t.Fatalf("%q", line)
	}
}
