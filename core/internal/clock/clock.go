// Package clock is the switch's own time zone (Settings > General > Time zone). The database keeps every
// moment in UTC; this package says where a day starts and ends, and writes times for people to read.
// Without a choice the zone is UTC, as it was before the setting existed.
package clock

import (
	"fmt"
	"strings"
	"sync/atomic"
	"time"
	_ "time/tzdata" // the zones must not depend on the server's own files
)

const day = "2006-01-02"
const sqlTime = "2006-01-02 15:04:05"

type zone struct {
	name string // "" while the admin has not chosen one
	loc  *time.Location
}

var current atomic.Pointer[zone]

func now() *zone {
	if z := current.Load(); z != nil {
		return z
	}
	return &zone{loc: time.UTC}
}

// Check says whether name is a time zone the switch knows ("" is: not chosen).
func Check(name string) error {
	if name == "" {
		return nil
	}
	if _, err := time.LoadLocation(name); err != nil || name == "Local" || len(name) > 64 {
		return fmt.Errorf("unknown time zone %q", name)
	}
	return nil
}

// Set changes the zone. An unknown name changes nothing.
func Set(name string) error {
	name = strings.TrimSpace(name)
	if z := current.Load(); z != nil && z.name == name {
		return nil
	}
	if err := Check(name); err != nil {
		return err
	}
	loc := time.UTC
	if name != "" {
		loc, _ = time.LoadLocation(name)
	}
	current.Store(&zone{name, loc})
	return nil
}

// Name is the chosen zone, "" while none is chosen.
func Name() string { return now().name }

// Label is the zone for a sentence: "UTC" while none is chosen.
func Label() string {
	if n := now().name; n != "" {
		return n
	}
	return "UTC"
}

func Loc() *time.Location { return now().loc }

// start is the first moment of a calendar day in loc. Some zones change their clocks at midnight, so a day
// may begin at 01:00, or have two midnights: the first one counts.
func start(y int, m time.Month, d int, loc *time.Location) time.Time {
	want := time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Format(day)
	t := time.Date(y, m, d, 0, 0, 0, 0, loc)
	if t.Format(day) < want { // midnight was skipped: the day starts at the change
		if _, end := t.ZoneBounds(); !end.IsZero() {
			t = end
		}
		return t.UTC()
	}
	if from, _ := t.ZoneBounds(); !from.IsZero() {
		if t.Format("15:04:05") != "00:00:00" && from.Format(day) == want { // skipped, seen from the other side
			return from.UTC()
		}
		_, off := from.Add(-time.Second).Zone()
		first := time.Date(y, m, d, 0, 0, 0, 0, time.FixedZone("", off))
		if first.Before(from) && first.Before(t) && first.In(loc).Format(day) == want {
			return first.UTC()
		}
	}
	return t.UTC()
}

// DayStart is the first moment (in UTC) of the day that is n days after the day t falls on.
func DayStart(t time.Time, n int) time.Time {
	y, m, d := t.In(Loc()).Date()
	return start(y, m, d+n, Loc())
}

// MonthStart is the first moment (in UTC) of the month t falls in.
func MonthStart(t time.Time) time.Time {
	y, m, _ := t.In(Loc()).Date()
	return start(y, m, 1, Loc())
}

// Server is the clock calling hours run on: the chosen zone or, until one is chosen, the server's own.
func Server() *time.Location {
	if Name() == "" {
		return time.Local
	}
	return Loc()
}

// Parse reads a calendar day, "2027-01-31", as its first moment (in UTC).
func Parse(v string) (time.Time, error) {
	t, err := time.Parse(day, v)
	if err != nil {
		return t, err
	}
	return start(t.Year(), t.Month(), t.Day(), Loc()), nil
}

// Day is the calendar day t falls on, "2027-01-31".
func Day(t time.Time) string { return t.In(Loc()).Format(day) }

// Date is that calendar day as a plain date (midnight UTC), for DATE columns and counting with days.
func Date(t time.Time) time.Time {
	y, m, d := t.In(Loc()).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// Text writes a moment for people: "2027-01-31 14:05 UTC", "2027-01-31 19:35 IST".
func Text(t time.Time) string {
	t = t.In(Loc())
	abbr, _ := t.Zone()
	if abbr == "" || abbr[0] == '+' || abbr[0] == '-' { // zones without a short name of their own
		abbr = "UTC" + t.Format("-07:00")
	}
	return t.Format("2006-01-02 15:04") + " " + abbr
}

// ---------------------------------------------------------------- SQL

// SQLDayStart is the first moment of the day n days before today, as a quoted SQL time.
func SQLDayStart(n int) string { return "'" + DayStart(time.Now(), -n).Format(sqlTime) + "'" }

// SQLMonthStart is the first moment of this month, as a quoted SQL time.
func SQLMonthStart() string { return "'" + MonthStart(time.Now()).Format(sqlTime) + "'" }

// SQLToday is today's date, as a quoted SQL date.
func SQLToday() string { return "'" + Day(time.Now()) + "'" }

// SQLLocal is a UTC time column as the clock on the wall showed it, for grouping rows by day or month. Only
// rows between from and to are read, so only the clock changes in that range are written out.
func SQLLocal(col string, from, to time.Time) string {
	loc := Loc()
	if loc == time.UTC {
		return col
	}
	if low := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC); from.Before(low) {
		from = low
	}
	if high := time.Now().AddDate(1, 0, 0); to.After(high) {
		to = high
	}
	var cases strings.Builder
	t := from.In(loc)
	_, off := t.Zone()
	for {
		_, end := t.ZoneBounds()
		if end.IsZero() || !end.Before(to) {
			break
		}
		if _, next := end.Zone(); next != off {
			fmt.Fprintf(&cases, " WHEN %s < '%s' THEN %d", col, end.UTC().Format(sqlTime), off)
			off = next
		}
		t = end
	}
	if cases.Len() == 0 {
		return fmt.Sprintf("(%s + INTERVAL %d SECOND)", col, off)
	}
	return fmt.Sprintf("(%s + INTERVAL CASE%s ELSE %d END SECOND)", col, cases.String(), off)
}
