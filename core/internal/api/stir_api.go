package api

import (
	"context"
	"crypto/x509"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/stir"
)

func init() {
	settingKeys["stir_enabled"] = "bool"
	settingKeys["stir_unknown_attest"] = "str"
	settingKeys["stir_us_only"] = "bool"
	settingKeys["stir_alert_email"] = "str"
}

func (a *API) stirInvalidate() {
	if a.Engine != nil {
		a.Engine.StirInvalidate()
	}
}

func stirUser(r *http.Request) string {
	if u := currentUser(r); u != nil {
		return u.Username
	}
	return ""
}

// ---------------------------------------------------------------- overview

func (a *API) stirOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	set, err := stirSettingsMap(ctx, a)
	if err != nil {
		serverError(w, err)
		return
	}
	out := map[string]any{
		"enabled":        set["stir_enabled"] == "1",
		"unknown_attest": stirDef(set["stir_unknown_attest"], "B"),
		"us_only":        set["stir_us_only"] != "0",
		"alert_email":    set["stir_alert_email"],
	}
	key, _ := a.stirLiveKey(ctx)
	cert, _ := a.stirActiveCert(ctx)
	out["key"], out["cert"] = key, cert
	pair := key != nil && cert != nil && key["spki_fp"] == cert["spki_fp"]
	expired := cert != nil && cert["expired"] == true
	out["pair_ok"] = pair

	var tnCount, tnA int
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(attest='A'),0) FROM stir_tns`).Scan(&tnCount, &tnA)
	out["tn_count"], out["tn_a"] = tnCount, tnA

	trunks := []map[string]any{}
	rows, err := a.DB.QueryContext(ctx, `SELECT c.id, c.name, c.host, c.status, COALESCE(t.sign,0) FROM carriers c LEFT JOIN stir_trunks t ON t.carrier_id=c.id ORDER BY c.name`)
	if err != nil {
		serverError(w, err)
		return
	}
	signing := 0
	for rows.Next() {
		var id int64
		var name, host, status string
		var sign bool
		rows.Scan(&id, &name, &host, &status, &sign)
		if sign {
			signing++
		}
		trunks = append(trunks, map[string]any{"id": id, "name": name, "host": host, "status": status, "sign": sign})
	}
	rows.Close()
	out["trunks"], out["trunks_signing"] = trunks, signing

	var signed, refused, a24, b24, c24 int
	a.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(signed=1),0), COALESCE(SUM(signed=0),0), COALESCE(SUM(signed=1 AND attest='A'),0),
		COALESCE(SUM(signed=1 AND attest='B'),0), COALESCE(SUM(signed=1 AND attest='C'),0)
		FROM stir_sign_log WHERE at > NOW() - INTERVAL 1 DAY`).Scan(&signed, &refused, &a24, &b24, &c24)
	out["signed_24h"], out["unsigned_24h"] = signed, refused
	out["by_attest"] = map[string]int{"A": a24, "B": b24, "C": c24}
	var vp, vf int // the tool; incoming calls are counted under "inbound"
	a.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(result='pass'),0), COALESCE(SUM(result='fail'),0) FROM stir_verifications WHERE source='tool' AND at > NOW() - INTERVAL 1 DAY`).Scan(&vp, &vf)
	out["verify_24h"] = map[string]int{"pass": vp, "fail": vf}

	// the call path, step by step, like the reference overview
	checks := []map[string]any{
		{"name": "Signing key", "ok": key != nil, "note": stirPick(key != nil, "A live ES256 key is stored encrypted.", "No live key. Generate or upload one on Private Keys.")},
		{"name": "Signing certificate", "ok": cert != nil && !expired, "note": stirPick(cert == nil, "No active certificate. Add one on Certificates.", stirPick(expired, "Expired: an expired certificate cannot sign. Replace it before relying on attestation.", "Inside its validity window."))},
		{"name": "Key and certificate pair", "ok": pair, "note": stirPick(pair, "The certificate's public key matches the live key.", "The live key does not match the certificate this switch announces.")},
		{"name": "Certificate URL (x5u)", "ok": cert != nil && cert["x5u_url"] != "", "note": "Verifiers download the certificate from this address. It must be public HTTPS."},
		{"name": "Trunks that sign", "ok": signing > 0, "note": fmt.Sprintf("%d of %d trunks add an Identity header.", signing, len(trunks))},
		{"name": "Signing switched on", "ok": out["enabled"], "note": "Settings below. When off, no call is signed."},
	}
	out["checks"] = checks
	var endpoints, overrides int
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM ps_endpoints`).Scan(&endpoints)
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM stir_tns WHERE cert_id IS NOT NULL`).Scan(&overrides)
	out["asterisk"] = map[string]any{"configured": a.AMI.Configured(), "connected": a.AMI.Connected(), "endpoints": endpoints}
	out["tn_overrides"] = overrides
	if out["inbound"], err = a.stirInbound(ctx); err != nil {
		serverError(w, err)
		return
	}
	state := "MISSING"
	switch {
	case key != nil && cert != nil && expired:
		state = "EXPIRED"
	case key != nil && cert != nil && pair && out["enabled"] == true && signing > 0:
		state = "LIVE"
	case key != nil && cert != nil && pair:
		state = "READY — NOT SIGNING"
	case key != nil || cert != nil:
		state = "INCOMPLETE"
	}
	out["state"] = state

	recent := []map[string]any{}
	mine, mineArgs := custScope(r, "l.customer_id")
	lr, err := a.DB.QueryContext(ctx, `SELECT l.at, l.orig, l.dest, l.attest, l.signed, l.note, COALESCE(c.name,''), `+custNameSQL("cu", "l.customer_id")+`
		FROM stir_sign_log l LEFT JOIN carriers c ON c.id=l.carrier_id LEFT JOIN customers cu ON cu.id=l.customer_id WHERE 1=1`+mine+` ORDER BY l.id DESC LIMIT 15`, mineArgs...)
	if err == nil {
		for lr.Next() {
			var at time.Time
			var o, d, at2, note, trunk, cust string
			var sg bool
			lr.Scan(&at, &o, &d, &at2, &sg, &note, &trunk, &cust)
			recent = append(recent, map[string]any{"at": at, "orig": o, "dest": d, "attest": at2, "signed": sg, "note": note, "trunk": trunk, "customer": cust})
		}
		lr.Close()
	}
	stirHide(r, recent)
	out["recent"] = recent
	ok(w, out)
}

func stirPick[T any](c bool, a, b T) T {
	if c {
		return a
	}
	return b
}

func stirDef(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func stirSettingsMap(ctx context.Context, a *API) (map[string]string, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT k, v FROM settings WHERE k LIKE 'stir\_%'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		rows.Scan(&k, &v)
		out[k] = v
	}
	return out, rows.Err()
}

func (a *API) stirSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled       *bool   `json:"enabled"`
		UnknownAttest *string `json:"unknown_attest"`
		USOnly        *bool   `json:"us_only"`
		AlertEmail    *string `json:"alert_email"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	put := map[string]string{}
	if in.Enabled != nil {
		put["stir_enabled"] = stirPick(*in.Enabled, "1", "0")
	}
	if in.USOnly != nil {
		put["stir_us_only"] = stirPick(*in.USOnly, "1", "0")
	}
	if in.UnknownAttest != nil {
		if *in.UnknownAttest != "B" && *in.UnknownAttest != "C" {
			fail(w, http.StatusBadRequest, "Unknown numbers are signed at B or C.")
			return
		}
		put["stir_unknown_attest"] = *in.UnknownAttest
	}
	if in.AlertEmail != nil {
		e := strings.TrimSpace(*in.AlertEmail)
		if e != "" && (!strings.Contains(e, "@") || len(e) > 160) {
			fail(w, http.StatusBadRequest, "Enter a valid email address or leave it empty.")
			return
		}
		put["stir_alert_email"] = e
	}
	if in.Enabled != nil && *in.Enabled {
		if k, _ := a.stirLiveKey(r.Context()); k == nil {
			fail(w, http.StatusConflict, "Add a signing key and certificate before switching signing on.")
			return
		}
	}
	for k, v := range put {
		if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO settings (k, v) VALUES (?, ?) ON DUPLICATE KEY UPDATE v=VALUES(v)`, k, v); err != nil {
			serverError(w, err)
			return
		}
	}
	a.stirInvalidate()
	a.audit(r, currentUser(r), "stir_settings", "", fmt.Sprint(put))
	a.stirOverview(w, r)
}

func (a *API) stirTrunk(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var in struct {
		Sign bool `json:"sign"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	var name string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT name FROM carriers WHERE id=?`, id).Scan(&name); err != nil {
		fail(w, http.StatusNotFound, "That trunk does not exist.")
		return
	}
	if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO stir_trunks (carrier_id, sign) VALUES (?, ?) ON DUPLICATE KEY UPDATE sign=VALUES(sign)`, id, in.Sign); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, currentUser(r), "stir_trunk", name, stirPick(in.Sign, "sign", "no sign"))
	ok(w, map[string]any{"id": id, "sign": in.Sign})
}

