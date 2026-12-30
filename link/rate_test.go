package main

import (
	"testing"
	"time"
)

// play sends `bits` per second for some seconds while the estimator reports a slowly rising target.
func play(r *steadyRate, now time.Time, seconds int, bits, target int) (time.Time, int) {
	for i := 0; i < seconds*10; i++ {
		now = now.Add(100 * time.Millisecond)
		r.add(bits/80, now)
		target += target / 150
		r.next(target, now)
	}
	return now, target
}

func TestStillScreenKeepsItsRate(t *testing.T) {
	r, now := &steadyRate{}, time.Now()
	now, _ = play(r, now, 5, 50_000, 5_000_000) // almost nothing is sent
	if got := r.next(300_000, now); got < 4_000_000 {
		t.Fatalf("one hiccup on a still screen lowered the rate to %d", got)
	}
}

func TestRealCongestionCountsAtOnce(t *testing.T) {
	r, now := &steadyRate{}, time.Now()
	now, _ = play(r, now, 5, 4_500_000, 5_000_000)
	if got := r.next(900_000, now); got != 900_000 {
		t.Fatalf("rate is %d although the connection is full", got)
	}
}

func TestRepeatedTroubleStillLowersTheRate(t *testing.T) {
	r, now, got := &steadyRate{}, time.Now(), 0
	now, _ = play(r, now, 5, 50_000, 5_000_000)
	for target := 900_000; target > 400_000; target -= 25_000 {
		now = now.Add(600 * time.Millisecond)
		got = r.next(target, now)
	}
	if got > 700_000 {
		t.Fatalf("rate is still %d after many drops", got)
	}
}

func TestRateRecoversAndHasALimit(t *testing.T) {
	r, now := &steadyRate{}, time.Now()
	now, _ = play(r, now, 5, 50_000, 5_000_000)
	before := r.next(300_000, now)
	_, _ = play(r, now, 60, 50_000, 300_000)
	if after := int(r.current); after < before || after > maxBitrate {
		t.Fatalf("from %d to %d", before, after)
	}
}
