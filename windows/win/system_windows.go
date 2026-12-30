package win

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	wtsapi32 = windows.NewLazySystemDLL("wtsapi32.dll")

	openInputDesktop = user32.NewProc("OpenInputDesktop")
	closeDesktop     = user32.NewProc("CloseDesktop")
	lockWorkStation  = user32.NewProc("LockWorkStation")
	messageBox       = user32.NewProc("MessageBoxW")
	executionState   = kernel32.NewProc("SetThreadExecutionState")
	querySession     = wtsapi32.NewProc("WTSQuerySessionInformationW")
	freeMemory       = wtsapi32.NewProc("WTSFreeMemory")
)

// Locked says whether the lock screen is shown.
func Locked() bool {
	const thisSession, infoEx = 0xFFFFFFFF, 25
	var data *struct {
		Level, _     uint32
		Session      uint32
		State, Flags int32
	}
	var size uint32
	ok, _, _ := querySession.Call(0, thisSession, infoEx, uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&size)))
	if ok == 0 || data == nil {
		return false
	}
	defer freeMemory.Call(uintptr(unsafe.Pointer(data)))
	return size >= 20 && data.Level == 1 && data.Flags == 0
}

// SecureDesktop says whether Windows shows something that normal programs may not see, such as the
// question for an administrator.
func SecureDesktop() bool {
	const readObjects = 1
	desktop, _, _ := openInputDesktop.Call(0, 0, readObjects)
	if desktop == 0 {
		return true
	}
	closeDesktop.Call(desktop)
	return false
}

// Lock asks Windows to show the lock screen. It takes a moment.
func Lock() bool {
	ok, _, _ := lockWorkStation.Call()
	return ok != 0
}

// StayAwake keeps the PC, and if wanted also its screen, from turning off by itself. It counts for the
// calling thread until the next call.
func StayAwake(system, screen bool) {
	flags := uintptr(0x80000000)
	if system || screen {
		flags |= 1
	}
	if screen {
		flags |= 2
	}
	executionState.Call(flags)
}

// Message shows a simple box with an OK button.
func Message(title, text string) {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	const warning, inFront = 0x30, 0x10000
	messageBox.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), warning|inFront)
}

// HideFromViewers shows this window as a black box in screen pictures.
func HideFromViewers(window uintptr) {
	user32.NewProc("SetWindowDisplayAffinity").Call(window, 1)
}

// ToFront brings a window forward, also if it is minimized.
func ToFront(window uintptr) {
	user32.NewProc("ShowWindow").Call(window, 9)
	user32.NewProc("SetForegroundWindow").Call(window)
}