// ---------------------------------------------------------------- keys

func (a *API) stirLiveKey(ctx context.Context) (map[string]any, error) {
	rows, err := a.stirKeyRows(ctx, "WHERE k.status='live' ORDER BY k.id DESC LIMIT 1")
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

func (a *API) stirKeyRows(ctx context.Context, where string) ([]map[string]any, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT k.id, k.name, k.alg, k.public_pem, k.spki_fp, k.source, k.status, k.created_by, k.created_at, k.replaced_at,
		(SELECT COUNT(*) FROM stir_certs c WHERE c.spki_fp=k.spki_fp AND c.role='signing' AND c.status<>'retired'),
		COALESCE((SELECT c.name FROM stir_certs c WHERE c.spki_fp=k.spki_fp AND c.role='signing' AND c.status='active' LIMIT 1),''),
		(SELECT MAX(c.not_after) FROM stir_certs c WHERE c.spki_fp=k.spki_fp AND c.role='signing' AND c.status<>'retired')
		FROM stir_keys k `+where)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var name, alg, pub, fp, src, st, by string
		var at time.Time
		var certs int
		var active string
		var replaced, certEnd sql.NullTime
		if err := rows.Scan(&id, &name, &alg, &pub, &fp, &src, &st, &by, &at, &replaced, &certs, &active, &certEnd); err != nil {
			return nil, err
		}
		certStatus := "NONE"
		if certEnd.Valid {
			d := time.Until(certEnd.Time)
			certStatus = stirPick(d < 0, "EXPIRED", stirPick(d < 30*24*time.Hour, "EXPIRING_SOON", "VALID"))
		}
		m := map[string]any{"id": id, "name": name, "alg": alg, "public_pem": pub, "spki_fp": fp, "source": src,
			"status": st, "created_by": by, "created_at": at, "paired_certs": certs, "active_cert": active, "cert_status": certStatus, "replaced_at": nil}
		if replaced.Valid {
			m["replaced_at"] = replaced.Time
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (a *API) stirKeys(w http.ResponseWriter, r *http.Request) {
	rows, err := a.stirKeyRows(r.Context(), "ORDER BY k.status='live' DESC, k.id DESC")
	if err != nil {
		serverError(w, err)
		return
	}
	cert, _ := a.stirActiveCert(r.Context())
	mismatch := false
	for _, k := range rows {
		if k["status"] == "live" && cert != nil && cert["spki_fp"] != k["spki_fp"] {
			mismatch = true
		}
	}
	ok(w, map[string]any{"rows": rows, "mismatch": mismatch})
}

func (a *API) stirKeySave(w http.ResponseWriter, r *http.Request, name string, keyPEM []byte, source string, makeLive bool, allowMismatch ...bool) {
	k, err := stir.ParseKey(keyPEM)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	pub, fp := stir.PublicPEM(k)
	if makeLive && !(len(allowMismatch) > 0 && allowMismatch[0]) {
		var certSPKI string
		a.DB.QueryRowContext(r.Context(), `SELECT spki_fp FROM stir_certs WHERE role='signing' AND status='active' LIMIT 1`).Scan(&certSPKI)
		if certSPKI != "" && certSPKI != fp {
			fail(w, http.StatusConflict, "This key does not match the certificate the switch announces. Calls would fail verification. Tick the mismatch box to install it anyway.")
			return
		}
	}
	sealed, err := stir.Seal(keyPEM)
	if err != nil {
		serverError(w, err)
		return
	}
	name = trimTo(strings.TrimSpace(name), 80)
	if name == "" {
		name = "Signing key " + time.Now().Format("2006-01-02")
	}
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	var live int
	tx.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM stir_keys WHERE status='live'`).Scan(&live)
	status := "superseded"
	if makeLive || live == 0 {
		status = "live"
		if _, err := tx.ExecContext(r.Context(), `UPDATE stir_keys SET status='superseded', replaced_at=NOW() WHERE status='live'`); err != nil {
			serverError(w, err)
			return
		}
	}
	res, err := tx.ExecContext(r.Context(), `INSERT INTO stir_keys (name, enc_key, public_pem, spki_fp, source, status, created_by) VALUES (?,?,?,?,?,?,?)`,
		name, sealed, pub, fp, source, status, stirUser(r))
	if err != nil {
		dbError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	id, _ := res.LastInsertId()
	a.stirInvalidate()
	a.audit(r, currentUser(r), "stir_key_"+source, name, "fingerprint "+fp[:16])
	rows, _ := a.stirKeyRows(r.Context(), "WHERE k.id="+strconv.FormatInt(id, 10))
	if len(rows) == 1 {
		ok(w, rows[0])
		return
	}
	ok(w, map[string]any{"id": id})
}

func (a *API) stirKeyGenerate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Live bool   `json:"live"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	p, err := stir.GenerateKey()
	if err != nil {
		serverError(w, err)
		return
	}
	a.stirKeySave(w, r, in.Name, p, "generated", in.Live)
}

func (a *API) stirKeyUpload(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name          string `json:"name"`
		PEM           string `json:"pem"`
		Live          bool   `json:"live"`
		AllowMismatch bool   `json:"allow_mismatch"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	a.stirKeySave(w, r, in.Name, []byte(in.PEM), "uploaded", in.Live, in.AllowMismatch)
}

