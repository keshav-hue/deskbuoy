package win

import (
	"runtime"
	"sync"
)

// Picture is one screen picture: 4 bytes per pixel (blue, green, red, unused).
type Picture struct {
	Width, Height, Stride int
	Pixels                []byte
}

// ToNV12 changes screen colors into the brightness and color layout that video encoders want.
// width and height must be even.
func ToNV12(p *Picture, width, height int, out []byte) {
	workers := min(runtime.NumCPU(), 4)
	rows := (height/2 + workers - 1) / workers
	var wait sync.WaitGroup
	for from := 0; from < height/2; from += rows {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for row := from; row < min(from+rows, height/2); row++ {
				convertTwoLines(p, width, height, row, out)
			}
		}()
	}
	wait.Wait()
}

func convertTwoLines(p *Picture, width, height, row int, out []byte) {
	color := out[width*height+row*width:][:width]
	for line := 0; line < 2; line++ {
		y := row*2 + line
		in := p.Pixels[y*p.Stride:][:width*4]
		light := out[y*width:][:width]
		for x := range light {
			b, g, r := int(in[x*4]), int(in[x*4+1]), int(in[x*4+2])
			light[x] = byte((47*r+157*g+16*b+128)>>8 + 16)
		}
	}
	a, c := p.Pixels[row*2*p.Stride:][:width*4], p.Pixels[(row*2+1)*p.Stride:][:width*4]
	for x := 0; x < width; x += 2 {
		i := x * 4
		b := int(a[i]) + int(a[i+4]) + int(c[i]) + int(c[i+4])
		g := int(a[i+1]) + int(a[i+5]) + int(c[i+1]) + int(c[i+5])
		r := int(a[i+2]) + int(a[i+6]) + int(c[i+2]) + int(c[i+6])
		color[x] = byte((-26*r-86*g+112*b+512)>>10 + 128)
		color[x+1] = byte((112*r-102*g-10*b+512)>>10 + 128)
	}
}
