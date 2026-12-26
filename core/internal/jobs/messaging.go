package jobs

import (
	"context"
	"log"
	"time"

	"anycall-switch/internal/anycall"
	"anycall-switch/internal/messaging"
)

// Messaging frees stuck SMS, asks providers about SMS still marked sent, asks eSIM suppliers about orders
// still waiting, and refreshes the Any Call link's prices once a day.
func (r *Runner) Messaging(ctx context.Context, now time.Time, set map[string]string) error {
	if err := messaging.Housekeeping(ctx, r.DB); err != nil {
		return err
	}
	if err := messaging.PollStatus(ctx, r.DB); err != nil {
		log.Printf("jobs: sms status: %v", err)
	}
	anycall.Daily(ctx, r.DB, set)
	return messaging.RefreshOrders(ctx, r.DB)
}