func (a *API) stirKeyActivate(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	var name string
	if err := tx.QueryRowContext(r.Context(), `SELECT name FROM stir_keys WHERE id=?`, id).Scan(&name); err != nil {
		fail(w, http.StatusNotFound, "That key does not exist.")
		return
	}
	tx.ExecContext(r.Context(), `UPDATE stir_keys SET status='superseded', replaced_at=NOW() WHERE status='live' AND id<>?`, id)
	tx.ExecContext(r.Context(), `UPDATE stir_keys SET status='live', replaced_at=NULL WHERE id=?`, id)
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	a.stirInvalidate()
	a.audit(r, currentUser(r), "stir_key_live", name, "")
	a.stirKeys(w, r)
}

// stirKeyDelete shreds a superseded key. The live key cannot be deleted while it signs.
func (a *API) stirKeyDelete(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var name, status string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT name, status FROM stir_keys WHERE id=?`, id).Scan(&name, &status); err != nil {
		fail(w, http.StatusNotFound, "That key does not exist.")
		return
	}
	if status == "live" {
		var on string
		a.DB.QueryRowContext(r.Context(), `SELECT v FROM settings WHERE k='stir_enabled'`).Scan(&on)
		if on == "1" {
			fail(w, http.StatusConflict, "This is the live signing key. Switch signing off or make another key live first.")
			return
		}
	}
	// overwrite before delete so the encrypted bytes do not linger in the row's old pages
	a.DB.ExecContext(r.Context(), `UPDATE stir_keys SET enc_key=REPEAT('\0', LENGTH(enc_key)) WHERE id=?`, id)
	if _, err := a.DB.ExecContext(r.Context(), `DELETE FROM stir_keys WHERE id=?`, id); err != nil {
		serverError(w, err)
		return
	}
	a.stirInvalidate()
	a.audit(r, currentUser(r), "stir_key_shred", name, status)
	a.stirKeys(w, r)
}

// ---------------------------------------------------------------- certificates

func (a *API) stirActiveCert(ctx context.Context) (map[string]any, error) {
	rows, err := a.stirCertRows(ctx, "WHERE role='signing' AND status='active' ORDER BY id DESC LIMIT 1")
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

func (a *API) stirCertRows(ctx context.Context, where string) ([]map[string]any, error) {
	live := ""
	a.DB.QueryRowContext(ctx, `SELECT spki_fp FROM stir_keys WHERE status='live' ORDER BY id DESC LIMIT 1`).Scan(&live)
	rows, err := a.DB.QueryContext(ctx, `SELECT id, name, role, pem, common_name, issuer, serial, not_before, not_after, fingerprint, spki_fp, x5u_url, status, created_at,
		(SELECT COUNT(*) FROM stir_tns t WHERE t.cert_id=stir_certs.id) FROM stir_certs `+where)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	now := time.Now()
	for rows.Next() {
		var id int64
		var name, role, pemS, cn, iss, serial, fp, spki, x5u, st string
		var nb, na sql.NullTime
		var at time.Time
		var tns int
		if err := rows.Scan(&id, &name, &role, &pemS, &cn, &iss, &serial, &nb, &na, &fp, &spki, &x5u, &st, &at, &tns); err != nil {
			return nil, err
		}
		days := 0
		if na.Valid {
			days = int(na.Time.Sub(now).Hours() / 24)
		}
		match := "unknown"
		if live != "" && role == "signing" {
			match = stirPick(live == spki, "match", "mismatch")
		}
		m := map[string]any{"id": id, "name": name, "role": role, "pem": pemS, "common_name": cn, "issuer": iss, "serial": serial,
			"not_before": nb.Time, "not_after": na.Time, "days_left": days, "expired": na.Valid && now.After(na.Time),
			"fingerprint": fp, "spki_fp": spki, "x5u_url": x5u, "status": st, "created_at": at, "key_match": match, "tn_overrides": tns}
		isCA := false
		if ci, err := stir.ParseCerts([]byte(pemS)); err == nil {
			m["tn_auth_list"], m["algorithm"], m["crl"], m["is_ca"] = ci[0].TNAuthList, ci[0].Algorithm, ci[0].CRL, ci[0].IsCA
			m["spc"], m["subject"], m["key_usage"] = ci[0].SPC, ci[0].Subject, ci[0].KeyUsage
			isCA = ci[0].IsCA
			if !ci[0].TNAuthList && role == "signing" {
				m["warnings"] = []string{"No TNAuthList: real verifiers refuse a SHAKEN certificate without one. Fine for a lab."}
			}
		}
		state := "VALID"
		switch {
		case na.Valid && now.After(na.Time):
			state = "EXPIRED"
		case role == "signing" && isCA:
			state = "INVALID"
		case days < 30:
			state = "EXPIRING_SOON"
		}
		m["state"] = state
		blockers := []string{}
		if role == "signing" {
			if state == "EXPIRED" {
				blockers = append(blockers, "Expired.")
			}
			if isCA {
				blockers = append(blockers, "A CA certificate cannot sign calls.")
			}
			if match == "mismatch" {
				blockers = append(blockers, "Does not pair with the live signing key.")
			}
			if live == "" {
				blockers = append(blockers, "There is no live signing key.")
			}
			if x5u == "" {
				blockers = append(blockers, "No certificate URL (x5u).")
			}
		}
		m["blockers"] = blockers
		m["activatable"] = role == "signing" && st != "active" && len(blockers) == 0
		m["deletable"] = st != "active"
		out = append(out, m)
	}
	return out, rows.Err()
}

func (a *API) stirCerts(w http.ResponseWriter, r *http.Request) {
	rows, err := a.stirCertRows(r.Context(), "ORDER BY status='active' DESC, role, id DESC")
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows, "public_base": a.stirPublicBase(r)})
}

// stirPublicBase is where this switch can publish a certificate (verifiers fetch x5u over HTTPS).
func (a *API) stirPublicBase(r *http.Request) string {
	var portal string
	a.DB.QueryRowContext(r.Context(), `SELECT v FROM settings WHERE k='portal_url'`).Scan(&portal)
	portal = strings.TrimRight(strings.TrimSpace(portal), "/")
	if portal == "" {
		scheme := "https"
		if r.TLS == nil && r.Header.Get("X-Forwarded-Proto") == "" {
			scheme = "http"
		}
		portal = scheme + "://" + r.Host
	}
	if i := strings.Index(portal[8:], "/"); i >= 0 && strings.HasPrefix(portal, "https://") {
		portal = portal[:8+i]
	}
	return portal + "/stir/cert/"
}

func (a *API) stirCertAdd(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name   string `json:"name"`
		PEM    string `json:"pem"`
		X5U    string `json:"x5u_url"`
		Role   string `json:"role"`
		Active bool   `json:"activate"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	certs, err := stir.ParseCerts([]byte(in.PEM))
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	ids, err := a.stirCertInsert(r, in.Name, in.X5U, in.Role, certs)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if in.Active && len(ids) > 0 {
		if msg := a.stirCertMakeActive(r, ids[0]); msg != "" {
			fail(w, http.StatusConflict, "Saved, but not activated: "+msg)
			return
		}
	}
	a.stirCerts(w, r)
}

