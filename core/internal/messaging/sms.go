package messaging

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"anycall-switch/internal/clock"
	"anycall-switch/internal/dialer"
	"anycall-switch/internal/money"
)

// MaxTries is how many times a message is tried before it fails for good (and is refunded).
const MaxTries = 3

var wake = make(chan struct{}, 1)

// Wake tells the sender there is new work.
func Wake() {
	select {
	case wake <- struct{}{}:
	default:
	}
}

// Price is the sell price per part for a number, from the longest matching prefix of the price list.
func Price(ctx context.Context, q querier, num string) (price money.Micro, country string, ok bool) {
	pf := prefixes(num)
	var raw string
	if err := q.QueryRowContext(ctx, `SELECT price, country FROM sms_prices WHERE prefix IN (`+placeholders(len(pf))+`)
		ORDER BY LENGTH(prefix) DESC LIMIT 1`, pf...).Scan(&raw, &country); err != nil {
		return 0, "", false
	}
	return dec(raw), country, true
}

// OptedOut reports whether the number replied STOP before.
func OptedOut(ctx context.Context, q querier, num string) bool {
	var n int
	q.QueryRowContext(ctx, `SELECT COUNT(*) FROM sms_optouts WHERE number=?`, num).Scan(&n)
	return n > 0
}

var reSender = regexp.MustCompile(`^([A-Za-z0-9 .&_-]{2,11}|\+?[0-9]{3,16})$`)

// Outgoing is one message to queue.
type Outgoing struct {
	CustomerID int64 // 0: a test by staff, nobody pays
	Sender     string
	To         string
	Text       string
	By         string
	JobID      int64 // a bulk send this message belongs to (0: none)
}

// Queued is the result of Queue.
type Queued struct {
	ID    int64       `json:"id"`
	To    string      `json:"to"`
	Parts int         `json:"parts"`
	Price money.Micro `json:"-"`
}

