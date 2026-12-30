package main

import (
	"strings"
	"time"

	"deskbuoy/windows/win"
)

// encoder turns pictures into H.264, see win/h264_windows.go.
type encoder interface {
	Encode(p *win.Picture, time int64, key bool) ([]byte, error)
	SetBitrate(bits int)
	Close()
}

const (
	videoEvery   = time.Second / 30
	startBitrate = 2_500_000
)

// video is used only by the viewer's own goroutine.
type video struct {
	start         func(width, height, bitrate int) (encoder, error)
	encoder       encoder
	width, height int
	bitrate       int
	last          *win.Picture
	lastAt        time.Time
	repeats       int
	stamp         int64
}

func (v *video) close() {
	if v.encoder != nil {
		v.encoder.Close()
	}
	*v = video{start: v.start, stamp: v.stamp}
}

// signal handles a connection message from the viewer's page. A new offer replaces an earlier session.
// event is called with what the page or the server must know.
func (f *feed) signal(id int, json string, event func(kind byte, content []byte)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v := f.viewer
	if v == nil || v.id != id {
		return
	}
	if strings.Contains(json, `"offer"`) {
		v.endDirect()
		var d *directVideo
		d = f.newDirect(func(kind byte, content []byte) {
			if f.directEvent(v, d, kind, content) {
				event(kind, content)
			}
		})
		v.direct, v.event, v.bitrate, v.small = d, event, startBitrate, false
	}
	if v.direct != nil {
		v.direct.send('S', []byte(json))
	}
}

// directEvent returns false for news from a session that was already replaced or stopped.
func (f *feed) directEvent(v *viewer, d *directVideo, kind byte, content []byte) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.viewer != v || v.direct != d {
		return false
	}
	switch kind {
	case 'C':
		if v.isDirect {
			return false
		}
		v.isDirect, v.restart, v.wantsKey = true, true, true
	case 'K':
		v.wantsKey = true
	case 'B':
		if len(content) != 4 {
			return false
		}
		v.bitrate = int(content[0])<<24 | int(content[1])<<16 | int(content[2])<<8 | int(content[3])
		// A smaller picture stays readable longer on a slow connection.
		small := v.bitrate < 700_000 || v.small && v.bitrate < 1_500_000
		if small != v.small && time.Since(v.resized) > 5*time.Second {
			v.small, v.resized = small, time.Now()
		}
	case 0:
		v.endDirect()
	case 'S', 'I':
	default:
		return false
	}
	select {
	case v.wake <- struct{}{}:
	default:
	}
	return true
}

func (f *feed) stopDirect(id int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if v := f.viewer; v != nil && v.id == id {
		v.endDirect()
	}
}

// endDirect goes back to pictures. Call with the feed's lock held.
func (v *viewer) endDirect() {
	v.endSound()
	if v.direct != nil {
		v.direct.stop()
		v.direct = nil
	}
	if v.isDirect {
		v.isDirect, v.restart, v.onTheWay = false, true, nil
	}
}

func (f *feed) videoWidth(v *viewer) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case v.small:
		return 960
	case v.width > 1024:
		return 1920
	}
	return 1440
}

// sendVideo encodes a new picture. A still one is sent a few more times, so it settles into sharp text.
func (f *feed) sendVideo(v *viewer, to *directVideo, picture *win.Picture) {
	c := &v.video
	f.mu.Lock()
	key, bitrate := v.wantsKey, v.bitrate
	v.wantsKey = false
	f.mu.Unlock()
	switch {
	case picture != nil:
		c.last, c.lastAt, c.repeats = picture, time.Now(), 0
	case c.last == nil:
		f.wantKey(v, key)
		return
	case key:
	case c.repeats < 5 && time.Since(c.lastAt) > 200*time.Millisecond:
		c.repeats++
		c.lastAt = time.Now()
	default:
		return
	}
	var err error
	if c.encoder == nil || c.width != c.last.Width || c.height != c.last.Height {
		if c.encoder != nil {
			c.encoder.Close()
			c.encoder = nil
		}
		c.width, c.height, c.bitrate, key = c.last.Width, c.last.Height, bitrate, true
		c.encoder, err = c.start(c.width, c.height, bitrate)
	} else if d := bitrate - c.bitrate; d > c.bitrate/20 || -d > c.bitrate/20 {
		c.bitrate = bitrate
		c.encoder.SetBitrate(bitrate)
	}
	var data []byte
	if err == nil {
		// Times must always grow, also when the same picture is sent again.
		c.stamp = max(time.Since(programStart).Microseconds(), c.stamp+1)
		data, err = c.encoder.Encode(c.last, c.stamp, key)
	}
	if err != nil {
		logf("The video encoder failed: %v", err)
		event := v.event
		f.stopDirect(v.id)
		event(0, nil)
		return
	}
	// After a dropped picture, the next one must be complete again.
	f.wantKey(v, len(data) == 0 && key || len(data) > 0 && !to.video(c.stamp, data))
}

func (f *feed) wantKey(v *viewer, key bool) {
	if key {
		f.mu.Lock()
		v.wantsKey = true
		f.mu.Unlock()
	}
}
