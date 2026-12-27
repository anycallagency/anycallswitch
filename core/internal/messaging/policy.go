package messaging

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"anycall-switch/internal/clock"
)

var reNumeric = regexp.MustCompile(`^\+?[0-9]{3,16}$`)

// Limits are the SMS settings staff set on SMS → Settings (blank = the default).
type Limits struct {
	MaxParts   int // most parts in one message (default 10)
	DailyLimit int // most texts one customer may send a day (0 = no limit)
}

func setting(ctx context.Context, q querier, key string) string {
	var v string
	q.QueryRowContext(ctx, `SELECT v FROM settings WHERE k=?`, key).Scan(&v)
	return strings.TrimSpace(v)
}

// LoadLimits reads the SMS limits.
func LoadLimits(ctx context.Context, q querier) Limits {
	l := Limits{MaxParts: 10}
	if n, err := strconv.Atoi(setting(ctx, q, "sms_max_parts")); err == nil && n >= 1 && n <= 10 {
		l.MaxParts = n
	}
	if n, err := strconv.Atoi(setting(ctx, q, "sms_daily_limit")); err == nil && n > 0 {
		l.DailyLimit = n
	}
	return l
}

// SentToday counts a customer's outgoing texts since midnight (the switch's time zone).
func SentToday(ctx context.Context, q querier, cust int64) int {
	var n int
	q.QueryRowContext(ctx, `SELECT COUNT(*) FROM sms_messages WHERE customer_id=? AND direction='out' AND created_at >= `+clock.SQLDayStart(0), cust).Scan(&n)
	return n
}

// SenderRule is what a country accepts as the sender: any, a number only, or one fixed sender.
type SenderRule struct {
	Prefix, Country, Rule, Sender string
}

// RuleFor finds the longest-prefix sender rule for a number (Rule "any" when none matches).
func RuleFor(ctx context.Context, q querier, num string) SenderRule {
	r := SenderRule{Rule: "any"}
	q.QueryRowContext(ctx, `SELECT prefix, country, rule, sender FROM sms_sender_rules WHERE ? LIKE CONCAT(prefix,'%')
		ORDER BY LENGTH(prefix) DESC LIMIT 1`, num).Scan(&r.Prefix, &r.Country, &r.Rule, &r.Sender)
	return r
}

// ApprovedSender reports whether a customer may send from a name (letters): staff approved it on SMS → Sender names.
func ApprovedSender(ctx context.Context, q querier, cust int64, name string) bool {
	var n int
	q.QueryRowContext(ctx, `SELECT COUNT(*) FROM sms_senders WHERE customer_id=? AND sender=? AND status='approved'`, cust, name).Scan(&n)
	return n > 0
}

// checkSender applies the sender rules for one customer message and returns the sender to use.
// A name must be approved for the customer (or be the default sender); a number must be one of theirs.
func checkSender(ctx context.Context, db *sql.DB, cust int64, sender, num string) (string, error) {
	rule := RuleFor(ctx, db, num)
	where := "this country"
	if rule.Country != "" {
		where = rule.Country
	}
	if rule.Rule == "fixed" && rule.Sender != "" {
		return rule.Sender, nil // the country takes one sender only; it replaces whatever was chosen
	}
	if cust == 0 || sender == "" {
		// an empty sender goes out as the default sender, so that is what the country rule must accept
		if rule.Rule == "number" && sender == "" {
			if def := setting(ctx, db, "sms_default_sender"); def != "" && !reNumeric.MatchString(def) {
				return "", UserError(fmt.Sprintf("Texts to %s must come from a phone number. Choose one of your numbers as the sender.", where))
			}
		}
		if rule.Rule == "number" && sender != "" && !reNumeric.MatchString(sender) {
			return "", UserError(fmt.Sprintf("Texts to %s must come from a phone number, not a name.", where))
		}
		return sender, nil
	}
	if reNumeric.MatchString(sender) {
		own := false
		for _, n := range CustomerNumbers(ctx, db, cust) {
			own = own || Normalize(n) == Normalize(sender)
		}
		if !own {
			return "", UserError("You can only send from one of your own numbers.")
		}
		return sender, nil
	}
	if rule.Rule == "number" {
		return "", UserError(fmt.Sprintf("Texts to %s must come from a phone number, not a name.", where))
	}
	if sender != setting(ctx, db, "sms_default_sender") && !ApprovedSender(ctx, db, cust, sender) {
		return "", UserError(fmt.Sprintf("The sender name %q is not approved yet. Ask for it on SMS → Sender names.", sender))
	}
	return sender, nil
}