// Queue checks, prices, charges and stores one outgoing message. Customers pay when the
// message is queued; if it never leaves (no route, every try failed) the money comes back.
func Queue(ctx context.Context, db *sql.DB, m Outgoing) (Queued, error) {
	num := Normalize(m.To)
	if len(num) < 6 || len(num) > 16 {
		return Queued{}, UserError(fmt.Sprintf("%q is not a phone number. Use the international form, like 447700900123.", strings.TrimSpace(m.To)))
	}
	text := strings.TrimSpace(m.Text)
	if text == "" {
		return Queued{}, UserError("Write the message text.")
	}
	enc, parts, _ := Parts(text)
	lim := LoadLimits(ctx, db)
	if parts > lim.MaxParts {
		return Queued{}, UserError(fmt.Sprintf("The message is too long: %d parts at most.", lim.MaxParts))
	}
	if m.CustomerID > 0 && lim.DailyLimit > 0 && SentToday(ctx, db, m.CustomerID) >= lim.DailyLimit {
		return Queued{}, UserError(fmt.Sprintf("You reached today's limit of %d texts. It resets at midnight (%s).", lim.DailyLimit, clock.Label()))
	}
	if OptedOut(ctx, db, num) {
		return Queued{}, UserError(fmt.Sprintf("%s asked not to get messages (replied STOP).", num))
	}
	sender := strings.TrimSpace(m.Sender)
	if sender != "" && !reSender.MatchString(sender) {
		return Queued{}, UserError("The sender must be a phone number or a name of 2 to 11 letters.")
	}
	sender, err := checkSender(ctx, db, m.CustomerID, sender, num)
	if err != nil {
		return Queued{}, err
	}
	var price money.Micro
	if m.CustomerID > 0 {
		p, _, ok := Price(ctx, db, num)
		if !ok {
			return Queued{}, UserError(fmt.Sprintf("There is no SMS price for %s yet. Ask support to add this country.", num))
		}
		price = p * money.Micro(parts)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Queued{}, err
	}
	var job any
	if m.JobID > 0 {
		job = m.JobID
	}
	defer tx.Rollback()
	var cust any
	if m.CustomerID > 0 {
		cust = m.CustomerID
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO sms_messages (customer_id, job_id, direction, sender, recipient, body, encoding, parts, status, price, created_by)
		VALUES (?, ?, 'out', ?, ?, ?, ?, ?, 'queued', ?, ?)`, cust, job, sender, num, text, enc, parts, price.String(), trim(m.By, 64))
	if err != nil {
		return Queued{}, err
	}
	id, _ := res.LastInsertId()
	if price > 0 {
		if _, err := charge(ctx, tx, m.CustomerID, price, "sms", fmt.Sprintf("SMS #%d to %s, %d part(s)", id, num, parts), m.By); err != nil {
			return Queued{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Queued{}, err
	}
	dialer.Posted(m.CustomerID, price)
	Wake()
	return Queued{ID: id, To: num, Parts: parts, Price: price}, nil
}

// ---------------------------------------------------------------- providers

// Provider is an SMS gateway as stored.
type Provider struct {
	ID                                   int64
	Name, Method, URL, ContentType, Body string
	Headers, AuthHeader, AuthValue       string
	SuccessContains, IDPath              string
	Cost                                 money.Micro
	PerSecond                            int
}

const providerCols = `p.id, p.name, p.method, p.url, p.content_type, COALESCE(p.body_template,''), COALESCE(p.headers,''), p.auth_header,
	p.auth_value, p.success_contains, p.id_path, p.cost, p.max_per_second`

func scanProvider(sc interface{ Scan(...any) error }) (Provider, error) {
	var p Provider
	var cost string
	err := sc.Scan(&p.ID, &p.Name, &p.Method, &p.URL, &p.ContentType, &p.Body, &p.Headers, &p.AuthHeader, &p.AuthValue,
		&p.SuccessContains, &p.IDPath, &cost, &p.PerSecond)
	p.Cost = dec(cost)
	return p, err
}

// LoadProvider reads one provider by id.
func LoadProvider(ctx context.Context, db *sql.DB, id int64) (Provider, error) {
	return scanProvider(db.QueryRowContext(ctx, `SELECT `+providerCols+` FROM sms_providers p WHERE p.id=?`, id))
}

// RouteFor is the provider for a number: the route with the longest matching prefix.
func RouteFor(ctx context.Context, db *sql.DB, num string) (Provider, bool, error) {
	pf := prefixes(num)
	p, err := scanProvider(db.QueryRowContext(ctx, `SELECT `+providerCols+` FROM sms_routes r JOIN sms_providers p ON p.id=r.provider_id
		WHERE p.status='active' AND r.prefix IN (`+placeholders(len(pf))+`) ORDER BY LENGTH(r.prefix) DESC LIMIT 1`, pf...))
	if err == sql.ErrNoRows {
		return p, false, nil
	}
	return p, err == nil, err
}

// SendVia makes the HTTP call to one provider. It returns the provider's message id.
func SendVia(ctx context.Context, p Provider, from, to, text, ref string) (string, *Response, error) {
	pace(p)
	res, err := Do(ctx, Request{Method: p.Method, URL: p.URL, ContentType: p.ContentType, Body: p.Body, Headers: p.Headers,
		AuthHeader: p.AuthHeader, AuthValue: p.AuthValue, Vars: map[string]string{"to": to, "from": from, "text": text, "ref": ref}})
	if err != nil {
		return "", nil, err
	}
	if res.Status < 200 || res.Status > 299 {
		if m := strings.TrimSpace(Path(res.JSON, "error.message")); m != "" { // a JSON API's own words
			return "", res, fmt.Errorf("%s answered HTTP %d: %s", p.Name, res.Status, trim(m, 200))
		}
		return "", res, fmt.Errorf("%s answered HTTP %d: %s", p.Name, res.Status, Snippet(res.Body))
	}
	if p.SuccessContains != "" && !strings.Contains(string(res.Body), p.SuccessContains) {
		return "", res, fmt.Errorf("%s did not confirm: %s", p.Name, Snippet(res.Body))
	}
	return Path(res.JSON, p.IDPath), res, nil
}

// pace keeps each provider under its messages-per-second limit.
var (
	paceMu   sync.Mutex
	paceNext = map[int64]time.Time{}
)

func pace(p Provider) {
	if p.PerSecond <= 0 {
		return
	}
	gap := time.Second / time.Duration(p.PerSecond)
	paceMu.Lock()
	now := time.Now()
	at := paceNext[p.ID]
	if at.Before(now) {
		at = now
	}
	paceNext[p.ID] = at.Add(gap)
	paceMu.Unlock()
	time.Sleep(time.Until(at))
}

// deliver sends one claimed message; on error it tries again later, and after MaxTries it fails.
func deliver(ctx context.Context, db *sql.DB, id int64) {
	var sender, to, body string
	var parts, attempts int
	if err := db.QueryRowContext(ctx, `SELECT sender, recipient, body, parts, attempts FROM sms_messages WHERE id=?`, id).
		Scan(&sender, &to, &body, &parts, &attempts); err != nil {
		log.Printf("sms %d: %v", id, err)
		return
	}
	if sender == "" {
		db.QueryRowContext(ctx, `SELECT v FROM settings WHERE k='sms_default_sender'`).Scan(&sender)
	}
	p, found, err := RouteFor(ctx, db, to)
	if err != nil {
		log.Printf("sms %d route: %v", id, err)
		db.ExecContext(ctx, `UPDATE sms_messages SET status='queued', next_try_at=UTC_TIMESTAMP() + INTERVAL 1 MINUTE WHERE id=?`, id)
		return
	}
	if !found {
		Fail(ctx, db, id, "No SMS route for this number. Add one under SMS setup.")
		return
	}
	ref, res, err := SendVia(ctx, p, sender, to, body, strconv.FormatInt(id, 10))
	if err == nil {
		unit := p.Cost
		if unit == 0 {
			unit = CostFor(ctx, db, to)
		}
		cost := unit * money.Micro(parts)
		db.ExecContext(ctx, `UPDATE sms_messages SET status='sent', provider_id=?, provider_ref=?, cost=?, attempts=attempts+1,
			sent_at=UTC_TIMESTAMP(), error='' WHERE id=?`, p.ID, trim(ref, 120), cost.String(), id)
		return
	}
	attempts++
	if res != nil && res.Status >= 400 && res.Status < 500 && res.Status != 408 && res.Status != 429 {
		Fail(ctx, db, id, "Refused by the provider: "+err.Error()) // a plain refusal: trying again cannot help
		return
	}
	if attempts >= MaxTries {
		Fail(ctx, db, id, fmt.Sprintf("Not sent after %d tries. %s", attempts, err.Error()))
		return
	}
	wait := attempts * attempts * 60 // 1 then 4 minutes
	db.ExecContext(ctx, `UPDATE sms_messages SET status='queued', provider_id=?, attempts=?, error=?, next_try_at=UTC_TIMESTAMP() + INTERVAL ? SECOND WHERE id=?`,
		p.ID, attempts, trim(err.Error(), 255), wait, id)
}

// Fail ends a message that never left and refunds the customer.
func Fail(ctx context.Context, db *sql.DB, id int64, why string) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	var cust sql.NullInt64
	var priceRaw string
	var refunded bool
	if err := tx.QueryRowContext(ctx, `SELECT customer_id, price, refunded FROM sms_messages WHERE id=? FOR UPDATE`, id).Scan(&cust, &priceRaw, &refunded); err != nil {
		return
	}
	if price := dec(priceRaw); cust.Valid && price > 0 && !refunded {
		if _, err := credit(ctx, tx, cust.Int64, price, "sms", fmt.Sprintf("Refund: SMS #%d was not sent", id), "system"); err == nil {
			refunded = true
		} else if err != ErrNoCustomer { // a deleted customer has no balance to refund
			log.Printf("sms %d refund: %v", id, err)
			return
		}
	}
	tx.ExecContext(ctx, `UPDATE sms_messages SET status='failed', error=?, refunded=?, done_at=UTC_TIMESTAMP() WHERE id=?`, trim(why, 255), refunded, id)
	tx.Commit()
}

// Run sends queued messages until ctx ends.
func Run(ctx context.Context, db *sql.DB) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	sem := make(chan struct{}, 8)
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
		case <-t.C:
		}
		rows, err := db.QueryContext(ctx, `SELECT id FROM sms_messages WHERE status='queued' AND direction='out' AND next_try_at <= UTC_TIMESTAMP() ORDER BY id LIMIT 200`)
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("sms queue: %v", err)
			}
			continue
		}
		var ids []int64
		for rows.Next() {
			var id int64
			rows.Scan(&id)
			ids = append(ids, id)
		}
		rows.Close()
		for _, id := range ids {
			res, err := db.ExecContext(ctx, `UPDATE sms_messages SET status='sending' WHERE id=? AND status='queued'`, id)
			if err != nil {
				continue
			}
			if n, _ := res.RowsAffected(); n == 0 {
				continue
			}
			sem <- struct{}{}
			go func(id int64) {
				defer func() { <-sem }()
				dctx, cancel := context.WithTimeout(context.Background(), time.Minute)
				defer cancel()
				deliver(dctx, db, id)
			}(id)
		}
		if len(ids) == 200 {
			Wake()
		}
	}
}

// Housekeeping frees messages stuck in "sending" (for example after a restart).
func Housekeeping(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `UPDATE sms_messages SET status='queued' WHERE status='sending' AND next_try_at < UTC_TIMESTAMP() - INTERVAL 5 MINUTE`)
	return err
}

// ---------------------------------------------------------------- webhooks

// Fields reads a value from a webhook: query, form or JSON (dot paths work for JSON).
type Fields struct {
	Form map[string][]string
	JSON any
}

func (f Fields) Get(name string) string {
	if name == "" {
		return ""
	}
	if v := f.Form[name]; len(v) > 0 {
		return strings.TrimSpace(v[0])
	}
	return strings.TrimSpace(Path(f.JSON, name))
}

// DeliveryReport updates a message from a provider's report. It returns the new status or "".
func DeliveryReport(ctx context.Context, db *sql.DB, providerID int64, f Fields) (string, error) {
	var idField, stField, okVals, badVals string
	if err := db.QueryRowContext(ctx, `SELECT dlr_id_field, dlr_status_field, dlr_delivered, dlr_failed FROM sms_providers WHERE id=?`, providerID).
		Scan(&idField, &stField, &okVals, &badVals); err != nil {
		return "", err
	}
	ref, st := f.Get(idField), f.Get(stField)
	if ref == "" || st == "" {
		return "", UserError("The report has no message id or status.")
	}
	return applyStatus(ctx, db, providerID, ref, st, okVals, badVals)
}

// applyStatus moves a sent message to delivered or failed from the provider's status word.
func applyStatus(ctx context.Context, db *sql.DB, providerID int64, ref, st, okVals, badVals string) (string, error) {
	in := func(list string) bool {
		for _, v := range strings.Split(list, ",") {
			if strings.EqualFold(strings.TrimSpace(v), st) {
				return true
			}
		}
		return false
	}
	var newSt string
	switch {
	case in(okVals):
		newSt = "delivered"
	case in(badVals):
		newSt = "failed"
	default:
		return "", nil // in-between states such as "accepted"
	}
	// a failed delivery report is not refunded: the provider took and charged the message
	_, err := db.ExecContext(ctx, `UPDATE sms_messages SET status=?, done_at=UTC_TIMESTAMP(), error=? WHERE provider_id=? AND provider_ref=? AND direction='out'
		AND status IN ('sent','delivered','failed')`, newSt, map[bool]string{true: "", false: "Not delivered: " + trim(st, 60)}[newSt == "delivered"], providerID, ref)
	return newSt, err
}

// Inbound stores a message that arrived for one of our numbers.
func Inbound(ctx context.Context, db *sql.DB, providerID int64, f Fields) (int64, error) {
	var fromF, toF, textF, idF string
	if err := db.QueryRowContext(ctx, `SELECT in_from_field, in_to_field, in_text_field, in_id_field FROM sms_providers WHERE id=?`, providerID).
		Scan(&fromF, &toF, &textF, &idF); err != nil {
		return 0, err
	}
	from, to, text := Normalize(f.Get(fromF)), Normalize(f.Get(toF)), f.Get(textF)
	if from == "" && f.Get(fromF) != "" {
		from = trim(f.Get(fromF), 20) // alphanumeric sender
	}
	if to == "" || text == "" {
		return 0, UserError("The message has no number or text.")
	}
	enc, parts, _ := Parts(text)
	cust := CustomerOfNumber(ctx, db, to)
	res, err := db.ExecContext(ctx, `INSERT INTO sms_messages (customer_id, direction, sender, recipient, body, encoding, parts, status, provider_id, provider_ref, done_at)
		VALUES (?, 'in', ?, ?, ?, ?, ?, 'received', ?, ?, UTC_TIMESTAMP())`, cust, trim(from, 20), trim(to, 20), trim(text, 4000), enc, parts, providerID, trim(f.Get(idF), 120))
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	var words string
	db.QueryRowContext(ctx, `SELECT v FROM settings WHERE k='sms_stop_words'`).Scan(&words)
	first := strings.ToUpper(strings.Fields(text + " x")[0])
	for _, w := range strings.Split(words, ",") {
		if w = strings.ToUpper(strings.TrimSpace(w)); w != "" && first == w && from != "" {
			db.ExecContext(ctx, `INSERT IGNORE INTO sms_optouts (number, source, note) VALUES (?, 'stop', ?)`, from, "Replied "+w)
		}
	}
	return id, nil
}

// CustomerOfNumber finds who owns one of our numbers (inbound numbers live in the dids table).
func CustomerOfNumber(ctx context.Context, db *sql.DB, num string) any {
	var cid sql.NullInt64
	if err := db.QueryRowContext(ctx, `SELECT customer_id FROM dids WHERE number IN (?, ?) AND customer_id IS NOT NULL LIMIT 1`, num, "+"+num).Scan(&cid); err != nil || !cid.Valid {
		return nil
	}
	return cid.Int64
}

// CustomerNumbers lists a customer's own numbers, which they may use as the sender.
func CustomerNumbers(ctx context.Context, db *sql.DB, custID int64) []string {
	out := []string{}
	rows, err := db.QueryContext(ctx, `SELECT number FROM dids WHERE customer_id=? ORDER BY number`, custID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		rows.Scan(&n)
		out = append(out, n)
	}
	return out
}

// RefundSMS gives a customer back what one outgoing message cost, without changing its status.
// It refuses staff tests, free messages and messages already refunded.
func RefundSMS(ctx context.Context, db *sql.DB, id int64, by, reason string) (int64, error) {
	reason = trim(strings.TrimSpace(reason), 200)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var cust sql.NullInt64
	var priceRaw, dir string
	var refunded bool
	if err := tx.QueryRowContext(ctx, `SELECT customer_id, price, refunded, direction FROM sms_messages WHERE id=? FOR UPDATE`, id).Scan(&cust, &priceRaw, &refunded, &dir); err != nil {
		if err == sql.ErrNoRows {
			return 0, UserError("Message not found.")
		}
		return 0, err
	}
	price := dec(priceRaw)
	switch {
	case refunded:
		return 0, UserError("This message was already refunded.")
	case dir != "out" || !cust.Valid || price <= 0:
		return 0, UserError("Nothing was charged for this message.")
	}
	if _, err := credit(ctx, tx, cust.Int64, price, "sms", refundNote(fmt.Sprintf("Refund: SMS #%d", id), reason), by); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE sms_messages SET refunded=1, refund_reason=? WHERE id=?`, reason, id); err != nil {
		return 0, err
	}
	return cust.Int64, tx.Commit()
}

