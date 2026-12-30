package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const maxClients = 64

// server listens on this PC only (127.0.0.1). Tailscale Funnel is what makes it reachable from outside.
// Everything below mu is used only while holding it. Nothing that waits happens under it.
type server struct {
	feed      *feed
	input     *input
	displays  *displays
	clipboard clipboard
	picker    picker
	locked    func() bool
	uploads   atomic.Int32
	// onViewing is called with true when a device starts viewing and false when it stops.
	onViewing func(bool)

	hashing sync.Mutex // one login at a time, because hashing is slow on purpose

	mu          sync.Mutex
	sessions    sessions
	throttle    throttle
	sockets     map[*socket]bool
	viewer      *socket
	nextID      int
	offers      map[string]*offer
	transfers   map[*transfer]bool
	toldScreens string
	toldFiles   string
}

func newServer(f *feed, in *input) *server {
	return &server{feed: f, input: in, offers: map[string]*offer{}, transfers: map[*transfer]bool{}, sessions: sessions{}, throttle: throttle{entries: map[string]*attempts{}},
		sockets: map[*socket]bool{}, onViewing: func(bool) {}}
}

// limited refuses connections above the limit and counts them until they are closed.
type limited struct {
	net.Listener
	slots chan struct{}
}

type counted struct {
	net.Conn
	once  sync.Once
	slots chan struct{}
}

func (l *limited) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		select {
		case l.slots <- struct{}{}:
			return &counted{Conn: c, slots: l.slots}, nil
		default:
			c.Close()
		}
	}
}

func (c *counted) Close() error {
	c.once.Do(func() { <-c.slots })
	return c.Conn.Close()
}

// listen opens the port. It fails if another program uses it.
func (s *server) listen(port string) (net.Listener, error) {
	l, err := net.Listen("tcp4", "127.0.0.1:"+port)
	if err != nil {
		return nil, err
	}
	return &limited{l, make(chan struct{}, maxClients)}, nil
}

func (s *server) serve(l net.Listener) error {
	go func() {
		for range time.Tick(5 * time.Second) {
			s.mu.Lock()
			s.sessions.removeExpired()
			s.dropLoggedOut()
			s.tellScreens()
			s.tellFiles()
			if s.viewer != nil && !loadSettings().Direct {
				s.feed.stopDirect(s.viewer.id)
				s.viewer.note("direct:off")
			}
			s.mu.Unlock()
		}
	}()
	web := &http.Server{
		Handler:           http.HandlerFunc(s.handle),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      60 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          quietLog,
	}
	web.SetKeepAlivesEnabled(false)
	logf("Ready at http://%s", l.Addr())
	return web.Serve(l)
}

type loginAnswer struct {
	token string
	wait  int
	err   error
}

func (s *server) tryLogin(password, code, address string) loginAnswer {
	s.mu.Lock()
	wait := s.throttle.begin(address)
	s.mu.Unlock()
	if wait > 0 {
		return loginAnswer{wait: wait}
	}
	s.hashing.Lock()
	epoch, left, err := checkLogin(password, code)
	s.hashing.Unlock()

	s.mu.Lock()
	defer s.mu.Unlock()
	s.throttle.finish(address, err == nil)
	switch {
	case err == nil:
		logf("Login succeeded. %d one-time codes left", left)
		return loginAnswer{token: s.sessions.create(epoch)}
	case errors.Is(err, errWrongLogin):
		logf("Wrong login attempt")
	default:
		logf("Login file problem: %v", err)
	}
	return loginAnswer{err: err}
}

// dropLoggedOut cuts off open connections straight away when their login ends. Call with mu held.
func (s *server) dropLoggedOut() {
	for c := range s.sockets {
		s.stillIn(c)
	}
	s.stopTransfers()
}

// stillIn ends a live connection whose login has expired. 4001 tells the page to show the login again.
func (s *server) stillIn(c *socket) bool {
	if c.over {
		return false
	}
	if s.sessions.valid(c.token) {
		return true
	}
	c.over = true
	s.stopViewing(c)
	c.end(4001)
	return false
}

func (s *server) stopViewing(c *socket) {
	s.feed.leave(c.id)
	if s.viewer == c {
		s.viewer = nil
		s.input.releaseAll()
		go s.picker.close()
		logf("Viewing stopped")
		s.onViewing(false)
	}
}

func (s *server) isViewed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.viewer != nil
}

