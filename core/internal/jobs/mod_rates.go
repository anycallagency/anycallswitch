package jobs

import (
	"context"
	"log"
	"time"

	"anycall-switch/internal/lerg"
)

// ModRates runs once per job tick for the rates module: it records the worker heartbeat (Import Jobs shows
// "worker not running" without it), starts and stops dated rates, and continues import jobs that are queued or
// whose worker stopped (for example after a restart). New imports start at once from the API; this is the safety net.
func (r *Runner) ModRates(ctx context.Context, now time.Time, set map[string]string) error {
	lerg.SetWorkerSeen(ctx, r.DB, now)
	if n, err := lerg.SweepDated(ctx, r.DB); err != nil {
		log.Printf("rates: dated rates: %v", err)
	} else if n > 0 {
		log.Printf("rates: %d dated rates started or stopped", n)
	}
	return lerg.Resume(ctx, r.DB, 20*time.Second)
}
