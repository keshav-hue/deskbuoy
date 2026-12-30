package main

import (
	"runtime"

	"github.com/pion/opus"
)

const (
	soundRate  = 48000
	soundFrame = soundRate / 50 // 20 ms
)

// soundSource gives what the PC plays: stereo, 48000 times a second.
type soundSource interface {
	// next waits for the next 20 ms and fills them in.
	next(frame []float32) error
	close()
}

func newSoundEncoder() (*opus.Encoder, error) {
	return opus.NewEncoder(opus.WithSampleRate(soundRate), opus.WithChannels(2), opus.WithBitrate(96_000),
		opus.WithApplication(opus.ApplicationAudio))
}

// sound needs the direct connection. It is off for every new connection until the viewer asks.
func (f *feed) sound(id int, on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v := f.viewer
	if v == nil || v.id != id || !v.isDirect || on == (v.soundStop != nil) {
		return
	}
	if !on {
		v.endSound()
		return
	}
	v.soundStop = make(chan struct{})
	go f.playSound(v.direct, v.soundStop)
}

// endSound must be called with the feed's lock held.
func (v *viewer) endSound() {
	if v.soundStop != nil {
		close(v.soundStop)
		v.soundStop = nil
	}
}

func (f *feed) playSound(to *directVideo, stop chan struct{}) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	from, err := f.newSound()
	if err != nil {
		logf("No sound: %v", err)
		return
	}
	defer from.close()
	encoder, err := newSoundEncoder()
	if err != nil {
		logf("The sound encoder could not start: %v", err)
		return
	}
	frame, packet := make([]float32, soundFrame*2), make([]byte, 1275)
	for {
		select {
		case <-stop:
			return
		default:
		}
		if err := from.next(frame); err != nil {
			logf("The sound stopped: %v", err)
			return
		}
		n, err := encoder.EncodeFloat32(frame, packet)
		if err != nil {
			logf("The sound encoder failed: %v", err)
			return
		}
		// Sound that cannot be sent in time is dropped, because late sound is worse than a short gap.
		if len(to.queue) <= 8 {
			to.send('A', packet[:n])
		}
	}
}
