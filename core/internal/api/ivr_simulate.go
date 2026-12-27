package api

// The simulator of the IVR builder: a walk through the flow on the screen, saved or not, with a pretend
// phone. It reads names from the database and changes nothing.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"anycall-switch/internal/ivr"
)

type simEvent struct {
	Step string `json:"step"`
	Kind string `json:"kind"` // play, note, ring, talked, noanswer, voicemail, menu
	Text string `json:"text"`
	IVR  int64  `json:"ivr_id,omitempty"` // the step belongs to this other IVR, not to the one on the screen
}

type simWait struct {
	Step string `json:"step"`
	Secs int    `json:"secs"`
}

// simPhone is ivr.Phone without a call.
type simPhone struct {
	now      time.Time
	keys     []string
	outcomes map[string]string // see ring
	rings    map[string]int
	st       *ivrStock
	self     int64
	flow     *ivr.Flow // the flow on the screen
	menu     int64     // the other IVR the caller is in now, 0 = the one on the screen
	cur      *ivr.Flow
	step     string // the step the last event was about
	events   []simEvent
	waiting  *simWait
}

func (p *simPhone) add(step, kind, text string) {
	p.step = step
	p.events = append(p.events, simEvent{step, kind, text, p.menu})
}

func (p *simPhone) Now() time.Time { return p.now }

func (p *simPhone) Play(s *ivr.Step, pr ivr.Prompt) bool {
	text := pr.Text
	switch {
	case pr.AudioID > 0:
		text = "Plays a recording that does not exist any more: the caller hears nothing."
		if c, has := p.st.clips[pr.AudioID]; has {
			text = fmt.Sprintf("Plays the recording %q (%d s).", c.name, c.seconds)
		}
	case pr.Empty():
		text = "The caller hears nothing."
	}
	p.add(s.ID, "play", text)
	return true
}

func (p *simPhone) Key(s *ivr.Step, pr ivr.Prompt, _ time.Duration) (string, bool) {
	p.Play(s, pr)
	if len(p.keys) == 0 {
		p.waiting = &simWait{s.ID, s.WaitSecs}
		return "", false
	}
	k := p.keys[0]
	p.keys = p.keys[1:]
	return k, true
}

func (p *simPhone) Connect(s *ivr.Step) ivr.Outcome {
	if s.Type == ivr.Queue && !s.Prompt.Empty() {
		p.Play(s, s.Prompt)
	}
	who := s.Number
	if s.Type != ivr.Forward {
		var names []string
		for _, m := range s.Members {
			if x, has := p.st.sip[m]; has && x.status == "active" {
				names = append(names, x.user)
			}
		}
		who = strings.Join(names, ", ")
	}
	switch {
	case who == "":
		p.add(s.ID, "noanswer", "There is nobody to ring.")
		return ivr.NoAnswer
	case s.Type == ivr.Queue:
		p.add(s.ID, "ring", fmt.Sprintf("Waits with music for up to %d seconds until one of these is free: %s.", s.WaitSecs, who))
	case s.Type == ivr.Forward:
		p.add(s.ID, "ring", fmt.Sprintf("Calls %s for up to %d seconds.", who, s.RingSecs))
	default:
		p.add(s.ID, "ring", fmt.Sprintf("Rings %s for up to %d seconds.", who, s.RingSecs))
	}
	if p.ring(s.ID) == "talked" {
		p.add(s.ID, "talked", "Answered.")
		return ivr.Talked
	}
	p.add(s.ID, "noanswer", "Nobody answered.")
	return ivr.NoAnswer
}

// ring is how the next ring of a step ends. Outcomes are named "<ivr id>:<step id>", because two IVRs can have
// equal step ids (0 = a new IVR without an id). A step that rings several times has its outcomes in order:
// "noanswer,talked". A ring without an outcome is not answered.
func (p *simPhone) ring(step string) string {
	id := p.menu
	if id == 0 {
		id = p.self
	}
	key := fmt.Sprintf("%d:%s", id, step)
	n := p.rings[key]
	p.rings[key]++
	if list := strings.Split(p.outcomes[key], ","); n < len(list) {
		return list[n]
	}
	return "noanswer"
}

func (p *simPhone) Record(s *ivr.Step) bool {
	if !s.Prompt.Empty() {
		p.Play(s, s.Prompt)
	}
	text := fmt.Sprintf("Records a message of up to %d seconds.", s.MaxSecs)
	if s.Email != "" {
		text += " Mails it to " + s.Email + "."
	}
	p.add(s.ID, "voicemail", text)
	return true
}

