package dialer

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"log"
	"sync"
	"time"

	"anycall-switch/internal/money"
	"anycall-switch/internal/store"
)

// Wallet is what the campaign runner and the AI billing need from the call engine, which knows the
// money held for calls in progress. *agi.Engine satisfies it.
type Wallet interface {
	Held(custID int64) (held, due money.Micro) // due: part of held, for AI calls that ended and wait for their charge
	Posted(custID int64, amt money.Micro)      // money just taken from the balance
	ReleaseAI(holdID int64)
	Dialling(custID int64, number string) bool
	FirstMinute(ctx context.Context, db store.Querier, custID int64, number string) money.Micro // the phone call's price beside an AI minute
}

type noWallet struct{}

func (noWallet) Held(int64) (held, due money.Micro) { return 0, 0 }
func (noWallet) Posted(int64, money.Micro)          {}
func (noWallet) ReleaseAI(int64)                    {}
func (noWallet) Dialling(int64, string) bool        { return false }

func (noWallet) FirstMinute(context.Context, store.Querier, int64, string) money.Micro { return 0 }

var (
	walletMu sync.RWMutex
	walletV  Wallet = noWallet{}
)

// SetWallet connects the call engine (called once at start-up).
func SetWallet(w Wallet) {
	walletMu.Lock()
	walletV = w
	walletMu.Unlock()
}

func wallet() Wallet {
	walletMu.RLock()
	defer walletMu.RUnlock()
	return walletV
}

// Hold is the money held for one AI call (table ai_holds).
type Hold struct {
	ID, CampaignCallID, CustomerID, AgentID int64
	Minutes, Included                       int64 // most started minutes that can be charged, and how many of them the plan includes
	Rate, Amount                            money.Micro
	MaxSecs, Secs                           int
	Started                                 time.Time
	Ended, Open                             bool // Open: the money is still held
}

// AIPrice is what mins started minutes cost when included of them are still free.
func AIPrice(rate money.Micro, included, mins int64) money.Micro {
	return rate * money.Micro(max(mins-included, 0))
}

// Due is what an ended call will cost by the seconds Asterisk counted.
func (h Hold) Due() money.Micro {
	if !h.Ended {
		return 0
	}
	return min(AIPrice(h.Rate, h.Included, AIMinutes(h.Secs)), h.Amount)
}

const (
	holdNoRecord = time.Hour      // the provider's log was read this long after the call and does not have it
	holdLongest  = 24 * time.Hour // the log could not be read at all
	holdMatchPre = 2 * time.Minute
	holdMatchAft = 3 * time.Minute // the agent answers within the ring time
	holdSecsOff  = 10              // seconds the provider and Asterisk may count differently
)

// OpenHolds lists the holds that wait for a charge.
func OpenHolds(ctx context.Context, db *sql.DB) ([]Hold, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, customer_id, minutes, included, rate, amount, secs, ended_at IS NOT NULL FROM ai_holds WHERE released_at IS NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Hold
	for rows.Next() {
		var h Hold
		var rate, amount string
		if err := rows.Scan(&h.ID, &h.CustomerID, &h.Minutes, &h.Included, &rate, &amount, &h.Secs, &h.Ended); err != nil {
			return nil, err
		}
		h.Rate, _ = money.Parse(rate)
		h.Amount, _ = money.Parse(amount)
		out = append(out, h)
	}
	return out, rows.Err()
}

// AILeg is what the engine needs to know before a campaign call is connected to an agent.
type AILeg struct {
	CampaignID, AgentID, CustomerID int64
	Enabled                         bool
	MaxSecs                         int
	Rate                            money.Micro
	Included                        int64 // plan minutes nobody uses or holds
	Available                       money.Micro
	Others                          int64   // campaign calls about to reach an agent, without a hold yet
	Stale                           []int64 // holds of this same call that never got a leg
}

