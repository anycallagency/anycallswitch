// Package ivr is the voice menu (IVR) of an incoming number: the flow a customer draws, the check of a
// flow before it is saved, and the walk through it. The call engine and the simulator in the panel use
// the same walk, so what the simulator shows is what a caller hears.
package ivr

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // office hours must not depend on the server's own time zone files
)

// Step types.
const (
	Announce  = "announce"   // play a prompt, go on
	Hours     = "hours"      // office hours: open or closed
	Digits    = "digits"     // play a prompt and wait for one key
	SIP       = "sip"        // ring one SIP account
	RingGroup = "ring_group" // ring several SIP accounts together
	Queue     = "queue"      // wait with music until somebody is free
	Forward   = "forward"    // call an outside phone number
	Voicemail = "voicemail"  // take a message
	Menu      = "menu"       // go on in another IVR of the same customer
	Hangup    = "hangup"     // end the call, after an optional prompt
)

// Link names. A key of a digits step is linked as "1", "*", "#", or "any" for every key without its own.
const (
	LinkNext    = "next"    // announce; also sip, ring_group, queue and forward when nobody answered
	LinkOpen    = "open"    // hours
	LinkClosed  = "closed"  // hours
	LinkAny     = "any"     // digits: any other key
	LinkNoKey   = "timeout" // digits: no key after all tries
	LinkBadKey  = "invalid" // digits: a wrong key after all tries
	maxSteps    = 60
	maxMembers  = 20
	maxText     = 1000
	maxHolidays = 100
)

// Prompt is what a caller hears: a recording of the customer, or a text read by a computer voice.
type Prompt struct {
	AudioID int64  `json:"audio_id,omitempty"`
	Text    string `json:"text,omitempty"`
}

func (p Prompt) Empty() bool { return p.AudioID == 0 && strings.TrimSpace(p.Text) == "" }

// TextKey names the recording made from a prompt's text.
func TextKey(text string) string {
	h := sha256.Sum256([]byte(strings.TrimSpace(text)))
	return hex.EncodeToString(h[:16])
}

// Step is one box of the flow. Only the fields of its type are used.
type Step struct {
	ID    string            `json:"id"`
	Type  string            `json:"type"`
	Label string            `json:"label,omitempty"`
	X     int               `json:"x"`
	Y     int               `json:"y"`
	Links map[string]string `json:"links,omitempty"` // link name -> step id

	Prompt Prompt `json:"prompt"` // announce, digits, voicemail, hangup; for a queue: said before the music

	WaitSecs int `json:"wait_secs,omitempty"` // digits: wait for a key; queue: longest wait
	Tries    int `json:"tries,omitempty"`     // digits: how often the prompt is played

	Members  []int64 `json:"members,omitempty"`   // sip (one), ring_group, queue: SIP account ids
	RingSecs int     `json:"ring_secs,omitempty"` // sip, ring_group, queue (each try), forward
	MaxCalls int     `json:"max_calls,omitempty"` // queue: callers waiting at once

	Number string `json:"number,omitempty"` // forward

	MaxSecs int    `json:"max_secs,omitempty"` // voicemail: longest message
	Email   string `json:"email,omitempty"`    // voicemail: also mail the message here

	MenuID int64 `json:"menu_id,omitempty"` // menu

	TZ       string                 `json:"tz,omitempty"`       // hours
	Week     map[string][][2]string `json:"week,omitempty"`     // hours: mon..sun -> [["09:00","17:00"], …]
	Holidays []string               `json:"holidays,omitempty"` // hours: closed on these dates (YYYY-MM-DD)
}

// Flow is what is saved in ivrs.flow.
type Flow struct {
	Entry string `json:"entry"`
	Steps []Step `json:"steps"`
}

func (f *Flow) Step(id string) *Step {
	if id == "" {
		return nil
	}
	for i := range f.Steps {
		if f.Steps[i].ID == id {
			return &f.Steps[i]
		}
	}
	return nil
}

func Parse(raw []byte) (*Flow, error) {
	var f Flow
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("the flow cannot be read: %w", err)
	}
	return &f, nil
}