func (p *simPhone) Load(menuID int64) *ivr.Flow {
	name := "this IVR"
	f := p.flow
	if menuID != p.self {
		x := p.st.ivrs[menuID]
		if x == nil || !x.enabled {
			return nil
		}
		name, f = fmt.Sprintf("the IVR %q", x.name), x.flow
	}
	p.add(p.menuStep(menuID), "menu", "Goes on in "+name+".")
	if p.cur, p.menu = f, menuID; menuID == p.self {
		p.menu = 0
	}
	return f
}

// menuStep is the step of the current flow that leads to an IVR; the walk does not name it.
func (p *simPhone) menuStep(menuID int64) string {
	for _, s := range p.cur.Steps {
		if s.Type == ivr.Menu && s.MenuID == menuID {
			return s.ID
		}
	}
	return ""
}

// Note gets a line that starts with the name of its step.
func (p *simPhone) Note(text string) {
	step := ""
	for i := range p.cur.Steps {
		if s := &p.cur.Steps[i]; strings.HasPrefix(text, s.Name()+": ") && (step == "" || s.ID == p.step) {
			step = s.ID
		}
	}
	p.add(step, "note", text)
}

var reSimKey = regexp.MustCompile(`^[0-9*#]?$`)

func (a *API) ivrSimulate(w http.ResponseWriter, r *http.Request, s dscope) {
	var in struct {
		CustomerID int64             `json:"customer_id"`
		IVRID      int64             `json:"ivr_id"`
		Flow       json.RawMessage   `json:"flow"`
		Keys       []string          `json:"keys"`
		At         string            `json:"at"`
		Outcomes   map[string]string `json:"outcomes"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	cust, err := a.simCustomer(ctx, s, in.CustomerID, in.IVRID)
	if err != nil {
		a.ivrError(w, err)
		return
	}
	f, err := ivr.Parse(in.Flow)
	if err != nil {
		fail(w, http.StatusBadRequest, "The flow cannot be read.")
		return
	}
	if err := f.Clean(); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	for _, k := range in.Keys {
		if len(in.Keys) > 200 || !reSimKey.MatchString(k) {
			fail(w, http.StatusBadRequest, "Keys are 0 to 9, * and #, or empty for no key.")
			return
		}
	}
	for _, list := range in.Outcomes {
		for o := range strings.SplitSeq(list, ",") {
			if o != "talked" && o != "noanswer" {
				fail(w, http.StatusBadRequest, "An outcome is talked or noanswer.")
				return
			}
		}
	}
	now, good := simTime(in.At, f)
	if !good {
		fail(w, http.StatusBadRequest, "Write the time like 2026-12-28T10:30.")
		return
	}
	st, err := a.readStock(ctx, cust)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, simulate(f, st, in.IVRID, in.Keys, now, in.Outcomes))
}

func (a *API) simCustomer(ctx context.Context, s dscope, cust, id int64) (int64, error) {
	if id > 0 {
		x, err := a.ivrLoad(ctx, a.DB, s, id)
		if err != nil {
			return 0, err
		}
		return x.custID, nil
	}
	return a.ivrCustomer(ctx, s, cust)
}

// simTime reads the pretend time. One without a zone is the clock on the wall of the first office hours step.
func simTime(at string, f *ivr.Flow) (time.Time, bool) {
	if at = strings.TrimSpace(at); at == "" {
		return time.Now(), true
	}
	if t, err := time.Parse(time.RFC3339, at); err == nil {
		return t, true
	}
	loc := time.UTC
	for _, s := range f.Steps {
		if s.Type == ivr.Hours {
			if l, err := time.LoadLocation(s.TZ); err == nil {
				loc = l
			}
			break
		}
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, at, loc); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func simulate(f *ivr.Flow, st *ivrStock, self int64, keys []string, now time.Time, outcomes map[string]string) map[string]any {
	p := &simPhone{now: now, keys: keys, outcomes: outcomes, rings: map[string]int{}, st: st, self: self, flow: f, cur: f, events: []simEvent{}}
	ended := ivr.Walk(f, p)
	if p.waiting != nil {
		return map[string]any{"events": p.events, "waiting": p.waiting, "ended": ""}
	}
	return map[string]any{"events": p.events, "waiting": nil, "ended": ended}
}
