package win

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	createFactory = windows.NewLazySystemDLL("dxgi.dll").NewProc("CreateDXGIFactory1")
	createDevice  = windows.NewLazySystemDLL("d3d11.dll").NewProc("D3D11CreateDevice")

	idFactory   = guid("770AAE78-F26F-4DBA-A829-253C83D1B387")
	idOutput1   = guid("00CDDEA8-939B-4B83-A340-A685226666CC")
	idTexture2D = guid("6F15AAF2-D208-4E89-9AB4-489535D34F9C")
)

// ErrNoChange means that the screen still looks the same.
var ErrNoChange = errors.New("the screen did not change")

const (
	waitTimeout  = 0x887A0027
	formatBGRA   = 87
	usageStaging = 3
	cpuRead      = 0x20000
)

// Duplication is the fast way to take screen pictures: the graphics card hands over what it shows.
type Duplication struct {
	device, context, output, staging *object
	width, height                    int
	pixels                           []byte
}

type frameInfo struct {
	Presented, MouseUpdated    int64
	Frames, Coalesced, Masked  uint32
	PointerX, PointerY         int32
	PointerVisible             int32
	MetadataSize, PointerShape uint32
}

type textureDesc struct {
	Width, Height, Mips, Array, Format, Samples, Quality, Usage, Bind, CPU, Misc uint32
}

type mapped struct {
	Data       *byte
	Row, Depth uint32
}

type outputDesc struct {
	Name                     [32]uint16
	Left, Top, Right, Bottom int32
	Attached, Rotation       int32
	Monitor                  uintptr
}

// NewDuplication opens the main screen.
func NewDuplication() (*Duplication, error) {
	if err := createDevice.Find(); err != nil {
		return nil, err
	}
	var factory *object
	code, _, _ := createFactory.Call(uintptr(unsafe.Pointer(idFactory)), uintptr(unsafe.Pointer(&factory)))
	if err := check("CreateDXGIFactory1", code); err != nil {
		return nil, err
	}
	defer factory.release()
	var last error = errNoScreenSeen
	// Laptops with two graphics cards show the screen through only one of them.
	for i := 0; i < 8; i++ {
		var adapter *object
		if check("", factory.call(7, uintptr(i), uintptr(unsafe.Pointer(&adapter)))) != nil {
			break
		}
		for j := 0; j < 8; j++ {
			var output *object
			if check("", adapter.call(7, uintptr(j), uintptr(unsafe.Pointer(&output)))) != nil {
				break
			}
			var desc outputDesc
			output.call(7, uintptr(unsafe.Pointer(&desc)))
			// The main screen is the one that starts at 0, 0.
			if desc.Attached == 0 || desc.Left != 0 || desc.Top != 0 {
				output.release()
				continue
			}
			d, err := duplicate(adapter, output)
			output.release()
			if err == nil {
				adapter.release()
				return d, nil
			}
			last = err
		}
		adapter.release()
	}
	return nil, last
}

func duplicate(adapter, output *object) (*Duplication, error) {
	d := &Duplication{}
	code, _, _ := createDevice.Call(uintptr(unsafe.Pointer(adapter)), 0, 0, 0x20, 0, 0, 7,
		uintptr(unsafe.Pointer(&d.device)), 0, uintptr(unsafe.Pointer(&d.context)))
	if err := check("D3D11CreateDevice", code); err != nil {
		return nil, err
	}
	output1, err := output.as(idOutput1)
	if err == nil {
		err = check("DuplicateOutput", output1.call(22, uintptr(unsafe.Pointer(d.device)), uintptr(unsafe.Pointer(&d.output))))
		output1.release()
	}
	if err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

// Next waits for a changed picture. It is valid until the following call.
func (d *Duplication) Next(milliseconds int) (*Picture, error) {
	var info frameInfo
	var resource *object
	code := d.output.call(8, uintptr(milliseconds), uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&resource)))
	if uint32(code) == waitTimeout {
		return nil, ErrNoChange
	}
	if err := check("AcquireNextFrame", code); err != nil {
		return nil, err
	}
	defer d.output.call(14)
	defer resource.release()
	if info.Presented == 0 {
		return nil, ErrNoChange // only the mouse moved
	}
	texture, err := resource.as(idTexture2D)
	if err != nil {
		return nil, err
	}
	defer texture.release()
	if d.staging == nil {
		var desc textureDesc
		texture.call(10, uintptr(unsafe.Pointer(&desc)))
		if desc.Format != formatBGRA {
			return nil, errors.New("the screen uses an unusual color format")
		}
		d.width, d.height = int(desc.Width), int(desc.Height)
		desc.Mips, desc.Array, desc.Samples, desc.Quality = 1, 1, 1, 0
		desc.Usage, desc.Bind, desc.CPU, desc.Misc = usageStaging, 0, cpuRead, 0
		if err := check("CreateTexture2D", d.device.call(5, uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&d.staging)))); err != nil {
			return nil, err
		}
		d.pixels = make([]byte, d.width*d.height*4)
	}
	d.context.call(47, uintptr(unsafe.Pointer(d.staging)), uintptr(unsafe.Pointer(texture)))
	var m mapped
	if err := check("Map", d.context.call(14, uintptr(unsafe.Pointer(d.staging)), 0, 1, 0, uintptr(unsafe.Pointer(&m)))); err != nil {
		return nil, err
	}
	source := unsafe.Slice(m.Data, int(m.Row)*(d.height-1)+d.width*4)
	for y := 0; y < d.height; y++ {
		copy(d.pixels[y*d.width*4:(y+1)*d.width*4], source[y*int(m.Row):])
	}
	d.context.call(15, uintptr(unsafe.Pointer(d.staging)), 0)
	return &Picture{d.width, d.height, d.width * 4, d.pixels}, nil
}

func (d *Duplication) Close() {
	for _, o := range []*object{d.staging, d.output, d.context, d.device} {
		o.release()
	}
	*d = Duplication{}
}
