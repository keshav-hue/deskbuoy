package win

import (
	"encoding/binary"
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	mfplat         = windows.NewLazySystemDLL("mfplat.dll")
	mfStartup      = mfplat.NewProc("MFStartup")
	mfShutdown     = mfplat.NewProc("MFShutdown")
	mfEnum         = mfplat.NewProc("MFTEnumEx")
	mfMediaType    = mfplat.NewProc("MFCreateMediaType")
	mfSample       = mfplat.NewProc("MFCreateSample")
	mfMemoryBuffer = mfplat.NewProc("MFCreateMemoryBuffer")

	videoEncoders = guid("F79EAC7D-E545-4387-BDEE-D647D7BDE42A")
	idTransform   = guid("BF94C121-5B05-4E6F-8000-BA598961414D")
	idCodecAPI    = guid("901DB4C7-31CE-41A2-85DC-8FA0BF41B8DA")
	friendlyName  = guid("314FFBAE-5B41-4C95-9C19-4E7D586FACE3")

	majorType   = guid("48EBA18E-F8C9-4687-BF11-0A74C9F96A8F")
	subType     = guid("F7E34C9A-42E8-4714-B74B-CB29D72C35E5")
	avgBitrate  = guid("20332624-FB0D-4D9E-BD0D-CBF6786C102E")
	interlace   = guid("E2724BB8-E676-4806-B4B2-A8D6EFB44CCD")
	frameSize   = guid("1652C33D-D6B2-4012-B834-72030849A37D")
	frameRate   = guid("C459A2E8-3D2C-4E44-B132-FEE5156C7BB0")
	pixelAspect = guid("C6376A1E-8D0A-4027-BE45-6D9A0AD39BB6")
	profile     = guid("AD76A80B-2D5C-4E0B-B375-64E520137036")
	video       = guid("73646976-0000-0010-8000-00AA00389B71")
	h264        = guid("34363248-0000-0010-8000-00AA00389B71")
	nv12        = guid("3231564E-0000-0010-8000-00AA00389B71")

	lowLatency  = guid("9C27891A-ED7A-40E1-88E8-B22727A024EE")
	rateControl = guid("1C0608E9-370C-4710-8A58-CB6181C42423")
	meanBitrate = guid("F7222374-2144-4815-B550-A37F8E12EE52")
	groupSize   = guid("95F31B26-95A4-41AA-9303-246A7FC6EEF1")
	matrix      = guid("3E23D450-2C75-4D25-A00E-B91670D12327")
	primaries   = guid("DBFBE4D7-0740-4EE0-8192-850AB0E21935")
	transfer    = guid("5FB0FCE9-BE5C-4935-A811-EC838F8EED93")
	lightRange  = guid("C21B8EE5-B956-4071-8DAF-325EDF5CAB11")
	forceKey    = guid("398C1B98-8353-475A-9EF2-8F265D260345")
)

const (
	mfVersion       = 0x00020070
	syncEncoders    = 1
	hardwareOnes    = 4
	sortAndFilter   = 0x40
	needMoreInput   = 0xC00D6D72
	providesSamples = 0x100
	baseline        = 66
)

type typeInfo struct{ Major, Sub windows.GUID }

// variant is a Windows VARIANT that holds a number or a yes/no value.
type variant struct {
	kind uint16
	_    [3]uint16
	num  uint64
	_    uint64
}

func number(n uint32) *variant { return &variant{kind: 19, num: uint64(n)} }
func yes() *variant            { return &variant{kind: 11, num: 0xFFFF} }

// StartMedia prepares the video encoders. The calling goroutine must stay on its thread.
func StartMedia() error {
	if err := mfStartup.Find(); err != nil {
		return errors.New("this Windows has no media features (Windows N needs the Media Feature Pack)")
	}
	windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED)
	code, _, _ := mfStartup.Call(mfVersion, 0)
	return check("MFStartup", code)
}

// StopMedia must follow every StartMedia that worked, on the same thread.
func StopMedia() {
	mfShutdown.Call()
	windows.CoUninitialize()
}

func findEncoders(flags uintptr) ([]*object, error) {
	out := typeInfo{*video, *h264}
	var list **object
	var count uint32
	category := *videoEncoders
	code, _, _ := mfEnum.Call(uintptr(unsafe.Pointer(&category)), flags, 0, uintptr(unsafe.Pointer(&out)),
		uintptr(unsafe.Pointer(&list)), uintptr(unsafe.Pointer(&count)))
	if err := check("MFTEnumEx", code); err != nil {
		return nil, err
	}
	if list == nil {
		return nil, nil
	}
	found := append([]*object(nil), unsafe.Slice(list, count)...)
	windows.CoTaskMemFree(unsafe.Pointer(list))
	return found, nil
}

