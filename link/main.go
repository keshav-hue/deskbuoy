// DeskbuoyLink gives the Deskbuoy server on this Mac a public HTTPS address through Tailscale Funnel.
//
// The Deskbuoy app starts it to turn the link on and stops it to turn the link off. It writes one JSON
// state per line to stdout. It quits when stdin closes, so it never outlives the app. The only command it
// reads is "logout", which removes this device from the Tailscale account.
//
// With -video it does something else: it sends the screen straight to one browser, see video.go.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"tailscale.com/client/local"
	"tailscale.com/envknob"
	"tailscale.com/ipn"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/tsnet"
)

// state is what the app shows. Kind is one of:
// starting, signin (URL), approve (URL, Text), waiting (Text), on (URL), error (Text), signedout.
type state struct {
	Kind    string `json:"kind"`
	URL     string `json:"url,omitempty"`
	Text    string `json:"text,omitempty"`
	Expires int64  `json:"expires,omitempty"` // when the Tailscale sign-in ends, in Unix seconds
}

var (
	reportMu sync.Mutex
	reported state
)

func report(s state) {
	reportMu.Lock()
	defer reportMu.Unlock()
	if s == reported {
		return
	}
	reported = s
	json.NewEncoder(os.Stdout).Encode(s)
}

func main() {
	log.SetFlags(0)
	dir := flag.String("dir", "", "folder for the Tailscale device key")
	name := flag.String("name", "my-desk", "device name, part of the public address")
	port := flag.Int("port", 8797, "port of the Deskbuoy server on this Mac")
	video := flag.Bool("video", false, "send direct video for one viewer, see video.go")
	stun := flag.String("stun", "", "server that tells both sides their internet address")
	flag.Parse()
	if *video {
		log.SetOutput(os.Stderr)
		if err := runVideo(os.Stdin, os.Stdout, *stun); err != nil {
			log.Fatal(err)
		}
		return
	}

	logout := make(chan struct{}, 1)
	go func() {
		in := bufio.NewScanner(os.Stdin)
		for in.Scan() {
			if in.Text() == "logout" {
				logout <- struct{}{}
			}
		}
		os.Exit(0)
	}()

	// For the automatic checks: show a given state without using the network.
	if fake := os.Getenv("DESKBUOY_FAKE_LINK"); fake != "" {
		var s state
		if err := json.Unmarshal([]byte(fake), &s); err != nil {
			log.Fatal(err)
		}
		report(s)
		<-logout
		report(state{Kind: "signedout"})
		return
	}

	if *dir == "" {
		log.Fatal("-dir is required")
	}
	if err := os.MkdirAll(*dir, 0o700); err != nil {
		log.Fatal(err)
	}
	// Do not send diagnostic logs to Tailscale, and ignore keys meant for other programs.
	envknob.SetNoLogsNoSupport()
	os.Unsetenv("TS_AUTHKEY")
	os.Unsetenv("TS_AUTH_KEY")

	report(state{Kind: "starting"})
	server := &tsnet.Server{Dir: *dir, Hostname: *name, UserLogf: func(string, ...any) {}}
	if err := server.Start(); err != nil {
		log.Fatalf("could not start Tailscale: %v", err)
	}
	client, err := server.LocalClient()
	if err != nil {
		log.Fatal(err)
	}

	link := &link{server: server, client: client, target: fmt.Sprintf("127.0.0.1:%d", *port)}
	tick := time.NewTicker(2 * time.Second)
	for {
		link.update()
		select {
		case <-tick.C:
		case <-logout:
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			if err := client.Logout(ctx); err != nil {
				log.Printf("Tailscale sign-out: %v", err)
			}
			cancel()
			server.Close()
			// Only ever remove the folder this program made.
			if _, err := os.Stat(filepath.Join(*dir, "tailscaled.state")); err == nil {
				os.RemoveAll(*dir)
			}
			report(state{Kind: "signedout"})
			return
		}
	}
}

type link struct {
	server   *tsnet.Server
	client   *local.Client
	target   string
	listener net.Listener
	failed   chan error
	retryAt  time.Time
}

// update looks at the current Tailscale state, does the next step and reports it.
func (l *link) update() {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	if l.listener != nil {
		select {
		case err := <-l.failed:
			log.Printf("the link stopped: %v", err)
			l.listener = nil
		default:
		}
	}
	status, err := l.client.Status(ctx)
	if err != nil {
		report(state{Kind: "error", Text: "Tailscale is not answering. Trying again."})
		return
	}
	switch status.BackendState {
	case "NeedsLogin":
		if status.AuthURL == "" {
			report(state{Kind: "starting"})
			return
		}
		report(state{Kind: "signin", URL: status.AuthURL})
	case "NeedsMachineAuth":
		report(state{Kind: "waiting", Text: "An admin of your Tailscale account must approve this device."})
	case "Running":
		if l.listener == nil && !l.open(ctx, status) {
			return
		}
		report(on(status))
	default:
		report(state{Kind: "starting"})
	}
}

func on(status *ipnstate.Status) state {
	s := state{Kind: "on", URL: "https://" + status.CertDomains[0]}
	if status.Self != nil && status.Self.KeyExpiry != nil {
		s.Expires = status.Self.KeyExpiry.Unix()
	}
	return s
}

// open makes the address public. New Tailscale accounts must allow that once on a web page.
func (l *link) open(ctx context.Context, status *ipnstate.Status) bool {
	if time.Now().Before(l.retryAt) {
		return false
	}
	if err := ipn.CheckFunnelAccess(443, status.Self); err != nil || len(status.CertDomains) == 0 {
		answer, err := l.client.QueryFeature(ctx, "funnel")
		switch {
		case err != nil:
			log.Printf("asking about Funnel: %v", err)
			report(state{Kind: "error", Text: "Could not check whether public links are allowed. Trying again."})
		case answer.Complete:
			report(state{Kind: "waiting", Text: "Tailscale is turning on public links."})
		case answer.URL != "":
			report(state{Kind: "approve", URL: answer.URL})
		default:
			report(state{Kind: "waiting", Text: "An admin of your Tailscale account must allow Funnel."})
		}
		l.retryAt = time.Now().Add(4 * time.Second)
		return false
	}

	report(state{Kind: "waiting", Text: "Preparing the secure address. The first time can take a minute."})
	if _, _, err := l.client.CertPair(ctx, status.CertDomains[0]); err != nil {
		log.Printf("certificate: %v", err)
		report(state{Kind: "error", Text: "Could not get the security certificate. Trying again in a minute."})
		l.retryAt = time.Now().Add(time.Minute)
		return false
	}
	listener, err := l.server.ListenFunnel("tcp", ":443", tsnet.FunnelOnly())
	if err != nil {
		log.Printf("opening the link: %v", err)
		report(state{Kind: "error", Text: "Could not open the link. Trying again."})
		l.retryAt = time.Now().Add(10 * time.Second)
		return false
	}
	failed := make(chan error, 1)
	l.listener, l.failed = listener, failed
	go func() { failed <- newServer(l.target).Serve(listener) }()
	return true
}

func newServer(target string) *http.Server {
	return &http.Server{
		Handler:           proxy(target),
		ConnContext:       rememberVisitor,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          log.New(discard{}, "", 0),
	}
}

type discard struct{}

func (discard) Write(b []byte) (int, error) { return len(b), nil }
