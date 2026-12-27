package agi

import (
	"fmt"
	"log"
	"slices"
	"time"

	"anycall-switch/internal/ivr"
)

// Queues of an IVR: callers hear music until a SIP account of the queue is free. First come, first
// served: the first caller waiting is offered to all free accounts together. A caller behind him gets a turn
// while everybody before him is being connected and an account is free that is not rung for them.
// The order lives in memory; a restart of the switch ends the calls that wait (ivrcall.go).

// queueKey is one queue step of one IVR.
type queueKey struct {
	ivr  int64
	step string
}

// queueCaller is a caller in a queue. Guarded by Engine.mu.
type queueCaller struct {
	uid     string
	wake    chan struct{} // something changed: look again
	ringing bool          // accounts are being rung for him
	until   time.Time     // that is over by then: he talks, even if the manager connection did not tell
}

// Vars for tests.
var (
	queuePause = 3 * time.Second // between two offers to the same caller
	queueTick  = 5 * time.Second // look again this often, whatever happens
)

// waitingLocked counts the callers that are not talking yet. Caller holds e.mu.
func (e *Engine) waitingLocked(key queueKey, now time.Time) int {
	n := 0
	for _, c := range e.queues[key] {
		if !c.ringing || now.Before(c.until) {
			n++
		}
	}
	return n
}

// joinQueue adds a caller at the end, or returns false when the queue is full. A nil caller only asks.
func (e *Engine) joinQueue(key queueKey, c *queueCaller, most int) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.waitingLocked(key, time.Now()) >= most {
		return false
	}
	if c != nil {
		e.queues[key] = append(e.queues[key], c)
	}
	return true
}

// dropCaller takes a caller out of his queue. Caller holds e.mu.
func (e *Engine) dropCaller(uid string) {
	for key, list := range e.queues {
		i := slices.IndexFunc(list, func(c *queueCaller) bool { return c.uid == uid })
		if i < 0 {
			continue
		}
		if list = slices.Delete(list, i, i+1); len(list) == 0 {
			delete(e.queues, key)
		} else {
			e.queues[key] = list
		}
		return
	}
}

// wakeQueues lets every waiting caller look again. Caller holds e.mu.
func (e *Engine) wakeQueues() {
	for _, list := range e.queues {
		for _, c := range list {
			select {
			case c.wake <- struct{}{}:
			default:
			}
		}
	}
}

// lineFree says whether a SIP account is neither in a call the engine knows about nor being rung by an
// IVR. Caller holds e.mu.
func (e *Engine) lineFree(id int64, now time.Time) bool {
	if e.sipCh[id] > 0 {
		return false
	}
	for _, r := range e.rings {
		if now.Before(r.until) && slices.Contains(r.ids, id) {
			return false
		}
	}
	return true
}

// queueTurn says whether everybody before the caller is being connected. Caller holds e.mu.
func (e *Engine) queueTurn(key queueKey, c *queueCaller) bool {
	for _, before := range e.queues[key] {
		if before == c {
			return true
		}
		if !before.ringing {
			return false
		}
	}
	return false
}

func (p *ivrPhone) queue(st *ivr.Step) string {
	e, key := p.e, queueKey{p.id, st.ID}
	full := func() string {
		p.Note(fmt.Sprintf("%s: %s waiting already.", st.Name(), plural(st.MaxCalls, "caller")))
		return ""
	}
	if !e.joinQueue(key, nil, st.MaxCalls) {
		return full()
	}
	if _, alive := p.play(st, st.Prompt, ""); !alive {
		return "CANCEL"
	}
	c := &queueCaller{uid: p.live.uid, wake: make(chan struct{}, 1)}
	if !e.joinQueue(key, c, st.MaxCalls) {
		return full()
	}
	defer func() {
		e.mu.Lock()
		e.dropCaller(c.uid)
		e.wakeQueues()
		e.mu.Unlock()
	}()
	began := time.Now()
	end := began.Add(time.Duration(st.WaitSecs) * time.Second)
	p.music(true)
	next := began // not offered before this
	for {
		now := time.Now()
		if end.Sub(now) < time.Second {
			p.music(false)
			p.Note(fmt.Sprintf("%s: nobody free after %d seconds.", st.Name(), int(now.Sub(began).Seconds())))
			return ""
		}
		wait := min(end.Sub(now), queueTick)
		if now.Before(next) {
			wait = min(wait, next.Sub(now))
		} else if p.myTurn(key, c, st.Members) {
			list, err := p.members(st.Members)
			if err != nil {
				log.Printf("ivr %d: %v", p.id, err)
			} else if len(list) == 0 {
				p.music(false)
				p.Note(st.Name() + ": none of its SIP accounts is active.")
				return ""
			}
			secs := min(st.RingSecs, int(end.Sub(now).Seconds()))
			status := p.ring(list, secs, "m(default)", func(m member) bool {
				// asked again under the lock: another caller may have been faster
				if !e.queueTurn(key, c) || !e.lineFree(m.id, now) || e.lineFull(m) {
					return false
				}
				return true
			}, c)
			if status == "ANSWER" || !p.up() {
				return status
			}
			if status != "" {
				next = time.Now().Add(queuePause)
				p.music(true)
				continue
			}
		}
		if !p.s.idle(wait, c.wake) {
			return "CANCEL"
		}
	}
}

// myTurn says whether the caller can be offered to somebody now.
func (p *ivrPhone) myTurn(key queueKey, c *queueCaller, members []int64) bool {
	e, now := p.e, time.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.queueTurn(key, c) && slices.ContainsFunc(members, func(id int64) bool { return e.lineFree(id, now) })
}

func (p *ivrPhone) music(on bool) {
	if on {
		p.s.cmd(5*time.Second, "SET MUSIC on default")
	} else {
		p.s.cmd(5*time.Second, "SET MUSIC off")
	}
}
