package ivr

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

type fake struct {
	now    time.Time
	keys   []string // "" = none, "hangup" = the caller leaves
	talk   map[string]Outcome
	menus  map[int64]*Flow
	played []string
	notes  []string
}

func (p *fake) Now() time.Time { return p.now }
func (p *fake) Play(s *Step, pr Prompt) bool {
	p.played = append(p.played, pr.Text)
	return true
}
func (p *fake) Key(s *Step, pr Prompt, _ time.Duration) (string, bool) {
	p.played = append(p.played, pr.Text)
	if len(p.keys) == 0 {
		return "", true
	}
	k := p.keys[0]
	p.keys = p.keys[1:]
	return k, k != "hangup"
}
func (p *fake) Connect(s *Step) Outcome {
	p.notes = append(p.notes, "connect "+s.ID)
	return p.talk[s.ID]
}
func (p *fake) Record(s *Step) bool { p.notes = append(p.notes, "record "+s.ID); return true }
func (p *fake) Load(id int64) *Flow { return p.menus[id] }
func (p *fake) Note(t string)       { p.notes = append(p.notes, t) }

func shop() *Flow {
	return &Flow{Entry: "h", Steps: []Step{
		{ID: "h", Type: Hours, TZ: "America/New_York", Week: map[string][][2]string{"mon": {{"09:00", "17:00"}}, "fri": {{"22:00", "02:00"}}},
			Holidays: []string{"2026-12-28"}, Links: map[string]string{"open": "m", "closed": "v"}},
		{ID: "m", Type: Digits, Prompt: Prompt{Text: "Press 1"}, Tries: 2, Links: map[string]string{"1": "s", "2": "q", "timeout": "v", "invalid": "x"}},
		{ID: "s", Type: SIP, Members: []int64{7}, Links: map[string]string{"next": "v"}},
		{ID: "q", Type: Queue, Members: []int64{7, 8}, Links: map[string]string{"next": "v"}},
		{ID: "v", Type: Voicemail, Prompt: Prompt{Text: "Leave a message"}},
		{ID: "x", Type: Hangup, Prompt: Prompt{Text: "Bye"}},
	}}
}

func at(s string) time.Time {
	loc, _ := time.LoadLocation("America/New_York")
	t, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
	if err != nil {
		panic(err)
	}
	return t
}

func TestCleanAndProblems(t *testing.T) {
	f := shop()
	if err := f.Clean(); err != nil {
		t.Fatal(err)
	}
	if p := f.Problems(); len(p) != 0 {
		t.Fatalf("problems: %v", p)
	}
	if m := f.Step("m"); m.WaitSecs != 5 || m.Tries != 2 || f.Step("q").WaitSecs != 300 || f.Step("s").RingSecs != 30 {
		t.Fatalf("defaults: %+v", f.Steps)
	}
	bad := map[string]func(*Flow){
		"unknown type": func(f *Flow) { f.Steps[0].Type = "shell" },
		"same id":      func(f *Flow) { f.Steps[1].ID = "h" },
		"id":           func(f *Flow) { f.Steps[1].ID = "a b" },
		"entry":        func(f *Flow) { f.Entry = "nope" },
		"link target":  func(f *Flow) { f.Steps[1].Links["1"] = "nope" },
		"link name":    func(f *Flow) { f.Steps[1].Links["12"] = "s" },
		"link of type": func(f *Flow) { f.Steps[4].Links = map[string]string{"next": "x"} },
		"zone":         func(f *Flow) { f.Steps[0].TZ = "../etc/passwd" },
		"clock":        func(f *Flow) { f.Steps[0].Week["mon"] = [][2]string{{"9", "17"}} },
		"holiday":      func(f *Flow) { f.Steps[0].Holidays = []string{"25 Dec"} },
		"mail":         func(f *Flow) { f.Steps[4].Email = "a@b.c\nBcc: x@y.z" },
		"two sip":      func(f *Flow) { f.Steps[2].Members = []int64{1, 2} },
		"number":       func(f *Flow) { f.Steps[2] = Step{ID: "s", Type: Forward, Number: "1415@evil"} },
		"long text":    func(f *Flow) { f.Steps[1].Prompt.Text = strings.Repeat("a", maxText+1) },
	}
	for name, change := range bad {
		f := shop()
		change(f)
		if f.Clean() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	f = &Flow{Entry: "a", Steps: []Step{
		{ID: "a", Type: Announce, Prompt: Prompt{Text: "x"}, Links: map[string]string{"next": "b"}, Number: "1", Members: []int64{1}},
		{ID: "b", Type: Announce, Prompt: Prompt{Text: "y"}, Links: map[string]string{"next": "a"}},
		{ID: "c", Type: Forward, Number: "+1 (415) 555-0100"}}}
	if err := f.Clean(); err != nil {
		t.Fatal(err)
	}
	if f.Steps[0].Number != "" || f.Steps[0].Members != nil || f.Steps[2].Number != "14155550100" {
		t.Errorf("not cleaned: %+v", f.Steps)
	}
	if p := fmt.Sprint(f.Problems()); !strings.Contains(p, "circle") || !strings.Contains(p, "never reach") {
		t.Errorf("problems: %s", p)
	}
}

func TestOpen(t *testing.T) {
	h := shop().Step("h")
	for when, want := range map[string]bool{
		"2026-12-21 08:59": false, "2026-12-21 09:00": true, "2026-12-21 16:59": true, "2026-12-21 17:00": false,
		"2026-12-22 10:00": false, // Tuesday: no hours
		"2026-12-28 10:00": false, // closed date
		"2026-12-25 23:00": true, "2026-12-26 01:59": true, "2026-12-26 02:00": false, "2026-12-25 01:00": false,
	} {
		if got := h.Open(at(when)); got != want {
			t.Errorf("%s: open=%v", when, got)
		}
	}
	all := &Step{Type: Hours, TZ: "UTC", Week: map[string][][2]string{"mon": {{"00:00", "24:00"}}}}
	if !all.Open(time.Date(2026, 12, 21, 23, 59, 0, 0, time.UTC)) || all.Open(time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)) {
		t.Error("a whole day")
	}
}

