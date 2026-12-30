package main

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	largestFile = 500_000_000
	maxUploads  = 3
	keepFree    = 2_000_000_000 // room for Windows itself
)

// files are exchanged only when switched on in the Deskbuoy window, and not at the lock screen.
func (s *server) filesProblem() string {
	if !loadSettings().Files {
		return "off"
	}
	if s.locked() {
		return "locked"
	}
	return ""
}

// transfer is a file on its way. It ends when the login does, or when files are switched off.
type transfer struct {
	token   string
	stopped atomic.Bool
	cut     func()
}

func (t *transfer) stop() {
	t.stopped.Store(true)
	t.cut()
}

// begin registers a transfer. The server's timer stops it when it is no longer allowed.
func (s *server) begin(w http.ResponseWriter, token string) (*transfer, *http.ResponseController) {
	control := http.NewResponseController(w)
	t := &transfer{token: token, cut: func() {
		past := time.Unix(1, 0)
		control.SetReadDeadline(past)
		control.SetWriteDeadline(past)
	}}
	s.mu.Lock()
	s.transfers[t] = true
	s.mu.Unlock()
	return t, control
}

func (s *server) end(t *transfer) {
	s.mu.Lock()
	delete(s.transfers, t)
	s.mu.Unlock()
}

// stopTransfers must be called with mu held.
func (s *server) stopTransfers() {
	allowed := len(s.transfers) == 0 || loadSettings().Files
	for t := range s.transfers {
		if !allowed || !s.sessions.valid(t.token) {
			t.stop()
		}
	}
}

func (s *server) touch(token string) {
	s.mu.Lock()
	s.sessions.touch(token)
	s.mu.Unlock()
}

// upload saves a file from the viewer. It is written under a temporary name and only gets its real name
// when it is complete, so a broken upload never looks like a finished file.
func (s *server) upload(w http.ResponseWriter, r *http.Request, token string) {
	switch {
	case !isOwnPage(r):
		short(w, r, http.StatusForbidden)
		return
	case token == "":
		short(w, r, http.StatusUnauthorized)
		return
	case s.filesProblem() != "":
		short(w, r, http.StatusForbidden)
		return
	case r.ContentLength <= 0:
		short(w, r, http.StatusLengthRequired)
		return
	case r.ContentLength > largestFile:
		short(w, r, http.StatusRequestEntityTooLarge)
		return
	}
	query, ok := strings.CutPrefix(r.URL.RawQuery, "name=")
	name, err := url.PathUnescape(query)
	if !ok || err != nil {
		short(w, r, http.StatusBadRequest)
		return
	}
	if s.uploads.Add(1) > maxUploads {
		s.uploads.Add(-1)
		short(w, r, http.StatusServiceUnavailable)
		return
	}
	defer s.uploads.Add(-1)
	t, control := s.begin(w, token)
	defer s.end(t)

	folder := filesFolder()
	err = os.MkdirAll(folder, 0o700)
	if free, known := freeSpace(folder); err == nil && known && free < uint64(r.ContentLength)+keepFree {
		short(w, r, http.StatusInsufficientStorage)
		return
	}
	var saved string
	if err == nil {
		saved, err = save(folder, safeName(name), r.ContentLength, func(buffer []byte) (int, error) {
			control.SetReadDeadline(time.Now().Add(20 * time.Second))
			if t.stopped.Load() {
				return 0, errors.New("stopped")
			}
			s.touch(token)
			return r.Body.Read(buffer)
		})
	}
	if t.stopped.Load() {
		panic(http.ErrAbortHandler) // no answer, just cut off
	}
	control.SetWriteDeadline(time.Now().Add(20 * time.Second))
	if err != nil {
		logf("A file could not be saved")
		short(w, r, http.StatusInternalServerError)
		return
	}
	logf("Received a file")
	answer(w, r, http.StatusOK, "text/plain", []byte(saved))
}

func save(folder, name string, size int64, read func([]byte) (int, error)) (string, error) {
	part := filepath.Join(folder, "."+hex.EncodeToString(randomBytes(16))+".part")
	file, err := os.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	defer os.Remove(part) // does nothing once the file has its real name
	defer file.Close()
	buffer := make([]byte, 256<<10)
	for left := size; left > 0; {
		n, err := read(buffer[:min(left, int64(len(buffer)))])
		if _, failed := file.Write(buffer[:n]); failed != nil {
			return "", failed
		}
		left -= int64(n)
		if err != nil && left > 0 {
			return "", err
		}
	}
	if err := file.Close(); err != nil {
		return "", err
	}
	if err := markAsDownload(part); err != nil {
		return "", err
	}
	ending := filepath.Ext(name)
	base := strings.TrimSuffix(name, ending)
	for number := 1; number < 1000; number++ {
		attempt := name
		if number > 1 {
			attempt = fmt.Sprintf("%s %d%s", base, number, ending)
		}
		// Fails if the name exists, in one step, so nothing is ever replaced.
		err := renameNew(part, filepath.Join(folder, attempt))
		if err == nil {
			return attempt, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", err
		}
	}
	return "", errors.New("too many files with this name")
}