// stirCertInsert stores a bundle: the first certificate in role (signing by default), the rest as CA certificates.
func (a *API) stirCertInsert(r *http.Request, name, x5u, role string, certs []stir.CertInfo) ([]int64, error) {
	x5u = strings.TrimSpace(x5u)
	if x5u != "" && !strings.HasPrefix(x5u, "https://") && !strings.HasPrefix(x5u, "http://") {
		return nil, errors.New("The certificate URL must start with https://.")
	}
	var ids []int64
	for i, c := range certs {
		rl, nm, u := "signing", strings.TrimSpace(name), x5u
		// later certificates in a bundle are the chain; a lone CA certificate is a CA unless asked otherwise
		if role == "ca" || i > 0 || (c.IsCA && role == "") {
			rl, u = "ca", ""
		}
		if nm == "" || i > 0 {
			nm = c.CommonName
		}
		if rl == "signing" && u == "" {
			u = a.stirPublicBase(r) + c.Fingerprint[:16] + ".pem"
		}
		var existing int64
		if a.DB.QueryRowContext(r.Context(), `SELECT id FROM stir_certs WHERE fingerprint=?`, c.Fingerprint).Scan(&existing) == nil {
			if i == 0 {
				return nil, errors.New("This certificate is already on the list.")
			}
			continue
		}
		res, err := a.DB.ExecContext(r.Context(), `INSERT INTO stir_certs (name, role, pem, common_name, issuer, serial, not_before, not_after, fingerprint, spki_fp, x5u_url)
			VALUES (?,?,?,?,?,?,?,?,?,?,?)`, trimTo(nm, 80), rl, c.PEM, trimTo(c.CommonName, 255), trimTo(c.Issuer, 255), trimTo(c.Serial, 80),
			c.NotBefore, c.NotAfter, c.Fingerprint, c.SPKI, trimTo(u, 500))
		if err != nil {
			return nil, err
		}
		id, _ := res.LastInsertId()
		ids = append(ids, id)
		a.audit(r, currentUser(r), "stir_cert_add", nm, rl+" "+c.Fingerprint[:16])
	}
	return ids, nil
}

func (a *API) stirCertTest(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CN   string `json:"common_name"`
		Days int    `json:"days"`
		X5U  string `json:"x5u_url"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	p, err := stir.Load(r.Context(), a.DB)
	if p == nil || p.Key == nil {
		fail(w, http.StatusConflict, "Generate or upload a signing key first. The test certificate is issued for the live key.")
		return
	}
	_ = err
	days := in.Days
	if days == 0 {
		days = 90
	}
	if days < 1 || days > 365 {
		fail(w, http.StatusBadRequest, "Valid for must be between 1 and 365 days.")
		return
	}
	cn := trimTo(strings.TrimSpace(in.CN), 120)
	if cn == "" {
		cn = "SHAKEN TEST"
	}
	leaf, ca, err := stir.TestCert(p.Key, cn, days, time.Now())
	if err != nil {
		serverError(w, err)
		return
	}
	certs, _ := stir.ParseCerts([]byte(leaf + ca))
	ids, err := a.stirCertInsert(r, cn+" (test)", in.X5U, "signing", certs)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(ids) > 0 {
		var active int
		a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM stir_certs WHERE role='signing' AND status='active'`).Scan(&active)
		if active == 0 {
			a.stirCertMakeActive(r, ids[0])
		}
	}
	a.stirCerts(w, r)
}

