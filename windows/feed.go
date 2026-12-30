package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
	"runtime"
	"slices"
	"sync"
	"time"

	"deskbuoy/windows/win"
)

// source takes pictures of the screen. It is used on one thread only.
type source interface {
	// next returns the screen, at most `longest` pixels on its longer side. If nothing changed, it waits up
	// to `wait` for that and then returns nil.
	// problem says why there is no picture: "locked", "secure" or "capture".
	next(longest int, wait time.Duration) (picture *win.Picture, problem string)
	close()
}

const (
	tileSize = 64
	maxAhead = 3
	// Bytes on their way to the phone before waiting. This keeps the delay short on slow links.
	maxBytesAhead = 100_000
	maxParts      = 6
	pictureEvery  = 40 * time.Millisecond
)

// feed turns screen pictures into small updates for one viewer: only the parts that changed, first
// quickly at lower quality, then sharper once they stop changing.
//
// Update format, big-endian: screen width u16, height u16, part count u8,
// then for each part: x u16, y u16, width u16, height u16, byte count u32, JPEG bytes.
type feed struct {
	newSource  func() source
	newEncoder func(width, height, bitrate int) (encoder, error)
	newDirect  func(onEvent func(kind byte, content []byte)) *directVideo
	newSound   func() (soundSource, error)
	mu         sync.Mutex
	viewer     *viewer
}

type viewer struct {
	id      int
	update  func([]byte)
	problem func(string)
	stop    chan struct{}
	wake    chan struct{}

	// Guarded by the feed's lock:
	width     int
	restart   bool
	onTheWay  []int // sizes of updates the phone has not drawn yet
	direct    *directVideo
	isDirect  bool // the browser is connected and gets video instead of pictures
	wantsKey  bool
	bitrate   int
	small     bool
	resized   time.Time
	event     func(kind byte, content []byte)
	soundStop chan struct{} // closed to end the sound

	// Used only by the viewer's own goroutine:
	latest, shown *win.Picture
	soft          map[int]time.Time // tiles sent at lower quality, and when each last changed
	video         video
}

func (f *feed) view(id, width int, update func([]byte), problem func(string)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if v := f.viewer; v != nil {
		if v.id == id {
			v.width, v.onTheWay = width, nil
			v.restart = v.restart || !v.isDirect
			return
		}
		v.endDirect()
		close(v.stop)
	}
	v := &viewer{id: id, width: width, update: update, problem: problem, restart: true,
		stop: make(chan struct{}), wake: make(chan struct{}, 1)}
	f.viewer = v
	go f.run(v)
}

// screenChanged starts over with the screen that was just chosen.
func (f *feed) screenChanged(id int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if v := f.viewer; v != nil && v.id == id {
		v.restart, v.wantsKey = true, true
	}
}

func (f *feed) ready(id int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if v := f.viewer; v != nil && v.id == id {
		if len(v.onTheWay) > 0 {
			v.onTheWay = v.onTheWay[1:]
		}
		select {
		case v.wake <- struct{}{}:
		default:
		}
	}
}

func (f *feed) leave(id int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if v := f.viewer; v != nil && v.id == id {
		v.endDirect()
		close(v.stop)
		f.viewer = nil
	}
}

func (f *feed) canSend(v *viewer) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(v.onTheWay) == 0 {
		return true
	}
	total := 0
	for _, size := range v.onTheWay {
		total += size
	}
	return len(v.onTheWay) < maxAhead && total < maxBytesAhead
}

func (f *feed) run(v *viewer) {
	runtime.LockOSThread() // some Windows calls belong to one thread
	defer runtime.UnlockOSThread()
	from := f.newSource()
	defer from.close()
	v.video.start = f.newEncoder
	defer v.video.close()
	told, toldAt := "", time.Time{}
	var lastPicture time.Time
	for {
		f.mu.Lock()
		restart, width, direct := v.restart, v.width, v.direct
		if !v.isDirect {
			direct = nil
		}
		v.restart = false
		f.mu.Unlock()
		if restart {
			v.latest, v.shown, v.soft, told = nil, nil, map[int]time.Time{}, ""
			v.video.close()
			from.close() // forget the last picture, so the next one is complete
		}
		if direct == nil && !f.canSend(v) {
			if v.pause(pictureEvery) {
				return
			}
			continue
		}
		every := pictureEvery
		if direct != nil {
			every, width = videoEvery, f.videoWidth(v)
		}
		if v.pause(every - time.Since(lastPicture)) {
			return
		}
		picture, problem := from.next(width, 15*time.Millisecond)
		if problem != "" {
			if direct != nil {
				// The page shows the reason only together with pictures. It tries direct video again later.
				f.stopDirect(v.id)
				v.event(0, nil)
			}
			// Repeated now and then, because the page's own messages can cover it.
			if problem != told || time.Since(toldAt) > 5*time.Second {
				told, toldAt = problem, time.Now()
				v.problem(problem)
			}
			v.shown = nil // the first picture afterwards is complete and clears the message
			if v.pause(250 * time.Millisecond) {
				return
			}
			continue
		}
		if picture != nil {
			told, lastPicture = "", time.Now()
		}
		if direct != nil {
			f.sendVideo(v, direct, picture)
			continue
		}
		if picture != nil {
			v.latest = picture
		}
		f.sendChanges(v)
		f.sharpen(v)
	}
}

