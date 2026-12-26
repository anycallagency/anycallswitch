package agi

import (
	"context"
	"time"
)

// Sample is one minute of traffic: the most calls at once, calls started,
// and the busiest second (calls per second).
type Sample struct {
	T     time.Time `json:"t"`
	Live  int       `json:"live"`
	Calls int       `json:"calls"`
	CPS   int       `json:"cps"`
}

const keepSamples = 7 * 24 * 60 // one week of minutes, about 400 KB

// noteStart counts a new call for the calls-per-second chart. Caller holds e.mu.
func (e *Engine) noteStart() {
	e.secStarts++
	e.cur.Calls++
}

// RunStats closes a sample every minute until ctx ends.
func (e *Engine) RunStats(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			e.mu.Lock()
			if n := len(e.live); n > e.cur.Live {
				e.cur.Live = n
			}
			if e.secStarts > e.cur.CPS {
				e.cur.CPS = e.secStarts
			}
			e.secStarts = 0
			min := now.UTC().Truncate(time.Minute)
			if e.cur.T.IsZero() {
				e.cur.T = min
			} else if min.After(e.cur.T) {
				e.samples = append(e.samples, e.cur)
				if len(e.samples) > keepSamples {
					e.samples = append(e.samples[:0], e.samples[len(e.samples)-keepSamples:]...)
				}
				e.cur = Sample{T: min, Live: len(e.live)}
			}
			e.mu.Unlock()
		}
	}
}

// Stats returns the minutes since `since`, plus the minute in progress.
func (e *Engine) Stats(since time.Time) []Sample {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []Sample{}
	for _, s := range e.samples {
		if !s.T.Before(since) {
			out = append(out, s)
		}
	}
	if !e.cur.T.IsZero() {
		out = append(out, e.cur)
	}
	return out
}