// stirCertMakeActive returns a refusal message, or "" when the certificate is now the one announced.
func (a *API) stirCertMakeActive(r *http.Request, id int64) string {
	ctx := r.Context()
	var role, spki, x5u, name string
	var na sql.NullTime
	if err := a.DB.QueryRowContext(ctx, `SELECT role, spki_fp, x5u_url, not_after, name FROM stir_certs WHERE id=?`, id).Scan(&role, &spki, &x5u, &na, &name); err != nil {
		return "That certificate does not exist."
	}
	if role != "signing" {
		return "A CA certificate cannot sign. Activate the signing certificate."
	}
	if na.Valid && time.Now().After(na.Time) {
		return "This certificate has expired."
	}
	if x5u == "" {
		return "Set the certificate URL (x5u) first."
	}
	var live string
	a.DB.QueryRowContext(ctx, `SELECT spki_fp FROM stir_keys WHERE status='live' LIMIT 1`).Scan(&live)
	if live == "" {
		return "There is no live signing key."
	}
	if live != spki {
		return "This certificate does NOT pair with the live signing key."
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err.Error()
	}
	defer tx.Rollback()
	tx.ExecContext(ctx, `UPDATE stir_certs SET status='retired' WHERE role='signing' AND status='active'`)
	tx.ExecContext(ctx, `UPDATE stir_certs SET status='active' WHERE id=?`, id)
	if err := tx.Commit(); err != nil {
		return err.Error()
	}
	a.stirInvalidate()
	a.audit(r, currentUser(r), "stir_cert_activate", name, "")
	return ""
}

func (a *API) stirCertActivate(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	if msg := a.stirCertMakeActive(r, id); msg != "" {
		fail(w, http.StatusConflict, msg)
		return
	}
	a.stirCerts(w, r)
}

func (a *API) stirCertUpdate(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var in struct {
		Name *string `json:"name"`
		X5U  *string `json:"x5u_url"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.X5U != nil {
		u := strings.TrimSpace(*in.X5U)
		if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
			fail(w, http.StatusBadRequest, "The certificate URL must start with https://.")
			return
		}
		a.DB.ExecContext(r.Context(), `UPDATE stir_certs SET x5u_url=? WHERE id=?`, trimTo(u, 500), id)
	}
	if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
		a.DB.ExecContext(r.Context(), `UPDATE stir_certs SET name=? WHERE id=?`, trimTo(strings.TrimSpace(*in.Name), 80), id)
	}
	a.stirInvalidate()
	a.audit(r, currentUser(r), "stir_cert_edit", strconv.FormatInt(id, 10), "")
	a.stirCerts(w, r)
}

func (a *API) stirCertDelete(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var st, name string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT status, name FROM stir_certs WHERE id=?`, id).Scan(&st, &name); err != nil {
		fail(w, http.StatusNotFound, "That certificate does not exist.")
		return
	}
	if st == "active" {
		fail(w, http.StatusConflict, "This is the certificate the switch announces. Activate another one first.")
		return
	}
	if _, err := a.DB.ExecContext(r.Context(), `DELETE FROM stir_certs WHERE id=?`, id); err != nil {
		dbError(w, err)
		return
	}
	a.audit(r, currentUser(r), "stir_cert_delete", name, "")
	a.stirCerts(w, r)
}

// stirCertPublic serves a signing certificate (public data) so it can be the x5u address.
func (a *API) stirCertPublic(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSuffix(r.PathValue("name"), ".pem")
	if len(name) < 16 || len(name) > 64 || strings.Trim(name, "0123456789abcdef") != "" {
		http.NotFound(w, r)
		return
	}
	var p string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT pem FROM stir_certs WHERE fingerprint LIKE CONCAT(?, '%') AND status<>'retired' ORDER BY role='signing' DESC LIMIT 1`, name).Scan(&p); err != nil {
		http.NotFound(w, r)
		return
	}
	// chain: leaf then the CA certificates
	rows, err := a.DB.QueryContext(r.Context(), `SELECT pem FROM stir_certs WHERE role='ca' ORDER BY id`)
	if err == nil {
		for rows.Next() {
			var c string
			rows.Scan(&c)
			p += c
		}
		rows.Close()
	}
	w.Header().Set("Content-Type", "application/x-pem-file")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	io.WriteString(w, p)
}

// ---------------------------------------------------------------- signing numbers (TNs)

func (a *API) stirTNs(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	limit := stirClamp(stirAtoiQ(r, "limit", 100), 1, 500)
	offset := stirClamp(stirAtoiQ(r, "offset", 0), 0, 1<<30)
	where, args := "WHERE 1=1", []any{}
	if q != "" {
		where += " AND (t.tn LIKE ? OR t.note LIKE ? OR cu.name LIKE ?)"
		like := "%" + q + "%"
		args = append(args, like, like, like)
	}
	// attest=A,BC and override=any,broken are lists: a number shows when it matches ANY value of each
	atF, okA := rsMulti(w, r, "attest", "attestation", func(s string) (any, bool) {
		switch strings.ToUpper(s) {
		case "A", "B", "C", "BC":
			return strings.ToUpper(s), true
		}
		return "Use one or more of: A, B, C, BC.", false
	})
	ovF, okO := rsMulti(w, r, "override", "override", rsEnum("any", "broken", "inherit"))
	if !okA || !okO {
		return
	}
	if len(atF) > 0 {
		var levels []any
		for _, v := range atF {
			if v == "BC" {
				levels = append(levels, "B", "C")
			} else {
				levels = append(levels, v)
			}
		}
		where += " AND " + rsIn("t.attest", levels)
		args = append(args, levels...)
	}
	live := ""
	a.DB.QueryRowContext(r.Context(), `SELECT spki_fp FROM stir_keys WHERE status='live' LIMIT 1`).Scan(&live)
	if len(ovF) > 0 {
		var or []string
		for _, v := range ovF {
			switch v {
			case "any":
				or = append(or, "t.cert_id IS NOT NULL")
			case "broken":
				or, args = append(or, "(t.cert_id IS NOT NULL AND (c.status='retired' OR c.spki_fp<>?))"), append(args, live)
			case "inherit":
				or = append(or, "t.cert_id IS NULL")
			}
		}
		where += " AND (" + strings.Join(or, " OR ") + ")"
	}
	var total int
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM stir_tns t LEFT JOIN customers cu ON cu.id=t.customer_id LEFT JOIN stir_certs c ON c.id=t.cert_id `+where, args...).Scan(&total)
	rows, err := a.DB.QueryContext(r.Context(), `SELECT t.id, t.tn, t.customer_id, COALESCE(cu.name,''), t.attest, t.cert_id, COALESCE(c.name,''), COALESCE(c.status,''),
		COALESCE(c.spki_fp,''), COALESCE(c.x5u_url,''), t.note, t.created_at FROM stir_tns t LEFT JOIN customers cu ON cu.id=t.customer_id LEFT JOIN stir_certs c ON c.id=t.cert_id `+where+
		` ORDER BY t.id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var cust, cert sql.NullInt64
		var tn, cname, at, certName, certSt, spki, x5u, note string
		var created time.Time
		rows.Scan(&id, &tn, &cust, &cname, &at, &cert, &certName, &certSt, &spki, &x5u, &note, &created)
		ov := "inherit"
		if cert.Valid {
			ov = stirPick(certSt == "retired" || spki != live, "broken", "pinned")
		}
		out = append(out, map[string]any{"id": id, "tn": tn, "customer_id": cust.Int64, "customer": cname, "attest": at,
			"cert_id": cert.Int64, "cert": certName, "cert_url": x5u, "override": ov, "has_override": cert.Valid, "note": note, "created_at": created})
	}
	var a1, b1, c1, broken int
	a.DB.QueryRowContext(r.Context(), `SELECT COALESCE(SUM(attest='A'),0), COALESCE(SUM(attest='B'),0), COALESCE(SUM(attest='C'),0) FROM stir_tns`).Scan(&a1, &b1, &c1)
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM stir_tns t JOIN stir_certs c ON c.id=t.cert_id WHERE c.status='retired' OR c.spki_fp<>?`, live).Scan(&broken)
	ok(w, map[string]any{"rows": out, "total": total, "counts": map[string]int{"A": a1, "B": b1, "C": c1, "broken": broken}})
}

