package main

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

type appSide struct {
	t        *testing.T
	in       *io.PipeWriter
	messages chan [2]any
	done     chan error
}

func startVideo(t *testing.T) *appSide {
	inRead, inWrite := io.Pipe()
	outRead, outWrite := io.Pipe()
	a := &appSide{t: t, in: inWrite, messages: make(chan [2]any, 1000), done: make(chan error, 1)}
	go func() { a.done <- runVideo(inRead, outWrite, "") }()
	go func() {
		for {
			kind, content, err := receive(outRead)
			if err != nil {
				return
			}
			a.messages <- [2]any{kind, content}
		}
	}()
	t.Cleanup(func() { inWrite.Close() })
	return a
}

func (a *appSide) send(kind byte, content []byte) { (&pipe{out: a.in}).send(kind, content) }

func (a *appSide) ends() {
	a.t.Helper()
	select {
	case <-a.done:
	case <-time.After(5 * time.Second):
		a.t.Fatal("still running")
	}
}

func TestVideoAndInputGoThrough(t *testing.T) {
	a := startVideo(t)
	browser, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer browser.Close()
	browser.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly})
	browser.AddTransceiverFromKind(webrtc.RTPCodecTypeAudio, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly})
	heard := make(chan []byte, 10)
	channel, _ := browser.CreateDataChannel("input", nil)
	pong, stamps := make(chan string, 1), make(chan uint32, 10)
	channel.OnOpen(func() { channel.SendText("ping:7"); channel.SendText("click:1:2:left:1:-") })
	channel.OnMessage(func(m webrtc.DataChannelMessage) { pong <- string(m.Data) })
	browser.OnTrack(func(track *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		for {
			packet, _, err := track.ReadRTP()
			if err != nil {
				return
			}
			if track.Kind() == webrtc.RTPCodecTypeAudio {
				heard <- packet.Payload
				continue
			}
			if packet.Marker {
				stamps <- packet.Timestamp
			}
		}
	})
	offer, _ := browser.CreateOffer(nil)
	gathered := webrtc.GatheringCompletePromise(browser)
	browser.SetLocalDescription(offer)
	<-gathered
	content, _ := json.Marshal(signal{Type: "offer", SDP: browser.LocalDescription().SDP})
	a.send(msgSignal, content)

	var input string
	connected, limit := false, time.After(15*time.Second)
	for !connected || input == "" {
		select {
		case m := <-a.messages:
			switch m[0].(byte) {
			case msgSignal:
				var s signal
				json.Unmarshal(m[1].([]byte), &s)
				if s.Candidate != nil {
					browser.AddICECandidate(*s.Candidate)
				} else if err := browser.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: s.SDP}); err != nil {
					t.Fatal(err)
				}
			case msgConnected:
				connected = true
			case msgInput:
				input = string(m[1].([]byte))
			}
		case <-limit:
			t.Fatalf("no direct connection: connected=%v input=%q", connected, input)
		}
	}
	if input != "click:1:2:left:1:-" {
		t.Fatal(input)
	}
	if p := <-pong; p != "ping:7" {
		t.Fatal(p)
	}
	for _, at := range []uint64{1_000_000, 3_000_000} { // two pictures, two seconds apart
		picture := append(binary.BigEndian.AppendUint64(nil, at), 0, 0, 0, 1, 0x65)
		a.send(msgVideo, append(picture, make([]byte, 5000)...))
	}
	first, second := <-stamps, <-stamps
	if second-first != 180_000 {
		t.Fatalf("time between pictures: %d", second-first)
	}
	a.send(msgSound, []byte("opus packet"))
	select {
	case h := <-heard:
		if string(h) != "opus packet" {
			t.Fatalf("%q", h)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no sound")
	}
	a.in.Close()
	a.ends()
}

func TestBadSignalsEndOnlyThisSession(t *testing.T) {
	for name, content := range map[string]string{
		"not JSON": "{", "wrong type": `{"type":"answer","sdp":""}`, "bad SDP": `{"type":"offer","sdp":"v=0\r\nnonsense"}`, "empty": `{}`,
	} {
		t.Run(name, func(t *testing.T) {
			a := startVideo(t)
			a.send(msgSignal, []byte(content))
			a.ends()
		})
	}
}

func TestBadCandidateIsIgnored(t *testing.T) {
	a := startVideo(t)
	a.send(msgSignal, []byte(`{"candidate":{"candidate":"candidate:nonsense"}}`))
	select {
	case <-a.done:
		t.Fatal("ended")
	case <-time.After(300 * time.Millisecond):
	}
}
