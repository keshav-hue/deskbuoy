package main

import (
	"strconv"
	"strings"
	"time"

	"deskbuoy/windows/win"
)

// Modifier keys, in the page's letters: c, s, o, t, w.
type mods struct{ ctrl, shift, alt, win bool }

// hands moves the real mouse and presses the real keys, or only writes down what it would do.
type hands interface {
	screen() win.Screen // the one that is shown
	move(x, y int, m mods)
	button(x, y int, right, down bool, count int, m mods)
	drag(x, y int)
	scroll(x, y, dx, dy int)
	key(name string, m mods)
	text(r rune, m mods)
	lock() bool
}

// input turns short text messages from the page into mouse and keyboard events. The messages are
// described in host/Sources/Deskbuoy/InputControl.swift. On Windows both c and t mean Ctrl.
type input struct {
	hands hands
	queue chan func()
	held  *[2]int // used only on the queue
	heldM mods
}

var keyNames = map[string]bool{"return": true, "tab": true, "delete": true, "esc": true, "left": true, "right": true, "up": true,
	"down": true, "home": true, "end": true, "pageup": true, "pagedown": true, "forwarddelete": true}

func newInput(h hands) *input {
	in := &input{hands: h, queue: make(chan func(), 512)}
	go func() {
		for action := range in.queue {
			action()
		}
	}()
	return in
}

// do adds an action. If the PC is hopelessly behind, new ones are dropped instead of piling up.
func (in *input) do(action func()) {
	select {
	case in.queue <- action:
	default:
	}
}

// must waits for a place in the queue, for actions that may not get lost.
func (in *input) must(action func()) {
	select {
	case in.queue <- action:
	default:
		go func() { in.queue <- action }()
	}
}

func parseMods(text string) (m mods, ok bool) {
	if text == "-" {
		return m, true
	}
	for _, letter := range text {
		switch letter {
		case 'c', 't':
			m.ctrl = true
		case 's':
			m.shift = true
		case 'o':
			m.alt = true
		case 'w':
			m.win = true
		default:
			return m, false
		}
	}
	return m, true
}

// number reads a whole number in the given range.
func number(text string, low, high int) (int, bool) {
	n, err := strconv.Atoi(text)
	return n, err == nil && n >= low && n <= high
}

func (in *input) point(x, y string) (px, py int, ok bool) {
	nx, okX := number(x, 0, 10000)
	ny, okY := number(y, 0, 10000)
	if !okX || !okY {
		return 0, 0, false
	}
	s := in.hands.screen()
	return s.X + (s.Width-1)*nx/10000, s.Y + (s.Height-1)*ny/10000, true
}

// handle returns false if the message is not a valid input message.
func (in *input) handle(message string) bool {
	if kind, _, _ := strings.Cut(message, ":"); kind == "text" {
		parts := strings.SplitN(message, ":", 3)
		if len(parts) != 3 {
			return false
		}
		m, ok := parseMods(parts[1])
		if !ok {
			return false
		}
		in.do(func() {
			for _, r := range parts[2] {
				if r == '\n' || r == '\r' {
					in.hands.key("return", m)
				} else {
					in.hands.text(r, m)
				}
				time.Sleep(4 * time.Millisecond)
			}
		})
		return true
	}
	parts := strings.Split(message, ":")
	switch {
	case parts[0] == "click" && len(parts) == 6:
		x, y, ok := in.point(parts[1], parts[2])
		count, okCount := number(parts[4], 1, 3)
		m, okMods := parseMods(parts[5])
		right := parts[3] == "right"
		if !ok || !okCount || !okMods || !right && parts[3] != "left" {
			return false
		}
		in.do(func() {
			in.release()
			in.hands.move(x, y, m)
			in.hands.button(x, y, right, true, count, m)
			time.Sleep(20 * time.Millisecond)
			in.hands.button(x, y, right, false, count, m)
		})
	case parts[0] == "down" && len(parts) == 5:
		x, y, ok := in.point(parts[1], parts[2])
		count, okCount := number(parts[3], 1, 3)
		m, okMods := parseMods(parts[4])
		if !ok || !okCount || !okMods {
			return false
		}
		in.do(func() {
			in.release()
			in.hands.move(x, y, m)
			in.hands.button(x, y, false, true, count, m)
			in.held, in.heldM = &[2]int{x, y}, m
		})
	case parts[0] == "drag" && len(parts) == 3:
		x, y, ok := in.point(parts[1], parts[2])
		if !ok {
			return false
		}
		in.do(func() {
			if in.held != nil {
				in.hands.drag(x, y)
				in.held = &[2]int{x, y}
			}
		})
	case parts[0] == "up" && len(parts) == 3:
		x, y, ok := in.point(parts[1], parts[2])
		if !ok {
			return false
		}
		in.must(func() {
			if in.held != nil {
				in.held = &[2]int{x, y}
			}
			in.release()
		})
	case parts[0] == "scroll" && len(parts) == 5:
		x, y, ok := in.point(parts[1], parts[2])
		dx, okX := number(parts[3], -5000, 5000)
		dy, okY := number(parts[4], -5000, 5000)
		if !ok || !okX || !okY {
			return false
		}
		in.do(func() {
			in.hands.move(x, y, mods{})
			in.hands.scroll(x, y, dx, dy)
		})
	case parts[0] == "key" && len(parts) == 3:
		m, ok := parseMods(parts[2])
		if !ok || !keyNames[parts[1]] {
			return false
		}
		in.do(func() { in.hands.key(parts[1], m) })
	default:
		return false
	}
	return true
}

// lock locks the PC, then reports whether it really is locked.
func (in *input) lock(done func(bool)) {
	in.must(func() {
		in.release()
		ok := in.hands.lock()
		go done(ok)
	})
}

// releaseAll lets go of the mouse button if the phone disappears in the middle of a drag.
func (in *input) releaseAll() { in.must(in.release) }

func (in *input) release() {
	if at := in.held; at != nil {
		in.held = nil
		in.hands.button(at[0], at[1], false, false, 1, in.heldM)
	}
}
