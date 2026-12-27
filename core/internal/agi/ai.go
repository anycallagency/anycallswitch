package agi

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/dialer"
	"anycall-switch/internal/money"
	"anycall-switch/internal/rating"
	"anycall-switch/internal/store"
)

// Money for AI minutes. The AI provider tells the length of a call minutes after it ended, so the
// switch holds the money first: before a campaign call is connected to an AI agent the leg gets a time
// limit the customer can pay for together with the phone call it runs on, and the price of those
// started minutes is held (table ai_holds) until the charge is posted.

const (
	// The leg is cut this long before the end of its last paid minute, so that a provider that
	// counts a moment longer than Asterisk does not start another minute.
	aiMargin = 3
	// The phone call goes on this long after the AI leg at most (hang-up on both sides).
	aiTail = 10
	// Less time than this is not worth connecting.
	aiShortest = 10
)

// aiHold is the money of one AI call that is not charged yet.
type aiHold struct {
	cust   int64
	amount money.Micro
	due    money.Micro // what the call will cost, once it has ended
}

// setAI adds, changes or (with an empty hold) removes the money held for one AI call. Caller holds e.mu.
func (e *Engine) setAI(id int64, h aiHold) {
	old := e.ai[id]
	e.aiSum[old.cust] -= old.amount
	if e.aiSum[old.cust] <= 0 {
		delete(e.aiSum, old.cust)
	}
	if h.cust == 0 {
		delete(e.ai, id)
		return
	}
	e.ai[id] = h
	e.aiSum[h.cust] += h.amount
}

// aiHeld is the money held for a customer's AI minutes. Caller holds e.mu.
func (e *Engine) aiHeld(custID int64) money.Micro { return e.aiSum[custID] }

func (e *Engine) loadAIHolds(ctx context.Context) error {
	list, err := dialer.OpenHolds(ctx, e.DB)
	if err != nil {
		return err
	}
	for _, h := range list {
		e.setAI(h.ID, aiHold{h.CustomerID, h.Amount, h.Due()})
	}
	return nil
}

// Held is the money held for a customer's calls and AI minutes, and how much of it is already spent:
// AI calls that ended and wait for their charge.
func (e *Engine) Held(custID int64) (held, due money.Micro) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.reserved[custID] + e.aiHeld(custID), e.dueLocked(custID)
}

// ReleaseAI lets go of the money of an AI call that was charged, or never will be.
func (e *Engine) ReleaseAI(id int64) {
	e.mu.Lock()
	e.setAI(id, aiHold{})
	e.mu.Unlock()
}

// FirstMinute is about what the phone call costs a customer until its first AI minute is over. An
// unknown price counts as nothing: the call engine refuses that call anyway.
func (e *Engine) FirstMinute(ctx context.Context, db store.Querier, custID int64, number string) money.Micro {
	var plan sql.NullInt64
	db.QueryRowContext(ctx, `SELECT rate_plan_id FROM customers WHERE id=?`, custID).Scan(&plan)
	sell, ok, err := e.sellRate(ctx, db, custID, plan, rating.Normalize(number))
	if err != nil || !ok {
		return 0
	}
	sell = e.adjustSell(ctx, db, account{custID: custID, planID: plan}, "", rating.Normalize(number), sell)
	return rating.Charge(sell.Rate, 60+2*aiTail)
}

// Dialling reports whether a campaign call to this number is still up.
func (e *Engine) Dialling(custID int64, number string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, l := range e.live {
		if l.CustomerID == custID && strings.HasPrefix(l.Channel, "Local/"+number+"@anycall-dialas") {
			return true
		}
	}
	return false
}

// aiLimit is how long an AI leg may run and the money that takes.
type aiLimit struct {
	minutes, secs    int
	amount, telMoney money.Micro
}

// fitAI finds the most started AI minutes (up to most) that room pays for. More than one minute must
// also leave others alone: the first minutes of calls that are about to reach an agent. It counts together with the phone
// call the leg runs on: tel is that call's price, elapsed the seconds it has lasted (rounded up) and
// telLeft the seconds it may still last. minutes = 0 when not even the first one fits.
func fitAI(room, others, rate money.Micro, included int64, most int, tel rating.Rate, elapsed, telLeft int) aiLimit {
	var best aiLimit
	for n := 1; n <= most; n++ {
		secs := min(n*60-aiMargin, telLeft)
		if secs < aiShortest {
			break
		}
		l := aiLimit{minutes: n, secs: secs, amount: dialer.AIPrice(rate, included, int64(n)),
			telMoney: rating.Charge(tel, elapsed+min(secs+aiTail, telLeft))}
		if n == 2 {
			room -= others
		}
		if l.amount+l.telMoney > room {
			break
		}
		best = l
		if secs == telLeft {
			break // more minutes would never be used
		}
	}
	return best
}

