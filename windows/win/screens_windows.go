package win

import (
	"cmp"
	"slices"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	enumMonitors = user32.NewProc("EnumDisplayMonitors")
	monitorInfo  = user32.NewProc("GetMonitorInfoW")

	monitorsMu    sync.Mutex
	monitorsFound []Screen
	// Go can only make a limited number of callbacks, so there is one for all.
	monitorFound = windows.NewCallback(func(monitor, _, _, _ uintptr) uintptr {
		info := struct {
			Size                     uint32
			Left, Top, Right, Bottom int32
			_                        [4]int32
			Flags                    uint32
			Name                     [32]uint16
		}{}
		info.Size = uint32(unsafe.Sizeof(info))
		if ok, _, _ := monitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok != 0 {
			monitorsFound = append(monitorsFound, Screen{Name: windows.UTF16ToString(info.Name[:]), X: int(info.Left), Y: int(info.Top),
				Width: int(info.Right - info.Left), Height: int(info.Bottom - info.Top), Main: info.Flags&1 != 0})
		}
		return 1
	})
)

// Screens lists the screens in use, the main one first.
func Screens() []Screen {
	monitorsMu.Lock()
	defer monitorsMu.Unlock()
	monitorsFound = nil
	enumMonitors.Call(0, 0, monitorFound, 0)
	all := slices.Clone(monitorsFound)
	slices.SortFunc(all, func(a, b Screen) int {
		if a.Main != b.Main {
			if a.Main {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return all
}