func nameOf(o *object) string {
	var text [128]uint16
	var length uint32
	if check("", o.call(12, uintptr(unsafe.Pointer(friendlyName)), uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)), uintptr(unsafe.Pointer(&length)))) != nil {
		return "unnamed"
	}
	return windows.UTF16ToString(text[:])
}

// HardwareEncoders lists the H.264 encoders of the graphics cards.
func HardwareEncoders() ([]string, error) {
	found, err := findEncoders(hardwareOnes | sortAndFilter)
	var names []string
	for _, o := range found {
		names = append(names, nameOf(o))
		o.release()
	}
	return names, err
}

// Encoder turns pictures into H.264 with the encoder that is part of Windows.
type Encoder struct {
	Name             string
	transform, codec *object
	width, height    int
	outputSize       uint32
	ownSamples       bool
	yuv              []byte
	// Refused lists settings this encoder did not accept.
	Refused []string
}

func NewEncoder(width, height, bitrate int) (*Encoder, error) {
	found, err := findEncoders(syncEncoders | sortAndFilter)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, errors.New("Windows has no H.264 encoder")
	}
	e := &Encoder{Name: nameOf(found[0]), width: width &^ 1, height: height &^ 1}
	err = check("ActivateObject", found[0].call(33, uintptr(unsafe.Pointer(idTransform)), uintptr(unsafe.Pointer(&e.transform))))
	for _, o := range found {
		o.release()
	}
	if err == nil {
		err = e.configure(bitrate)
	}
	if err != nil {
		e.Close()
		return nil, err
	}
	e.yuv = make([]byte, e.width*e.height*3/2)
	return e, nil
}

func (e *Encoder) set(name string, key *windows.GUID, value *variant) {
	if check("", e.codec.call(9, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(value)))) != nil {
		e.Refused = append(e.Refused, name)
	}
}

func (e *Encoder) configure(bitrate int) error {
	var err error
	if e.codec, err = e.transform.as(idCodecAPI); err != nil {
		return err
	}
	e.set("low delay", lowLatency, yes())
	e.set("steady rate", rateControl, number(0))
	e.set("bitrate", meanBitrate, number(uint32(bitrate)))
	e.set("rare full pictures", groupSize, number(3000))

	// The encoder wants to know the output first.
	if err := e.setType(16, "SetOutputType", h264, uint32(bitrate)); err != nil {
		return err
	}
	if err := e.setType(15, "SetInputType", nv12, 0); err != nil {
		return err
	}
	var info struct{ Flags, Size, Alignment uint32 }
	if err := check("GetOutputStreamInfo", e.transform.call(7, 0, uintptr(unsafe.Pointer(&info)))); err != nil {
		return err
	}
	e.ownSamples = info.Flags&providesSamples != 0
	e.outputSize = max(info.Size, uint32(e.width*e.height))
	for _, message := range []uintptr{0x10000000, 0x10000003} { // begin, start of stream
		if err := check("ProcessMessage", e.transform.call(23, message, 0)); err != nil {
			return err
		}
	}
	return nil
}

func (e *Encoder) setType(index int, what string, sub *windows.GUID, bitrate uint32) error {
	var t *object
	code, _, _ := mfMediaType.Call(uintptr(unsafe.Pointer(&t)))
	if err := check("MFCreateMediaType", code); err != nil {
		return err
	}
	defer t.release()
	id := func(key, value *windows.GUID) {
		t.call(24, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(value)))
	}
	small := func(key *windows.GUID, value uint32) { t.call(21, uintptr(unsafe.Pointer(key)), uintptr(value)) }
	pair := func(key *windows.GUID, a, b int) {
		t.call(22, uintptr(unsafe.Pointer(key)), uintptr(uint64(a)<<32|uint64(b)))
	}
	id(majorType, video)
	id(subType, sub)
	small(interlace, 2) // whole pictures
	pair(frameSize, e.width, e.height)
	pair(frameRate, 30, 1)
	pair(pixelAspect, 1, 1)
	// The colors of ToNV12: BT.709 with 16 as black and 235 as white.
	small(matrix, 1)
	small(primaries, 2)
	small(transfer, 5)
	small(lightRange, 2)
	if bitrate > 0 {
		small(avgBitrate, bitrate)
		small(profile, baseline)
	}
	return check(what, e.transform.call(index, 0, uintptr(unsafe.Pointer(t)), 0))
}