func stirAtoiQ(r *http.Request, k string, d int) int {
	if v, err := strconv.Atoi(r.URL.Query().Get(k)); err == nil {
		return v
	}
	return d
}

type tnIn struct {
	TN         string `json:"tn"`
	CustomerID int64  `json:"customer_id"`
	Attest     string `json:"attest"`
	CertID     int64  `json:"cert_id"`
	CertKeep   bool   `json:"cert_keep"`
	Note       string `json:"note"`
}

func (a *API) tnValidate(ctx context.Context, in *tnIn) error {
	in.TN = stir.NormalizeTN(in.TN)
	if len(in.TN) < 8 || len(in.TN) > 15 {
		return errors.New("Enter the number in full international form, e.g. 12025550100.")
	}
	if in.Attest != "A" && in.Attest != "B" && in.Attest != "C" {
		return errors.New("Attestation must be A, B or C.")
	}
	if in.CustomerID != 0 {
		var x int
		if a.DB.QueryRowContext(ctx, `SELECT 1 FROM customers WHERE id=?`, in.CustomerID).Scan(&x) != nil {
			return errors.New("That customer does not exist.")
		}
	}
	if in.CertID != 0 {
		var role string
		if a.DB.QueryRowContext(ctx, `SELECT role FROM stir_certs WHERE id=?`, in.CertID).Scan(&role) != nil || role != "signing" {
			return errors.New("Pick a signing certificate for the override.")
		}
	}
	in.Note = trimTo(strings.TrimSpace(in.Note), 160)
	return nil
}

