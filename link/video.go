package main

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/interceptor/pkg/cc"
	"github.com/pion/interceptor/pkg/gcc"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

// Direct video: one process for one viewer. The Deskbuoy server starts it after a login and ends it by
// closing stdin, so the video can never outlive the login.
//
// Messages in both directions: length (4 bytes, big-endian, counts the type), type (1 byte), content.
const (
	msgSignal    = 'S' // JSON to or from the browser: an offer, an answer or a candidate
	msgVideo     = 'V' // from the app: time in microseconds (8 bytes), then one H.264 picture (Annex B)
	msgSound     = 'A' // from the app: 20 milliseconds of Opus sound
	msgInput     = 'I' // to the app: a mouse or keyboard message
	msgKey       = 'K' // to the app: the browser needs a complete picture
	msgBitrate   = 'B' // to the app: bits per second the connection can carry (4 bytes)
	msgConnected = 'C' // to the app: the browser is connected directly
)

const (
	maxMessage   = 8 << 20
	maxInput     = 4 << 10
	startBitrate = 2_500_000
	minBitrate   = 300_000
	maxBitrate   = 12_000_000
)

type pipe struct {
	mu  sync.Mutex
	out io.Writer
}

func (p *pipe) send(kind byte, content []byte) {
	message := make([]byte, 5, 5+len(content))
	binary.BigEndian.PutUint32(message, uint32(len(content)+1))
	message[4] = kind
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, err := p.out.Write(append(message, content...)); err != nil {
		os.Exit(0) // the app is gone
	}
}

func receive(in io.Reader) (byte, []byte, error) {
	var head [5]byte
	if _, err := io.ReadFull(in, head[:]); err != nil {
		return 0, nil, err
	}
	size := binary.BigEndian.Uint32(head[:4])
	if size < 1 || size > maxMessage {
		return 0, nil, errors.New("bad message size")
	}
	content := make([]byte, size-1)
	_, err := io.ReadFull(in, content)
	return head[4], content, err
}

type signal struct {
	Type      string                   `json:"type,omitempty"`
	SDP       string                   `json:"sdp,omitempty"`
	Candidate *webrtc.ICECandidateInit `json:"candidate,omitempty"`
}

func runVideo(in io.Reader, out io.Writer, stun string) error {
	app := &pipe{out: out}
	peer, track, sound, pace, err := newPeer(app, stun)
	if err != nil {
		return err
	}
	defer peer.Close()

	done := make(chan error, 2)
	peer.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		switch s {
		case webrtc.PeerConnectionStateConnected:
			app.send(msgConnected, nil)
		case webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateClosed:
			done <- errors.New("the direct connection ended")
		}
	})
	go func() { done <- serve(bufio.NewReaderSize(in, 1<<20), app, peer, track, sound, pace) }()
	return <-done
}

