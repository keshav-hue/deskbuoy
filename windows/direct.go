package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

// addressServer tells the browser and the helper their own internet address. It never sees the picture.
var addressServer = func() string {
	if s, ok := os.LookupEnv("DESKBUOY_STUN"); ok {
		return s
	}
	return "stun:stun.cloudflare.com:3478"
}()

// directVideo is one session: a helper process that talks to one browser, see link/video.go. Ending the
// process ends the video at once.
type directVideo struct {
	queue chan []byte
	quit  context.CancelFunc
	once  sync.Once
}

// startDirect returns at once. onEvent gets the helper's messages by their letter (S, I, C, K, B), and 0
// when the session is over.
func startDirect(helper string, prepare func(*exec.Cmd), onEvent func(kind byte, content []byte)) *directVideo {
	ctx, cancel := context.WithCancel(context.Background())
	d := &directVideo{queue: make(chan []byte, 64), quit: cancel}
	c := exec.CommandContext(ctx, helper, "-video", "-stun", addressServer)
	prepare(c)
	go func() {
		defer onEvent(0, nil)
		defer d.stop()
		in, err := c.StdinPipe()
		if err != nil {
			return
		}
		out, err := c.StdoutPipe()
		if err == nil {
			err = c.Start()
		}
		if err != nil {
			logf("Could not start direct video: %v", err)
			return
		}
		go func() {
			defer in.Close()
			for {
				select {
				case <-ctx.Done():
					return
				case message := <-d.queue:
					if _, err := in.Write(message); err != nil {
						return
					}
				}
			}
		}()
		readHelper(bufio.NewReader(out), onEvent)
		d.stop()
		c.Wait()
	}()
	return d
}

func readHelper(out io.Reader, onEvent func(kind byte, content []byte)) {
	var head [5]byte
	for {
		if _, err := io.ReadFull(out, head[:]); err != nil {
			return
		}
		size := binary.BigEndian.Uint32(head[:4])
		if size < 1 || size > 1_000_000 {
			return
		}
		content := make([]byte, size-1)
		if _, err := io.ReadFull(out, content); err != nil {
			return
		}
		onEvent(head[4], content)
	}
}

func (d *directVideo) stop() { d.once.Do(d.quit) }

func (d *directVideo) send(kind byte, content ...[]byte) bool {
	size := 1
	for _, part := range content {
		size += len(part)
	}
	message := append(binary.BigEndian.AppendUint32(make([]byte, 0, 4+size), uint32(size)), kind)
	for _, part := range content {
		message = append(message, part...)
	}
	select {
	case d.queue <- message:
		return true
	default:
		return false
	}
}

var programStart = time.Now()

// video returns false if the picture was dropped because the helper is behind.
func (d *directVideo) video(at int64, picture []byte) bool {
	return len(d.queue) <= 4 && d.send('V', binary.BigEndian.AppendUint64(nil, uint64(at)), picture)
}
