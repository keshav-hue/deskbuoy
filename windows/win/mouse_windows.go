package win

import (
	"errors"
	"unsafe"
)

var (
	sendInput = user32.NewProc("SendInput")
	cursorPos = user32.NewProc("GetCursorPos")
)

type mouseInput struct {
	Kind  uint32
	_     uint32
	X, Y  int32
	Data  uint32
	Flags uint32
	Time  uint32
	_     uint32
	Extra uintptr
}

const (
	mouseMove     = 0x0001
	mouseAbsolute = 0x8000
	allScreens    = 0x4000
)

// Pointer returns where the mouse pointer is.
func Pointer() (x, y int, err error) {
	var p struct{ X, Y int32 }
	if ok, _, _ := cursorPos.Call(uintptr(unsafe.Pointer(&p))); ok == 0 {
		return 0, 0, errors.New("Windows did not tell where the mouse is")
	}
	return int(p.X), int(p.Y), nil
}

// MovePointer moves the mouse pointer to a pixel, counted across all screens.
func MovePointer(x, y int) error {
	left, top, width, height := metric(76), metric(77), metric(78), metric(79)
	if width < 2 || height < 2 {
		return errNoScreenSeen
	}
	// Windows wants 0 to 65535 across all screens and rounds down, so aim at the middle of the pixel.
	scale := func(v, size int) int32 { return int32((v*65536 + 32768) / size) }
	event := mouseInput{X: scale(x-left, width), Y: scale(y-top, height), Flags: mouseMove | mouseAbsolute | allScreens}
	if sent, _, _ := sendInput.Call(1, uintptr(unsafe.Pointer(&event)), unsafe.Sizeof(event)); sent != 1 {
		return errors.New("Windows blocked the mouse")
	}
	return nil
}