func newPeer(app *pipe, stun string) (*webrtc.PeerConnection, *webrtc.TrackLocalStaticRTP, *webrtc.TrackLocalStaticSample, *pacer, error) {
	h264 := webrtc.RTPCodecCapability{
		MimeType:    webrtc.MimeTypeH264,
		ClockRate:   90000,
		SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f",
		RTCPFeedback: []webrtc.RTCPFeedback{
			{Type: "nack"}, {Type: "nack", Parameter: "pli"}, {Type: "ccm", Parameter: "fir"},
		},
	}
	opus := webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2, SDPFmtpLine: "minptime=10;useinbandfec=1"}
	engine := &webrtc.MediaEngine{}
	if err := engine.RegisterCodec(webrtc.RTPCodecParameters{RTPCodecCapability: h264, PayloadType: 102}, webrtc.RTPCodecTypeVideo); err != nil {
		return nil, nil, nil, nil, err
	}
	if err := engine.RegisterCodec(webrtc.RTPCodecParameters{RTPCodecCapability: opus, PayloadType: 111}, webrtc.RTPCodecTypeAudio); err != nil {
		return nil, nil, nil, nil, err
	}
	// Measure how much the connection can carry, so the picture never piles up on the way.
	registry := &interceptor.Registry{}
	pace := newPacer(func(bits int) { app.send(msgBitrate, binary.BigEndian.AppendUint32(nil, uint32(bits))) })
	control, err := cc.NewInterceptor(func() (cc.BandwidthEstimator, error) {
		return gcc.NewSendSideBWE(gcc.SendSideBWEInitialBitrate(startBitrate), gcc.SendSideBWEPacer(pace),
			gcc.SendSideBWEMinBitrate(minBitrate), gcc.SendSideBWEMaxBitrate(maxBitrate))
	})
	if err != nil {
		return nil, nil, nil, nil, err
	}
	registry.Add(control)
	if err := webrtc.ConfigureTWCCHeaderExtensionSender(engine, registry); err != nil {
		return nil, nil, nil, nil, err
	}
	if err := webrtc.RegisterDefaultInterceptors(engine, registry); err != nil {
		return nil, nil, nil, nil, err
	}
	settings := webrtc.SettingEngine{}
	settings.SetICETimeouts(4*time.Second, 6*time.Second, time.Second)

	config := webrtc.Configuration{}
	if stun != "" {
		config.ICEServers = []webrtc.ICEServer{{URLs: []string{stun}}}
	}
	api := webrtc.NewAPI(webrtc.WithMediaEngine(engine), webrtc.WithInterceptorRegistry(registry), webrtc.WithSettingEngine(settings))
	peer, err := api.NewPeerConnection(config)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	track, err := webrtc.NewTrackLocalStaticRTP(h264, "screen", "deskbuoy")
	if err != nil {
		return nil, nil, nil, nil, err
	}
	sender, err := peer.AddTrack(track)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	// A stream of its own: otherwise browsers hold the picture back to match it with the sound.
	sound, err := webrtc.NewTrackLocalStaticSample(opus, "sound", "deskbuoy-sound")
	if err != nil {
		return nil, nil, nil, nil, err
	}
	soundSender, err := peer.AddTrack(sound)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	go func() {
		for {
			if _, _, err := soundSender.ReadRTCP(); err != nil {
				return
			}
		}
	}()
	go func() {
		for {
			packets, _, err := sender.ReadRTCP()
			if err != nil {
				return
			}
			for _, packet := range packets {
				switch packet.(type) {
				case *rtcp.PictureLossIndication, *rtcp.FullIntraRequest:
					app.send(msgKey, nil)
				}
			}
		}
	}()
	peer.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil {
			return
		}
		found := c.ToJSON()
		content, _ := json.Marshal(signal{Candidate: &found})
		app.send(msgSignal, content)
	})
	peer.OnDataChannel(func(channel *webrtc.DataChannel) {
		channel.OnMessage(func(m webrtc.DataChannelMessage) {
			text := string(m.Data)
			switch {
			case !m.IsString || len(m.Data) > maxInput:
			case strings.HasPrefix(text, "ping:"):
				channel.SendText(text)
			default:
				app.send(msgInput, m.Data)
			}
		})
	})
	return peer, track, sound, pace, nil
}

func serve(in io.Reader, app *pipe, peer *webrtc.PeerConnection, track *webrtc.TrackLocalStaticRTP, sound *webrtc.TrackLocalStaticSample, pace *pacer) error {
	packets := rtp.NewPacketizer(1200, 0, 0, &codecs.H264Payloader{}, rtp.NewRandomSequencer(), 90000)
	for {
		kind, content, err := receive(in)
		if err != nil {
			return nil // the app closed the session
		}
		if kind != msgSignal {
			pace.sent(len(content))
		}
		switch kind {
		case msgSignal:
			var s signal
			if err := json.Unmarshal(content, &s); err != nil {
				return err
			}
			if err := apply(s, app, peer); err != nil {
				return err
			}
		case msgSound:
			if err := sound.WriteSample(media.Sample{Data: content, Duration: 20 * time.Millisecond}); err != nil {
				log.Printf("sending sound: %v", err)
			}
		case msgVideo:
			if len(content) < 9 {
				continue
			}
			// Real capture times, because a still screen sends nothing for a while.
			stamp := uint32(binary.BigEndian.Uint64(content) * 9 / 100)
			for _, packet := range packets.Packetize(content[8:], 0) {
				packet.Timestamp = stamp
				if err := track.WriteRTP(packet); err != nil {
					log.Printf("sending video: %v", err)
				}
			}
		}
	}
}

func apply(s signal, app *pipe, peer *webrtc.PeerConnection) error {
	if s.Candidate != nil {
		// One unusable address is normal. The others may still work.
		if err := peer.AddICECandidate(*s.Candidate); err != nil {
			log.Printf("address from the browser: %v", err)
		}
		return nil
	}
	if s.Type != "offer" {
		return errors.New("expected an offer")
	}
	if err := peer.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: s.SDP}); err != nil {
		return err
	}
	answer, err := peer.CreateAnswer(nil)
	if err != nil {
		return err
	}
	// Send the answer before addresses are looked up, so the browser gets it first.
	content, _ := json.Marshal(signal{Type: "answer", SDP: answer.SDP})
	app.send(msgSignal, content)
	return peer.SetLocalDescription(answer)
}
