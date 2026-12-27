package ivr

import (
	"fmt"
	"time"
)

// Outcome of connecting a caller to somebody.
type Outcome int

const (
	NoAnswer Outcome = iota // nobody took the call: the flow goes on at "next"
	Talked                  // the call was answered and is over
	Gone                    // the caller hung up, or the line to Asterisk is gone
)

// Phone is the caller's side of a flow: a real call in the call engine, a pretend one in the simulator.
// Every method that returns alive=false ends the walk: the caller hung up or the call's time is up.
type Phone interface {
	Now() time.Time
	Play(s *Step, p Prompt) (alive bool)
	// Key plays the prompt, which a key interrupts, and waits for one key. "" = none in time.
	Key(s *Step, p Prompt, wait time.Duration) (key string, alive bool)
	Connect(s *Step) Outcome // sip, ring_group, queue, forward
	Record(s *Step) (alive bool)
	// Load gives another IVR of the same customer, or nil when it is gone or switched off.
	Load(menuID int64) *Flow
	Note(text string) // one line for the call's record
}

const (
	maxHops  = 200 // steps in one call
	maxMenus = 10  // IVRs opened one after the other without a key in between
)

// Walk runs a flow until the caller is connected, leaves, or the flow ends. It returns why it ended.
func Walk(f *Flow, ph Phone) string {
	cur, menus := f.Entry, 0
	for hop := 0; hop < maxHops; hop++ {
		s := f.Step(cur)
		if s == nil {
			return "The flow ended."
		}
		alive := true
		switch s.Type {
		case Announce:
			alive = ph.Play(s, s.Prompt)
			cur = s.Links[LinkNext]
		case Hours:
			if s.Open(ph.Now()) {
				ph.Note(s.Name() + ": open.")
				cur = s.Links[LinkOpen]
			} else {
				ph.Note(s.Name() + ": closed.")
				cur = s.Links[LinkClosed]
			}
		case Digits:
			var pressed bool
			cur, pressed, alive = askKey(s, ph)
			if pressed {
				menus = 0
			}
		case SIP, RingGroup, Queue, Forward:
			switch ph.Connect(s) {
			case Talked:
				return "Connected by " + s.Name() + "."
			case Gone:
				alive = false
			}
			cur = s.Links[LinkNext]
		case Voicemail:
			ph.Record(s)
			return "Ended in voicemail."
		case Menu:
			if menus++; menus > maxMenus {
				return "The IVRs lead to each other in a circle."
			}
			next := ph.Load(s.MenuID)
			if next == nil {
				ph.Note(s.Name() + ": that IVR is gone or switched off.")
				return "The flow ended."
			}
			f, cur = next, next.Entry
		case Hangup:
			if !s.Prompt.Empty() {
				ph.Play(s, s.Prompt)
			}
			return "Ended by the IVR."
		default:
			return "The flow ended."
		}
		if !alive {
			return "The caller hung up in " + s.Name() + "."
		}
	}
	return "The flow was too long."
}

// askKey plays a digits step until a key leads somewhere or the tries are used up.
func askKey(s *Step, ph Phone) (next string, pressed, alive bool) {
	last := ""
	for try := 1; try <= max(1, s.Tries); try++ {
		key, ok := ph.Key(s, s.Prompt, time.Duration(max(1, s.WaitSecs))*time.Second)
		if !ok {
			return "", false, false
		}
		last = key
		if key == "" {
			ph.Note(s.Name() + ": no key.")
			continue
		}
		to := s.Links[key]
		if to == "" {
			to = s.Links[LinkAny]
		}
		if to != "" {
			ph.Note(fmt.Sprintf("%s: key %s.", s.Name(), key))
			return to, true, true
		}
		ph.Note(fmt.Sprintf("%s: key %s is not in the menu.", s.Name(), key))
	}
	if last == "" {
		return s.Links[LinkNoKey], false, true
	}
	return s.Links[LinkBadKey], false, true
}
