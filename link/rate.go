package main

import (
	"math"
	"sync"
	"time"

	"github.com/pion/interceptor/pkg/gcc"
)

// steadyRate corrects the bandwidth estimate for screens that are often still.
//
// The estimator lowers its target to what arrived recently. When the screen is still almost nothing is sent,
// so one short network hiccup would make it believe that the connection carries almost nothing. A drop
// therefore only counts fully if we were really using the connection. Otherwise it is a small step down.
type steadyRate struct {
	current  float64
	raw      int
	changed  time.Time
	stepped  time.Time
	sent     float64 // bits, fading with a time constant of one second
	lastSent time.Time
}

func (r *steadyRate) fade(now time.Time) {
	r.sent *= math.Exp(-now.Sub(r.lastSent).Seconds())
	r.lastSent = now
}

func (r *steadyRate) add(bytes int, now time.Time) {
	r.fade(now)
	r.sent += float64(bytes * 8)
}

// next takes a new target from the estimator and returns the rate to use.
func (r *steadyRate) next(target int, now time.Time) int {
	r.fade(now)
	switch {
	case r.current == 0:
		r.current = float64(target)
	case target < r.raw && r.sent > 0.5*r.current:
		r.current = math.Min(r.current, float64(target))
	case target < r.raw:
		if now.Sub(r.stepped) > 500*time.Millisecond {
			r.current *= 0.85
			r.stepped = now
		}
	default:
		// Recover as fast as the estimator itself does: 8% a second.
		r.current *= math.Pow(1.08, math.Min(now.Sub(r.changed).Seconds(), 1))
	}
	r.current = math.Min(math.Max(r.current, float64(target)), maxBitrate)
	r.raw, r.changed = target, now
	return int(r.current)
}

// pacer spreads packets out at the corrected rate and tells the app about it.
type pacer struct {
	*gcc.LeakyBucketPacer
	mu     sync.Mutex
	rate   steadyRate
	report func(bits int)
}

func newPacer(report func(bits int)) *pacer {
	return &pacer{LeakyBucketPacer: gcc.NewLeakyBucketPacer(startBitrate), report: report}
}

func (p *pacer) SetTargetBitrate(target int) {
	p.mu.Lock()
	bits := p.rate.next(target, time.Now())
	p.mu.Unlock()
	p.LeakyBucketPacer.SetTargetBitrate(bits)
	p.report(bits)
}

func (p *pacer) sent(bytes int) {
	p.mu.Lock()
	p.rate.add(bytes, time.Now())
	p.mu.Unlock()
}
