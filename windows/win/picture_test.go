package win

import (
	"image/color"
	"testing"
)

func TestScale(t *testing.T) {
	p := &Picture{1680, 1050, 1680*4 + 16, make([]byte, (1680*4+16)*1050)}
	for i := range p.Pixels {
		p.Pixels[i] = 200
	}
	w, h := Fit(p.Width, p.Height, 1024)
	if w != 1024 || h != 640 {
		t.Fatal(w, h)
	}
	for i, v := range Scale(p, w, h).Pixels {
		if i%4 != 3 && v != 200 {
			t.Fatalf("an even color changed to %d", v)
		}
	}
	// Black and white columns, halved, are gray.
	q := &Picture{4, 2, 16, make([]byte, 32)}
	for i := range q.Pixels {
		if i/4%2 == 0 {
			q.Pixels[i] = 255
		}
	}
	if got := Scale(q, 2, 1).Pixels[0]; got < 127 || got > 128 {
		t.Fatal(got)
	}
}

func TestToYCbCr(t *testing.T) {
	for _, c := range []color.RGBA{{0, 0, 0, 255}, {255, 255, 255, 255}, {255, 0, 0, 255}, {0, 0, 255, 255}, {12, 200, 90, 255}} {
		p := &Picture{5, 3, 24, make([]byte, 72)}
		for i := 0; i+3 < 72; i += 4 {
			p.Pixels[i], p.Pixels[i+1], p.Pixels[i+2] = c.B, c.G, c.R
		}
		out := ToYCbCr(p)
		for x := range 5 {
			r, g, b, _ := out.At(x, 2).RGBA()
			for _, d := range []int{int(r>>8) - int(c.R), int(g>>8) - int(c.G), int(b>>8) - int(c.B)} {
				if d < -3 || d > 3 {
					t.Fatalf("%v became %d %d %d", c, r>>8, g>>8, b>>8)
				}
			}
		}
	}
}
