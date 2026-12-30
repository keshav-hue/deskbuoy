package main

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	maxBody    = 2 << 10
	maxMessage = 32 << 10
)

var hostPattern = regexp.MustCompile(`^[A-Za-z0-9.:-]{1,253}$`)

// isLocal is true for a page opened directly on this PC, without Funnel. Only then is plain HTTP used.
func isLocal(host string) bool {
	return strings.HasPrefix(host, "127.0.0.1:") || strings.HasPrefix(host, "localhost:")
}

func originOf(host string) string {
	if isLocal(host) {
		return "http://" + host
	}
	return "https://" + host
}

func cookieName(host string) string {
	if isLocal(host) {
		return "sa_local"
	}
	return "__Host-sa"
}

func setCookie(w http.ResponseWriter, host, token string) {
	c := &http.Cookie{Name: cookieName(host), Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: !isLocal(host)}
	if token == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

// isOwnPage: other websites cannot add this header without permission, which this server never gives.
func isOwnPage(r *http.Request) bool {
	origin := r.Header.Values("Origin")
	return r.Header.Get("X-Deskbuoy") == "1" && (len(origin) == 0 || len(origin) == 1 && origin[0] == originOf(r.Host))
}

// addressOf: Funnel adds the visitor's address at the end; anything before that could be made up.
func addressOf(r *http.Request) string {
	all := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	last := strings.TrimSpace(all[len(all)-1])
	if last == "" {
		return "local"
	}
	return last[:min(len(last), 64)]
}

func answer(w http.ResponseWriter, r *http.Request, status int, kind string, body []byte) {
	h := w.Header()
	connect := "connect-src 'self'"
	if status == http.StatusOK {
		// Old Safari does not count wss:// as 'self', so it is listed by name.
		connect += " ws" + strings.TrimPrefix(originOf(r.Host), "http")
	}
	h.Set("Content-Type", kind)
	h.Set("Content-Length", strconv.Itoa(len(body)))
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src 'self' blob:; "+
		connect+"; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("X-Robots-Tag", "noindex")
	w.WriteHeader(status)
	w.Write(body)
}

func short(w http.ResponseWriter, r *http.Request, status int) {
	answer(w, r, status, "text/plain", []byte(http.StatusText(status)))
}

func (s *server) handle(w http.ResponseWriter, r *http.Request) {
	upload := r.Method == http.MethodPost && r.URL.Path == "/upload"
	if !upload && (r.ContentLength < 0 || r.ContentLength > maxBody) {
		short(w, r, http.StatusRequestEntityTooLarge)
		return
	}
	if !hostPattern.MatchString(r.Host) {
		short(w, r, http.StatusBadRequest)
		return
	}
	token := ""
	if c, err := r.Cookie(cookieName(r.Host)); err == nil {
		s.mu.Lock()
		if s.sessions.valid(c.Value) {
			token = c.Value
		}
		s.mu.Unlock()
	}
	if upload {
		s.upload(w, r, token)
		return
	}
	if key, ok := strings.CutPrefix(r.URL.Path, "/download/"); ok && r.Method == http.MethodGet {
		s.download(w, r, key)
		return
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /":
		page := logPage
		if token != "" {
			page = homePage
		}
		answer(w, r, http.StatusOK, "text/html; charset=utf-8", page)
	case "GET /icon.png":
		answer(w, r, http.StatusOK, "image/png", icon)
	case "GET /session":
		if token == "" {
			short(w, r, http.StatusUnauthorized)
			return
		}
		short(w, r, http.StatusOK)
	case "GET /ws":
		origin := r.Header.Values("Origin")
		switch {
		case token == "":
			short(w, r, http.StatusUnauthorized)
		case len(origin) != 1 || origin[0] != originOf(r.Host):
			short(w, r, http.StatusForbidden)
		default:
			s.upgrade(w, r, token)
		}
	case "POST /login":
		if !isOwnPage(r) {
			short(w, r, http.StatusForbidden)
			return
		}
		s.login(w, r)
	case "POST /logout":
		if !isOwnPage(r) {
			short(w, r, http.StatusForbidden)
			return
		}
		if token != "" {
			s.mu.Lock()
			s.sessions.end(token)
			s.dropLoggedOut()
			s.mu.Unlock()
			logf("Logged out")
		}
		setCookie(w, r.Host, "")
		short(w, r, http.StatusOK)
	default:
		short(w, r, http.StatusNotFound)
	}
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err != nil {
		short(w, r, http.StatusBadRequest)
		return
	}
	fields := map[string]string{}
	for pair := range strings.SplitSeq(string(body), "&") {
		if key, value, ok := strings.Cut(pair, "="); ok {
			if value, err := url.PathUnescape(value); err == nil {
				fields[key] = value
			}
		}
	}
	password, hasPassword := fields["password"]
	code, hasCode := fields["code"]
	if !hasPassword || !hasCode || len(password) > maxPassword || len(code) > 64 {
		short(w, r, http.StatusBadRequest)
		return
	}
	result := s.tryLogin(password, code, addressOf(r))
	switch {
	case result.wait > 0:
		w.Header().Set("Retry-After", strconv.Itoa(result.wait))
		short(w, r, http.StatusTooManyRequests)
	case result.err == errWrongLogin:
		short(w, r, http.StatusUnauthorized)
	case result.err != nil:
		short(w, r, http.StatusInternalServerError)
	default:
		setCookie(w, r.Host, result.token)
		short(w, r, http.StatusOK)
	}
}

// socket is one live connection. token never changes; over is guarded by the server's lock.
type socket struct {
	id    int
	token string
	over  bool
	conn  net.Conn
	out   chan []byte
}

func (s *server) upgrade(w http.ResponseWriter, r *http.Request, token string) {
	key := r.Header.Get("Sec-WebSocket-Key")
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") || r.Header.Get("Sec-WebSocket-Version") != "13" || key == "" {
		short(w, r, http.StatusBadRequest)
		return
	}
	conn, buffered, err := http.NewResponseController(w).Hijack()
	if err != nil {
		short(w, r, http.StatusInternalServerError)
		return
	}
	conn.SetDeadline(time.Time{})
	digest := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	c := &socket{token: token, conn: conn, out: make(chan []byte, 64)}
	c.out <- []byte("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " +
		base64.StdEncoding.EncodeToString(digest[:]) + "\r\n\r\n")
	s.mu.Lock()
	s.nextID++
	c.id = s.nextID
	s.sockets[c] = true
	s.mu.Unlock()
	logf("#%d connected", c.id)
	go c.write()
	s.read(c, buffered.Reader)

	s.mu.Lock()
	c.over = true
	delete(s.sockets, c)
	s.stopViewing(c)
	c.end(0)
	s.mu.Unlock()
	logf("#%d disconnected", c.id)
}