func TestWalk(t *testing.T) {
	open := at("2026-12-21 10:00")
	run := func(p *fake) (string, string) {
		f := shop()
		if err := f.Clean(); err != nil {
			t.Fatal(err)
		}
		if p.now.IsZero() {
			p.now = open
		}
		return Walk(f, p), strings.Join(p.notes, "|")
	}
	for _, c := range []struct {
		name, end, notes string
		p                *fake
	}{
		{"key 1", "Connected by", "connect s", &fake{keys: []string{"1"}, talk: map[string]Outcome{"s": Talked}}},
		{"nobody", "Ended in voicemail", "connect s|record v", &fake{keys: []string{"1"}}},
		{"left", "hung up", "connect q", &fake{keys: []string{"2"}, talk: map[string]Outcome{"q": Gone}}},
		{"wrong then right", "Connected by", "not in the menu.|Menu keys: key 1.|connect s", &fake{keys: []string{"9", "1"}, talk: map[string]Outcome{"s": Talked}}},
		{"wrong twice", "Ended by the IVR", "key 9", &fake{keys: []string{"9", "9"}}},
		{"no key", "Ended in voicemail", "no key.|record v", &fake{}},
		{"hangup in menu", "hung up in Menu keys", "", &fake{keys: []string{"hangup"}}},
		{"closed", "Ended in voicemail", "closed.|record v", &fake{now: at("2026-12-22 10:00")}},
	} {
		end, notes := run(c.p)
		if !strings.Contains(end, c.end) || !strings.Contains(notes, c.notes) {
			t.Errorf("%s: %q, %q", c.name, end, notes)
		}
	}
	// two IVRs that open each other end instead of running for ever
	a, b := &Flow{Entry: "a", Steps: []Step{{ID: "a", Type: Menu, MenuID: 2}}}, &Flow{Entry: "b", Steps: []Step{{ID: "b", Type: Menu, MenuID: 1}}}
	if end := Walk(a, &fake{menus: map[int64]*Flow{1: a, 2: b}}); !strings.Contains(end, "circle") {
		t.Error(end)
	}
	loop := &Flow{Entry: "a", Steps: []Step{{ID: "a", Type: Announce, Links: map[string]string{"next": "a"}}}}
	if end := Walk(loop, &fake{}); !strings.Contains(end, "too long") {
		t.Error(end)
	}
}
