package main

import (
	"bytes"
	"errors"
	"time"

	"deskbuoy/windows/win"
)

// screenSource takes pictures of the chosen screen: the fast way if the graphics card allows it, otherwise
// the simple way.
type screenSource struct {
	displays *displays
	screen   win.Screen
	fast     *win.Duplication
	slow     *win.GDICapture
	opened   time.Time // when the fast way was opened
	retryAt  time.Time // when to try the fast way again

	base    *win.Picture // the last picture, without the pointer
	painter win.CursorPainter
	cursor  win.Cursor

	checked time.Time
	problem string
}

func (s *screenSource) close() {
	if s.fast != nil {
		s.fast.Close()
	}
	if s.slow != nil {
		s.slow.Close()
	}
	*s = screenSource{displays: s.displays, painter: s.painter}
}

func (s *screenSource) next(longest int, wait time.Duration) (*win.Picture, string) {
	if s.problem != "" || time.Since(s.checked) > 250*time.Millisecond {
		s.checked, s.problem = time.Now(), ""
		if win.Locked() {
			s.problem = "locked"
		} else if win.SecureDesktop() {
			s.problem = "secure"
		}
	}
	if s.problem != "" {
		s.base = nil
		return nil, s.problem
	}
	// Also notices when a screen was plugged in, moved or changed its size.
	if screen, _, _ := s.displays.current(); screen != s.screen {
		s.close()
		s.screen = screen
	}
	picture, err := s.grab(wait)
	if err != nil {
		s.base = nil
		// Around the lock screen the reason may only become clear a moment later.
		if win.Locked() {
			return nil, "locked"
		}
		if win.SecureDesktop() {
			return nil, "secure"
		}
		return nil, "capture"
	}
	cursor := win.CurrentCursor()
	if picture == nil && (s.base == nil || cursor == s.cursor) {
		return nil, ""
	}
	if picture != nil {
		s.base = picture
	}
	s.cursor = cursor
	// Draw the pointer into a copy, because the picture itself is used again when only the mouse moves.
	whole := *s.base
	whole.Pixels = append([]byte(nil), s.base.Pixels...)
	cursor.X -= s.screen.X
	cursor.Y -= s.screen.Y
	s.painter.Paint(&whole, cursor)
	width, height := win.Fit(whole.Width, whole.Height, longest)
	if width == whole.Width && height == whole.Height {
		return &whole, ""
	}
	return win.Scale(&whole, width, height), ""
}

// grab returns nil if the screen did not change.
func (s *screenSource) grab(wait time.Duration) (*win.Picture, error) {
	width, height := s.screen.Width, s.screen.Height
	if s.fast == nil && time.Now().After(s.retryAt) {
		d, err := win.NewDuplication(s.screen)
		if err != nil {
			s.retryAt = time.Now().Add(10 * time.Second)
		} else {
			s.fast, s.opened = d, time.Now()
		}
	}
	if s.fast != nil {
		p, err := s.fast.Next(int(wait / time.Millisecond))
		switch {
		case err == nil && p.Width == width && p.Height == height:
			return p, nil
		case err == nil:
			// A turned screen arrives lying on its side. The simple way gets it right.
			s.dropFast(time.Minute)
		case errors.Is(err, win.ErrNoChange):
			if s.base != nil || time.Since(s.opened) < 300*time.Millisecond {
				return nil, nil
			}
			// A still screen may send nothing at all, so take the first picture the simple way.
		default:
			s.dropFast(0) // normal after a change of the screen size
		}
	}
	if s.slow == nil {
		c, err := win.NewGDICapture(s.screen)
		if err != nil {
			return nil, err
		}
		s.slow = c
	}
	p, err := s.slow.Next()
	if err != nil || p.Width != width || p.Height != height {
		s.slow.Close()
		s.slow = nil
	}
	if err != nil {
		return nil, err
	}
	if s.slow == nil {
		return nil, nil // the size just changed; the next one fits
	}
	// Unlike the fast way, this one does not say whether anything changed.
	if s.base != nil && s.base.Width == p.Width && s.base.Height == p.Height && bytes.Equal(s.base.Pixels, p.Pixels) {
		time.Sleep(wait)
		return nil, nil
	}
	copied := *p
	copied.Pixels = append([]byte(nil), p.Pixels...)
	return &copied, nil
}

func (s *screenSource) dropFast(wait time.Duration) {
	s.fast.Close()
	s.fast = nil
	s.retryAt = time.Now().Add(wait)
}