// view shows the screen to this device. One viewer at a time: the newest one takes over, for example
// after a lost connection. 4002 tells the old page.
func (s *server) view(c *socket, width int) {
	if s.viewer != c {
		if old := s.viewer; old != nil {
			old.over = true
			s.stopViewing(old)
			old.end(4002)
		}
		s.viewer = c
		s.displays.reset()
		logf("Viewing started")
		s.onViewing(true)
	}
	c.note("control:on")
	s.toldScreens, s.toldFiles = "", ""
	s.tellScreens()
	s.tellFiles()
	s.feed.view(c.id, width,
		func(data []byte) { s.forward(c, 2, data) },
		func(problem string) { s.forward(c, 1, []byte("problem:"+problem)) })
}

// tellScreens tells the page how many screens there are and which one is shown, and again when that changes.
func (s *server) tellScreens() {
	if s.viewer == nil {
		return
	}
	_, index, count := s.displays.current()
	if note := fmt.Sprintf("screens:%d:%d", count, index); note != s.toldScreens {
		s.toldScreens = note
		s.viewer.note(note)
	}
}

func (s *server) tellFiles() {
	if s.viewer == nil {
		return
	}
	note := "files:off"
	if loadSettings().Files {
		note = "files:on"
	}
	if note != s.toldFiles {
		s.toldFiles = note
		s.viewer.note(note)
	}
}

// forward sends something from the screen, unless the login ended meanwhile.
func (s *server) forward(c *socket, opcode byte, data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.viewer == c && s.stillIn(c) {
		c.send(opcode, data)
	}
}

// direct passes on connection messages for direct video. Only the viewing device can start it.
func (s *server) direct(c *socket, json string) {
	if s.viewer != c || !loadSettings().Direct {
		c.note("direct:off")
		return
	}
	s.feed.signal(c.id, json, func(kind byte, content []byte) {
		switch kind {
		case 'S':
			s.forward(c, 1, append([]byte("rtc:"), content...))
		case 'I':
			s.message(c, string(content)) // checks the login again
		case 'C':
			logf("Direct video started")
			s.forward(c, 1, []byte("direct:on"))
		case 0:
			logf("Direct video ended")
			s.forward(c, 1, []byte("direct:off"))
		}
	})
}

// message handles one text message from the page. The login is checked for every single one.
func (s *server) message(c *socket, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.stillIn(c) {
		return
	}
	used := true
	switch {
	case text == "hello":
		// Tells the page whether it may try direct video, and which server to ask for its address.
		if loadSettings().Direct {
			c.note("direct:try:" + addressServer)
		} else {
			c.note("direct:off")
		}
		used = false
	case text == "active":
	case len(text) > 5 && text[:5] == "ping:":
		c.note(text)
		used = false
	case strings.HasPrefix(text, "rtc:"):
		s.direct(c, text[4:])
		used = false
	case text == "rtcstop":
		s.feed.stopDirect(c.id)
		used = false
	case text == "sound:on" || text == "sound:off":
		s.feed.sound(c.id, text == "sound:on")
	case strings.HasPrefix(text, "screen:"):
		index, err := strconv.Atoi(text[7:])
		if err == nil && s.viewer == c && s.displays.choose(index) {
			s.input.releaseAll()
			s.feed.screenChanged(c.id)
			s.tellScreens()
		}
	case text == "filepick":
		s.pick(c)
	case text == "clipget":
		if s.viewer == c {
			go func() { s.forward(c, 1, []byte(readClipboard(s.clipboard, s.locked))) }()
		}
	case strings.HasPrefix(text, "clipset:"):
		if s.viewer == c && len(text) > 8 {
			go func() { s.forward(c, 1, []byte(writeClipboard(s.clipboard, text[8:]))) }()
		}
	case text == "ready":
		s.feed.ready(c.id)
		used = false
	case text == "view:fast":
		s.view(c, 1024)
		used = false
	case text == "view:sharp":
		s.view(c, 1600)
		used = false
	case text == "lock":
		if s.viewer == c {
			s.input.lock(func(ok bool) {
				note := "lockfailed"
				if ok {
					note = "locked"
				}
				s.forward(c, 1, []byte(note))
			})
		}
	default:
		used = s.viewer == c && s.input.handle(text)
	}
	if used {
		s.sessions.touch(c.token)
	}
}

func logf(format string, args ...any) {
	fmt.Fprintf(output, "%s  %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
}

func fail(message string) {
	fmt.Fprintln(os.Stderr, message)
	showProblem(message)
	os.Exit(1)
}
