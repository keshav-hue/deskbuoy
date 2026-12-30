// The Deskbuoy test for Windows PCs: tries the parts of Windows that Deskbuoy needs and shows how fast
// they are. It opens no connection and saves no screen picture. The result is text, also written to
// "Deskbuoy test result.txt" next to the program.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"deskbuoy/windows/win"
)

var (
	report strings.Builder
	failed int
)

func say(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	fmt.Println(line)
	report.WriteString(line + "\r\n")
}

func test(name string, run func() (string, error)) {
	defer func() {
		if problem := recover(); problem != nil {
			failed++
			say("FAIL  %s: %v", name, problem)
		}
	}()
	note, err := run()
	if err != nil {
		failed++
		say("FAIL  %s: %v", name, err)
		return
	}
	say("OK    %s: %s", name, note)
}

func ms(d time.Duration) string { return fmt.Sprintf("%.1f ms", float64(d.Microseconds())/1000) }

func main() {
	runtime.LockOSThread()
	real := win.UseRealPixels()
	version := windows.RtlGetVersion()
	width, height := win.MainScreen()
	say("Deskbuoy test for Windows")
	say("Windows %d.%d build %d, %d processors", version.MajorVersion, version.MinorVersion, version.BuildNumber, runtime.NumCPU())
	say("Main screen %d x %d, enlarged to %d%%, %d screen(s), real pixels: %v", width, height, win.Scaling(), win.ScreenCount(), real)
	say("")

	var sample *win.Picture
	test("Screen, simple way", func() (string, error) {
		c, err := win.NewGDICapture(win.Screens()[0])
		if err != nil {
			return "", err
		}
		defer c.Close()
		start := time.Now()
		const count = 20
		var p *win.Picture
		for range count {
			if p, err = c.Next(); err != nil {
				return "", err
			}
		}
		took := time.Since(start) / count
		sample = keep(p)
		return ms(took) + " per picture" + blank(p), nil
	})
	test("Screen, fast way", fast(&sample))
	if sample == nil {
		sample = &win.Picture{Width: 1280, Height: 720, Stride: 5120, Pixels: make([]byte, 5120*720)}
	}

	media := win.StartMedia()
	test("Video encoder of Windows", func() (string, error) {
		if media != nil {
			return "", media
		}
		return encode(sample)
	})
	test("Video encoders of the graphics card", func() (string, error) {
		if media != nil {
			return "", media
		}
		names, err := win.HardwareEncoders()
		if len(names) == 0 {
			return "none (not a problem)", err
		}
		return strings.Join(names, ", "), err
	})
	test("Mouse", mouse)
	test("Helper for the link and direct video", helper)
	test("Window parts (WebView2)", func() (string, error) {
		const client = `Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
		for _, place := range []struct {
			root registry.Key
			path string
		}{{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\` + client}, {registry.CURRENT_USER, `Software\` + client}} {
			key, err := registry.OpenKey(place.root, place.path, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			found, _, err := key.GetStringValue("pv")
			key.Close()
			if err == nil && found != "" && found != "0.0.0.0" {
				return "version " + found, nil
			}
		}
		return "", errors.New("not installed")
	})

	say("")
	if failed == 0 {
		say("Everything works.")
	} else {
		say("%d part(s) did not work.", failed)
	}
	if own, err := os.Executable(); err == nil {
		file := filepath.Join(filepath.Dir(own), "Deskbuoy test result.txt")
		if os.WriteFile(file, []byte(report.String()), 0o644) == nil {
			fmt.Println("\nSaved as \"Deskbuoy test result.txt\" next to this program.")
		}
	}
	if len(os.Args) < 2 || os.Args[1] != "-quick" {
		fmt.Print("Press Enter to close.")
		bufio.NewReader(os.Stdin).ReadString('\n')
	} else if failed > 0 {
		os.Exit(1)
	}
}

func keep(p *win.Picture) *win.Picture {
	copied := *p
	copied.Pixels = append([]byte(nil), p.Pixels...)
	return &copied
}

func blank(p *win.Picture) string {
	for i := 0; i+2 < len(p.Pixels); i += 4 {
		if p.Pixels[i]|p.Pixels[i+1]|p.Pixels[i+2] != 0 {
			return ""
		}
	}
	return ", BUT THE PICTURE IS BLACK"
}

func fast(sample **win.Picture) func() (string, error) {
	return func() (string, error) {
		d, err := win.NewDuplication(win.Screens()[0])
		if err != nil {
			return "", err
		}
		defer d.Close()
		var work time.Duration
		count, start := 0, time.Now()
		var last *win.Picture
		for time.Since(start) < 3*time.Second && count < 40 {
			fmt.Print(".") // something on the screen has to change
			p, err := d.Next(0)
			if errors.Is(err, win.ErrNoChange) {
				time.Sleep(5 * time.Millisecond)
				continue
			}
			if err != nil {
				return "", err
			}
			count++
			last = p
		}
		total := time.Since(start)
		fmt.Println()
		if count == 0 {
			return "", errors.New("no picture arrived")
		}
		// Time only the copying, by asking again while the screen changes.
		tries := 0
		for i := 0; i < 200 && tries < 10; i++ {
			fmt.Print(".")
			before := time.Now()
			if p, err := d.Next(100); err == nil {
				work += time.Since(before)
				tries++
				last = p
			}
		}
		fmt.Println()
		*sample = keep(last)
		note := fmt.Sprintf("%d x %d, %d pictures in %s", last.Width, last.Height, count, ms(total))
		if tries > 0 {
			note += ", " + ms(work/time.Duration(tries)) + " to wait for and copy one"
		}
		return note + blank(last), nil
	}
}

func encode(p *win.Picture) (string, error) {
	e, err := win.NewEncoder(p.Width, p.Height, 4_000_000)
	if err != nil {
		return "", err
	}
	defer e.Close()
	const count = 60
	var convert, total time.Duration
	bytes, first, outputs, fullAt := 0, -1, 0, []int{}
	profile := ""
	yuv := make([]byte, p.Width*p.Height*3/2)
	for i := range count {
		// A moving stripe, so there is something to encode.
		line := (i * 8 % (p.Height - 8)) * p.Stride
		for x := line; x < line+8*p.Stride; x++ {
			p.Pixels[x] ^= 0x5A
		}
		before := time.Now()
		win.ToNV12(p, p.Width&^1, p.Height&^1, yuv)
		convert += time.Since(before)
		before = time.Now()
		data, err := e.Encode(p, int64(i)*33_333, i == 40)
		total += time.Since(before)
		if err != nil {
			return "", err
		}
		if len(data) == 0 {
			continue
		}
		if first < 0 {
			first = i
		}
		outputs++
		bytes += len(data)
		kinds, found := win.Parts(data)
		if found != "" {
			profile = found
		}
		for _, kind := range kinds {
			if kind == 5 {
				if len(fullAt) == 0 || fullAt[len(fullAt)-1] != i {
					fullAt = append(fullAt, i)
				}
			}
		}
	}
	if outputs == 0 || profile == "" {
		return "", fmt.Errorf("%s gave no usable video (%d outputs)", e.Name, outputs)
	}
	note := fmt.Sprintf("%s, %d x %d, %s per picture (%s of it for colors), first video after picture %d, %d of %d came out, full pictures at %v, type %s, %d kB",
		e.Name, p.Width, p.Height, ms(total/count), ms(convert/count), first+1, outputs, count, fullAt, profile, bytes/1000)
	if len(e.Refused) > 0 {
		note += ", refused: " + strings.Join(e.Refused, ", ")
	}
	return note, nil
}

func mouse() (string, error) {
	x, y, err := win.Pointer()
	if err != nil {
		return "", err
	}
	defer win.MovePointer(x, y)
	width, height := win.MainScreen()
	for _, want := range [][2]int{{0, 0}, {width - 1, 0}, {width / 3, height / 3}, {0, height - 1}, {width - 1, height - 1}} {
		if err := win.MovePointer(want[0], want[1]); err != nil {
			return "", err
		}
		time.Sleep(30 * time.Millisecond)
		gotX, gotY, err := win.Pointer()
		if err != nil {
			return "", err
		}
		if gotX != want[0] || gotY != want[1] {
			return "", fmt.Errorf("aimed at %v but reached %d, %d", want, gotX, gotY)
		}
	}
	return "reaches all corners exactly", nil
}

// helper starts DeskbuoyLink.exe in its test mode, which uses no network, and checks that it quits with us.
func helper() (string, error) {
	own, err := os.Executable()
	if err != nil {
		return "", err
	}
	path := filepath.Join(filepath.Dir(own), "DeskbuoyLink.exe")
	if _, err := os.Stat(path); err != nil {
		return "", errors.New("DeskbuoyLink.exe is missing. Extract the whole zip first")
	}
	for _, args := range [][]string{nil, {"-video"}} {
		c := exec.Command(path, args...)
		c.Env = append(os.Environ(), `DESKBUOY_FAKE_LINK={"kind":"on","url":"https://example.invalid"}`)
		in, err := c.StdinPipe()
		if err != nil {
			return "", err
		}
		out, err := c.StdoutPipe()
		if err != nil {
			return "", err
		}
		if err := c.Start(); err != nil {
			return "", err
		}
		timer := time.AfterFunc(20*time.Second, func() { c.Process.Kill() })
		if args == nil {
			line, err := bufio.NewReader(out).ReadString('\n')
			if err != nil || !strings.Contains(line, `"on"`) {
				c.Process.Kill()
				c.Wait()
				return "", fmt.Errorf("no answer (%v)", err)
			}
		}
		in.Close()
		err = c.Wait()
		if !timer.Stop() {
			return "", errors.New("it did not quit")
		}
		if err != nil {
			return "", err
		}
	}
	return "starts and quits", nil
}