// SetBitrate changes how much data the following pictures may use, in bits per second.
func (e *Encoder) SetBitrate(bits int) { e.set("new bitrate", meanBitrate, number(uint32(bits))) }

func newSample(size uint32) (sample, buffer *object, err error) {
	code, _, _ := mfSample.Call(uintptr(unsafe.Pointer(&sample)))
	if err = check("MFCreateSample", code); err != nil {
		return
	}
	code, _, _ = mfMemoryBuffer.Call(uintptr(size), uintptr(unsafe.Pointer(&buffer)))
	if err = check("MFCreateMemoryBuffer", code); err == nil {
		err = check("AddBuffer", sample.call(42, uintptr(unsafe.Pointer(buffer))))
	}
	if err != nil {
		buffer.release()
		sample.release()
	}
	return
}

// Encode returns the H.264 data that is ready, or nothing if the encoder wants more pictures first.
// The time is in microseconds.
func (e *Encoder) Encode(p *Picture, time int64, key bool) ([]byte, error) {
	if p.Width < e.width || p.Height < e.height {
		return nil, errors.New("the picture has the wrong size")
	}
	if key {
		e.codec.call(9, uintptr(unsafe.Pointer(forceKey)), uintptr(unsafe.Pointer(number(1))))
	}
	ToNV12(p, e.width, e.height, e.yuv)
	sample, buffer, err := newSample(uint32(len(e.yuv)))
	if err != nil {
		return nil, err
	}
	defer sample.release()
	defer buffer.release()
	var data *byte
	if err := check("Lock", buffer.call(3, uintptr(unsafe.Pointer(&data)), 0, 0)); err != nil {
		return nil, err
	}
	copy(unsafe.Slice(data, len(e.yuv)), e.yuv)
	buffer.call(4)
	buffer.call(6, uintptr(len(e.yuv)))
	sample.call(36, uintptr(time*10)) // Windows counts in steps of 100 nanoseconds
	sample.call(38, 333_333)
	if err := check("ProcessInput", e.transform.call(24, 0, uintptr(unsafe.Pointer(sample)), 0)); err != nil {
		return nil, err
	}
	var all []byte
	for {
		part, err := e.output()
		if err != nil || part == nil {
			return all, err
		}
		all = append(all, part...)
	}
}

func (e *Encoder) output() ([]byte, error) {
	type outputBuffer struct {
		Stream uint32
		Sample *object
		Status uint32
		Events *object
	}
	var out outputBuffer
	if !e.ownSamples {
		sample, buffer, err := newSample(e.outputSize)
		if err != nil {
			return nil, err
		}
		buffer.release() // the sample keeps it
		out.Sample = sample
	}
	var status uint32
	code := e.transform.call(25, 0, 1, uintptr(unsafe.Pointer(&out)), uintptr(unsafe.Pointer(&status)))
	defer out.Sample.release()
	defer out.Events.release()
	if uint32(code) == needMoreInput {
		return nil, nil
	}
	if err := check("ProcessOutput", code); err != nil {
		return nil, err
	}
	var buffer *object
	if err := check("ConvertToContiguousBuffer", out.Sample.call(41, uintptr(unsafe.Pointer(&buffer)))); err != nil {
		return nil, err
	}
	defer buffer.release()
	var data *byte
	var length uint32
	if err := check("Lock", buffer.call(3, uintptr(unsafe.Pointer(&data)), 0, uintptr(unsafe.Pointer(&length)))); err != nil {
		return nil, err
	}
	defer buffer.call(4)
	return append([]byte{}, unsafe.Slice(data, length)...), nil
}

func (e *Encoder) Close() {
	e.codec.release()
	e.transform.release()
	e.codec, e.transform = nil, nil
}

// Parts returns the kinds of the H.264 parts (5 full picture, 7 and 8 setup) and the profile, for checks.
func Parts(data []byte) (kinds []int, profile string) {
	for i := 0; i+4 < len(data); i++ {
		if data[i] == 0 && data[i+1] == 0 && data[i+2] == 1 {
			kind := int(data[i+3] & 31)
			kinds = append(kinds, kind)
			if kind == 7 && i+7 <= len(data) {
				profile = hex(binary.BigEndian.Uint32(append([]byte{0}, data[i+4:i+7]...)))
			}
			i += 3
		}
	}
	return
}

func hex(n uint32) string {
	const digits = "0123456789abcdef"
	var out [6]byte
	for i := range out {
		out[i] = digits[n>>(20-4*i)&15]
	}
	return string(out[:])
}
