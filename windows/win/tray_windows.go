package win

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32        = windows.NewLazySystemDLL("shell32.dll")
	notifyIcon     = shell32.NewProc("Shell_NotifyIconW")
	registerClass  = user32.NewProc("RegisterClassExW")
	createWindow   = user32.NewProc("CreateWindowExW")
	defaultProc    = user32.NewProc("DefWindowProcW")
	getMessage     = user32.NewProc("GetMessageW")
	dispatch       = user32.NewProc("DispatchMessageW")
	translate      = user32.NewProc("TranslateMessage")
	postQuit       = user32.NewProc("PostQuitMessage")
	postMessage    = user32.NewProc("PostMessageW")
	loadImage      = user32.NewProc("LoadImageW")
	createMenu     = user32.NewProc("CreatePopupMenu")
	appendMenu     = user32.NewProc("AppendMenuW")
	destroyMenu    = user32.NewProc("DestroyMenu")
	trackMenu      = user32.NewProc("TrackPopupMenu")
	setForeground  = user32.NewProc("SetForegroundWindow")
	namedMessage   = user32.NewProc("RegisterWindowMessageW")
	moduleHandle   = kernel32.NewProc("GetModuleHandleW")
	trayWindowName = "DeskbuoyTray"
)

const (
	trayEvent   = 0x8001
	refreshIcon = 0x8002
	leftClick   = 0x0202
	rightClick  = 0x0205
	iconID      = 32512 // see winres.json
)

type trayData struct {
	Size            uint32
	Window          uintptr
	ID, Flags       uint32
	Message         uint32
	Icon            uintptr
	Tip             [128]uint16
	State, Mask     uint32
	Info            [256]uint16
	Version         uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	Item            windows.GUID
	BalloonIconFile uintptr
}

// Tray is the small icon next to the clock.
type Tray struct {
	Open func()
	Quit func()
	Tip  func() string

	window  uintptr
	data    trayData
	taskbar uintptr
}

type windowClass struct {
	Size, Style                   uint32
	Proc                          uintptr
	ClassExtra, WindowExtra       int32
	Instance, Icon, Cursor, Brush uintptr
	MenuName, ClassName           *uint16
	SmallIcon                     uintptr
}

// Run shows the icon and handles clicks until Stop. The calling goroutine must stay on its thread.
// started is called once the icon can be used.
func (t *Tray) Run(started func()) error {
	name, _ := windows.UTF16PtrFromString(trayWindowName)
	instance, _, _ := moduleHandle.Call(0)
	class := windowClass{Proc: windows.NewCallback(t.handle), Instance: instance, ClassName: name}
	class.Size = uint32(unsafe.Sizeof(class))
	if ok, _, err := registerClass.Call(uintptr(unsafe.Pointer(&class))); ok == 0 {
		return err
	}
	again, _ := windows.UTF16PtrFromString("TaskbarCreated")
	t.taskbar, _, _ = namedMessage.Call(uintptr(unsafe.Pointer(again)))
	t.window, _, _ = createWindow.Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)), 0, 0, 0, 0, 0, 0, 0, instance, 0)
	if t.window == 0 {
		return errors.New("Windows did not create the tray window")
	}
	icon, _, _ := loadImage.Call(instance, iconID, 1, uintptr(metric(49)), uintptr(metric(50)), 0)
	t.data = trayData{Window: t.window, ID: 1, Flags: 7, Message: trayEvent, Icon: icon}
	t.data.Size = uint32(unsafe.Sizeof(t.data))
	t.show(0)
	started()
	var message struct {
		Window  uintptr
		Message uint32
		WParam  uintptr
		LParam  uintptr
		Time    uint32
		X, Y    int32
		_       uint32
	}
	for {
		more, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		if int32(more) <= 0 {
			break
		}
		translate.Call(uintptr(unsafe.Pointer(&message)))
		dispatch.Call(uintptr(unsafe.Pointer(&message)))
	}
	notifyIcon.Call(2, uintptr(unsafe.Pointer(&t.data)))
	return nil
}

func (t *Tray) show(action uintptr) {
	text, _ := windows.UTF16FromString(t.Tip())
	t.data.Tip = [128]uint16{}
	copy(t.data.Tip[:127], text)
	notifyIcon.Call(action, uintptr(unsafe.Pointer(&t.data)))
}

// Refresh updates the text of the icon. It may be called from anywhere.
func (t *Tray) Refresh() {
	if t.window != 0 {
		postMessage.Call(t.window, refreshIcon, 0, 0)
	}
}

func (t *Tray) handle(window, message, w, l uintptr) uintptr {
	switch message {
	case trayEvent:
		switch l & 0xFFFF {
		case leftClick:
			t.Open()
		case rightClick:
			t.menu()
		}
		return 0
	case refreshIcon:
		t.show(1)
		return 0
	case t.taskbar:
		if t.taskbar != 0 {
			t.show(0) // Explorer was restarted
			return 0
		}
	}
	result, _, _ := defaultProc.Call(window, message, w, l)
	return result
}

func (t *Tray) menu() {
	menu, _, _ := createMenu.Call()
	defer destroyMenu.Call(menu)
	for id, text := range []string{"Open Deskbuoy", "Quit"} {
		label, _ := windows.UTF16PtrFromString(text)
		appendMenu.Call(menu, 0, uintptr(id+1), uintptr(unsafe.Pointer(label)))
	}
	x, y, _ := Pointer()
	setForeground.Call(t.window) // otherwise the menu stays open after a click elsewhere
	chosen, _, _ := trackMenu.Call(menu, 0x0180, uintptr(x), uintptr(y), 0, t.window, 0)
	switch chosen {
	case 1:
		t.Open()
	case 2:
		t.Quit()
		postQuit.Call(0)
	}
}
