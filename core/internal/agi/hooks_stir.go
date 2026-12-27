package agi

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/stir"
)

// STIR/SHAKEN rules of a rate plan that can refuse a call. Signing itself is in hooks_dial.go.

// attestRule says why the plan refuses a caller ID that is not registered at level A or B for this customer
// or for the switch itself, "" when it does not.
func (e *Engine) attestRule(ctx context.Context, planID sql.NullInt64, custID int64, cli string) (string, error) {
	if !planID.Valid {
		return "", nil
	}
	var on bool
	err := e.DB.QueryRowContext(ctx, `SELECT stir_require_ab FROM rate_plans WHERE id=?`, planID.Int64).Scan(&on)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if !on {
		return "", nil
	}
	if tn := stir.NormalizeTN(cli); tn != "" { // as the signer looks it up
		var owner sql.NullInt64
		var level string
		err := e.DB.QueryRowContext(ctx, `SELECT customer_id, attest FROM stir_tns WHERE tn=?`, tn).Scan(&owner, &level)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
		if (level == "A" || level == "B") && (!owner.Valid || owner.Int64 == custID) {
			return "", nil
		}
	}
	shown := strings.TrimPrefix(trim(cli, 40), "+")
	if shown == "" {
		shown = "(none)"
	}
	return "Caller ID " + shown + " is not registered at attestation A or B, which this plan requires.", nil
}

const (
	verifyTime    = 2500 * time.Millisecond // the most a check may delay a call
	verifyHeaders = 5                       // Identity headers read of one call
)

// verifyCaller checks the signature of an incoming call and stores the result. It returns the cause and the
// reason when the plan refuses the call. Whatever goes wrong in here, the call goes on.
func (e *Engine) verifyCaller(s *session, rec *callRecord, d didInfo) (cause int, why string) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("stir: check of call %s: panic: %v", rec.uniqueid, r)
			cause, why = 0, ""
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), verifyTime)
	defer cancel()
	headers := identityHeaders(ctx, s)
	asserted := ""
	for n := 1; n <= 2 && len(headers) > 0 && asserted == "" && ctx.Err() == nil; n++ { // a call may have a sip: and a tel: one
		v := s.get("${PJSIP_HEADER(read,P-Asserted-Identity," + strconv.Itoa(n) + ")}")
		if v == "" {
			break
		}
		asserted = stir.AssertedTN(v)
	}
	if s.lost != nil {
		return 0, ""
	}
	done := make(chan stir.Report, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("stir: check of call %s: panic: %v", rec.uniqueid, r)
				done <- stir.Report{Result: stir.Unchecked, Detail: "The check failed with an internal error"}
			}
		}()
		done <- e.verifier.Check(ctx, headers, stir.Call{From: rec.src, Asserted: asserted, To: d.number, At: rec.started})
	}()
	var r stir.Report
	select {
	case r = <-done:
	case <-ctx.Done():
		r = stir.Report{Result: stir.Unchecked, Detail: "The check took too long"}
	}
	if r.Result == stir.Fail {
		switch d.onFail {
		case "sip403":
			cause = causeRejected
		case "sip503":
			cause = causeCongestion
		}
		if cause > 0 {
			why = "Signature check failed: " + r.Reason + "."
		}
	}
	args := []any{trim(rec.uniqueid, 64), d.custID, rec.carrierID, trim(rec.src, 20), trim(d.number, 20), r.Attest, trim(r.X5U, 500), r.Result, cause > 0, trim(r.Detail, 2000)}
	go func() { // the call does not wait for this
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := e.DB.ExecContext(ctx, `INSERT INTO stir_verifications (source, uniqueid, customer_id, carrier_id, orig, dest, attest, x5u, result, refused, detail)
			VALUES ('inbound',?,?,?,?,?,?,?,?,?,?)`, args...); err != nil {
			log.Printf("stir: result of call %s not saved: %v", args[0], err)
		}
	}()
	return cause, why
}

// identityHeaders reads the call's Identity headers. "y" is the short name RFC 8224 gives them; Asterisk
// keeps a header under the name it came with. A value holds quotes, brackets and semicolons but never a line
// break (the SIP parser joins folded lines), so it arrives whole. Asterisk reads about 4,000 characters at
// most and gives nothing for a longer one.
func identityHeaders(ctx context.Context, s *session) (out []string) {
	for _, name := range []string{"Identity", "y"} {
		for n := 1; len(out) < verifyHeaders && ctx.Err() == nil; n++ {
			v := s.get("${PJSIP_HEADER(read," + name + "," + strconv.Itoa(n) + ")}")
			if v == "" {
				break
			}
			out = append(out, v)
		}
	}
	return out
}
