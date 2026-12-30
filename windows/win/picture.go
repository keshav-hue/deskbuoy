package win

import (
	"image"
	"runtime"
	"sync"
)

// Screen is one screen. X and Y say where it is, seen from the main one.
type Screen struct {
	Name                string
	X, Y, Width, Height int
	Main                bool
}

// Fit returns the size of a picture whose longer side is at most `longest`. Pictures never get larger.
func Fit(width, height, longest int) (int, int) {
	if side := max(width, height); side > longest {
		return max(1, (width*longest+side/2)/side), max(1, (height*longest+side/2)/side)
	}
	return width, height
}

// inParallel splits rows over a few processors.
func inParallel(rows int, work func(from, to int)) {
	workers := min(runtime.NumCPU(), 4)
	each := max(16, (rows+workers-1)/workers)
	var wait sync.WaitGroup
	for from := 0; from < rows; from += each {
		wait.Go(func() { work(from, min(from+each, rows)) })
	}
	wait.Wait()
}

// share says how much each source pixel adds to one result pixel. The parts add up to 256.
type share struct {
	first int
	parts []int
}

func shares(from, to int) []share {
	out := make([]share, to)
	for i := range out {
		// The result pixel covers start to end, counted in steps of 1/to source pixels.
		start, end := i*from, (i+1)*from
		first, last := start/to, (end-1)/to
		parts := make([]int, last-first+1)
		left, biggest := 256, 0
		for j := range parts {
			covered := min(end, (first+j+1)*to) - max(start, (first+j)*to)
			parts[j] = covered * 256 / from
			left -= parts[j]
			if parts[j] > parts[biggest] {
				biggest = j
			}
		}
		parts[biggest] += left
		out[i] = share{first, parts}
	}
	return out
}

// Scale makes a smaller copy in which every source pixel counts, so small text stays readable.
func Scale(p *Picture, width, height int) *Picture {
	out := &Picture{width, height, width * 4, make([]byte, width*height*4)}
	if width == p.Width && height == p.Height {
		for y := range height {
			copy(out.Pixels[y*out.Stride:][:width*4], p.Pixels[y*p.Stride:])
		}
		return out
	}
	across, down := shares(p.Width, width), shares(p.Height, height)
	narrow := make([]byte, width*p.Height*4)
	inParallel(p.Height, func(from, to int) {
		for y := from; y < to; y++ {
			in, line := p.Pixels[y*p.Stride:][:p.Width*4], narrow[y*width*4:][:width*4]
			for x := range across {
				b, g, r, at := 128, 128, 128, across[x].first*4
				for _, part := range across[x].parts {
					b += int(in[at]) * part
					g += int(in[at+1]) * part
					r += int(in[at+2]) * part
					at += 4
				}
				line[x*4], line[x*4+1], line[x*4+2] = byte(b>>8), byte(g>>8), byte(r>>8)
			}
		}
	})
	inParallel(height, func(from, to int) {
		sums := make([]int, width*4)
		for y := from; y < to; y++ {
			for i := range sums {
				sums[i] = 128
			}
			for j, part := range down[y].parts {
				for i, value := range narrow[(down[y].first+j)*width*4:][:width*4] {
					sums[i] += int(value) * part
				}
			}
			line := out.Pixels[y*out.Stride:][:width*4]
			for i, sum := range sums {
				line[i] = byte(sum >> 8)
			}
		}
	})
	return out
}

// ToYCbCr changes screen colors into the layout that JPEG uses, which is much faster than letting the
// JPEG encoder ask for every pixel.
func ToYCbCr(p *Picture) *image.YCbCr {
	out := image.NewYCbCr(image.Rect(0, 0, p.Width, p.Height), image.YCbCrSubsampleRatio420)
	inParallel((p.Height+1)/2, func(from, to int) {
		for row := from; row < to; row++ {
			for y := row * 2; y < min(row*2+2, p.Height); y++ {
				in, light := p.Pixels[y*p.Stride:][:p.Width*4], out.Y[y*out.YStride:][:p.Width]
				for x := range light {
					light[x] = byte((19595*int(in[x*4+2]) + 38470*int(in[x*4+1]) + 7471*int(in[x*4]) + 1<<15) >> 16)
				}
			}
			a := p.Pixels[row*2*p.Stride:][:p.Width*4]
			c := a
			if row*2+1 < p.Height {
				c = p.Pixels[(row*2+1)*p.Stride:][:p.Width*4]
			}
			for x := 0; x < (p.Width+1)/2; x++ {
				i := x * 8
				j := min(i+4, p.Width*4-4)
				b := int(a[i]) + int(a[j]) + int(c[i]) + int(c[j])
				g := int(a[i+1]) + int(a[j+1]) + int(c[i+1]) + int(c[j+1])
				r := int(a[i+2]) + int(a[j+2]) + int(c[i+2]) + int(c[j+2])
				out.Cb[row*out.CStride+x] = clamp((-11056*r - 21712*g + 32768*b + 1<<17) >> 18)
				out.Cr[row*out.CStride+x] = clamp((32768*r - 27440*g - 5328*b + 1<<17) >> 18)
			}
		}
	})
	return out
}

func clamp(n int) byte { return byte(max(0, min(255, n+128))) }
