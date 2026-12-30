package win

import (
	"errors"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	openClipboard  = user32.NewProc("OpenClipboard")
	closeClipboard = user32.NewProc("CloseClipboard")
	emptyClipboard = user32.NewProc("EmptyClipboard")
	getClipboard   = user32.NewProc("GetClipboardData")
	setClipboard   = user32.NewProc("SetClipboardData")
	globalAlloc    = kernel32.NewProc("GlobalAlloc")
	globalFree     = kernel32.NewProc("GlobalFree")
	globalLock     = kernel32.NewProc("GlobalLock")
	globalUnlock   = kernel32.NewProc("GlobalUnlock")
	globalSize     = kernel32.NewProc("GlobalSize")
)

const unicodeText = 13

// withClipboard waits a moment if another program is using the clipboard.
func withClipboard(body func() error) error {
	runtime.LockOSThread() // the clipboard belongs to the thread that opened it
	defer runtime.UnlockOSThread()
	for range 20 {
		if ok, _, _ := openClipboard.Call(0); ok != 0 {
			defer closeClipboard.Call()
			return body()
		}
		time.Sleep(25 * time.Millisecond)
	}
	return errors.New("another program is using the clipboard")
}

// ReadClipboard returns the text on the clipboard, or nothing if there is none.
func ReadClipboard() (text string, err error) {
	err = withClipboard(func() error {
		handle, _, _ := getClipboard.Call(unicodeText)
		if handle == 0 {
			return nil
		}
		size, _, _ := globalSize.Call(handle)
		var data *uint16
		*(*uintptr)(unsafe.Pointer(&data)), _, _ = globalLock.Call(handle)
		if data == nil {
			return errors.New("the clipboard could not be read")
		}
		defer globalUnlock.Call(handle)
		text = windows.UTF16ToString(unsafe.Slice(data, size/2))
		return nil
	})
	return
}

func WriteClipboard(text string) error {
	units, err := windows.UTF16FromString(text)
	if err != nil {
		return err
	}
	return withClipboard(func() error {
		emptyClipboard.Call()
		handle, _, _ := globalAlloc.Call(2, uintptr(len(units)*2))
		if handle == 0 {
			return errors.New("not enough memory")
		}
		var data *uint16
		*(*uintptr)(unsafe.Pointer(&data)), _, _ = globalLock.Call(handle)
		if data == nil {
			globalFree.Call(handle)
			return errors.New("not enough memory")
		}
		copy(unsafe.Slice(data, len(units)), units)
		globalUnlock.Call(handle)
		if ok, _, _ := setClipboard.Call(unicodeText, handle); ok == 0 {
			globalFree.Call(handle)
			return errors.New("Windows refused the text")
		}
		return nil // the memory now belongs to Windows
	})
}