var (
	reID    = regexp.MustCompile(`^[a-z0-9]{1,12}$`)
	reKey   = regexp.MustCompile(`^[0-9*#]$`)
	reClock = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$|^24:00$`)
	reMail  = regexp.MustCompile(`^[^@\s<>",;]+@[^@\s<>",;]+\.[^@\s<>",;]+$`)
	reNum   = regexp.MustCompile(`^[0-9]{5,20}$`)
)

// Days are the keys of Step.Week, in order.
var Days = []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}

func linkOK(typ, name string) bool {
	switch typ {
	case Announce, SIP, RingGroup, Queue, Forward:
		return name == LinkNext
	case Hours:
		return name == LinkOpen || name == LinkClosed
	case Digits:
		return reKey.MatchString(name) || name == LinkAny || name == LinkNoKey || name == LinkBadKey
	}
	return false
}

func within(v *int, def, lo, hi int) {
	if *v == 0 {
		*v = def
	}
	*v = max(lo, min(hi, *v))
}

// Clean puts a flow from a browser in order: defaults, limits, and nothing a step's type does not use.
// It refuses what cannot work at all. A half-drawn flow is fine; Problems lists what is still missing.
func (f *Flow) Clean() error {
	if len(f.Steps) > maxSteps {
		return fmt.Errorf("An IVR can have up to %d steps.", maxSteps)
	}
	seen := map[string]bool{}
	for i := range f.Steps {
		id := f.Steps[i].ID
		if !reID.MatchString(id) || seen[id] {
			return errors.New("The flow has a step without its own id.")
		}
		seen[id] = true
	}
	if f.Entry != "" && !seen[f.Entry] {
		return errors.New("The first step is not part of the flow.")
	}
	for i := range f.Steps {
		in := f.Steps[i]
		s := Step{ID: in.ID, Type: in.Type, Label: cut(strings.TrimSpace(in.Label), 60),
			X: max(-20000, min(20000, in.X)), Y: max(-20000, min(20000, in.Y)), Links: map[string]string{}}
		for name, to := range in.Links {
			if to == "" {
				continue
			}
			if !linkOK(in.Type, name) || !seen[to] {
				return fmt.Errorf("%s: a line leads to a step that does not exist.", in.Name())
			}
			s.Links[name] = to
		}
		prompt := in.Prompt
		prompt.Text = strings.TrimSpace(prompt.Text)
		if len([]rune(prompt.Text)) > maxText {
			return fmt.Errorf("%s: keep the text under %d characters.", in.Name(), maxText)
		}
		if prompt.AudioID < 0 {
			prompt.AudioID = 0
		}
		if prompt.AudioID > 0 {
			prompt.Text = ""
		}
		members := func(most int) error {
			for _, id := range in.Members {
				if id > 0 && !slices.Contains(s.Members, id) {
					s.Members = append(s.Members, id)
				}
			}
			if len(s.Members) > most {
				return fmt.Errorf("%s: up to %d SIP accounts.", in.Name(), most)
			}
			return nil
		}
		s.RingSecs, s.WaitSecs, s.Tries, s.MaxCalls, s.MaxSecs = in.RingSecs, in.WaitSecs, in.Tries, in.MaxCalls, in.MaxSecs
		used := func(ring, wait, tries, calls, secs bool) {
			keep := func(on bool, v *int) {
				if !on {
					*v = 0
				}
			}
			keep(ring, &s.RingSecs)
			keep(wait, &s.WaitSecs)
			keep(tries, &s.Tries)
			keep(calls, &s.MaxCalls)
			keep(secs, &s.MaxSecs)
		}
		switch in.Type {
		case Announce, Hangup:
			s.Prompt = prompt
			used(false, false, false, false, false)
		case Digits:
			s.Prompt = prompt
			used(false, true, true, false, false)
			within(&s.WaitSecs, 5, 1, 30)
			within(&s.Tries, 3, 1, 10)
		case SIP:
			if err := members(1); err != nil {
				return err
			}
			used(true, false, false, false, false)
			within(&s.RingSecs, 30, 5, 120)
		case RingGroup:
			if err := members(maxMembers); err != nil {
				return err
			}
			used(true, false, false, false, false)
			within(&s.RingSecs, 30, 5, 120)
		case Queue:
			if err := members(maxMembers); err != nil {
				return err
			}
			s.Prompt = prompt
			used(true, true, false, true, false)
			within(&s.RingSecs, 20, 5, 60)
			within(&s.WaitSecs, 300, 10, 3600)
			within(&s.MaxCalls, 10, 1, 100)
		case Forward:
			s.Number = digitsOnly(in.Number)
			if s.Number != "" && !reNum.MatchString(s.Number) {
				return fmt.Errorf("%s: give a full phone number with country code, like 14155550100.", in.Name())
			}
			used(true, false, false, false, false)
			within(&s.RingSecs, 60, 5, 120)
		case Voicemail:
			s.Prompt = prompt
			used(false, false, false, false, true)
			within(&s.MaxSecs, 120, 5, 300)
			if s.Email = strings.TrimSpace(in.Email); s.Email != "" && (len(s.Email) > 160 || !reMail.MatchString(s.Email)) {
				return fmt.Errorf("%s: this is not an email address.", in.Name())
			}
		case Menu:
			s.MenuID = max(0, in.MenuID)
			used(false, false, false, false, false)
		case Hours:
			used(false, false, false, false, false)
			if s.TZ = strings.TrimSpace(in.TZ); s.TZ == "" {
				s.TZ = "UTC"
			}
			if _, err := time.LoadLocation(s.TZ); err != nil || s.TZ == "Local" {
				return fmt.Errorf("%s: the time zone %q is not known.", in.Name(), cut(s.TZ, 40))
			}
			s.Week = map[string][][2]string{}
			for _, d := range Days {
				for _, r := range in.Week[d] {
					if !reClock.MatchString(r[0]) || !reClock.MatchString(r[1]) || r[0] == "24:00" || r[0] == r[1] {
						return fmt.Errorf("%s: write opening hours like 09:00 and 17:00.", in.Name())
					}
					if len(s.Week[d]) >= 6 {
						return fmt.Errorf("%s: up to 6 opening times a day.", in.Name())
					}
					s.Week[d] = append(s.Week[d], r)
				}
			}
			for _, h := range in.Holidays {
				if _, err := time.Parse("2006-01-02", h); err != nil {
					return fmt.Errorf("%s: write closed dates like 2026-12-25.", in.Name())
				}
				if !slices.Contains(s.Holidays, h) {
					s.Holidays = append(s.Holidays, h)
				}
			}
			if len(s.Holidays) > maxHolidays {
				return fmt.Errorf("%s: up to %d closed dates.", in.Name(), maxHolidays)
			}
			slices.Sort(s.Holidays)
		default:
			return errors.New("The flow has a step of an unknown type.")
		}
		f.Steps[i] = s
	}
	return nil
}

