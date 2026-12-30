package win

import (
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	keyboardLayout  = user32.NewProc("GetKeyboardLayout")
	foreground      = user32.NewProc("GetForegroundWindow")
	windowThread    = user32.NewProc("GetWindowThreadProcessId")
	keyForCharacter = user32.NewProc("VkKeyScanExW")
	scanCode        = user32.NewProc("MapVirtualKeyW")
	doubleClickTime = user32.NewProc("GetDoubleClickTime")
)

const (
	keyBack, keyTab, keyReturn, keyShift, keyCtrl, keyAlt, keyEsc = 0x08, 0x09, 0x0D, 0x10, 0x11, 0x12, 0x1B
	keyPageUp, keyPageDown, keyEnd, keyHome                       = 0x21, 0x22, 0x23, 0x24
	keyLeft, keyUp, keyRight, keyDown, keyDelete, keyWin          = 0x25, 0x26, 0x27, 0x28, 0x2E, 0x5B

	keyExtended = 1
	keyUpEvent  = 2
	keyUnicode  = 4
)

var named = map[string]uint16{"return": keyReturn, "tab": keyTab, "delete": keyBack, "esc": keyEsc, "left": keyLeft,
	"right": keyRight, "up": keyUp, "down": keyDown, "home": keyHome, "end": keyEnd, "pageup": keyPageUp,
	"pagedown": keyPageDown, "forwarddelete": keyDelete}

type keyInput struct {
	Kind      uint32
	_         uint32
	Key, Scan uint16
	Flags     uint32
	Time      uint32
	_         uint32
	Extra     uintptr
	_         uint64
}

func press(key uint16, down bool) {
	scan, _, _ := scanCode.Call(uintptr(key), 0)
	event := keyInput{Kind: 1, Key: key, Scan: uint16(scan)}
	if key >= keyPageUp && key <= keyDown || key == keyDelete || key == keyWin {
		event.Flags = keyExtended
	}
	if !down {
		event.Flags |= keyUpEvent
	}
	sendInput.Call(1, uintptr(unsafe.Pointer(&event)), unsafe.Sizeof(event))
}

// Hold presses or lets go of the keys that change what other keys and clicks do.
func Hold(ctrl, shift, alt, win, down bool) {
	for _, one := range []struct {
		wanted bool
		key    uint16
	}{{ctrl, keyCtrl}, {shift, keyShift}, {alt, keyAlt}, {win, keyWin}} {
		if one.wanted {
			press(one.key, down)
		}
	}
}

// Key presses a key by its name.
func Key(name string) {
	if key := named[name]; key != 0 {
		press(key, true)
		press(key, false)
	}
}

// Type enters a character as plain text. That does not depend on the keyboard layout or Caps Lock.
func Type(r rune) {
	units := utf16.AppendRune(nil, r)
	events := make([]keyInput, 0, 4)
	for _, flags := range []uint32{keyUnicode, keyUnicode | keyUpEvent} {
		for _, unit := range units {
			events = append(events, keyInput{Kind: 1, Scan: unit, Flags: flags})
		}
	}
	sendInput.Call(uintptr(len(events)), uintptr(unsafe.Pointer(&events[0])), unsafe.Sizeof(events[0]))
}

// Shortcut presses the key that has this character on the keyboard, for use with held keys.
func Shortcut(r rune) {
	if r > 0xFFFF {
		return
	}
	window, _, _ := foreground.Call()
	thread, _, _ := windowThread.Call(window, 0)
	layout, _, _ := keyboardLayout.Call(thread)
	found, _, _ := keyForCharacter.Call(uintptr(r), layout)
	if int16(found) == -1 {
		return
	}
	needsShift := found&0x100 != 0
	Hold(false, needsShift, false, false, true)
	press(uint16(found&0xFF), true)
	press(uint16(found&0xFF), false)
	Hold(false, needsShift, false, false, false)
}

const (
	leftDown, leftUp, rightDown, rightUp = 0x02, 0x04, 0x08, 0x10
	wheelUpDown, wheelAcross             = 0x0800, 0x1000
)

// Button presses or lets go of a mouse button where the pointer is.
func Button(right, down bool) {
	flags := uint32(leftUp)
	switch {
	case right && down:
		flags = rightDown
	case right:
		flags = rightUp
	case down:
		flags = leftDown
	}
	event := mouseInput{Flags: flags}
	sendInput.Call(1, uintptr(unsafe.Pointer(&event)), unsafe.Sizeof(event))
}

// Wheel turns the mouse wheel. 120 is one notch; positive is up or right.
func Wheel(across, up int) {
	for _, one := range []struct {
		amount int
		flags  uint32
	}{{up, wheelUpDown}, {across, wheelAcross}} {
		if one.amount != 0 {
			event := mouseInput{Data: uint32(int32(one.amount)), Flags: one.flags}
			sendInput.Call(1, uintptr(unsafe.Pointer(&event)), unsafe.Sizeof(event))
		}
	}
}

// DoubleClickTime is how quickly two clicks must follow each other to count as a double click.
func DoubleClickTime() time.Duration {
	ms, _, _ := doubleClickTime.Call()
	return time.Duration(ms) * time.Millisecond
}
