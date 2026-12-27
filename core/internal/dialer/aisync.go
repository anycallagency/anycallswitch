package dialer

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"strings"
	"time"

	"anycall-switch/internal/anycall"
	"anycall-switch/internal/money"
)

// agentGone says that the agent's customer was deleted: of its calls no names, numbers or texts are stored any more.
const agentGone = `customer_id IS NOT NULL AND customer_id NOT IN (SELECT id FROM customers)`

// SyncAICalls copies each agent's calls from ElevenLabs into ai_calls and charges
// finished ones to the agent's owner (sell price per started minute, ledger kind "ai").
func SyncAICalls(ctx context.Context, db *sql.DB, el *ElevenLabs, now time.Time) (int, error) {
	if el.Key == "" {
		return 0, nil
	}
	type agent struct {
		id       int64
		cust     sql.NullInt64
		remote   string
		since    sql.NullTime
		sell, cp money.Micro
		name     string
		gone     bool
	}
	rows, err := db.QueryContext(ctx, `SELECT id, customer_id, remote_id, calls_synced_at, sell_per_min, cost_per_min, name, `+agentGone+` FROM ai_agents
		WHERE provider='elevenlabs' AND remote_id<>''`)
	if err != nil {
		return 0, err
	}
	var agents []agent
	for rows.Next() {
		var a agent
		var sell, cost string
		if err := rows.Scan(&a.id, &a.cust, &a.remote, &a.since, &sell, &cost, &a.name, &a.gone); err != nil {
			rows.Close()
			return 0, err
		}
		a.sell, _ = money.Parse(sell)
		a.cp, _ = money.Parse(cost)
		agents = append(agents, a)
	}
	rows.Close()
	added := 0
	var firstErr error
	for _, a := range agents {
		var after int64
		if a.since.Valid {
			after = a.since.Time.Add(-2 * time.Hour).Unix() // overlap: calls still running last time
		}
		convs, err := el.Conversations(ctx, a.remote, after)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, cv := range convs {
			if cv.ID == "" {
				continue
			}
			dir := "in"
			if cv.Direction == "outbound" || cv.Direction == "out" {
				dir = "out"
			}
			started := time.Unix(cv.StartUnix, 0).UTC()
			if cv.StartUnix <= 0 {
				started = now
			}
			if a.gone {
				cv.Summary = ""
			}
			res, err := db.ExecContext(ctx, `INSERT INTO ai_calls (agent_id, customer_id, conversation_id, direction, started_at, duration, status, summary)
				VALUES (?,?,?,?,?,?,?,?)
				ON DUPLICATE KEY UPDATE duration=IF(charged=0, VALUES(duration), duration), status=IF(charged=0, VALUES(status), status),
					summary=IF(VALUES(summary)<>'', VALUES(summary), summary)`,
				a.id, a.cust, clip(cv.ID, 80), dir, started, max(cv.Duration, 0), clip(cv.Status, 20), clip(cv.Summary, 500))
			if err != nil {
				return added, err
			}
			if n, _ := res.RowsAffected(); n == 1 {
				added++
			}
		}
		if err := chargeAICalls(ctx, db, a.id, a.cust, a.sell, a.cp, a.name); err != nil {
			return added, err
		}
		db.ExecContext(ctx, `UPDATE ai_agents SET calls_synced_at=? WHERE id=?`, now, a.id)
	}
	return added, firstErr
}

// anycallZone: Any Call's AI call log is in its server time (India, UTC+5:30, no daylight saving).
var anycallZone = time.FixedZone("IST", 19800)

// SyncAnyCallAI copies the calls of agents kept at Any Call (provider "anycall") from the account's
// AI call log into ai_calls, then charges finished ones like ElevenLabs calls.
func SyncAnyCallAI(ctx context.Context, db *sql.DB, c *anycall.Client, now time.Time) (int, error) {
	if c == nil || c.Key == "" {
		return 0, nil
	}
	type agent struct {
		id       int64
		cust     sql.NullInt64
		sell, cp money.Micro
		name     string
		since    sql.NullTime
		gone     bool
	}
	rows, err := db.QueryContext(ctx, `SELECT id, customer_id, remote_id, calls_synced_at, sell_per_min, cost_per_min, name, `+agentGone+` FROM ai_agents
		WHERE provider='anycall' AND remote_id<>''`)
	if err != nil {
		return 0, err
	}
	agents := map[int64]*agent{}
	oldest := now.Add(-72 * time.Hour)
	for rows.Next() {
		var a agent
		var remote, sell, cost string
		if err := rows.Scan(&a.id, &a.cust, &remote, &a.since, &sell, &cost, &a.name, &a.gone); err != nil {
			rows.Close()
			return 0, err
		}
		a.sell, _ = money.Parse(sell)
		a.cp, _ = money.Parse(cost)
		if rid := anycall.RemoteAIID(remote); rid > 0 {
			agents[rid] = &a
		}
		if !a.since.Valid {
			oldest = now.Add(-30 * 24 * time.Hour) // a new agent: look back further once
		} else if t := a.since.Time.Add(-2 * time.Hour); t.Before(oldest) {
			oldest = t
		}
	}
	rows.Close()
	if len(agents) == 0 {
		return 0, nil
	}
	added := 0
	for page := 1; page <= 10; page++ {
		calls, err := c.AICalls(ctx, page)
		if err != nil {
			return added, err
		}
		done := len(calls) < 100
		for _, cv := range calls {
			started, perr := time.ParseInLocation("2006-01-02 15:04:05", strings.SplitN(cv.StartedAt, ".", 2)[0], anycallZone)
			if perr != nil {
				started = now
			}
			if started.Before(oldest) {
				done = true
				continue
			}
			a := agents[cv.AgentID]
			if a == nil || cv.ID == 0 {
				continue
			}
			if a.gone {
				cv.Caller, cv.DID = "", ""
			}
			dir := "in"
			if cv.Direction == "outbound" {
				dir = "out"
			}
			st := "running"
			switch cv.Status {
			case "completed":
				st = "done"
			case "abandoned", "failed", "refused", "error":
				st = "failed"
			}
			res, err := db.ExecContext(ctx, `INSERT INTO ai_calls (agent_id, customer_id, conversation_id, direction, caller, called, started_at, duration, status)
				VALUES (?,?,?,?,?,?,?,?,?)
				ON DUPLICATE KEY UPDATE duration=IF(charged=0, VALUES(duration), duration), status=IF(charged=0, VALUES(status), status)`,
				a.id, a.cust, fmt.Sprintf("ac-%d", cv.ID), dir, clip(cv.Caller, 40), clip(cv.DID, 40), started.UTC(), max(cv.Billsec, 0), st)
			if err != nil {
				return added, err
			}
			if n, _ := res.RowsAffected(); n == 1 {
				added++
			}
		}
		if done {
			break
		}
	}
	for _, a := range agents {
		if err := chargeAICalls(ctx, db, a.id, a.cust, a.sell, a.cp, a.name); err != nil {
			return added, err
		}
		db.ExecContext(ctx, `UPDATE ai_agents SET calls_synced_at=? WHERE id=?`, now, a.id)
	}
	return added, nil
}

