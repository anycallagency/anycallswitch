package jobs

import (
	"testing"
	"time"

	"anycall-switch/internal/clock"
)

// The daily backup runs once on every day, also on the days the clocks change.
func TestBackupDue(t *testing.T) {
	defer clock.Set("")
	for _, zone := range []string{"", "Asia/Kolkata", "Europe/Berlin", "America/New_York", "America/Havana"} {
		if err := clock.Set(zone); err != nil {
			t.Fatal(err)
		}
		for _, hour := range []int{0, 2, 3, 23} {
			last, runs := "", 0
			from := clock.DayStart(time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC), 0)
			for now := from; now.Before(clock.DayStart(from, 365)); now = now.Add(5 * time.Minute) {
				if day := clock.Day(now); backupDue(now, hour) && last != day {
					last = day
					runs++
				}
			}
			if runs != 365 {
				t.Errorf("%q at %d: %d backups in 365 days", zone, hour, runs)
			}
		}
	}
}
