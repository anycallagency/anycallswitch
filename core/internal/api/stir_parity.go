package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"anycall-switch/internal/stir"
)

// ---------------------------------------------------------------- private keys: check before install, remove all

// stirKeyCheck reads a pasted key without storing it and says whether it pairs with the announced certificate.
func (a *API) stirKeyCheck(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PEM string `json:"pem"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	k, err := stir.ParseKey([]byte(in.PEM))
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	_, fp := stir.PublicPEM(k)
	out := map[string]any{"key_type": "EC P-256 (ES256)", "spki_fp": fp, "match": "NONE", "cert": ""}
	var certFP, certName string
	a.DB.QueryRowContext(r.Context(), `SELECT spki_fp, name FROM stir_certs WHERE role='signing' AND status='active' LIMIT 1`).Scan(&certFP, &certName)
	if certFP != "" {
		out["match"] = stirPick(certFP == fp, "MATCH", "MISMATCH")
		out["cert"] = certName
	}
	var dup string
	if a.DB.QueryRowContext(r.Context(), `SELECT name FROM stir_keys WHERE spki_fp=?`, fp).Scan(&dup) == nil {
		out["duplicate_of"] = dup
	}
	ok(w, out)
}

// stirKeyPurge removes every key ("keys") or keys and certificates ("full"). Signing stops either way.
func (a *API) stirKeyPurge(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Mode   string `json:"mode"`
		Phrase string `json:"phrase"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	want := map[string]string{"keys": "REMOVE KEYS", "full": "REMOVE EVERYTHING"}[in.Mode]
	if want == "" {
		fail(w, http.StatusBadRequest, "Mode must be keys or full.")
		return
	}
	if strings.TrimSpace(in.Phrase) != want {
		fail(w, http.StatusBadRequest, "Type "+want+" to confirm.")
		return
	}
	ctx := r.Context()
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	var keys, certs int64
	tx.ExecContext(ctx, `UPDATE stir_keys SET enc_key=REPEAT('\0', LENGTH(enc_key))`)
	if res, err := tx.ExecContext(ctx, `DELETE FROM stir_keys`); err == nil {
		keys, _ = res.RowsAffected()
	} else {
		serverError(w, err)
		return
	}
	if in.Mode == "full" {
		res, err := tx.ExecContext(ctx, `DELETE FROM stir_certs`)
		if err != nil {
			serverError(w, err)
			return
		}
		certs, _ = res.RowsAffected()
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO settings (k, v) VALUES ('stir_enabled','0') ON DUPLICATE KEY UPDATE v='0'`); err != nil {
		serverError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	a.stirInvalidate()
	a.audit(r, currentUser(r), "stir_key_purge", in.Mode, strings.Join([]string{itoa64(keys), "keys,", itoa64(certs), "certificates"}, " "))
	ok(w, map[string]any{"keys_removed": keys, "certs_removed": certs, "signing": false})
}

func itoa64(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// ---------------------------------------------------------------- security center: trusted addresses

func (a *API) scTrustedRows(ctx context.Context) []map[string]any {
	out := []map[string]any{}
	rows, err := a.DB.QueryContext(ctx, `SELECT id, kind, address, description, created_by, created_at FROM sc_trusted ORDER BY id`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var kind, addr, desc, by string
		var at time.Time
		rows.Scan(&id, &kind, &addr, &desc, &by, &at)
		out = append(out, map[string]any{"id": id, "kind": kind, "address": addr, "description": desc, "created_by": by, "created_at": at})
	}
	return out
}

func (a *API) scTrusted(w http.ResponseWriter, r *http.Request) {
	ok(w, map[string]any{"rows": a.scTrustedRows(r.Context())})
}

func (a *API) scTrustedAdd(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Address     string `json:"address"`
		Description string `json:"description"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	addr := strings.TrimSpace(in.Address)
	kind := "ip"
	if strings.Contains(addr, "/") {
		_, n, err := net.ParseCIDR(addr)
		if err != nil {
			fail(w, http.StatusBadRequest, "Enter an IP address or a range like 203.0.113.0/24.")
			return
		}
		if ones, bits := n.Mask.Size(); bits-ones > 16 {
			fail(w, http.StatusBadRequest, "A trusted range can be at most a /16 (IPv4) or /112 (IPv6).")
			return
		}
		addr, kind = n.String(), "range"
	} else if ip := net.ParseIP(addr); ip != nil {
		addr = ip.String()
	} else {
		fail(w, http.StatusBadRequest, "Enter an IP address or a range like 203.0.113.0/24.")
		return
	}
	desc := trimTo(strings.TrimSpace(in.Description), 160)
	if desc == "" {
		fail(w, http.StatusBadRequest, "Say what this address is (for example: carrier media server).")
		return
	}
	if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO sc_trusted (kind, address, description, created_by) VALUES (?,?,?,?)`, kind, addr, desc, stirUser(r)); err != nil {
		if strings.Contains(err.Error(), "Duplicate") {
			fail(w, http.StatusConflict, "That address is already trusted.")
			return
		}
		serverError(w, err)
		return
	}
	a.audit(r, currentUser(r), "trusted_add", addr, desc)
	a.scTrusted(w, r)
}

func (a *API) scTrustedDelete(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var addr string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT address FROM sc_trusted WHERE id=?`, id).Scan(&addr); err != nil {
		fail(w, http.StatusNotFound, "That trusted address does not exist.")
		return
	}
	a.DB.ExecContext(r.Context(), `DELETE FROM sc_trusted WHERE id=?`, id)
	a.audit(r, currentUser(r), "trusted_remove", addr, "")
	a.scTrusted(w, r)
}

