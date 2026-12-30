package main

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"

	"tailscale.com/ipn"
)

type visitorKey struct{}

// rememberVisitor stores the visitor's real address, which only the Funnel connection itself knows.
func rememberVisitor(ctx context.Context, conn net.Conn) context.Context {
	if secure, ok := conn.(*tls.Conn); ok {
		conn = secure.NetConn()
	}
	if funnel, ok := conn.(*ipn.FunnelConn); ok && funnel.Src.IsValid() {
		return context.WithValue(ctx, visitorKey{}, funnel.Src.Addr())
	}
	return ctx
}

// proxy passes requests to the Deskbuoy server. That server limits wrong logins per visitor address, so
// the address must be right: anything the visitor claims is dropped, and requests without one are refused.
func proxy(target string) http.Handler {
	forward := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(&url.URL{Scheme: "http", Host: target})
			r.Out.Host = r.In.Host
			visitor := r.In.Context().Value(visitorKey{}).(netip.Addr)
			r.Out.Header.Set("X-Forwarded-For", visitor.Unmap().String())
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "Deskbuoy is not answering on the Mac. Try again in a moment.", http.StatusBadGateway)
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := r.Context().Value(visitorKey{}).(netip.Addr); !ok {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		forward.ServeHTTP(w, r)
	})
}