// Problem is something a caller would run into.
type Problem struct {
	Step string `json:"step"`
	Text string `json:"text"`
}

// Problems lists what is missing in a cleaned flow. A flow with problems can be saved, but a number
// cannot be pointed at it and it cannot be switched on.
func (f *Flow) Problems() []Problem {
	out := []Problem{}
	add := func(s *Step, text string) { out = append(out, Problem{s.ID, s.Name() + ": " + text}) }
	if f.Step(f.Entry) == nil {
		return append(out, Problem{"", "Choose the first step of the call."})
	}
	reach := map[string]bool{}
	var visit func(id string)
	visit = func(id string) {
		s := f.Step(id)
		if s == nil || reach[id] {
			return
		}
		reach[id] = true
		for _, to := range s.Links {
			visit(to)
		}
	}
	visit(f.Entry)
	for i := range f.Steps {
		s := &f.Steps[i]
		if !reach[s.ID] {
			add(s, "no line leads here, so callers never reach it.")
			continue
		}
		switch s.Type {
		case Announce:
			if s.Prompt.Empty() {
				add(s, "choose a recording or write a text.")
			}
		case Digits:
			keys := 0
			for name := range s.Links {
				if name == LinkAny || reKey.MatchString(name) {
					keys++
				}
			}
			if keys == 0 {
				add(s, "connect at least one key.")
			}
			if s.Prompt.Empty() {
				add(s, "choose a recording or write a text, or callers hear nothing.")
			}
		case SIP, RingGroup, Queue:
			if len(s.Members) == 0 {
				add(s, "choose a SIP account.")
			}
		case Forward:
			if s.Number == "" {
				add(s, "give the phone number.")
			}
		case Menu:
			if s.MenuID == 0 {
				add(s, "choose the IVR to go to.")
			}
		case Hours:
			open := 0
			for _, r := range s.Week {
				open += len(r)
			}
			if open == 0 {
				add(s, "set opening hours; now it is always closed.")
			}
			if s.Links[LinkOpen] == "" {
				add(s, "connect what happens when you are open.")
			}
		}
	}
	// a circle of steps that need nothing from the caller would run for ever
	if s := f.endless(); s != nil {
		add(s, "these steps go round in a circle without waiting for a key.")
	}
	return out
}

