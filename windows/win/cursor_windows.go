package win

import (
	"unsafe"
)

var (
	cursorInfo = user32.NewProc("GetCursorInfo")
	iconInfo   = user32.NewProc("GetIconInfo")
	drawIcon   = user32.NewProc("DrawIconEx")
)

// Cursor is the mouse pointer. Windows leaves it out of screen pictures, so it is drawn in afterwards.
type Cursor struct {
	Handle uintptr // 0 if hidden
	X, Y   int
}

const cursorSize = 64

// CursorPainter remembers what the last pointer looks like.
type CursorPainter struct {
	handle       uintptr
	hotX, hotY   int
	black, white []byte // the pointer drawn on black and on white
}

func CurrentCursor() Cursor {
	info := struct {
		Size, Flags uint32
		Handle      uintptr
		X, Y        int32
	}{Size: 24}
	if ok, _, _ := cursorInfo.Call(uintptr(unsafe.Pointer(&info))); ok == 0 || info.Flags&1 == 0 {
		return Cursor{}
	}
	return Cursor{info.Handle, int(info.X), int(info.Y)}
}

func (c *CursorPainter) load(handle uintptr) {
	c.handle, c.black, c.white = handle, nil, nil
	var info struct {
		Icon        int32
		HotX, HotY  uint32
		Mask, Color uintptr
	}
	if ok, _, _ := iconInfo.Call(handle, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return
	}
	deleteObject.Call(info.Mask)
	if info.Color != 0 {
		deleteObject.Call(info.Color)
	}
	c.hotX, c.hotY = int(info.HotX), int(info.HotY)
	c.black, c.white = drawnOn(handle, 0), drawnOn(handle, 255)
}

func drawnOn(handle uintptr, background byte) []byte {
	dc, _, _ := createDC.Call(0)
	if dc == 0 {
		return nil
	}
	defer deleteDC.Call(dc)
	header := bitmapHeader{Size: 40, Width: cursorSize, Height: -cursorSize, Planes: 1, BitCount: 32}
	var pixels *byte
	bitmap, _, _ := createDIB.Call(dc, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&pixels)), 0, 0)
	if bitmap == 0 || pixels == nil {
		return nil
	}
	defer deleteObject.Call(bitmap)
	before, _, _ := selectObject.Call(dc, bitmap)
	defer selectObject.Call(dc, before)
	all := unsafe.Slice(pixels, cursorSize*cursorSize*4)
	for i := range all {
		all[i] = background
	}
	drawIcon.Call(dc, 0, 0, handle, 0, 0, 0, 0, 3)
	gdi32.NewProc("GdiFlush").Call()
	return append([]byte(nil), all...)
}

// Paint draws the pointer into the picture.
func (c *CursorPainter) Paint(p *Picture, at Cursor) {
	if at.Handle == 0 {
		return
	}
	if at.Handle != c.handle {
		c.load(at.Handle)
	}
	if c.black == nil || c.white == nil {
		return
	}
	left, top := at.X-c.hotX, at.Y-c.hotY
	for y := max(0, -top); y < cursorSize && top+y < p.Height; y++ {
		for x := max(0, -left); x < cursorSize && left+x < p.Width; x++ {
			i, j := (y*cursorSize+x)*4, (top+y)*p.Stride+(left+x)*4
			for k := range 3 {
				// The difference between both says how much of the background shines through.
				dark, light := int(c.black[i+k]), int(c.white[i+k])
				p.Pixels[j+k] = byte(max(0, min(255, dark+int(p.Pixels[j+k])*(light-dark)/255)))
			}
		}
	}
}
