// Deskbuoy for Windows: see and control this PC from any web browser. The Mac app in ../host is the model
// for the login, the server and the messages; both use the same page.
package main

import (
	"io"
	"log"
	"os"
	"os/exec"
	"strings"
)

var (
	version           = "dev"
	output  io.Writer = os.Stdout
	// Broken requests from strangers are not worth a log line.
	quietLog = log.New(io.Discard, "", 0)
)

func port() string {
	if p := os.Getenv("PORT"); p != "" {
		return p
	}
	return "8797"
}

func main() {
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		if err := runCommand(os.Args[1]); err != nil {
			fail(err.Error())
		}
		return
	}
	if os.Getenv("DESKBUOY_FAKE") != "1" {
		runApp()
		return
	}
	if !hasLogin() {
		fail("No login yet. Run this first: Deskbuoy setup")
	}
	screens := &displays{list: fakeScreens}
	s := newServer(&feed{
		newSource:  func() source { return &fakeSource{displays: screens} },
		newEncoder: func(_, _, _ int) (encoder, error) { return fakeEncoder{}, nil },
		newDirect: func(onEvent func(byte, []byte)) *directVideo {
			return startDirect(os.Getenv("DESKBUOY_LINK"), func(*exec.Cmd) {}, onEvent)
		},
		newSound: func() (soundSource, error) { return &fakeSound{}, nil },
	}, newInput(fakeHands{screens}))
	s.displays, s.clipboard, s.picker = screens, &fakeClipboard{}, fakePicker{}
	s.locked = func() bool { return os.Getenv("DESKBUOY_FAKE_LOCKED") == "1" }
	l, err := s.listen(port())
	if err == nil {
		err = s.serve(l)
	}
	fail("Could not start: " + err.Error())
}