// LoadAILeg reads the agent, its price for the customer and the customer's money.
func LoadAILeg(ctx context.Context, db *sql.DB, callID int64) (AILeg, error) {
	var l AILeg
	var owner sql.NullInt64
	var sell, status string
	if err := db.QueryRowContext(ctx, `SELECT c.id, c.customer_id, a.id, a.customer_id, a.status, a.sell_per_min, a.max_seconds
		FROM campaign_calls cc JOIN campaigns c ON c.id=cc.campaign_id JOIN ai_agents a ON a.id=IF(c.answer_with='ai', c.agent_id, c.press1_agent_id)
		WHERE cc.id=?`, callID).Scan(&l.CampaignID, &l.CustomerID, &l.AgentID, &owner, &status, &sell, &l.MaxSecs); err != nil {
		return l, err
	}
	l.Enabled, l.MaxSecs = status == "enabled", max(l.MaxSecs, 30)
	if owner.Valid { // an agent without an owner is not charged to anybody
		l.CustomerID = owner.Int64
		s, _ := money.Parse(sell)
		var err error
		if l.Rate, l.Included, err = aiRate(ctx, db, l.CustomerID, s); err != nil {
			return l, err
		}
	}
	rows, err := db.QueryContext(ctx, `SELECT id FROM ai_holds WHERE campaign_call_id=? AND ended_at IS NULL AND released_at IS NULL`, callID)
	if err != nil {
		return l, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		l.Stale = append(l.Stale, id)
	}
	if err := rows.Err(); err != nil {
		return l, err
	}
	if l.Others, err = aiPending(ctx, db, l.CustomerID, callID); err != nil {
		return l, err
	}
	l.Available, err = Available(ctx, db, l.CustomerID)
	return l, err
}

