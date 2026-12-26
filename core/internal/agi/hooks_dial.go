package agi

import (
	"context"
	"log"
	"sync"
	"time"

	"anycall-switch/internal/stir"
)

// STIR/SHAKEN: each trunk attempt gets its own signed PASSporT. The Identity header value goes in the
// inherited channel variable STIR_IDENTITY; the dialplan's pre-dial handler (anycall-stir) adds it to the
// outbound INVITE with PJSIP_HEADER(add,Identity). STIR_ATTEST carries the level for reports.

var stirSigners sync.Map // *Engine -> *stir.Signer

func (e *Engine) stirSigner() *stir.Signer {
	if v, ok := stirSigners.Load(e); ok {
		return v.(*stir.Signer)
	}
	v, _ := stirSigners.LoadOrStore(e, &stir.Signer{DB: e.DB})
	return v.(*stir.Signer)
}

// StirInvalidate makes the next call re-read the signing key, certificate and settings.
func (e *Engine) StirInvalidate() { e.stirSigner().Invalidate() }

// beforeDial may set channel variables or SIP headers for one trunk attempt (STIR/SHAKEN). Owned by the STIR module.
func (e *Engine) beforeDial(ctx context.Context, s *session, acc account, carrierID int64, cli, dst string) {
	if e.DB == nil {
		return
	}
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var rule stir.PlanRule
	if acc.planID.Valid {
		var mode, max string
		if e.DB.QueryRowContext(cctx, `SELECT stir_mode, stir_max FROM rate_plans WHERE id=?`, acc.planID.Int64).Scan(&mode, &max) == nil {
			rule = stir.PlanRule{Off: mode == "off", Max: max}
		}
	}
	d := e.stirSigner().ForCallPlan(cctx, carrierID, acc.custID, rule, cli, dst, time.Now())
	if d.Sign {
		s.set("__STIR_IDENTITY", d.Identity)
		s.set("STIR_ATTEST", d.Attest)
	} else {
		if d.Note == stir.NoteOff {
			return // nothing on this switch signs, so nothing to clear
		}
		// an earlier trunk attempt on this call may have signed: the next carrier must not get that header
		s.set("__STIR_IDENTITY", "")
		s.set("STIR_ATTEST", "")
		if d.Note == stir.NoteTrunk {
			return
		}
	}
	var cust, cert any
	if acc.custID != 0 {
		cust = acc.custID
	}
	if d.CertID != 0 {
		cert = d.CertID
	}
	if _, err := e.DB.ExecContext(cctx, `INSERT INTO stir_sign_log (uniqueid, customer_id, carrier_id, orig, dest, attest, cert_id, signed, note)
		VALUES (?,?,?,?,?,?,?,?,?)`, s.env["agi_uniqueid"], cust, carrierID, stirCut(d.Orig, 20), stirCut(d.Dest, 20), d.Attest, cert, d.Sign, stirCut(d.Note, 200)); err != nil {
		log.Printf("stir: sign log: %v", err)
	}
}

func stirCut(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