// AIMinutes is the number of started minutes billed for a call.
func AIMinutes(secs int) int64 { return int64((max(secs, 0) + 59) / 60) }

func chargeAICalls(ctx context.Context, db *sql.DB, agentID int64, cust sql.NullInt64, sell, cost money.Micro, name string) error {
	rows, err := db.QueryContext(ctx, `SELECT id, duration, started_at FROM ai_calls WHERE agent_id=? AND charged=0 AND status IN ('done','failed') LIMIT 500`, agentID)
	if err != nil {
		return err
	}
	type due struct {
		id      int64
		secs    int
		started time.Time
	}
	var list []due
	for rows.Next() {
		var d due
		rows.Scan(&d.id, &d.secs, &d.started)
		list = append(list, d)
	}
	rows.Close()
	gone := false // a deleted customer is not charged any more, and must not stop the bill of the others
	if cust.Valid && len(list) > 0 {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM customers WHERE id=?`, cust.Int64).Scan(&n); err != nil {
			return err
		}
		gone = n == 0
	}
	for _, d := range list {
		mins := AIMinutes(d.secs)
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		spent := cost * money.Micro(mins)
		// a call this switch connected has its money held: it never costs more than that
		h, held, err := matchHold(ctx, tx, agentID, d.started, d.secs)
		if err != nil {
			tx.Rollback()
			return err
		}
		if held && !h.Ended {
			tx.Rollback() // still connected here: next time
			continue
		}
		if held {
			mins = min(mins, h.Minutes)
		}
		// an AI plan prices the call: its bundle first, then its per-minute rate
		pp := pricePlan(ctx, tx, cust, sell, mins, h.ID)
		billed := pp.rate * money.Micro(mins-pp.included)
		if gone {
			billed = 0
		}
		if held && cust.Valid && billed > 0 {
			if billed, err = holdLimit(ctx, tx, cust.Int64, billed, h); err != nil {
				tx.Rollback()
				return err
			}
		}
		var plan any
		if pp.planID > 0 {
			plan = pp.planID
		}
		res, err := tx.ExecContext(ctx, `UPDATE ai_calls SET charged=1, billed=?, cost=?, included_min=?, rate=?, plan_id=? WHERE id=? AND charged=0`,
			billed.String(), spent.String(), pp.included, pp.rate.String(), plan, d.id)
		if err != nil {
			tx.Rollback()
			return err
		}
		n, _ := res.RowsAffected()
		if n == 1 && pp.subID > 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE ai_subscriptions SET minutes_used=minutes_used+? WHERE id=?`, mins, pp.subID); err != nil {
				tx.Rollback()
				return err
			}
		}
		if n == 1 && cust.Valid && billed > 0 {
			note := fmt.Sprintf("AI agent %s: %d min", name, mins)
			if pp.included > 0 {
				note += fmt.Sprintf(" (%d included)", pp.included)
			}
			if err := ChargeTx(ctx, tx, cust.Int64, -billed, "ai", note, false); err != nil {
				tx.Rollback()
				return err
			}
		}
		if n == 1 && held {
			if _, err := tx.ExecContext(ctx, `UPDATE ai_holds SET ai_call_id=?, released_at=COALESCE(released_at, UTC_TIMESTAMP()) WHERE id=?`, d.id, h.ID); err != nil {
				tx.Rollback()
				return err
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		if n == 1 && cust.Valid {
			wallet().Posted(cust.Int64, billed)
		}
		if n == 1 && held {
			wallet().ReleaseAI(h.ID)
		}
	}
	return nil
}

// holdLimit keeps a charge within the money held for the call. When the hold was already given back
// (the record came very late), it takes no more than the customer can still spend.
func holdLimit(ctx context.Context, tx *sql.Tx, custID int64, billed money.Micro, h Hold) (money.Micro, error) {
	limit := h.Amount
	if !h.Open {
		avail, err := Available(ctx, tx, custID)
		if err != nil {
			return 0, err
		}
		limit = max(avail-Held(custID), 0)
	}
	if billed > limit {
		log.Printf("ai: call of customer %d charged $%s instead of $%s: more is not held for it", custID, limit, billed)
		return limit, nil
	}
	return billed, nil
}
