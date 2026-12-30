package main

import (
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	webview "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
	"rsc.io/qr"

	"deskbuoy/windows/win"
)

//go:embed ui.html
var ui string

func showProblem(message string) {
	if os.Getenv("DESKBUOY_FAKE") != "1" && len(os.Args) < 2 {
		win.Message("Deskbuoy", message)
	}
}

func newWindowsEncoder(width, height, bitrate int) (encoder, error) {
	if err := win.StartMedia(); err != nil {
		return nil, err
	}
	e, err := win.NewEncoder(width, height, bitrate)
	if err != nil {
		win.StopMedia()
		return nil, err
	}
	return &windowsEncoder{e}, nil
}

type windowsSound struct{ *win.Loopback }

func (s windowsSound) next(frame []float32) error { return s.Next(frame) }
func (s windowsSound) close()                     { s.Close() }

type windowsEncoder struct{ *win.Encoder }

func (e *windowsEncoder) Close() {
	e.Encoder.Close()
	win.StopMedia()
}

// app is the tray icon and the window. The window talks to it with direct calls, not over the network,
// so other programs and websites cannot use its buttons.
type app struct {
	server *server
	link   *link
	tray   *win.Tray
	awake  chan struct{}

	mu      sync.Mutex
	window  webview.WebView // nil while closed
	opening bool
	codes   []string // new codes, only until the user has saved them
	busy    bool
	message string
	bad     bool
}

func runApp() {
	runtime.LockOSThread()
	win.UseRealPixels()
	background := slices.Contains(os.Args[1:], "-background")

	// Only one Deskbuoy at a time. A second start opens the window of the first.
	openName, _ := windows.UTF16PtrFromString(`Local\DeskbuoyOpen`)
	open, err := windows.CreateEvent(nil, 0, 0, openName)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		if !background {
			windows.SetEvent(open)
		}
		return
	}

	if err := os.MkdirAll(dataFolder, 0o700); err != nil {
		fail("Deskbuoy cannot save its settings: " + err.Error())
	}
	logPath := filepath.Join(dataFolder, "log.txt")
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if info, err := os.Stat(logPath); err == nil && info.Size() > 1_000_000 {
		flags |= os.O_TRUNC
	}
	if file, err := os.OpenFile(logPath, flags, 0o600); err == nil {
		output = file
	}
	logf("Deskbuoy %s started", version)

	own, err := os.Executable()
	if err != nil {
		fail(err.Error())
	}
	a := &app{awake: make(chan struct{}, 1)}
	helper := filepath.Join(filepath.Dir(own), "DeskbuoyLink.exe")
	hidden := func(c *exec.Cmd) {
		c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	}
	screens := &displays{list: win.Screens}
	a.server = newServer(&feed{
		newSource:  func() source { return &screenSource{displays: screens} },
		newEncoder: newWindowsEncoder,
		newDirect:  func(onEvent func(byte, []byte)) *directVideo { return startDirect(helper, hidden, onEvent) },
		newSound: func() (soundSource, error) {
			l, err := win.NewLoopback()
			if err != nil {
				return nil, err
			}
			return windowsSound{l}, nil
		},
	}, newInput(&realHands{displays: screens}))
	a.server.displays, a.server.clipboard, a.server.picker, a.server.locked = screens, realClipboard{}, realPicker{}, win.Locked
	a.server.onViewing = func(on bool) { go a.viewingChanged(on) }
	a.link = &link{helper: helper, folder: filepath.Join(dataFolder, "tailscale"), port: port(),
		state: linkState{Kind: "off"}, onChange: func(linkState) { a.changed() },
		prepare: hidden}
	a.tray = &win.Tray{Open: a.open, Quit: func() { logf("Quit") }, Tip: a.tip}

	listener, err := a.server.listen(port())
	if err != nil {
		fail("Another program uses port " + port() + ", which Deskbuoy needs. Restart the PC and try again.")
	}
	go func() { fail("The server stopped: " + a.server.serve(listener).Error()) }()
	if startsAtSignIn() {
		setStartAtSignIn(true) // the folder may have been moved
	}
	a.link.startIfWanted()
	go a.keepAwake()
	go func() {
		for {
			if _, err := windows.WaitForSingleObject(open, windows.INFINITE); err != nil {
				return
			}
			a.open()
		}
	}()
	err = a.tray.Run(func() {
		if !background || !loadSettings().SetupDone {
			a.open()
		}
	})
	if err != nil {
		fail("Deskbuoy could not show its icon: " + err.Error())
	}
}

