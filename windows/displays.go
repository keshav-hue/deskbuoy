package main

import (
	"sync"

	"deskbuoy/windows/win"
)

// displays knows the screens and which one is shown. The picture and the mouse both use current, so they
// always match.
type displays struct {
	list func() []win.Screen // the main screen comes first

	mu     sync.Mutex
	chosen string
}

// current is the chosen screen, or the main one if it was unplugged or none was chosen.
func (d *displays) current() (screen win.Screen, index, count int) {
	d.mu.Lock()
	chosen := d.chosen
	d.mu.Unlock()
	all := d.list()
	for i, s := range all {
		if s.Name == chosen {
			return s, i, len(all)
		}
	}
	if len(all) == 0 {
		return win.Screen{Width: 1, Height: 1}, 0, 1
	}
	return all[0], 0, len(all)
}

// choose takes a position in the list. It returns false if there is no such screen.
func (d *displays) choose(index int) bool {
	all := d.list()
	if index < 0 || index >= len(all) {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.chosen = all[index].Name
	return true
}

func (d *displays) reset() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.chosen = ""
}
