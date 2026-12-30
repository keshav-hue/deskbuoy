package main

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// The rules here are the same as in the Mac app, see host/Sources/Deskbuoy/Auth.swift.

// authFile is what is saved on disk. It holds hashes only, never the password or the codes.
type authFile struct {
	Salt       []byte   `json:"salt"`
	Iterations int      `json:"iterations"`
	Password   []byte   `json:"password"`
	Codes      [][]byte `json:"codes"`
	Epoch      int64    `json:"epoch"` // changing this logs every device out
}

const (
	codeCount   = 20
	minPassword = 14
	maxPassword = 256
	iterations  = 600_000
	// No 0/O or 1/I/L, so a handwritten list stays readable. Ten characters is about 49 bits.
	alphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"
)

var dataFolder = func() string {
	if path := os.Getenv("DESKBUOY_HOME"); path != "" {
		return path
	}
	base, err := os.UserCacheDir() // %LOCALAPPDATA%, which only this user can open
	if err != nil {
		fail("Windows did not say where to keep settings: " + err.Error())
	}
	return filepath.Join(base, "Deskbuoy")
}()

func authPath() string { return filepath.Join(dataFolder, "auth.json") }

func hasLogin() bool {
	_, err := os.Stat(authPath())
	return err == nil
}

func loadAuth() (a authFile, err error) {
	data, err := os.ReadFile(authPath())
	if err != nil {
		return a, err
	}
	if err = json.Unmarshal(data, &a); err != nil {
		return a, err
	}
	if len(a.Salt) < 16 || a.Iterations < iterations || len(a.Password) != 32 {
		return a, errors.New("the login file is damaged")
	}
	return a, nil
}

// writeFile replaces a file in one step, so a crash never leaves half of it.
func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), "new-*") // readable by this user only
	if err != nil {
		return err
	}
	_, err = temporary.Write(data)
	if err == nil {
		err = temporary.Sync()
	}
	if closing := temporary.Close(); err == nil {
		err = closing
	}
	if err == nil {
		err = os.Rename(temporary.Name(), path)
	}
	if err != nil {
		os.Remove(temporary.Name())
	}
	return err
}

func writeAuth(a authFile) error {
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	return writeFile(authPath(), data)
}

// updateAuth reads, changes and saves as one step, so the server and a command cannot overwrite each other.
func updateAuth(change func(*authFile) error) error {
	return locked(func() error {
		a, err := loadAuth()
		if err != nil {
			return err
		}
		if err := change(&a); err != nil {
			return err
		}
		return writeAuth(a)
	})
}

func randomBytes(count int) []byte {
	b := make([]byte, count)
	rand.Read(b) // never fails: the program ends instead
	return b
}

func newCodes() []string {
	codes := make([]string, codeCount)
	for i := range codes {
		code := make([]byte, 10)
		for j := range code {
			n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
			if err != nil {
				panic(err)
			}
			code[j] = alphabet[n.Int64()]
		}
		codes[i] = string(code)
	}
	return codes
}

// hash is deliberately slow, so a stolen file is expensive to guess against.
func hash(secret string, salt []byte, rounds int) []byte {
	out, err := pbkdf2.Key(sha256.New, norm.NFC.String(secret), salt, rounds, 32)
	if err != nil {
		panic(err)
	}
	return out
}

func hashAll(codes []string, salt []byte, rounds int) [][]byte {
	out := make([][]byte, len(codes))
	var wait sync.WaitGroup
	for i, code := range codes {
		wait.Go(func() { out[i] = hash(code, salt, rounds) })
	}
	wait.Wait()
	return out
}

func checkPassword(password string) error {
	if utf8.RuneCountInString(norm.NFC.String(password)) < minPassword {
		return fmt.Errorf("The password must have at least %d characters.", minPassword)
	}
	if len(password) > maxPassword {
		return errors.New("That password is too long.")
	}
	return nil
}

// createLogin makes a new login, replacing any old one, and returns its codes.
func createLogin(password string) ([]string, error) {
	if err := checkPassword(password); err != nil {
		return nil, err
	}
	codes, salt := newCodes(), randomBytes(16)
	a := authFile{salt, iterations, hash(password, salt, iterations), hashAll(codes, salt, iterations), time.Now().Unix()}
	return codes, locked(func() error { return writeAuth(a) })
}

// replaceCodes cancels all old codes and returns the new ones. They are not kept in readable form.
func replaceCodes() ([]string, error) {
	a, err := loadAuth()
	if err != nil {
		return nil, err
	}
	codes := newCodes()
	hashes := hashAll(codes, a.Salt, a.Iterations)
	err = updateAuth(func(now *authFile) error {
		if string(now.Salt) != string(a.Salt) {
			return errors.New("The login changed meanwhile. Try again.")
		}
		now.Codes = hashes
		return nil
	})
	return codes, err
}

