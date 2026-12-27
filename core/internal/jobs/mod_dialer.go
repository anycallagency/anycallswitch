package jobs

import (
	"context"
	"time"

	"anycall-switch/internal/anycall"
	"anycall-switch/internal/dialer"
)

// ModDialer runs once per job tick for the dialer module: it removes browser lines of
// disabled SIP accounts, renews AI plans, releases money held for AI calls nobody will charge and,
// every five minutes, copies AI agent calls from ElevenLabs and charges the finished ones.
func (r *Runner) ModDialer(ctx context.Context, now time.Time, set map[string]string) error {
	if _, err := dialer.CleanWebLines(ctx, r.DB); err != nil {
		return err
	}
	// AI plans: monthly fees that are due, and paused plans whose wallet now covers the fee
	if _, _, err := dialer.RenewPlans(ctx, r.DB, now); err != nil {
		return err
	}
	// money held for AI calls that will never be charged
	if err := dialer.ReleaseHolds(ctx, r.DB, now); err != nil {
		return err
	}
	// also with the AI provider "Off": that stops new agents, not the bill for calls already made
	if now.Minute()%5 != 0 {
		return nil
	}
	sctx, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	var err error
	if set["elevenlabs_api_key"] != "" {
		_, err = dialer.SyncAICalls(sctx, r.DB, dialer.NewElevenLabs(set), now)
	}
	// agents kept at Any Call (AI provider "Any Call"): their calls come from the account's AI call log
	if set["anycall_api_key"] != "" {
		if _, e := dialer.SyncAnyCallAI(sctx, r.DB, anycall.New(set["anycall_api_url"], set["anycall_api_key"]), now); e != nil && err == nil {
			err = e
		}
	}
	return err
}
