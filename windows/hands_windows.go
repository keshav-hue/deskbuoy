package main

import (
	"time"

	"deskbuoy/windows/win"
)

// realHands moves the mouse and presses keys on this PC.
type realHands struct {
	displays *displays
	x, y     int // where the last click was
	at       time.Time
	clicks   int
}

func (h *realHands) screen() win.Screen { s, _, _ := h.displays.current(); return s }

func (h *realHands) move(x, y int, _ mods) { win.MovePointer(x, y) }
func (h *realHands) drag(x, y int)         { win.MovePointer(x, y) }

func hold(m mods, down bool) { win.Hold(m.ctrl, m.shift, m.alt, m.win, down) }

// button: Windows itself decides what a double click is, by time and place. The page may already know
// that this is the second click while the first one arrived too long ago, so repeat what is missing.
func (h *realHands) button(x, y int, right, down bool, count int, m mods) {
	win.MovePointer(x, y)
	if !down {
		win.Button(right, false)
		hold(m, false)
		return
	}
	hold(m, true)
	if right {
		win.Button(true, true)
		return
	}
	if h.x != x || h.y != y || time.Since(h.at) > win.DoubleClickTime()*3/4 {
		h.clicks = 0
	}
	for h.clicks < count-1 {
		win.Button(false, true)
		win.Button(false, false)
		h.clicks++
	}
	win.Button(false, true)
	h.x, h.y, h.at, h.clicks = x, y, time.Now(), h.clicks+1
}

// scroll: the page counts in screen points, Windows in notches of 120. One notch moves about 100 points.
func (h *realHands) scroll(_, _, dx, dy int) { win.Wheel(-dx*6/5, dy*6/5) }

func (h *realHands) key(name string, m mods) {
	hold(m, true)
	win.Key(name)
	hold(m, false)
}

func (h *realHands) text(r rune, m mods) {
	if m == (mods{}) {
		win.Type(r)
		return
	}
	hold(m, true)
	win.Shortcut(r)
	hold(m, false)
}

func (h *realHands) lock() bool {
	if !win.Lock() {
		return false
	}
	for range 20 {
		if win.Locked() {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}