// write is the only place that writes to the connection. It closes it when nothing more will come.
func (c *socket) write() {
	defer c.conn.Close()
	for data := range c.out {
		if data == nil {
			return
		}
		c.conn.SetWriteDeadline(time.Now().Add(20 * time.Second))
		if _, err := c.conn.Write(data); err != nil {
			return
		}
	}
}

// push never waits. A connection that is this far behind is broken.
func (c *socket) push(data []byte) {
	select {
	case c.out <- data:
	default:
		c.conn.Close()
	}
}

func (c *socket) send(opcode byte, payload []byte) {
	head := []byte{0x80 | opcode}
	switch n := len(payload); {
	case n < 126:
		head = append(head, byte(n))
	case n < 65536:
		head = binary.BigEndian.AppendUint16(append(head, 126), uint16(n))
	default:
		head = binary.BigEndian.AppendUint64(append(head, 127), uint64(n))
	}
	c.push(append(head, payload...))
}

func (c *socket) note(text string) { c.send(1, []byte(text)) }

// end says goodbye with this code, or just closes for 0.
func (c *socket) end(code uint16) {
	if code != 0 {
		c.send(8, binary.BigEndian.AppendUint16(nil, code))
	}
	c.push(nil)
}

// read handles messages until the connection ends. Browsers always mask, and this page only sends short,
// unsplit messages, so anything else ends the connection.
func (s *server) read(c *socket, in *bufio.Reader) {
	var head [2]byte
	for {
		c.conn.SetReadDeadline(time.Now().Add(20 * time.Second))
		if _, err := io.ReadFull(in, head[:]); err != nil {
			return
		}
		length := int(head[1] & 0x7F)
		if head[0]&0xF0 != 0x80 || head[1]&0x80 == 0 || length == 127 {
			return
		}
		if length == 126 {
			var long [2]byte
			if _, err := io.ReadFull(in, long[:]); err != nil {
				return
			}
			length = int(binary.BigEndian.Uint16(long[:]))
		}
		if length > maxMessage {
			return
		}
		content := make([]byte, 4+length)
		if _, err := io.ReadFull(in, content); err != nil {
			return
		}
		mask, payload := content[:4], content[4:]
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
		switch head[0] & 15 {
		case 1:
			s.message(c, string(payload))
		case 8:
			s.mu.Lock()
			c.send(8, payload[:min(len(payload), 2)])
			s.mu.Unlock()
			return
		case 9:
			if len(payload) > 125 {
				return
			}
			c.send(10, payload)
		case 10:
		default:
			return
		}
	}
}