// refundNote adds the staff reason (shown in the customer's wallet) to a refund line.
func refundNote(base, reason string) string {
	if reason == "" {
		return base
	}
	return trim(base+" — "+reason, 250)
}

// CostFor is what one part to num costs us when the provider has no flat cost: the cost column of the
// matching price row (filled by the Any Call link), else 0.
func CostFor(ctx context.Context, q querier, num string) money.Micro {
	pf := prefixes(num)
	var raw sql.NullString
	q.QueryRowContext(ctx, `SELECT cost FROM sms_prices WHERE cost IS NOT NULL AND prefix IN (`+placeholders(len(pf))+`)
		ORDER BY LENGTH(prefix) DESC LIMIT 1`, pf...).Scan(&raw)
	if !raw.Valid {
		return 0
	}
	return dec(raw.String)
}

// PollStatus asks providers that have a status address (poll_url) about messages still marked sent.
// Young messages are asked about every minute, then every 15 minutes up to 6 hours, then every 2 hours up to 2 days.
func PollStatus(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `SELECT m.id, m.provider_id, m.provider_ref, p.poll_url, p.poll_status_path, p.dlr_delivered, p.dlr_failed,
			p.auth_header, p.auth_value, COALESCE(p.headers,'')
		FROM sms_messages m JOIN sms_providers p ON p.id=m.provider_id
		WHERE m.direction='out' AND m.status='sent' AND m.provider_ref<>'' AND p.poll_url<>'' AND p.status='active'
		  AND m.sent_at > UTC_TIMESTAMP() - INTERVAL 2 DAY AND m.sent_at < UTC_TIMESTAMP() - INTERVAL 20 SECOND
		  AND (TIMESTAMPDIFF(MINUTE, m.sent_at, UTC_TIMESTAMP()) < 10
		    OR (TIMESTAMPDIFF(MINUTE, m.sent_at, UTC_TIMESTAMP()) < 360 AND TIMESTAMPDIFF(MINUTE, m.sent_at, UTC_TIMESTAMP()) % 15 = 0)
		    OR TIMESTAMPDIFF(MINUTE, m.sent_at, UTC_TIMESTAMP()) % 120 = 0)
		ORDER BY m.sent_at DESC LIMIT 30`)
	if err != nil {
		return err
	}
	type item struct {
		id, prov                                       int64
		ref, url, path, ok, bad, authH, authV, headers string
	}
	var list []item
	for rows.Next() {
		var x item
		if rows.Scan(&x.id, &x.prov, &x.ref, &x.url, &x.path, &x.ok, &x.bad, &x.authH, &x.authV, &x.headers) == nil {
			list = append(list, x)
		}
	}
	rows.Close()
	for _, x := range list {
		res, err := Do(ctx, Request{Method: "GET", URL: x.url, Headers: x.headers, AuthHeader: x.authH, AuthValue: x.authV, Vars: map[string]string{"id": x.ref}})
		if err != nil || res.Status < 200 || res.Status > 299 {
			continue
		}
		if st := strings.TrimSpace(Path(res.JSON, x.path)); st != "" {
			applyStatus(ctx, db, x.prov, x.ref, st, x.ok, x.bad)
		}
	}
	return nil
}
