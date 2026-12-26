package jobs

import (
	"context"
	"strconv"
	"time"
)

// lastSecurityTidy limits the security housekeeping to once an hour.
var lastSecurityTidy time.Time

// ModSecurity runs once per job tick for the security module: it prunes old sign-in events and ended sessions
// (security_log_keep_days, default 180, 0 keeps them) and drops group links, screening overrides and
// pool assignments that point at deleted plans or customers.
func (r *Runner) ModSecurity(ctx context.Context, now time.Time, set map[string]string) error {
	if now.Sub(lastSecurityTidy) < time.Hour {
		return nil
	}
	lastSecurityTidy = now
	keep := 180
	if v, err := strconv.Atoi(set["security_log_keep_days"]); err == nil && v >= 0 {
		keep = v
	}
	if keep > 0 {
		cut := now.UTC().AddDate(0, 0, -keep)
		if _, err := r.DB.ExecContext(ctx, `DELETE FROM sec_login_events WHERE created_at < ? LIMIT 50000`, cut); err != nil {
			return err
		}
		if _, err := r.DB.ExecContext(ctx, `DELETE FROM sec_sessions WHERE created_at < ? AND (revoked_at IS NOT NULL OR expires_at IS NULL OR expires_at < ?) LIMIT 50000`, cut, cut); err != nil {
			return err
		}
	}
	for _, q := range []string{
		`DELETE FROM sec_group_links WHERE target='plan' AND target_id NOT IN (SELECT id FROM rate_plans)`,
		`DELETE FROM sec_group_links WHERE target='customer' AND target_id NOT IN (SELECT id FROM customers)`,
		`DELETE FROM sec_policy WHERE scope='plan' AND scope_id NOT IN (SELECT id FROM rate_plans)`,
		`DELETE FROM sec_policy WHERE scope='customer' AND scope_id NOT IN (SELECT id FROM customers)`,
		`UPDATE sec_policy SET pool_enabled=NULL, pool_id=NULL WHERE pool_id IS NOT NULL AND pool_id NOT IN (SELECT id FROM sec_pools)`,
	} {
		if _, err := r.DB.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}
