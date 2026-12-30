package main

import (
	"bufio"
	"encoding/json"
	"io"
	"net/url"
	"os/exec"
	"regexp"
	"sync"
	"time"
)

// linkState is what the helper reports, see link/main.go. Kind is off, starting, signin, approve,
// waiting, on or problem.
type linkState struct {
	Kind    string `json:"kind"`
	URL     string `json:"url"`
	Text    string `json:"text"`
	Expires int64  `json:"expires"`
}

// link runs the helper that gives this PC its public address. The link is on exactly while the helper
// runs. If the helper stops by itself, it is started again.
type link struct {
	helper, folder, port string
	prepare              func(*exec.Cmd) // hides the helper's window
	onChange             func(linkState)

	mu       sync.Mutex
	state    linkState
	input    io.WriteCloser
	run      int // counts starts and stops, so news from an old helper is ignored
	failures int
}

// The name becomes part of a web address.
var linkName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`)

func (l *link) current() linkState {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.state
}

// set must be called with mu held.
func (l *link) set(s linkState) {
	if s != l.state {
		l.state = s
		go l.onChange(s)
	}
}

func (l *link) startIfWanted() {
	if loadSettings().LinkOn {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.launch()
	}
}

func (l *link) turnOn(name string) {
	changeSettings(func(s *settings) {
		s.LinkOn = true
		if name != "" {
			s.Name = name
		}
	})
	l.mu.Lock()
	defer l.mu.Unlock()
	l.failures = 0
	l.launch()
}

func (l *link) turnOff() {
	changeSettings(func(s *settings) { s.LinkOn = false })
	logf("Public link turned off")
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stop()
	l.set(linkState{Kind: "off"})
}

// signOut removes this PC from the Tailscale account and forgets the sign-in.
func (l *link) signOut() {
	changeSettings(func(s *settings) { s.LinkOn = false })
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.input == nil {
		l.launch()
	}
	if l.input != nil {
		io.WriteString(l.input, "logout\n")
		l.set(linkState{Kind: "waiting", Text: "Signing out…"})
	}
}

// stop must be called with mu held. The helper quits when its input closes, also if this app crashes.
func (l *link) stop() {
	l.run++
	if l.input != nil {
		l.input.Close()
		l.input = nil
	}
}

// launch must be called with mu held.
func (l *link) launch() {
	l.stop()
	run := l.run
	c := exec.Command(l.helper, "-dir", l.folder, "-port", l.port, "-name", loadSettings().Name)
	l.prepare(c)
	in, err := c.StdinPipe()
	if err != nil {
		l.set(linkState{Kind: "problem", Text: err.Error()})
		return
	}
	out, err := c.StdoutPipe()
	if err == nil {
		err = c.Start()
	}
	if err != nil {
		logf("Could not start the link helper: %v", err)
		l.set(linkState{Kind: "problem", Text: "DeskbuoyLink.exe does not start. Keep it in the same folder as Deskbuoy, and check that your virus scanner did not remove it."})
		l.again(run)
		return
	}
	l.input = in
	l.set(linkState{Kind: "starting"})
	go func() {
		lines := bufio.NewScanner(out)
		for lines.Scan() {
			var s linkState
			if json.Unmarshal(lines.Bytes(), &s) == nil {
				l.apply(run, s)
			}
		}
		c.Wait()
		l.mu.Lock()
		defer l.mu.Unlock()
		if run != l.run {
			return
		}
		l.stop()
		if !loadSettings().LinkOn {
			l.set(linkState{Kind: "off"})
			return
		}
		l.set(linkState{Kind: "problem", Text: "The link stopped. Starting it again…"})
		l.again(l.run)
	}()
}

// again must be called with mu held.
func (l *link) again(run int) {
	l.failures++
	delay := min(time.Second<<min(l.failures, 6), time.Minute)
	logf("The link helper stopped. Starting it again in %v", delay)
	time.AfterFunc(delay, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if run == l.run && loadSettings().LinkOn {
			l.launch()
		}
	})
}

func isWebPage(address string) bool {
	u, err := url.Parse(address)
	return err == nil && u.Scheme == "https" && u.Host != ""
}

func (l *link) apply(run int, s linkState) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if run != l.run {
		return
	}
	switch s.Kind {
	case "signin", "approve", "on":
		if !isWebPage(s.URL) {
			s = linkState{Kind: "problem", Text: "Tailscale sent no usable address."}
		} else if s.Kind == "on" {
			l.failures = 0
			if l.state.Kind != "on" {
				logf("Public link is on")
				changeSettings(func(s *settings) { s.SignedIn = true })
			}
		}
	case "waiting":
	case "error":
		s.Kind = "problem"
	case "signedout":
		logf("Signed out of Tailscale")
		changeSettings(func(s *settings) { s.SignedIn = false })
		s = linkState{Kind: "off"}
	default:
		s = linkState{Kind: "starting"}
	}
	l.set(s)
}