// StartAI is asked by the dialplan before a campaign call is connected to an AI agent. It returns the
// most seconds the AI leg may last, or 0 when it must not start. When the customer's own money, without
// what other calls hold, is the reason, the campaign is paused.
func (e *Engine) StartAI(ctx context.Context, callID int64, channel string) (int, error) {
	e.aiMu.Lock()
	defer e.aiMu.Unlock()
	began := time.Now()
	leg, err := dialer.LoadAILeg(ctx, e.DB, callID)
	if err != nil {
		return 0, err
	}
	if !leg.Enabled {
		dialer.NoteCall(ctx, e.DB, callID, "The AI agent is switched off.")
		return 0, nil
	}
	// an earlier try for the same call whose answer never reached Asterisk
	for _, id := range leg.Stale {
		if err := dialer.ReleaseHold(ctx, e.DB, id, "asked again"); err != nil {
			return 0, err
		}
		e.ReleaseAI(id)
	}

	e.mu.Lock()
	var tel *LiveCall
	other := strings.TrimSuffix(channel, ";1") + ";2" // the engine's half of the Local channel
	for _, l := range e.live {
		if l.Channel == other {
			tel = l
			break
		}
	}
	var price rating.Rate
	elapsed, telLeft := 0, leg.MaxSecs+60
	room := leg.Available - e.reserved[leg.CustomerID] - e.aiHeld(leg.CustomerID) - e.postedSince(leg.CustomerID, began)
	own := leg.Available - e.dueLocked(leg.CustomerID)
	if tel != nil {
		since := tel.StartedAt
		if !tel.answered.IsZero() {
			since = tel.answered
		}
		elapsed = int(time.Since(since).Seconds()) + 1
		telLeft = tel.MaxSeconds - elapsed
		if tel.CustomerID == leg.CustomerID {
			price = tel.rec.sell
			room += tel.hold
		}
	}
	most := int(dialer.AIMinutes(leg.MaxSecs))
	others := money.Micro(leg.Others) * (leg.Rate + rating.Charge(price, 60+2*aiTail))
	fit := fitAI(room, others, leg.Rate, leg.Included, most, price, elapsed, telLeft)
	if fit.minutes == 0 {
		e.mu.Unlock()
		dialer.NoteCall(ctx, e.DB, callID, "Not enough money for an AI minute.")
		if fitAI(own, 0, leg.Rate, leg.Included, 1, price, elapsed, telLeft).minutes == 0 {
			dialer.PauseNoMoney(ctx, e.DB, leg.CampaignID)
		}
		return 0, nil
	}
	// held in memory first, so that nothing else can spend the money while the row is written
	e.setAI(-callID, aiHold{cust: leg.CustomerID, amount: fit.amount})
	var telBefore money.Micro
	if tel != nil && tel.CustomerID == leg.CustomerID {
		telBefore = tel.hold
		e.setHold(tel, fit.telMoney)
	}
	e.mu.Unlock()

	h := dialer.Hold{CampaignCallID: callID, CustomerID: leg.CustomerID, AgentID: leg.AgentID, Minutes: int64(fit.minutes),
		Included: min(leg.Included, int64(fit.minutes)), Rate: leg.Rate, Amount: fit.amount, MaxSecs: fit.secs}
	id, err := dialer.SaveHold(ctx, e.DB, h)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.setAI(-callID, aiHold{})
	if err != nil {
		if tel != nil && tel.CustomerID == leg.CustomerID && !tel.closed {
			e.setHold(tel, telBefore)
		}
		return 0, fmt.Errorf("money for the AI leg could not be held: %w", err)
	}
	e.setAI(id, aiHold{cust: leg.CustomerID, amount: fit.amount})
	if tel != nil && tel.CustomerID == leg.CustomerID && !tel.closed {
		uid, hold := tel.uid, tel.hold
		go func() { // only for a restart: the saved copy may hold more until then
			c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			e.DB.ExecContext(c, `UPDATE open_calls SET hold=? WHERE uniqueid=?`, hold.String(), uid)
		}()
	}
	return fit.secs, nil
}

// dueLocked is Held's due. Caller holds e.mu.
func (e *Engine) dueLocked(custID int64) money.Micro {
	var due money.Micro
	for _, h := range e.ai {
		if h.cust == custID {
			due += h.due
		}
	}
	return due
}

// EndCampaignCall closes a campaign call the dialplan reported as over, and reduces the money held for
// its AI leg (dialStatus and aiSecs of that leg) to what the leg used.
func (e *Engine) EndCampaignCall(ctx context.Context, callID int64, secs int, dialStatus string, aiSecs int) error {
	h, found, err := dialer.EndHold(ctx, e.DB, callID, dialStatus == "ANSWER", aiSecs)
	if err != nil {
		return err
	}
	if found {
		e.mu.Lock()
		if h.Minutes == 0 {
			e.setAI(h.ID, aiHold{})
		} else {
			e.setAI(h.ID, aiHold{h.CustomerID, h.Amount, h.Due()})
		}
		e.mu.Unlock()
	}
	return dialer.EndCall(ctx, e.DB, callID, secs, time.Now().UTC())
}

// replayHooks closes the campaign calls that ended while this program was away.
func (e *Engine) replayHooks(ctx context.Context, pbx PBX) {
	out, err := pbx.Command(ctx, "database show "+hookFamily)
	if err != nil {
		return
	}
	for key, v := range parseFamily(out, hookFamily) {
		id, err := strconv.ParseInt(key, 10, 64)
		if err != nil {
			continue
		}
		f := append(strings.Split(v, "|"), "", "", "")
		is, err := dialer.TokenIs(ctx, e.DB, id, f[3])
		if err == nil && is {
			err = e.EndCampaignCall(ctx, id, atoiDef(f[0], 0), f[1], atoiDef(f[2], 0))
		}
		if err != nil { // the report stays for the next round; the others go on
			log.Printf("campaign call %d: %v (will be tried again)", id, err)
			continue
		}
		pbx.Command(ctx, "database del "+hookFamily+" "+key)
	}
}