// changePassword changes only the password. Codes stay valid, and every device is logged out.
func changePassword(password string) error {
	if err := checkPassword(password); err != nil {
		return err
	}
	return updateAuth(func(a *authFile) error {
		a.Password = hash(password, a.Salt, a.Iterations)
		a.Epoch++
		return nil
	})
}

func logoutEveryone() error { return updateAuth(func(a *authFile) error { a.Epoch++; return nil }) }

func displayCode(code string) string { return code[:5] + "-" + code[5:] }

func normalizeCode(code string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, strings.ToUpper(code))
}

func findCode(codes [][]byte, wanted []byte) int {
	found := -1
	for i, code := range codes {
		if subtle.ConstantTimeCompare(code, wanted) == 1 {
			found = i
		}
	}
	return found
}

var errWrongLogin = errors.New("wrong login")

// checkLogin checks both parts and uses up the code. A code is only used up when the password is right too.
func checkLogin(password, code string) (epoch int64, codesLeft int, err error) {
	a, err := loadAuth()
	if err != nil {
		return 0, 0, err
	}
	passwordHash := hash(password, a.Salt, a.Iterations)
	codeHash := hash(normalizeCode(code), a.Salt, a.Iterations)
	right := subtle.ConstantTimeCompare(passwordHash, a.Password) == 1
	if known := findCode(a.Codes, codeHash) >= 0; !right || !known {
		return 0, 0, errWrongLogin
	}
	err = updateAuth(func(now *authFile) error {
		// Look again under the lock: the code or password may have just changed.
		index := findCode(now.Codes, codeHash)
		if index < 0 || subtle.ConstantTimeCompare(passwordHash, now.Password) != 1 {
			return errWrongLogin
		}
		now.Codes = append(now.Codes[:index], now.Codes[index+1:]...)
		epoch, codesLeft = now.Epoch, len(now.Codes)
		return nil
	})
	return
}

// sessions are the logged-in devices. They are kept in memory only.
type sessions map[[32]byte]*session

type session struct {
	started, lastActive time.Time
	epoch               int64
}

const totalLimit = 8 * time.Hour

var idleLimit = func() time.Duration {
	// Can be shortened for testing, never lengthened.
	if n, err := strconv.ParseFloat(os.Getenv("DESKBUOY_IDLE_SECONDS"), 64); err == nil && n >= 1 && n < 600 {
		return time.Duration(n * float64(time.Second))
	}
	return 10 * time.Minute
}()

func (s sessions) create(epoch int64) string {
	token := hex.EncodeToString(randomBytes(32))
	s[sha256.Sum256([]byte(token))] = &session{time.Now(), time.Now(), epoch}
	return token
}

func (s sessions) valid(token string) bool { return s[sha256.Sum256([]byte(token))] != nil }
func (s sessions) end(token string)        { delete(s, sha256.Sum256([]byte(token))) }
func (s sessions) touch(token string) {
	if found := s[sha256.Sum256([]byte(token))]; found != nil {
		found.lastActive = time.Now()
	}
}

func (s sessions) removeExpired() {
	if len(s) == 0 {
		return
	}
	a, err := loadAuth() // if the login file is missing or damaged, log everyone out
	for key, one := range s {
		if err != nil || one.epoch != a.Epoch || time.Since(one.lastActive) >= idleLimit || time.Since(one.started) >= totalLimit {
			delete(s, key)
		}
	}
}

// throttle slows down repeated wrong logins per address. The wait is capped, so nobody is locked out for good.
type throttle struct {
	entries map[string]*attempts
	pending int
}

type attempts struct {
	failures    int
	until, last time.Time
	busy        bool
}

// begin returns 0 if this address may try now, otherwise how many seconds to wait.
func (t *throttle) begin(address string) int {
	now := time.Now()
	for key, e := range t.entries {
		if !e.busy && now.Sub(e.last) >= time.Hour {
			delete(t.entries, key)
		}
	}
	e := t.entries[address]
	if e == nil {
		e = &attempts{}
	}
	if e.busy || t.pending >= 5 {
		return 2
	}
	if e.until.After(now) {
		return int(math.Ceil(e.until.Sub(now).Seconds()))
	}
	e.busy, e.last = true, now
	t.entries[address] = e
	t.pending++
	return 0
}

func (t *throttle) finish(address string, success bool) {
	t.pending--
	e := t.entries[address]
	if e == nil {
		return
	}
	if success {
		delete(t.entries, address)
		return
	}
	e.busy, e.last = false, time.Now()
	e.failures++
	if e.failures >= 3 {
		wait := min(math.Pow(2, float64(min(e.failures, 12))), 300)
		e.until = time.Now().Add(time.Duration(wait) * time.Second)
	}
}
