package main

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"os"
	"sync"
	"time"

	"deskbuoy/windows/win"
)

// For the automatic checks (DESKBUOY_FAKE=1), so they never need the real screen, mouse or keyboard.

func fakeScreens() []win.Screen {
	return []win.Screen{{Name: "1", Width: 1680, Height: 1050, Main: true}, {Name: "2", X: 1680, Y: -200, Width: 1000, Height: 2000}}
}

type fakeClipboard struct {
	mu   sync.Mutex
	text string
}

func (c *fakeClipboard) read() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.text, nil
}

func (c *fakeClipboard) write(text string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.text = text
	return nil
}

type fakePicker struct{}

func (fakePicker) pick() string { return os.Getenv("DESKBUOY_FAKE_PICK") }
func (fakePicker) close()       {}

// fakeSound is a 440 Hz tone, so the checks can recognise it.
type fakeSound struct {
	started time.Time
	at      int
}

func (f *fakeSound) close() {}
func (f *fakeSound) next(frame []float32) error {
	if f.at == 0 {
		f.started = time.Now()
	}
	for i := 0; i < len(frame); i += 2 {
		value := float32(math.Sin(float64(f.at)*2*math.Pi*440/soundRate)) * 0.3
		frame[i], frame[i+1] = value, value
		f.at++
	}
	time.Sleep(time.Until(f.started.Add(time.Duration(f.at) * time.Second / soundRate)))
	return nil
}

// fakeSource is a made-up screen. A block moves for 2 seconds, then everything stays still for 3.
type fakeSource struct {
	displays *displays
	started  time.Time
	tick     int
	base     *win.Picture
}

func (f *fakeSource) close() { *f = fakeSource{displays: f.displays} }

func (f *fakeSource) next(longest int, wait time.Duration) (*win.Picture, string) {
	screen, _, _ := f.displays.current()
	width, height := win.Fit(screen.Width, screen.Height, longest)
	if f.base == nil {
		f.started, f.tick = time.Now(), -1
		f.base = &win.Picture{Width: width, Height: height, Stride: width * 4, Pixels: make([]byte, width*height*4)}
		fill(f.base, 0, 0, width, height, 0xF2F2F2)
		// Rows of dark specks look like lines of text to the picture compressor.
		random := rand.New(rand.NewPCG(1, 2))
		for y := 40; y < height-10; y += height / 32 {
			for x := 20; x < width*2/3; x += 3 {
				if random.IntN(3) > 0 {
					fill(f.base, x, y+random.IntN(6), 2, 4, 0x202020)
				}
			}
		}
	}
	tick := int(time.Since(f.started) / (100 * time.Millisecond))
	if tick == f.tick {
		time.Sleep(wait)
		return nil, ""
	}
	first := f.tick < 0
	f.tick = tick
	if tick%50 >= 20 && !first {
		return nil, ""
	}
	p := *f.base
	p.Pixels = append([]byte(nil), f.base.Pixels...)
	fill(&p, tick*9%(width-60), 4, 60, 22, 0xE6661A)
	return &p, ""
}

func fill(p *win.Picture, x, y, width, height, color int) {
	for row := y; row < min(y+height, p.Height); row++ {
		for column := x; column < min(x+width, p.Width); column++ {
			at := row*p.Stride + column*4
			p.Pixels[at], p.Pixels[at+1], p.Pixels[at+2] = byte(color), byte(color>>8), byte(color>>16)
		}
	}
}

// fakeEncoder makes something that begins like real H.264.
type fakeEncoder struct{}

func (fakeEncoder) SetBitrate(int) {}
func (fakeEncoder) Close()         {}
func (fakeEncoder) Encode(_ *win.Picture, _ int64, key bool) ([]byte, error) {
	if key {
		return []byte{0, 0, 0, 1, 0x67, 1, 2, 3}, nil
	}
	return []byte{0, 0, 0, 1, 0x41, 1, 2, 3}, nil
}

// fakeHands describes events in the log, in the same way as the Mac app.
type fakeHands struct{ displays *displays }

func (fakeHands) event(kind, x, y int, m mods, rest string, args ...any) {
	flags := 0
	for bit, on := range map[int]bool{0x100000: m.ctrl, 0x20000: m.shift, 0x80000: m.alt, 0x800000: m.win} {
		if on {
			flags |= bit
		}
	}
	logf("EVENT %d at %d,%d flags %d "+rest, append([]any{kind, x, y, flags}, args...)...)
}

func (f fakeHands) screen() win.Screen    { s, _, _ := f.displays.current(); return s }
func (f fakeHands) move(x, y int, m mods) { f.event(5, x, y, m, "count 0") }
func (f fakeHands) button(x, y int, right, down bool, count int, m mods) {
	kind := 2
	if down {
		kind = 1
	}
	if right {
		kind += 2
	}
	f.event(kind, x, y, m, "count %d", count)
}
func (f fakeHands) drag(x, y int)           { f.event(6, x, y, mods{}, "count 1") }
func (f fakeHands) scroll(x, y, dx, dy int) { f.event(22, x, y, mods{}, "scroll %d,%d", dx, dy) }
func (f fakeHands) key(name string, m mods) {
	f.event(10, 0, 0, m, "key %s", name)
	f.event(11, 0, 0, m, "key %s", name)
}
func (f fakeHands) text(r rune, m mods) {
	quoted, _ := json.Marshal(string(r))
	f.event(10, 0, 0, m, "key %c text %s", r, quoted)
	f.event(11, 0, 0, m, "key %c text %s", r, quoted)
}
func (fakeHands) lock() bool { logf("EVENT lock"); return true }
