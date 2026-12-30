// Package win holds the parts of Deskbuoy that talk to Windows itself: screen, video encoder, mouse.
// It calls Windows directly, so no C compiler is needed.
package win

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// object is any COM object: a pointer to a table of functions.
type object struct{ table *[64]uintptr }

// Result is a failed Windows call.
type Result struct {
	What string
	Code uint32
}

func (r *Result) Error() string { return fmt.Sprintf("%s failed (0x%08X)", r.What, r.Code) }

func check(what string, code uintptr) error {
	if int32(code) >= 0 {
		return nil
	}
	return &Result{what, uint32(code)}
}

// call runs one function of the object. The numbers come from the order in the Windows headers.
//
//go:uintptrescapes
func (o *object) call(index int, args ...uintptr) uintptr {
	all := append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)
	code, _, _ := syscall.SyscallN(o.table[index], all...)
	return code
}

func (o *object) release() {
	if o != nil {
		o.call(2)
	}
}

func (o *object) as(id *windows.GUID) (*object, error) {
	var found *object
	err := check("QueryInterface", o.call(0, uintptr(unsafe.Pointer(id)), uintptr(unsafe.Pointer(&found))))
	return found, err
}

func guid(text string) *windows.GUID {
	id, err := windows.GUIDFromString("{" + text + "}")
	if err != nil {
		panic(err)
	}
	return &id
}