// aiPending counts the customer's calls on the way to an AI agent that hold no AI money yet, except
// one call.
func aiPending(ctx context.Context, q rowQuerier, custID, except int64) (int64, error) {
	var n int64
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM campaigns k JOIN campaign_calls cc ON cc.campaign_id=k.id
		WHERE k.customer_id=? AND k.answer_with='ai' AND cc.status IN ('dialing','answered') AND cc.finished_at IS NULL AND cc.id<>?
			AND NOT EXISTS (SELECT 1 FROM ai_holds h WHERE h.campaign_call_id=cc.id AND h.started_at >= cc.dialed_at)`, custID, except).Scan(&n)
	return n, err
}

// aiRate is the price of the customer's next AI minute: the plan's rate with its included minutes that
// are neither used nor held, or the agent's own price without an active plan (as pricePlan does).
func aiRate(ctx context.Context, q rowQuerier, custID int64, agentSell money.Micro) (money.Micro, int64, error) {
	var left int64
	var rate string
	err := q.QueryRowContext(ctx, `SELECT p.per_min_rate, p.included_minutes - s.minutes_used
			- (SELECT COALESCE(SUM(h.included),0) FROM ai_holds h WHERE h.released_at IS NULL AND h.customer_id=s.customer_id)
		FROM ai_subscriptions s JOIN ai_plans p ON p.id=s.plan_id WHERE s.customer_id=? AND s.status='active' ORDER BY s.id DESC LIMIT 1`, custID).Scan(&rate, &left)
	if err == sql.ErrNoRows {
		return agentSell, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	r, _ := money.Parse(rate)
	return r, max(left, 0), nil
}

// SaveHold writes a new hold.
func SaveHold(ctx context.Context, db *sql.DB, h Hold) (int64, error) {
	res, err := db.ExecContext(ctx, `INSERT INTO ai_holds (campaign_call_id, customer_id, agent_id, minutes, included, rate, amount, max_secs, started_at)
		VALUES (?,?,?,?,?,?,?,?,UTC_TIMESTAMP())`, h.CampaignCallID, h.CustomerID, h.AgentID, h.Minutes, h.Included, h.Rate.String(), h.Amount.String(), h.MaxSecs)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ReleaseHold gives the money back without a charge.
func ReleaseHold(ctx context.Context, db *sql.DB, id int64, why string) error {
	_, err := db.ExecContext(ctx, `UPDATE ai_holds SET released_at=UTC_TIMESTAMP(), ended_at=COALESCE(ended_at, UTC_TIMESTAMP()) WHERE id=? AND released_at IS NULL`, id)
	if err == nil {
		log.Printf("ai: money held for AI call %d released: %s", id, why)
	}
	return err
}

// EndHold notes that a campaign call's AI leg is over. The hold shrinks to the minutes the leg used and
// one more, because the provider counts the seconds itself; a leg the agent never answered holds nothing.
func EndHold(ctx context.Context, db *sql.DB, callID int64, answered bool, secs int) (Hold, bool, error) {
	var h Hold
	var rate string
	err := db.QueryRowContext(ctx, `SELECT id, customer_id, minutes, included, rate FROM ai_holds WHERE campaign_call_id=? AND ended_at IS NULL AND released_at IS NULL
		ORDER BY id DESC LIMIT 1`, callID).Scan(&h.ID, &h.CustomerID, &h.Minutes, &h.Included, &rate)
	if err == sql.ErrNoRows {
		return h, false, nil
	}
	if err != nil {
		return h, false, err
	}
	h.Rate, _ = money.Parse(rate)
	h.shrink(answered, secs)
	_, err = db.ExecContext(ctx, `UPDATE ai_holds SET ended_at=UTC_TIMESTAMP(), secs=?, minutes=?, included=?, amount=?, released_at=IF(?=0, UTC_TIMESTAMP(), NULL)
		WHERE id=? AND released_at IS NULL`, h.Secs, h.Minutes, h.Included, h.Amount.String(), h.Minutes, h.ID)
	return h, true, err
}

func (h *Hold) shrink(answered bool, secs int) {
	h.Ended, h.Secs = true, max(secs, 0)
	if answered {
		h.Minutes = min(h.Minutes, AIMinutes(h.Secs)+1)
	} else {
		h.Minutes, h.Secs = 0, 0
	}
	h.Included = min(h.Included, h.Minutes)
	h.Amount = AIPrice(h.Rate, h.Included, h.Minutes)
}

// matchHold finds the hold of a call the provider reports: the same agent, started at the same time and
// just as long. A call without one did not come from a campaign (somebody called the agent directly).
func matchHold(ctx context.Context, tx *sql.Tx, agentID int64, started time.Time, secs int) (h Hold, found bool, err error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, customer_id, minutes, amount, max_secs, secs, started_at, ended_at IS NOT NULL, released_at IS NULL FROM ai_holds
		WHERE agent_id=? AND ai_call_id IS NULL AND started_at BETWEEN ? AND ? ORDER BY id FOR UPDATE`,
		agentID, started.Add(-holdMatchAft), started.Add(holdMatchPre))
	if err != nil {
		return h, false, err
	}
	defer rows.Close()
	var list []Hold
	for rows.Next() {
		var c Hold
		var amount string
		if err := rows.Scan(&c.ID, &c.CustomerID, &c.Minutes, &amount, &c.MaxSecs, &c.Secs, &c.Started, &c.Ended, &c.Open); err != nil {
			return h, false, err
		}
		c.Amount, _ = money.Parse(amount)
		list = append(list, c)
	}
	h, found = pickHold(list, started, secs)
	return h, found, rows.Err()
}

// pickHold chooses the hold a call of secs seconds belongs to: the closest one among the ended calls of
// that length, else one still running, whose length is not known yet.
func pickHold(list []Hold, started time.Time, secs int) (best Hold, found bool) {
	var far int
	for _, h := range list {
		diff := max(h.Secs-secs, secs-h.Secs)
		switch {
		case !h.Ended:
			diff = 0
		case h.Minutes == 0: // never reached the agent
			continue
		case h.Secs == h.MaxSecs && secs < h.Secs: // nobody reported its end: the length is only the limit
			diff = 0
		case diff > holdSecsOff:
			continue
		}
		away := int(h.Started.Sub(started).Abs().Seconds()) + diff
		if !h.Ended {
			away += int(holdLongest.Seconds())
		}
		if !found || away < far {
			best, far, found = h, away, true
		}
	}
	return best, found
}

