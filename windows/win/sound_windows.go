package win

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	createInstance = windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")

	deviceList    = guid("BCDE0395-E52F-467C-8E3D-C4579291692E")
	idDeviceList  = guid("A95664D2-9614-4F35-A746-DE8DB63617E6")
	idAudioClient = guid("1CB9AD4C-DBFA-4C32-B178-C2F568A703B2")
	idCapture     = guid("C8ADBD64-E71E-48A0-A4DE-185C395CD317")
)

// Loopback records what the PC plays, as stereo with 48000 samples a second.
type Loopback struct {
	devices, client, capture *object
	device                   string
	waiting                  []float32
	started                  time.Time
	given                    time.Duration // how much sound was handed over since then
	checked                  time.Time
}

type waveFormat struct {
	Kind, Channels    uint16
	Rate, BytesPerSec uint32
	Block, Bits, Size uint16
}

const (
	loopback     = 0x00020000
	convert      = 0x80000000 | 0x08000000
	silentPacket = 2
	frame20ms    = 960
)

func NewLoopback() (*Loopback, error) {
	windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED)
	l := &Loopback{}
	const everywhere = 23
	code, _, _ := createInstance.Call(uintptr(unsafe.Pointer(deviceList)), 0, everywhere, uintptr(unsafe.Pointer(idDeviceList)), uintptr(unsafe.Pointer(&l.devices)))
	err := check("CoCreateInstance", code)
	if err == nil {
		err = l.open()
	}
	if err != nil {
		l.Close()
		return nil, err
	}
	l.started = time.Now()
	return l, nil
}

func (l *Loopback) speaker() (*object, string, error) {
	var device *object
	if err := check("finding the speakers", l.devices.call(4, 0, 0, uintptr(unsafe.Pointer(&device)))); err != nil {
		return nil, "", err
	}
	var id *uint16
	if err := check("GetId", device.call(5, uintptr(unsafe.Pointer(&id)))); err != nil {
		device.release()
		return nil, "", err
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(id))
	return device, windows.UTF16PtrToString(id), nil
}

func (l *Loopback) open() error {
	l.shut()
	device, id, err := l.speaker()
	if err != nil {
		return err
	}
	defer device.release()
	if err := check("Activate", device.call(3, uintptr(unsafe.Pointer(idAudioClient)), 23, 0, uintptr(unsafe.Pointer(&l.client)))); err != nil {
		return err
	}
	const float = 3
	format := waveFormat{float, 2, 48000, 48000 * 8, 8, 32, 0}
	const buffer = 2_000_000 // 200 ms, in steps of 100 nanoseconds
	if err := check("Initialize", l.client.call(3, 0, loopback|convert, buffer, 0, uintptr(unsafe.Pointer(&format)), 0)); err != nil {
		return err
	}
	if err := check("GetService", l.client.call(14, uintptr(unsafe.Pointer(idCapture)), uintptr(unsafe.Pointer(&l.capture)))); err != nil {
		return err
	}
	l.device = id
	return check("Start", l.client.call(10))
}

func (l *Loopback) shut() {
	if l.client != nil {
		l.client.call(11)
	}
	l.capture.release()
	l.client.release()
	l.capture, l.client = nil, nil
}

// read takes everything that is ready.
func (l *Loopback) read() error {
	for {
		var ready uint32
		if err := check("GetNextPacketSize", l.capture.call(5, uintptr(unsafe.Pointer(&ready)))); err != nil {
			return err
		}
		if ready == 0 {
			return nil
		}
		var data *float32
		var count, flags uint32
		if err := check("GetBuffer", l.capture.call(3, uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&flags)), 0, 0)); err != nil {
			return err
		}
		if flags&silentPacket != 0 || data == nil {
			l.waiting = append(l.waiting, make([]float32, count*2)...)
		} else {
			l.waiting = append(l.waiting, unsafe.Slice(data, count*2)...)
		}
		l.capture.call(4, uintptr(count))
	}
}

// Next fills in the next 20 milliseconds. Windows sends nothing while nothing plays, so silence is added.
func (l *Loopback) Next(out []float32) error {
	for {
		if time.Since(l.checked) > 2*time.Second {
			l.checked = time.Now()
			// Follow the user to other speakers or headphones.
			if device, id, err := l.speaker(); err == nil {
				device.release()
				if id != l.device || l.capture == nil {
					l.open()
				}
			}
		}
		if l.capture != nil {
			if err := l.read(); err != nil {
				l.shut() // unplugged; the check above looks for the next one
			}
		}
		if len(l.waiting) >= frame20ms*2 {
			copy(out, l.waiting[:frame20ms*2])
			// After a pause of this program, skip what is too old to be useful.
			if len(l.waiting) > 10*frame20ms*2 {
				l.waiting = l.waiting[len(l.waiting)-2*frame20ms*2:]
			}
			l.waiting = append(l.waiting[:0], l.waiting[frame20ms*2:]...)
			break
		}
		if time.Since(l.started)-l.given > 80*time.Millisecond {
			clear(out)
			copy(out, l.waiting)
			l.waiting = l.waiting[:0]
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	l.given += 20 * time.Millisecond
	if behind := time.Since(l.started) - l.given; behind > 500*time.Millisecond || behind < -500*time.Millisecond {
		l.started, l.given = time.Now(), 0
	}
	return nil
}

func (l *Loopback) Close() {
	l.shut()
	l.devices.release()
	l.devices = nil
	windows.CoUninitialize()
}