// safeName keeps only a plain name: no folders, no hidden files, no characters that are special in Windows,
// invisible or change the direction of the text.
func safeName(name string) string {
	name = norm.NFC.String(strings.ToValidUTF8(name, ""))
	parts := strings.FieldsFunc(name, func(r rune) bool { return r == '/' || r == '\\' || r == ':' })
	clean := ""
	if len(parts) > 0 {
		clean = parts[len(parts)-1]
	}
	clean = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>"|?*`, r) || unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Co) {
			return -1
		}
		return r
	}, clean)
	// Windows drops dots and spaces at the end, so they could hide the real ending.
	clean = strings.TrimLeft(strings.TrimRight(clean, ". \u00A0"), ". \u00A0")
	ending := filepath.Ext(clean)
	base := strings.TrimRight(strings.TrimSuffix(clean, ending), ". ")
	ending = strings.TrimRight(shorten(ending, 21), ". ")
	base = strings.TrimRight(shorten(base, 180), ". ")
	if base == "" {
		base = "file"
	}
	if isDevice(base) {
		base = "file " + base
	}
	return base + ending
}

func shorten(text string, bytes int) string {
	for len(text) > bytes {
		_, size := utf8.DecodeLastRuneInString(text)
		text = text[:len(text)-size]
	}
	return text
}

// isDevice: Windows treats names such as CON or COM1.txt as devices, not files.
func isDevice(base string) bool {
	first, _, _ := strings.Cut(strings.ToUpper(base), ".")
	first = strings.TrimSpace(first)
	switch first {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	runes := []rune(first)
	return len(runes) == 4 && (strings.HasPrefix(first, "COM") || strings.HasPrefix(first, "LPT")) && strings.ContainsRune("0123456789¹²³", runes[3])
}

// offer is a file the user picked, in a window on the PC's own screen, for the viewer to download.
type offer struct {
	path, name string
	size       int64
	owner      string // the login that asked; the link stops working when it ends
	until      time.Time
}

// pick shows the window for choosing a file. The viewer sees it on the PC's screen and clicks in it.
// Call with mu held.
func (s *server) pick(c *socket) {
	if s.viewer != c {
		return
	}
	if problem := s.filesProblem(); problem != "" {
		c.note("file:" + problem)
		return
	}
	go func() {
		path := s.picker.pick()
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.viewer != c || !s.stillIn(c) {
			return
		}
		if path == "" {
			c.note("file:none")
			return
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			c.note("file:failed")
			return
		}
		for key, o := range s.offers {
			if time.Now().After(o.until) {
				delete(s.offers, key)
			}
		}
		key := hex.EncodeToString(randomBytes(24))
		o := &offer{path, safeName(filepath.Base(path)), info.Size(), c.token, time.Now().Add(10 * time.Minute)}
		s.offers[key] = o
		c.note(fmt.Sprintf("file:ready:%s:%d:%s", key, o.size, o.name))
	}()
}

// download: the key itself is the permission. It is 192 random bits, valid for 10 minutes and only while the
// login that asked for the file lasts. Pages opened from the Home Screen download without their cookie.
func (s *server) download(w http.ResponseWriter, r *http.Request, key string) {
	if s.filesProblem() != "" {
		short(w, r, http.StatusForbidden)
		return
	}
	s.mu.Lock()
	o := s.offers[key]
	if o != nil && (time.Now().After(o.until) || !s.sessions.valid(o.owner)) {
		o = nil
	}
	s.mu.Unlock()
	if o == nil {
		short(w, r, http.StatusNotFound)
		return
	}
	file, err := os.Open(o.path)
	if err != nil {
		short(w, r, http.StatusNotFound)
		return
	}
	defer file.Close()
	t, control := s.begin(w, o.owner)
	defer s.end(t)
	logf("Sending a file")
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Length", strconv.FormatInt(o.size, 10))
	h.Set("Content-Disposition", "attachment; filename*=UTF-8''"+encodeName(o.name))
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	buffer := make([]byte, 256<<10)
	for left := o.size; left > 0; {
		n, err := io.ReadFull(file, buffer[:min(left, int64(len(buffer)))])
		if err != nil {
			panic(http.ErrAbortHandler) // the file got shorter: break off, so the browser notices
		}
		control.SetWriteDeadline(time.Now().Add(20 * time.Second))
		if t.stopped.Load() {
			panic(http.ErrAbortHandler)
		}
		if _, err := w.Write(buffer[:n]); err != nil {
			return
		}
		left -= int64(n)
		s.touch(o.owner)
	}
}

func encodeName(name string) string {
	var out strings.Builder
	for i := range len(name) {
		if c := name[i]; c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			out.WriteByte(c)
		} else {
			fmt.Fprintf(&out, "%%%02X", c)
		}
	}
	return out.String()
}

// picker shows the window for choosing a file. pick returns "" if nothing was chosen.
type picker interface {
	pick() string
	close()
}
