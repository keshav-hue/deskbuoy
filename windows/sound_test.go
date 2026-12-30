package main

import (
	"math"
	"testing"

	"github.com/pion/opus"
)

// The tone must come out of the decoder as the same tone, at about the same loudness.
func TestSound(t *testing.T) {
	encoder, err := newSoundEncoder()
	if err != nil {
		t.Fatal(err)
	}
	decoder, err := opus.NewDecoderWithOutput(soundRate, 2)
	if err != nil {
		t.Fatal(err)
	}
	frame, packet, at := make([]float32, soundFrame*2), make([]byte, 1275), 0
	crossings, energy, samples, bytes, last := 0, 0.0, 0, 0, float32(0)
	for i := range 100 {
		for j := 0; j < len(frame); j += 2 {
			frame[j] = float32(math.Sin(float64(at)*2*math.Pi*440/soundRate)) * 0.3
			frame[j+1] = frame[j]
			at++
		}
		n, err := encoder.EncodeFloat32(frame, packet)
		if err != nil {
			t.Fatal(err)
		}
		bytes += n
		out := make([]float32, 5760*2)
		if _, _, err := decoder.DecodeFloat32(packet[:n], out); err != nil {
			t.Fatal(err)
		}
		if i < 5 {
			continue
		}
		for j := 0; j < soundFrame*2; j += 2 {
			if last < 0 && out[j] >= 0 {
				crossings++
			}
			last = out[j]
			energy += float64(last * last)
			samples++
		}
	}
	tone := float64(crossings) * soundRate / float64(samples)
	loudness := math.Sqrt(energy/float64(samples)) * math.Sqrt2
	if tone < 435 || tone > 445 || loudness < 0.27 || loudness > 0.33 {
		t.Errorf("got %.0f Hz with loudness %.2f", tone, loudness)
	}
	t.Logf("%.0f Hz, loudness %.2f, %d kbit/s", tone, loudness, bytes*8/2000)
}
