package clock

import (
	"strings"
	"testing"
	"time"
)

func with(t *testing.T, name string) {
	t.Helper()
	if err := Set(name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Set("") })
}

func at(s string) time.Time {
	t, err := time.Parse("2006-01-02 15:04:05", s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestNotChosenIsUTC(t *testing.T) {
	with(t, "")
	if got := DayStart(at("2026-12-28 23:59:59"), 0); !got.Equal(at("2026-12-28 00:00:00")) {
		t.Errorf("day start %v", got)
	}
	if got := SQLLocal("started_at", time.Time{}, time.Now()); got != "started_at" {
		t.Errorf("SQL changed without a zone: %s", got)
	}
	if got := Text(at("2026-12-27 09:05:00")); got != "2026-12-27 09:05 UTC" {
		t.Errorf("text %q", got)
	}
}

func TestDays(t *testing.T) {
	with(t, "Asia/Kolkata")
	late := at("2026-12-27 18:30:00") // 00:00 on the 28th in India
	if Day(late) != "2026-12-28" || Day(late.Add(-time.Second)) != "2026-12-27" {
		t.Errorf("India's midnight: %s, %s", Day(late), Day(late.Add(-time.Second)))
	}
	if got := DayStart(late, 0); !got.Equal(late) {
		t.Errorf("day start %v", got)
	}
	if got := MonthStart(at("2026-12-31 19:00:00")); !got.Equal(at("2026-12-31 18:30:00")) {
		t.Errorf("month start %v", got) // it is already January there
	}
	if got := Date(late); !got.Equal(at("2026-12-28 00:00:00")) {
		t.Errorf("date %v", got)
	}
	if got := Text(late); got != "2026-12-28 00:00 IST" {
		t.Errorf("text %q", got)
	}
	if got := SQLLocal("c", at("2026-01-01 00:00:00"), at("2026-12-01 00:00:00")); got != "(c + INTERVAL 19800 SECOND)" {
		t.Errorf("SQL %s", got)
	}
}

func TestSummerTime(t *testing.T) {
	with(t, "Europe/Berlin")
	if got := DayStart(at("2026-10-26 12:00:00"), -1); !got.Equal(at("2026-10-24 22:00:00")) {
		t.Errorf("the 25-hour day starts %v", got)
	}
	got := SQLLocal("c", at("2026-10-01 00:00:00"), at("2026-11-01 00:00:00"))
	if want := "(c + INTERVAL CASE WHEN c < '2026-10-25 01:00:00' THEN 7200 ELSE 3600 END SECOND)"; got != want {
		t.Errorf("SQL %s", got)
	}
	// a wild range must not make an endless expression
	if s := SQLLocal("c", time.Time{}, at("9999-01-01 00:00:00")); strings.Count(s, "WHEN") > 80 {
		t.Errorf("%d clock changes written", strings.Count(s, "WHEN"))
	}
}

// In every zone, each day starts at the first moment that carries its date.
func TestEveryDayStart(t *testing.T) {
	for _, name := range []string{"UTC", "Asia/Kolkata", "Africa/Cairo", "Asia/Beirut", "America/Santiago", "America/Havana", "America/Asuncion",
		"America/Scoresbysund", "Atlantic/Azores", "America/Sao_Paulo", "Asia/Tehran", "Asia/Amman", "Asia/Gaza", "Africa/Casablanca", "America/New_York",
		"Europe/London", "Europe/Kyiv", "Australia/Lord_Howe", "Pacific/Apia", "Pacific/Chatham", "Pacific/Kiritimati", "Asia/Kathmandu", "America/St_Johns"} {
		with(t, name)
		for d := at("2012-01-01 00:00:00"); d.Year() < 2032; d = d.AddDate(0, 0, 1) {
			want := d.Format(day)
			s, err := Parse(want)
			if err != nil || Day(s) != want || Day(s.Add(-time.Second)) >= want {
				t.Fatalf("%s: %s starts %v (local %v), a second earlier %s", name, want, s, s.In(Loc()), Day(s.Add(-time.Second)))
			}
		}
	}
}

func TestNames(t *testing.T) {
	with(t, "Asia/Calcutta") // the old name some browsers send
	for _, bad := range []string{"Mars/Base", "Local", "../etc/passwd", "IST+5"} {
		if Set(bad) == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	if Name() != "Asia/Calcutta" {
		t.Errorf("a refused name changed the zone to %q", Name())
	}
}