func (a *app) tip() string {
	switch {
	case a.server.isViewed():
		return "Deskbuoy: a device is viewing this PC"
	case a.link.current().Kind == "on":
		return "Deskbuoy: ready"
	}
	return "Deskbuoy: the link is off"
}

func (a *app) changed() {
	a.tray.Refresh()
	select {
	case a.awake <- struct{}{}:
	default:
	}
}

func (a *app) viewingChanged(on bool) {
	a.changed()
	if on {
		// A tiny move turns the screen on if it was off.
		if x, y, err := win.Pointer(); err == nil {
			win.MovePointer(x+1, y)
			win.MovePointer(x, y)
		}
	}
}

func (a *app) keepAwake() {
	runtime.LockOSThread() // Windows remembers this per thread
	for {
		s := loadSettings()
		viewed := a.server.isViewed()
		win.StayAwake(viewed || s.LinkOn && s.Awake, viewed)
		select {
		case <-a.awake:
		case <-time.After(time.Minute):
		}
	}
}

// open shows the window. Each window lives on a thread of its own and is gone when it is closed.
func (a *app) open() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.window != nil {
		win.ToFront(uintptr(a.window.Window()))
		return
	}
	if a.opening {
		return
	}
	a.opening = true
	go func() {
		runtime.LockOSThread() // never unlocked, so the thread ends with the window
		scale := uint(win.Scaling())
		_, screen := win.MainScreen()
		height := min(720*scale/100, uint(screen)*85/100)
		w := webview.NewWithOptions(webview.WebViewOptions{AutoFocus: true, DataPath: filepath.Join(dataFolder, "window"),
			WindowOptions: webview.WindowOptions{Title: "Deskbuoy", Width: 520 * scale / 100, Height: height, Center: true, IconId: 32512}})
		if w == nil {
			a.mu.Lock()
			a.opening = false
			a.mu.Unlock()
			win.Message("Deskbuoy", "Deskbuoy cannot show its window. It needs Microsoft Edge WebView2, a free part of Windows that you can get from Microsoft's website.")
			return
		}
		if os.Getenv("DESKBUOY_SHOW_WINDOW") != "1" { // only for the checks
			win.HideFromViewers(uintptr(w.Window()))
		}
		w.Bind("getState", a.state)
		w.Bind("act", a.act)
		w.SetHtml(ui)
		a.mu.Lock()
		a.window, a.opening = w, false
		a.mu.Unlock()
		w.Run()
		a.mu.Lock()
		a.window, a.message = nil, ""
		a.mu.Unlock()
	}()
}

type uiState struct {
	Version   string    `json:"version"`
	HasLogin  bool      `json:"hasLogin"`
	SetupDone bool      `json:"setupDone"`
	Broken    bool      `json:"broken"`
	CodesLeft int       `json:"codesLeft"`
	Codes     []string  `json:"codes"`
	Busy      bool      `json:"busy"`
	Message   string    `json:"message"`
	Bad       bool      `json:"bad"`
	Viewing   bool      `json:"viewing"`
	Link      linkState `json:"link"`
	QR        string    `json:"qr"`
	Name      string    `json:"name"`
	SignedIn  bool      `json:"signedIn"`
	Startup   bool      `json:"startup"`
	Awake     bool      `json:"awake"`
	Direct    bool      `json:"direct"`
	Files     bool      `json:"files"`
}

