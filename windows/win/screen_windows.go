package win

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32 = windows.NewLazySystemDLL("user32.dll")
	gdi32  = windows.NewLazySystemDLL("gdi32.dll")

	setDPIContext   = user32.NewProc("SetProcessDpiAwarenessContext")
	systemMetrics   = user32.NewProc("GetSystemMetrics")
	getDC           = user32.NewProc("GetDC")
	releaseDC       = user32.NewProc("ReleaseDC")
	dpiForSystem    = user32.NewProc("GetDpiForSystem")
	createDC        = gdi32.NewProc("CreateCompatibleDC")
	deleteDC        = gdi32.NewProc("DeleteDC")
	createDIB       = gdi32.NewProc("CreateDIBSection")
	selectObject    = gdi32.NewProc("SelectObject")
	deleteObject    = gdi32.NewProc("DeleteObject")
	bitBlt          = gdi32.NewProc("BitBlt")
	errAccess       = errors.New("Windows did not give access to the screen")
	errNoScreenSeen = errors.New("no screen found")
)

const (
	copyPixels    = 0x00CC0020
	layeredAsWell = 0x40000000
)

// UseRealPixels makes sizes and positions true pixels, also when Windows enlarges everything. Call it first.
func UseRealPixels() bool {
	const perMonitorV2 = ^uintptr(3) // -4
	if setDPIContext.Find() != nil {
		return false
	}
	ok, _, _ := setDPIContext.Call(perMonitorV2)
	return ok != 0
}

// Scaling is the enlargement of the main screen in percent.
func Scaling() int {
	if dpiForSystem.Find() != nil {
		return 100
	}
	dpi, _, _ := dpiForSystem.Call()
	return int(dpi) * 100 / 96
}

func metric(index int) int {
	value, _, _ := systemMetrics.Call(uintptr(index))
	return int(int32(value))
}

// MainScreen returns the size of the main screen. Its top left corner is always 0, 0.
func MainScreen() (width, height int) { return metric(0), metric(1) }

// ScreenCount returns how many screens are in use.
func ScreenCount() int { return metric(80) }

// GDICapture takes pictures the old way. It works almost everywhere but costs more.
type GDICapture struct {
	x, y                           int
	screen, memory, bitmap, before uintptr
	picture                        Picture
}

type bitmapHeader struct {
	Size                   uint32
	Width, Height          int32
	Planes, BitCount       uint16
	Compression, ImageSize uint32
	XPerMeter, YPerMeter   int32
	Used, Important        uint32
	_                      uint32
}

func NewGDICapture(screen Screen) (*GDICapture, error) {
	width, height := screen.Width, screen.Height
	if width <= 0 || height <= 0 {
		return nil, errNoScreenSeen
	}
	c := &GDICapture{x: screen.X, y: screen.Y}
	c.screen, _, _ = getDC.Call(0)
	c.memory, _, _ = createDC.Call(c.screen)
	// A negative height puts the top line first.
	header := bitmapHeader{Size: 40, Width: int32(width), Height: int32(-height), Planes: 1, BitCount: 32}
	var pixels *byte
	c.bitmap, _, _ = createDIB.Call(c.screen, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&pixels)), 0, 0)
	if c.screen == 0 || c.memory == 0 || c.bitmap == 0 || pixels == nil {
		c.Close()
		return nil, errAccess
	}
	c.before, _, _ = selectObject.Call(c.memory, c.bitmap)
	c.picture = Picture{width, height, width * 4, unsafe.Slice(pixels, width*height*4)}
	return c, nil
}

// Next takes a picture. It is valid until the following call.
func (c *GDICapture) Next() (*Picture, error) {
	ok, _, _ := bitBlt.Call(c.memory, 0, 0, uintptr(c.picture.Width), uintptr(c.picture.Height), c.screen, uintptr(c.x), uintptr(c.y), copyPixels|layeredAsWell)
	if ok == 0 {
		return nil, errAccess
	}
	return &c.picture, nil
}

func (c *GDICapture) Close() {
	if c.before != 0 {
		selectObject.Call(c.memory, c.before)
	}
	if c.bitmap != 0 {
		deleteObject.Call(c.bitmap)
	}
	if c.memory != 0 {
		deleteDC.Call(c.memory)
	}
	if c.screen != 0 {
		releaseDC.Call(0, c.screen)
	}
	*c = GDICapture{}
}