// scTrustedMatch returns the description of the trusted entry that covers ip, or "".
func (a *API) scTrustedMatch(ctx context.Context, ip net.IP) string {
	for _, t := range a.scTrustedRows(ctx) {
		addr, _ := t["address"].(string)
		desc, _ := t["description"].(string)
		if _, n, err := net.ParseCIDR(addr); err == nil && n.Contains(ip) {
			return desc
		}
		if x := net.ParseIP(addr); x != nil && x.Equal(ip) {
			return desc
		}
	}
	return ""
}

// scBan blocks an address from the Security Center, refusing trusted addresses first.
func (a *API) scBan(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<10))
	if err != nil {
		fail(w, http.StatusBadRequest, "The request could not be read.")
		return
	}
	var in struct{ IP string }
	json.Unmarshal(body, &in)
	if ip := net.ParseIP(strings.TrimSpace(in.IP)); ip != nil {
		if d := a.scTrustedMatch(r.Context(), ip); d != "" {
			fail(w, http.StatusConflict, "This address is on the trusted list ("+d+"). Remove it from Trusted IPs first.")
			return
		}
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	a.ban(w, r)
}

// ---------------------------------------------------------------- servers: traffic

// serverTraffic adds live and recent call counts per SIP account and per trunk.
func (a *API) serverTraffic(ctx context.Context) map[string]any {
	out := map[string]any{"calls_now": 0}
	if a.Engine != nil {
		out["calls_now"] = len(a.Engine.Live())
	}
	var hour, hourOK int
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(disposition='ANSWERED'),0) FROM cdrs WHERE started_at > NOW() - INTERVAL 1 HOUR`).Scan(&hour, &hourOK)
	out["calls_hour"], out["answered_hour"] = hour, hourOK
	busy := []map[string]any{}
	rows, err := a.DB.QueryContext(ctx, `SELECT COALESCE(s.username, CONCAT('#', d.sip_account_id)), COALESCE(cu.name,''), COUNT(*), COALESCE(SUM(d.disposition='ANSWERED'),0), COALESCE(SUM(d.billsec),0)
		FROM cdrs d LEFT JOIN sip_accounts s ON s.id=d.sip_account_id LEFT JOIN customers cu ON cu.id=d.customer_id
		WHERE d.started_at > NOW() - INTERVAL 1 HOUR AND d.sip_account_id IS NOT NULL
		GROUP BY d.sip_account_id ORDER BY COUNT(*) DESC LIMIT 10`)
	if err == nil {
		for rows.Next() {
			var acct, cust string
			var calls, ans, secs int
			rows.Scan(&acct, &cust, &calls, &ans, &secs)
			busy = append(busy, map[string]any{"account": acct, "customer": cust, "calls": calls, "answered": ans, "minutes": round1(float64(secs) / 60)})
		}
		rows.Close()
	}
	out["busiest"] = busy
	per := map[int64]map[string]int{}
	tr, err := a.DB.QueryContext(ctx, `SELECT carrier_id, COUNT(*), COALESCE(SUM(disposition='ANSWERED'),0), COALESCE(SUM(sip_code IN (401,403,407)),0)
		FROM cdrs WHERE started_at > NOW() - INTERVAL 1 DAY AND carrier_id IS NOT NULL GROUP BY carrier_id`)
	if err == nil {
		for tr.Next() {
			var id int64
			var n, ans, refused int
			tr.Scan(&id, &n, &ans, &refused)
			per[id] = map[string]int{"calls": n, "answered": ans, "refused": refused}
		}
		tr.Close()
	}
	out["per_trunk"] = per
	return out
}

func nullTime(t sql.NullTime) any {
	if t.Valid {
		return t.Time
	}
	return nil
}