func (a *app) state() uiState {
	s, link := loadSettings(), a.link.current()
	out := uiState{Version: version, HasLogin: hasLogin(), SetupDone: s.SetupDone, Viewing: a.server.isViewed(), Link: link,
		Name: s.Name, SignedIn: s.SignedIn, Startup: startsAtSignIn(), Awake: s.Awake, Direct: s.Direct, Files: s.Files}
	if out.HasLogin {
		auth, err := loadAuth()
		out.Broken, out.CodesLeft = err != nil, len(auth.Codes)
	}
	if link.Kind == "on" {
		if code, err := qr.Encode(link.URL, qr.M); err == nil {
			code.Scale = 5
			out.QR = "data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG())
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	out.Busy, out.Message, out.Bad = a.busy, a.message, a.bad
	for _, code := range a.codes {
		out.Codes = append(out.Codes, displayCode(code))
	}
	return out
}

func (a *app) say(message string, bad bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.message, a.bad = message, bad
}

// protected are the actions that change who can log in. Someone who controls the PC from afar may not
// use them to let themselves in again later.
var protected = map[string]bool{"create": true, "codes": true, "password": true}

// act runs a button of the window. Slow work continues in the background; the window asks for the state.
func (a *app) act(name, value string) {
	a.say("", false)
	if protected[name] {
		if a.server.isViewed() {
			a.say("A device is viewing this PC now. Log it out first.", true)
			return
		}
		a.mu.Lock()
		busy := a.busy
		a.busy = true
		a.mu.Unlock()
		if busy {
			return
		}
		go a.changeLogin(name, value)
		return
	}
	switch name {
	case "saved":
		a.mu.Lock()
		a.codes = nil
		a.mu.Unlock()
	case "done":
		changeSettings(func(s *settings) { s.SetupDone = true })
	case "linkOn":
		if !linkName.MatchString(value) {
			a.say("Use only small letters, numbers and dashes for the name.", true)
			return
		}
		a.link.turnOn(value)
	case "linkOff":
		a.link.turnOff()
	case "signOut":
		a.link.signOut()
	case "page":
		// Only the pages this app itself knows are ever opened.
		link := a.link.current()
		if value == "devices" {
			openPage("https://login.tailscale.com/admin/machines")
		} else if link.Kind == "signin" || link.Kind == "approve" {
			openPage(link.URL)
		}
	case "startup":
		if err := setStartAtSignIn(value == "on"); err != nil {
			a.say("Windows refused that: "+err.Error(), true)
		}
	case "awake":
		changeSettings(func(s *settings) { s.Awake = value == "on" })
		a.changed()
	case "direct":
		changeSettings(func(s *settings) { s.Direct = value == "on" })
	case "files":
		changeSettings(func(s *settings) { s.Files = value == "on" })
	case "logout":
		if err := logoutEveryone(); err != nil {
			a.say(err.Error(), true)
			return
		}
		a.server.mu.Lock()
		a.server.sessions.removeExpired()
		a.server.dropLoggedOut()
		a.server.mu.Unlock()
		a.say("Every device was logged out.", false)
	}
}

func (a *app) changeLogin(name, value string) {
	var codes []string
	var err error
	message := ""
	switch name {
	case "create":
		if codes, err = createLogin(value); err == nil && !startsAtSignIn() && !loadSettings().SetupDone {
			setStartAtSignIn(true)
		}
	case "codes":
		codes, err = replaceCodes()
	case "password":
		if err = changePassword(value); err == nil {
			message = "Password changed. Every device was logged out. Your codes still work."
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.busy = false
	if err != nil {
		a.message, a.bad = err.Error(), true
		return
	}
	a.message = message
	if codes != nil {
		a.codes = codes
	}
}

func openPage(address string) {
	if !isWebPage(address) || strings.ContainsAny(address, "\" ") {
		return
	}
	target, _ := windows.UTF16PtrFromString(address)
	verb, _ := windows.UTF16PtrFromString("open")
	if err := windows.ShellExecute(0, verb, target, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		logf("Could not open the browser: %v", fmt.Errorf("%w", err))
	}
}
