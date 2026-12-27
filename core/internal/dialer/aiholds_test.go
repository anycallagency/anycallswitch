package dialer

import (
	"testing"
	"time"
)

func TestHoldShrinks(t *testing.T) {
	cases := []struct {
		answered            bool
		secs                int
		mins, incl, amt, du int64
	}{
		{false, 0, 0, 0, 0, 0},      // never answered: nothing is held
		{true, 5, 2, 2, 0, 0},       // one started minute and a spare one
		{true, 60, 2, 2, 0, 0},      // still the first
		{true, 121, 4, 2, 200, 100}, // the third started: 1 paid is due, 2 are held
		{true, 600, 5, 2, 300, 300}, // never more than was held
	}
	for _, c := range cases {
		h := Hold{Minutes: 5, Included: 2, Rate: 100, Amount: 300}
		if h.Due() != 0 {
			t.Fatal("a running call owes nothing yet")
		}
		h.shrink(c.answered, c.secs)
		if h.Minutes != c.mins || h.Included != c.incl || int64(h.Amount) != c.amt || int64(h.Due()) != c.du {
			t.Errorf("%+v: %+v due %d", c, h, h.Due())
		}
	}
}

func TestPickHold(t *testing.T) {
	t0 := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	ended := func(id int64, start, secs int) Hold {
		return Hold{ID: id, Started: at(start), Secs: secs, MaxSecs: 597, Minutes: AIMinutes(secs) + 1, Ended: true, Open: true}
	}
	missed := Hold{ID: 9, Started: t0, MaxSecs: 597, Ended: true}                                         // the agent never answered
	running := Hold{ID: 8, Started: t0, MaxSecs: 597, Minutes: 10, Open: true}                            // not over yet
	unreported := Hold{ID: 7, Started: t0, Secs: 597, MaxSecs: 597, Minutes: 10, Ended: true, Open: true} // its end was never reported
	cases := []struct {
		name string
		list []Hold
		secs int
		want int64
	}{
		{"the same call", []Hold{ended(1, 0, 118)}, 121, 1},
		{"a direct call beside a missed campaign call", []Hold{missed}, 300, 0},
		{"a direct call beside a short campaign call", []Hold{ended(1, 0, 20)}, 300, 0},
		{"the right one of two", []Hold{ended(1, 0, 20), ended(2, 30, 300)}, 298, 2},
		{"ended before running", []Hold{running, ended(1, 40, 50)}, 50, 1},
		{"wait for the running one", []Hold{running, missed}, 50, 8},
		{"no report of the end", []Hold{unreported}, 40, 7},
		{"none", nil, 40, 0},
	}
	for _, c := range cases {
		h, found := pickHold(c.list, at(2), c.secs)
		if h.ID != c.want || found != (c.want != 0) {
			t.Errorf("%s: hold %d", c.name, h.ID)
		}
		// whatever is chosen never makes the call cheaper than its minutes
		if found && h.Ended && AIMinutes(c.secs) > h.Minutes {
			t.Errorf("%s: %d minutes held for %d seconds", c.name, h.Minutes, c.secs)
		}
	}
}