// pause waits, but not longer than until something happens. It returns true when the viewer is gone.
func (v *viewer) pause(wait time.Duration) bool {
	if wait <= 0 {
		select {
		case <-v.stop:
			return true
		default:
			return false
		}
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-v.stop:
		return true
	case <-v.wake:
	case <-timer.C:
	}
	return false
}

func (f *feed) sendChanges(v *viewer) {
	if v.latest == nil || v.latest == v.shown {
		return
	}
	changed := changedTiles(v.shown, v.latest)
	if len(changed) > 0 {
		f.send(v, changed, v.latest, false)
		now := time.Now()
		for _, tile := range changed {
			v.soft[tile] = now
		}
	}
	v.shown = v.latest
}

// sharpen sends settled parts again at better quality, so text becomes easy to read.
func (f *feed) sharpen(v *viewer) {
	if v.shown == nil || !f.canSend(v) {
		return
	}
	var settled []int
	for tile, changed := range v.soft {
		if time.Since(changed) > 700*time.Millisecond {
			settled = append(settled, tile)
		}
	}
	if len(settled) == 0 {
		return
	}
	slices.Sort(settled)
	// A strip at a time, so new changes never wait behind one huge picture.
	strip := settled[:min(len(settled), columns(v.shown)*2)]
	f.send(v, strip, v.shown, true)
	for _, tile := range strip {
		delete(v.soft, tile)
	}
}

func (f *feed) send(v *viewer, tiles []int, p *win.Picture, sharp bool) {
	areas := areasOf(tiles, p)
	message := binary.BigEndian.AppendUint16(nil, uint16(p.Width))
	message = binary.BigEndian.AppendUint16(message, uint16(p.Height))
	message = append(message, byte(len(areas)))
	for _, area := range areas {
		part := cut(p, area)
		quality := 45
		if sharp {
			quality = 82
		} else if p.Width > 1024 && area.Dx()*area.Dy() > 200_000 {
			// Large moving areas in sharper mode go out at half size first. The page stretches them.
			part, quality = win.Scale(part, area.Dx()/2, area.Dy()/2), 55
		}
		data := toJPEG(part, quality)
		for _, n := range []int{area.Min.X, area.Min.Y, area.Dx(), area.Dy()} {
			message = binary.BigEndian.AppendUint16(message, uint16(n))
		}
		message = append(binary.BigEndian.AppendUint32(message, uint32(len(data))), data...)
	}
	f.mu.Lock()
	v.onTheWay = append(v.onTheWay, len(message))
	f.mu.Unlock()
	v.update(message)
}

// cut looks at a part of the picture without copying it.
func cut(p *win.Picture, area image.Rectangle) *win.Picture {
	return &win.Picture{Width: area.Dx(), Height: area.Dy(), Stride: p.Stride, Pixels: p.Pixels[area.Min.Y*p.Stride+area.Min.X*4:]}
}

func toJPEG(p *win.Picture, quality int) []byte {
	var out bytes.Buffer
	if err := jpeg.Encode(&out, win.ToYCbCr(p), &jpeg.Options{Quality: quality}); err != nil {
		panic(err) // only for impossible sizes
	}
	return out.Bytes()
}

func columns(p *win.Picture) int { return (p.Width + tileSize - 1) / tileSize }

func changedTiles(old, now *win.Picture) []int {
	across, down := columns(now), (now.Height+tileSize-1)/tileSize
	var changed []int
	whole := old == nil || old.Width != now.Width || old.Height != now.Height
	for tile := range across * down {
		x, y := tile%across*tileSize, tile/across*tileSize
		if whole || tileDiffers(old, now, x, y) {
			changed = append(changed, tile)
		}
	}
	return changed
}

func tileDiffers(old, now *win.Picture, x, y int) bool {
	from, to := x*4, min(x+tileSize, now.Width)*4
	for line := y; line < min(y+tileSize, now.Height); line++ {
		if !bytes.Equal(old.Pixels[line*old.Stride+from:line*old.Stride+to], now.Pixels[line*now.Stride+from:line*now.Stride+to]) {
			return true
		}
	}
	return false
}

// areasOf groups touching tiles into rectangles. Many scattered ones are sent as a single rectangle.
func areasOf(tiles []int, p *win.Picture) []image.Rectangle {
	across := columns(p)
	left := map[int]bool{}
	for _, tile := range tiles {
		left[tile] = true
	}
	var groups []image.Rectangle
	var all image.Rectangle
	for _, first := range tiles {
		if !left[first] {
			continue
		}
		delete(left, first)
		var area image.Rectangle
		stack := []int{first}
		for len(stack) > 0 {
			tile := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			x, y := tile%across, tile/across
			area = area.Union(image.Rect(x*tileSize, y*tileSize, (x+1)*tileSize, (y+1)*tileSize))
			near := []int{tile - across, tile + across}
			if x > 0 {
				near = append(near, tile-1)
			}
			if x < across-1 {
				near = append(near, tile+1)
			}
			for _, next := range near {
				if left[next] {
					delete(left, next)
					stack = append(stack, next)
				}
			}
		}
		area = area.Intersect(image.Rect(0, 0, p.Width, p.Height))
		groups = append(groups, area)
		all = all.Union(area)
	}
	if len(groups) > maxParts {
		return []image.Rectangle{all}
	}
	return groups
}