func stirNull(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

func (a *API) stirTNCreate(w http.ResponseWriter, r *http.Request) {
	var in tnIn
	if !readJSON(w, r, &in) {
		return
	}
	if err := a.tnValidate(r.Context(), &in); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := a.DB.ExecContext(r.Context(), `INSERT INTO stir_tns (tn, customer_id, attest, cert_id, note) VALUES (?,?,?,?,?)`,
		in.TN, stirNull(in.CustomerID), in.Attest, stirNull(in.CertID), in.Note)
	if err != nil {
		dbError(w, err)
		return
	}
	id, _ := res.LastInsertId()
	a.audit(r, currentUser(r), "stir_tn_add", in.TN, in.Attest)
	ok(w, map[string]any{"id": id, "tn": in.TN})
}

func (a *API) stirTNUpdate(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var in tnIn
	if !readJSON(w, r, &in) {
		return
	}
	if err := a.tnValidate(r.Context(), &in); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	q, args := `UPDATE stir_tns SET tn=?, customer_id=?, attest=?, cert_id=?, note=? WHERE id=?`, []any{in.TN, stirNull(in.CustomerID), in.Attest, stirNull(in.CertID), in.Note, id}
	if in.CertKeep {
		q, args = `UPDATE stir_tns SET tn=?, customer_id=?, attest=?, note=? WHERE id=?`, []any{in.TN, stirNull(in.CustomerID), in.Attest, in.Note, id}
	}
	res, err := a.DB.ExecContext(r.Context(), q, args...)
	if err != nil {
		dbError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var x int
		if a.DB.QueryRowContext(r.Context(), `SELECT 1 FROM stir_tns WHERE id=?`, id).Scan(&x) != nil {
			fail(w, http.StatusNotFound, "That number does not exist.")
			return
		}
	}
	a.audit(r, currentUser(r), "stir_tn_edit", in.TN, in.Attest)
	ok(w, map[string]any{"id": id, "tn": in.TN})
}

func (a *API) stirTNDelete(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var tn string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT tn FROM stir_tns WHERE id=?`, id).Scan(&tn); err != nil {
		fail(w, http.StatusNotFound, "That number does not exist.")
		return
	}
	a.DB.ExecContext(r.Context(), `DELETE FROM stir_tns WHERE id=?`, id)
	a.audit(r, currentUser(r), "stir_tn_delete", tn, "")
	ok(w, map[string]any{"deleted": id})
}

// stirTNImport takes CSV text: number[,attestation[,customer id[,note]]]; a header row is skipped.
func (a *API) stirTNImport(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CSV      string `json:"csv"`
		DryRun   bool   `json:"dry_run"`
		Attest   string `json:"attest"`   // A, B or C for every row; empty = read it from the file
		Existing string `json:"existing"` // "update" (default) or "skip"
		CertID   int64  `json:"cert_id"`  // pin every imported number to this certificate
	}
	if !readJSON(w, r, &in) {
		return
	}
	cr := csv.NewReader(strings.NewReader(in.CSV))
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	recs, err := cr.ReadAll()
	if err != nil {
		fail(w, http.StatusBadRequest, "The file is not valid CSV: "+err.Error())
		return
	}
	if len(recs) > 20000 {
		fail(w, http.StatusBadRequest, "Import at most 20,000 numbers at a time.")
		return
	}
	added, updated, skipped := 0, 0, 0
	problems := []string{}
	if in.Attest != "" && !contains([]string{"A", "B", "C"}, strings.ToUpper(in.Attest)) {
		fail(w, http.StatusBadRequest, "Attestation must be A, B or C.")
		return
	}
	for i, rec := range recs {
		if len(rec) == 0 || strings.TrimSpace(strings.Join(rec, "")) == "" {
			continue
		}
		if i == 0 && stir.NormalizeTN(rec[0]) == "" {
			continue // header
		}
		t := tnIn{TN: rec[0]}
		if len(rec) > 1 {
			t.Attest = strings.ToUpper(strings.TrimSpace(rec[1]))
		}
		if len(rec) > 2 && strings.TrimSpace(rec[2]) != "" {
			t.CustomerID, _ = strconv.ParseInt(strings.TrimSpace(rec[2]), 10, 64)
		}
		if len(rec) > 3 {
			t.Note = rec[3]
		}
		if in.Attest != "" {
			t.Attest = strings.ToUpper(in.Attest)
		} else if t.Attest == "" {
			t.Attest = "A"
		}
		t.CertID = in.CertID
		if err := a.tnValidate(r.Context(), &t); err != nil {
			if len(problems) < 50 {
				problems = append(problems, fmt.Sprintf("Line %d: %s", i+1, err.Error()))
			}
			continue
		}
		if in.Existing == "skip" || in.DryRun {
			var x int
			if a.DB.QueryRowContext(r.Context(), `SELECT 1 FROM stir_tns WHERE tn=?`, t.TN).Scan(&x) == nil {
				if in.Existing == "skip" {
					skipped++
				} else {
					updated++
				}
				continue
			}
		}
		if in.DryRun {
			added++
			continue
		}
		res, err := a.DB.ExecContext(r.Context(), `INSERT INTO stir_tns (tn, customer_id, attest, cert_id, note) VALUES (?,?,?,?,?)
			ON DUPLICATE KEY UPDATE customer_id=VALUES(customer_id), attest=VALUES(attest), cert_id=IF(VALUES(cert_id) IS NULL, cert_id, VALUES(cert_id)), note=IF(VALUES(note)='', note, VALUES(note))`,
			t.TN, stirNull(t.CustomerID), t.Attest, stirNull(t.CertID), t.Note)
		if err != nil {
			serverError(w, err)
			return
		}
		if n, _ := res.RowsAffected(); n == 1 {
			added++
		} else if n == 2 {
			updated++
		}
	}
	if !in.DryRun {
		a.audit(r, currentUser(r), "stir_tn_import", "", fmt.Sprintf("%d added, %d updated, %d skipped, %d refused", added, updated, skipped, len(problems)))
	}
	ok(w, map[string]any{"added": added, "updated": updated, "skipped": skipped, "problems": problems, "dry_run": in.DryRun})
}

// ---------------------------------------------------------------- identity test and verification

func (a *API) stirIdentityTest(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Orig   string `json:"orig"`
		Dest   string `json:"dest"`
		Attest string `json:"attest"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	p, err := stir.Load(r.Context(), a.DB)
	if p == nil || p.Key == nil {
		fail(w, http.StatusConflict, "There is no live signing key. Add one on Private Keys.")
		return
	}
	if errors.Is(err, stir.ErrNoCert) || p.X5U == "" {
		fail(w, http.StatusConflict, "There is no active signing certificate. Add one on Certificates.")
		return
	}
	now := time.Now()
	token, ident, claims, err := stir.Sign(p.Key, p.X5U, in.Attest, in.Orig, in.Dest, now)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	parsed, _ := stir.Parse(ident)
	var pemS string
	a.DB.QueryRowContext(r.Context(), `SELECT pem FROM stir_certs WHERE id=?`, p.CertID).Scan(&pemS)
	certs := stirCertList(pemS)
	result, checks := stir.Verify(parsed, certs, now, 60*time.Second, nil) // who issued it is not the question here
	valid := len(certs) > 0 && result != stir.Fail
	ok(w, map[string]any{"identity": ident, "token": token, "header": parsed.Header, "claims": claims,
		"x5u": p.X5U, "valid": valid, "checks": checks, "probe": true})
}

// stirCertList reads the certificates of a PEM text, nil when it holds none.
func stirCertList(p string) (out []*x509.Certificate) {
	list, _ := stir.ParseCerts([]byte(p))
	for _, c := range list {
		out = append(out, c.Cert)
	}
	return out
}

func (a *API) stirVerify(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Identity string `json:"identity"`
		CertPEM  string `json:"cert_pem"`
		MaxAge   int    `json:"max_age"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.Identity) > 16384 || len(in.CertPEM) > 65536 {
		fail(w, http.StatusBadRequest, "That is too long for an Identity header.")
		return
	}
	p, err := stir.Parse(in.Identity)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	maxAge := 60 * time.Second
	if in.MaxAge > 0 {
		maxAge = time.Duration(stirClamp(in.MaxAge, 1, 86400*365)) * time.Second
	}
	source := ""
	var certs []*x509.Certificate // the signer's, then those it came with
	if strings.TrimSpace(in.CertPEM) != "" {
		if _, err := stir.ParseCerts([]byte(in.CertPEM)); err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		certs, source = stirCertList(in.CertPEM), "pasted"
	} else {
		// a certificate this switch announces or holds: match by x5u
		var pemS string
		if a.DB.QueryRowContext(r.Context(), `SELECT pem FROM stir_certs WHERE x5u_url=? AND role='signing' ORDER BY status='active' DESC LIMIT 1`, p.Header.X5u).Scan(&pemS) == nil {
			if certs = stirCertList(pemS); certs != nil {
				source = "stored"
			}
		}
	}
	// the same authorities as for incoming calls, so both judge a signer the same way
	roots, err := stir.HandRoots(r.Context(), a.DB)
	if err != nil {
		serverError(w, err)
		return
	}
	result, checks := stir.Verify(p, certs, time.Now(), maxAge, roots)
	note := ""
	if result == stir.Unchecked {
		note = stirPick(len(certs) == 0, "There is no certificate to check the signature against.",
			"The signature is right, but no trusted authorities are set, so the signer is unknown.")
	}
	detail := []string{}
	if note != "" {
		detail = append(detail, strings.TrimSuffix(note, "."))
	}
	for _, c := range checks {
		if !c.OK {
			detail = append(detail, c.Name)
		}
	}
	dest := ""
	if len(p.Claims.Dest.TN) > 0 {
		dest = p.Claims.Dest.TN[0]
	}
	a.DB.ExecContext(r.Context(), `INSERT INTO stir_verifications (source, orig, dest, attest, x5u, result, detail, by_user) VALUES ('tool',?,?,?,?,?,?,?)`,
		trimTo(p.Claims.Orig.TN, 20), trimTo(dest, 20), trimTo(p.Claims.Attest, 1), trimTo(p.Header.X5u, 500), result,
		strings.Join(detail, "; "), stirUser(r))
	ok(w, map[string]any{"valid": result == stir.Pass, "result": result, "note": note, "checks": checks, "header": p.Header, "claims": p.Claims, "params": p.Params,
		"cert_source": source, "iat_time": time.Unix(p.Claims.Iat, 0).UTC()})
}

// stirVerifications lists checked signatures, newest first: those of the tool, and of incoming calls when asked for.
func (a *API) stirVerifications(w http.ResponseWriter, r *http.Request) {
	srcF, okS := rsMulti(w, r, "source", "source", rsEnum("tool", "inbound"))
	if !okS {
		return
	}
	resF, okR := rsMulti(w, r, "result", "result", rsEnum("pass", "fail", "none", "unchecked"))
	if !okR {
		return
	}
	where, args := "1=1", []any{}
	switch {
	case len(srcF) == 0: // before incoming calls were checked there were only these
		where = "v.source='tool'"
	case slices.Contains(srcF, "tool") && slices.Contains(srcF, "inbound"): // all: without a condition the indexes work best
	default:
		where, args = rsIn("v.source", srcF), append(args, srcF...)
	}
	if len(resF) > 0 {
		where, args = where+" AND "+rsIn("v.result", resF), append(args, resF...)
	}
	// checks by hand belong to no customer, so staff limited to their own customers do not get them
	mine, mineArgs := custScope(r, "v.customer_id")
	where, args = where+mine, append(args, mineArgs...)
	limit := stirClamp(stirAtoiQ(r, "limit", 100), 1, 500)
	offset := stirClamp(stirAtoiQ(r, "offset", 0), 0, 1<<30)
	rows, err := a.DB.QueryContext(r.Context(), `SELECT v.id, v.at, v.source, v.orig, v.dest, v.attest, v.x5u, v.result, v.detail, v.by_user,
		v.uniqueid, v.refused, v.customer_id, `+custNameSQL("cu", "v.customer_id")+`, v.carrier_id, COALESCE(c.name,'')
		FROM stir_verifications v LEFT JOIN carriers c ON c.id=v.carrier_id LEFT JOIN customers cu ON cu.id=v.customer_id
		WHERE `+where+` ORDER BY v.id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var at time.Time
		var src, o, d, att, x5u, res, det, by, uid, cust, carrier string
		var refused bool
		var custID, carrierID sql.NullInt64
		if err := rows.Scan(&id, &at, &src, &o, &d, &att, &x5u, &res, &det, &by, &uid, &refused, &custID, &cust, &carrierID, &carrier); err != nil {
			serverError(w, err)
			return
		}
		out = append(out, map[string]any{"id": id, "at": at, "source": src, "orig": o, "dest": d, "attest": att, "x5u": x5u, "result": res, "detail": det, "by": by,
			"uniqueid": uid, "refused": refused, "customer_id": custID.Int64, "customer": cust, "carrier_id": carrierID.Int64, "carrier": carrier})
	}
	stirHide(r, out)
	ok(w, map[string]any{"rows": out})
}

