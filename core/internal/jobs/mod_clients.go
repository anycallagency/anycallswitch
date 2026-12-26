package jobs

import (
	"context"
	"time"
)

// ModClients runs once per job tick for the clients module: it clears reseller
// portal sessions that have ended and app sign-ins that expired long ago (a
// signed-out device stays listed for a year so App Users keeps counting the person).
func (r *Runner) ModClients(ctx context.Context, now time.Time, set map[string]string) error {
	if now.Minute()%10 != 0 {
		return nil
	}
	if _, err := r.DB.ExecContext(ctx, `DELETE FROM reseller_sessions WHERE expires_at < UTC_TIMESTAMP() LIMIT 5000`); err != nil {
		return err
	}
	_, err := r.DB.ExecContext(ctx, `DELETE FROM app_sessions WHERE expires_at < UTC_TIMESTAMP() - INTERVAL 365 DAY LIMIT 5000`)
	return err
}
