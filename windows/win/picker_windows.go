package win

import (
	"runtime"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	openFileName = windows.NewLazySystemDLL("comdlg32.dll").NewProc("GetOpenFileNameW")
	findWindow   = user32.NewProc("FindWindowW")
	setWindowPos = user32.NewProc("SetWindowPos")
	picking      atomic.Bool
	pickerTitle  atomic.Pointer[uint16]
)

type openFile struct {
	Size                    uint32
	Owner, Instance         uintptr
	Filter, CustomFilter    *uint16
	MaxCustom, FilterIndex  uint32
	File                    *uint16
	MaxFile                 uint32
	FileTitle               *uint16
	MaxFileTitle            uint32
	InitialFolder, Title    *uint16
	Flags                   uint32
	FileOffset, Extension   uint16
	DefaultExtension        *uint16
	Data, Hook              uintptr
	Template                *uint16
	Reserved                uintptr
	ReservedNumber, FlagsEx uint32
}

func pickerWindow() uintptr {
	title := pickerTitle.Load()
	if title == nil {
		return 0
	}
	dialog, _ := windows.UTF16PtrFromString("#32770")
	window, _, _ := findWindow.Call(uintptr(unsafe.Pointer(dialog)), uintptr(unsafe.Pointer(title)))
	return window
}

// PickFile shows the usual Windows window for choosing a file and waits for the answer. It returns "" if
// nothing was chosen, or if the window is already open.
func PickFile(title string) string {
	if !picking.CompareAndSwap(false, true) {
		return ""
	}
	defer picking.Store(false)
	runtime.LockOSThread() // never unlocked: the window may leave settings behind on this thread
	windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	text, _ := windows.UTF16PtrFromString(title)
	pickerTitle.Store(text)
	defer pickerTitle.Store(nil)
	go func() {
		// Deskbuoy works in the background, so its window could open behind the others.
		for range 100 {
			time.Sleep(50 * time.Millisecond)
			if window := pickerWindow(); window != 0 {
				const topmost, keepSizeAndPlace = ^uintptr(0), 3
				setWindowPos.Call(window, topmost, 0, 0, 0, 0, keepSizeAndPlace)
				setForeground.Call(window)
				return
			}
		}
	}()
	path := make([]uint16, 32<<10)
	var start *uint16 // Windows shows the last used folder if this is missing
	if documents, err := windows.KnownFolderPath(windows.FOLDERID_Documents, 0); err == nil {
		start, _ = windows.UTF16PtrFromString(documents)
	}
	all, _ := windows.UTF16FromString("All files")
	filter := append(append(all, '*', '.', '*', 0), 0)
	const mustExist, keepFolder, hideReadOnly, explorer = 0x1000 | 0x800, 0x8, 0x4, 0x80000
	o := openFile{Filter: &filter[0], File: &path[0], MaxFile: uint32(len(path)), Title: text, InitialFolder: start, Flags: mustExist | keepFolder | hideReadOnly | explorer}
	o.Size = uint32(unsafe.Sizeof(o))
	if ok, _, _ := openFileName.Call(uintptr(unsafe.Pointer(&o))); ok == 0 {
		return ""
	}
	return windows.UTF16ToString(path)
}

// ClosePicker cancels the window, for when the viewer is gone.
func ClosePicker() {
	if window := pickerWindow(); window != 0 {
		const command, cancel = 0x0111, 2
		postMessage.Call(window, command, cancel, 0)
	}
}