// Held is the money held for a customer's calls in progress and AI minutes. It is spoken for: nothing
// else may be bought with it.
func Held(custID int64) money.Micro {
	held, _ := wallet().Held(custID)
	return held
}

// Posted tells the call engine about money just taken from a balance.
func Posted(custID int64, amt money.Micro) { wallet().Posted(custID, amt) }

// ReleaseHolds lets go of money whose AI call will not be charged: the provider's log was read long
// after the call and does not have it, or it could not be read for a day.
func ReleaseHolds(ctx context.Context, db *sql.DB, now time.Time) error {
	// a leg nobody reported as ended (server down) is over when its time limit is
	if _, err := db.ExecContext(ctx, `UPDATE ai_holds SET ended_at=started_at + INTERVAL max_secs SECOND, secs=max_secs
		WHERE released_at IS NULL AND ended_at IS NULL AND started_at + INTERVAL (max_secs + 300) SECOND < ?`, now); err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, `SELECT h.id FROM ai_holds h LEFT JOIN ai_agents a ON a.id=h.agent_id
		WHERE h.released_at IS NULL AND h.ended_at IS NOT NULL AND (h.ended_at < ? OR (a.calls_synced_at > h.ended_at + INTERVAL ? SECOND
			AND NOT EXISTS (SELECT 1 FROM ai_calls x WHERE x.agent_id=h.agent_id AND x.charged=0
				AND x.started_at BETWEEN h.started_at - INTERVAL ? SECOND AND h.started_at + INTERVAL ? SECOND)))`,
		now.Add(-holdLongest), int(holdNoRecord.Seconds()), int(holdMatchPre.Seconds()), int(holdMatchAft.Seconds()))
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if err := ReleaseHold(ctx, db, id, "the provider has no record of the call"); err != nil {
			return err
		}
		wallet().ReleaseAI(id)
	}
	_, err = db.ExecContext(ctx, `DELETE FROM ai_holds WHERE released_at < ? LIMIT 5000`, now.AddDate(0, 0, -30))
	return err
}

// NoteCall puts a remark on a campaign call that is up.
func NoteCall(ctx context.Context, db *sql.DB, callID int64, note string) {
	db.ExecContext(ctx, `UPDATE campaign_calls SET note=? WHERE id=? AND status IN ('answered','pressed')`, clip(note, 160), callID)
}

// noMoney is why a campaign pauses when its customer has no money left.
const noMoney = "Not enough balance. Top up, then start the campaign again."

// PauseNoMoney stops a campaign whose customer cannot pay for the next call.
func PauseNoMoney(ctx context.Context, db *sql.DB, campaignID int64) {
	db.ExecContext(ctx, `UPDATE campaigns SET status='paused', status_note=? WHERE id=? AND status='running'`, noMoney, campaignID)
}

// TokenIs checks a call report's secret token.
func TokenIs(ctx context.Context, db *sql.DB, callID int64, token string) (bool, error) {
	var stored string
	err := db.QueryRowContext(ctx, `SELECT token FROM campaign_calls WHERE id=?`, callID).Scan(&stored)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return len(token) >= 16 && subtle.ConstantTimeCompare([]byte(token), []byte(stored)) == 1, err
}

// EndCall closes a campaign call whose answered side hung up after secs seconds.
func EndCall(ctx context.Context, db *sql.DB, callID int64, secs int, now time.Time) error {
	var status string
	if err := db.QueryRowContext(ctx, `SELECT status FROM campaign_calls WHERE id=?`, callID).Scan(&status); err != nil {
		return err
	}
	if status == "dialing" && secs <= 0 {
		return FinishAttempt(ctx, db, callID, "noanswer", "Not answered.", now)
	}
	secs = max(0, min(secs, 86400))
	// "answered" may be missing when the switch was restarting at that moment
	_, err := db.ExecContext(ctx, `UPDATE campaign_calls SET billsec=?, finished_at=COALESCE(finished_at, ?), answered_at=COALESCE(answered_at, ?),
		status=IF(status='dialing', 'answered', status) WHERE id=?`, secs, now, now.Add(-time.Duration(secs)*time.Second), callID)
	return err
}
