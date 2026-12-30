package win

import "testing"

func TestToNV12(t *testing.T) {
	colors := map[string]struct{ in, want [3]byte }{ // blue, green, red to Y, U, V
		"black": {[3]byte{0, 0, 0}, [3]byte{16, 128, 128}},
		"white": {[3]byte{255, 255, 255}, [3]byte{235, 128, 128}},
		"red":   {[3]byte{0, 0, 255}, [3]byte{63, 102, 240}},
		"blue":  {[3]byte{255, 0, 0}, [3]byte{32, 240, 118}},
	}
	const width, height = 6, 10
	for name, c := range colors {
		p := &Picture{width, height, width*4 + 8, make([]byte, (width*4+8)*height)}
		for i := 0; i+3 < len(p.Pixels); i += 4 {
			copy(p.Pixels[i:], c.in[:])
		}
		out := make([]byte, width*height*3/2)
		ToNV12(p, width, height, out)
		for i, got := range out {
			want := c.want[0]
			if i >= width*height {
				want = c.want[1+i%2]
			}
			if d := int(got) - int(want); d < -1 || d > 1 {
				t.Fatalf("%s: byte %d is %d, want %d", name, i, got, want)
			}
		}
	}
}