// stirHide takes the trunk out of lists of calls for roles that must not see where calls go.
func stirHide(r *http.Request, rows []map[string]any) {
	if u := currentUser(r); u == nil || !u.HidePrices {
		return
	}
	for _, row := range rows {
		for _, k := range []string{"carrier", "carrier_id", "trunk"} {
			delete(row, k)
		}
	}
}

func (a *API) stirSignLog(w http.ResponseWriter, r *http.Request) {
	limit := stirClamp(stirAtoiQ(r, "limit", 100), 1, 500)
	mine, args := custScope(r, "l.customer_id")
	rows, err := a.DB.QueryContext(r.Context(), `SELECT l.id, l.at, l.uniqueid, l.orig, l.dest, l.attest, l.signed, l.note, COALESCE(c.name,''), `+custNameSQL("cu", "l.customer_id")+`
		FROM stir_sign_log l LEFT JOIN carriers c ON c.id=l.carrier_id LEFT JOIN customers cu ON cu.id=l.customer_id WHERE 1=1`+mine+` ORDER BY l.id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var at time.Time
		var uid, o, d, att, note, trunk, cust string
		var sg bool
		rows.Scan(&id, &at, &uid, &o, &d, &att, &sg, &note, &trunk, &cust)
		out = append(out, map[string]any{"id": id, "at": at, "uniqueid": uid, "orig": o, "dest": d, "attest": att, "signed": sg, "note": note, "trunk": trunk, "customer": cust})
	}
	stirHide(r, out)
	ok(w, map[string]any{"rows": out})
}

func stirClamp(n, lo, hi int) int {
	if n < lo {
		return lo
	}
	if n > hi {
		return hi
	}
	return n
}