// endless finds a circle in which no step waits for the caller or takes time by itself.
func (f *Flow) endless() *Step {
	state := map[string]int{}
	var bad *Step
	var visit func(id string)
	visit = func(id string) {
		s := f.Step(id)
		if s == nil || bad != nil || (s.Type != Announce && s.Type != Hours) {
			return
		}
		switch state[id] {
		case 1:
			bad = s
			return
		case 2:
			return
		}
		state[id] = 1
		for _, to := range s.Links {
			visit(to)
		}
		state[id] = 2
	}
	for i := range f.Steps {
		visit(f.Steps[i].ID)
	}
	return bad
}

// Refs are the things of the customer a flow uses. The API checks that each belongs to the customer.
type Refs struct {
	SIP, Audio, Menus []int64
	Texts             []string // prompts a voice must be made for
}

func (f *Flow) Refs() Refs {
	var r Refs
	add := func(list *[]int64, id int64) {
		if id > 0 && !slices.Contains(*list, id) {
			*list = append(*list, id)
		}
	}
	for _, s := range f.Steps {
		for _, m := range s.Members {
			add(&r.SIP, m)
		}
		add(&r.Menus, s.MenuID)
		add(&r.Audio, s.Prompt.AudioID)
		if t := strings.TrimSpace(s.Prompt.Text); t != "" && s.Prompt.AudioID == 0 && !slices.Contains(r.Texts, t) {
			r.Texts = append(r.Texts, t)
		}
	}
	return r
}

var typeNames = map[string]string{Announce: "Announcement", Hours: "Office hours", Digits: "Menu keys", SIP: "SIP account",
	RingGroup: "Ring group", Queue: "Queue", Forward: "Forward", Voicemail: "Voicemail", Menu: "Other IVR", Hangup: "Hang up"}

// Name is the step's label, or its type in words.
func (s *Step) Name() string {
	if s.Label != "" {
		return s.Label
	}
	if n := typeNames[s.Type]; n != "" {
		return n
	}
	return "Step"
}

// Open says whether an hours step is open at t. A range that ends before it starts goes past midnight
// and belongs to the day it starts on. A closed date closes the ranges that start on it.
func (s *Step) Open(t time.Time) bool {
	loc, err := time.LoadLocation(s.TZ)
	if err != nil {
		loc = time.UTC
	}
	t = t.In(loc)
	clock := t.Format("15:04")
	on := func(day time.Time, f func(from, to string) bool) bool {
		if slices.Contains(s.Holidays, day.Format("2006-01-02")) {
			return false
		}
		for _, r := range s.Week[strings.ToLower(day.Format("Mon"))] {
			if f(r[0], r[1]) {
				return true
			}
		}
		return false
	}
	y, m, d := t.Date()
	noon := time.Date(y, m, d, 12, 0, 0, 0, loc) // a day back from noon is always yesterday, also when clocks change
	return on(noon, func(from, to string) bool {
		if to > from {
			return clock >= from && clock < to
		}
		return clock >= from
	}) || on(noon.AddDate(0, 0, -1), func(from, to string) bool { return to < from && clock < to })
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func digitsOnly(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		if strings.ContainsRune(" +-().", r) {
			return -1
		}
		return 'x' // anything else is not a phone number: Clean refuses it
	}, strings.TrimSpace(s))
}
