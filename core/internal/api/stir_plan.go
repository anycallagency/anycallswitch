package api

import (
	"context"
	"crypto/x509"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"anycall-switch/internal/stir"
)

// STIR/SHAKEN rules of a rate plan and the trusted authorities for incoming calls (migration 160).

// ---------------------------------------------------------------- plan rules

// planStirCols are the STIR/SHAKEN rules of a plan; whatever copies a plan copies all of them.
const planStirCols = "stir_mode, stir_max, stir_min, stir_require_ab, stir_verify, stir_verify_action"

// checkPlanStir refuses a lowest signed level above the highest level the plan allows: no call would be signed.
func (a *API) checkPlanStir(ctx context.Context, id int64, v map[string]any) error {
	newLow, setLow := v["stir_min"].(string)
	newHigh, setHigh := v["stir_max"].(string)
	if !setLow && !setHigh {
		return nil
	}
	low, high := "C", "none" // a new plan
	if id > 0 && !(setLow && setHigh) {
		if err := a.DB.QueryRowContext(ctx, `SELECT stir_min, stir_max FROM rate_plans WHERE id=?`, id).Scan(&low, &high); err != nil {
			return err
		}
	}
	if setLow {
		low = newLow
	}
	if setHigh {
		high = newHigh
	}
	if (high == "B" || high == "C") && low != "" && low < high { // "A" < "B" < "C"
		return badConflict("This plan signs calls at most at level %s, so with a lowest level of %s no call would be signed. Lower the lowest level or raise the highest attestation.", high, low)
	}
	return nil
}

// stirBlockers lists what keeps the switch from signing calls; empty = it can sign.
func (a *API) stirBlockers(ctx context.Context) (blockers []string, trunks int, err error) {
	set, err := stirSettingsMap(ctx, a)
	if err != nil {
		return nil, 0, err
	}
	key, err := a.stirLiveKey(ctx)
	if err != nil {
		return nil, 0, err
	}
	cert, err := a.stirActiveCert(ctx)
	if err != nil {
		return nil, 0, err
	}
	if err := a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM stir_trunks t JOIN carriers c ON c.id=t.carrier_id WHERE t.sign=1 AND c.status='active'`).Scan(&trunks); err != nil {
		return nil, 0, err
	}
	blockers = []string{}
	add := func(bad bool, why string) {
		if bad {
			blockers = append(blockers, why)
		}
	}
	add(set["stir_enabled"] != "1", "Signing is switched off for the whole switch.")
	add(key == nil, "There is no live signing key.")
	add(cert == nil, "There is no active signing certificate.")
	if cert != nil {
		add(cert["expired"] == true, "The signing certificate has expired.")
		add(cert["is_ca"] == true, "The active certificate is a CA certificate. It cannot sign calls.")
		add(cert["x5u_url"] == "", "The signing certificate has no address (x5u).")
		add(key != nil && key["spki_fp"] != cert["spki_fp"], "The signing certificate does not match the live key.")
	}
	add(trunks == 0, "No active trunk is set to sign.")
	return blockers, trunks, nil
}

// planStir is what the STIR/SHAKEN tab of a plan needs besides the plan itself.
func (a *API) planStir(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	ctx := r.Context()
	var x int
	if err := a.DB.QueryRowContext(ctx, `SELECT 1 FROM rate_plans WHERE id=?`, id).Scan(&x); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, http.StatusNotFound, "Not found.")
			return
		}
		serverError(w, err)
		return
	}
	blockers, trunks, err := a.stirBlockers(ctx)
	if err != nil {
		serverError(w, err)
		return
	}
	cas, err := a.stirCACount(ctx)
	if err != nil {
		serverError(w, err)
		return
	}
	// caller IDs that pass "Require A/B" for somebody whose call can use this plan: any customer may dial its tech prefix
	var tns int
	if err := a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM stir_tns WHERE attest IN ('A','B')
		AND (customer_id IS NULL OR customer_id IN (SELECT id FROM customers WHERE rate_plan_id=?)
			OR (SELECT tech_prefix FROM rate_plans WHERE id=?)<>'')`, id, id).Scan(&tns); err != nil {
		serverError(w, err)
		return
	}
	// incoming calls of the customers who are on this plan now; null when they cannot be counted
	verification := map[string]any{"trusted_cas": cas, "checked_24h": nil, "failed_24h": nil, "refused_24h": nil}
	if day := a.stirLastDay(ctx); day != nil {
		n := day[id]
		verification["checked_24h"], verification["failed_24h"], verification["refused_24h"] = n.pass+n.fail+n.none+n.unchecked, n.fail, n.refused
	}
	ok(w, map[string]any{
		"signing":      map[string]any{"available": len(blockers) == 0, "blockers": blockers, "trunks_signing": trunks},
		"verification": verification,
		"tn_count":     tns,
	})
}

// stirCounts are the results of checked incoming calls.
type stirCounts struct{ pass, fail, none, unchecked, refused int }

// stirDay keeps the counts of the last 24 hours for a moment.
type stirDay struct {
	mu   sync.Mutex
	at   time.Time
	plan map[int64]stirCounts // nil: they could not be counted
}

// stirLastDay counts the checked incoming calls of the last 24 hours for each plan (0: no plan), nil when that
// takes too long. Every checked call has a row, so this is one query for all pages, at most every 30 seconds,
// and the database gives it up after 2 seconds. The index verify_day answers it alone.
func (a *API) stirLastDay(ctx context.Context) map[int64]stirCounts {
	d := &a.stirDay
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.at.IsZero() && time.Since(d.at) < 30*time.Second {
		return d.plan
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second) // others wait for it too
	defer cancel()
	plan, err := a.stirCountDay(ctx)
	if err != nil {
		log.Printf("stir: results of the last 24 hours not counted: %v", err)
		plan = nil
	}
	d.plan, d.at = plan, time.Now()
	return plan
}

func (a *API) stirCountDay(ctx context.Context) (map[int64]stirCounts, error) {
	rows, err := a.DB.QueryContext(ctx, `SET STATEMENT max_statement_time=2 FOR
		SELECT COALESCE(c.rate_plan_id,0), v.result, v.refused, SUM(v.n)
		FROM (SELECT customer_id, result, refused, COUNT(*) AS n FROM stir_verifications
			WHERE source='inbound' AND at > NOW() - INTERVAL 1 DAY GROUP BY customer_id, result, refused) v
		LEFT JOIN customers c ON c.id=v.customer_id GROUP BY 1, 2, 3`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]stirCounts{}
	for rows.Next() {
		var plan int64
		var result string
		var refused bool
		var n int
		if err := rows.Scan(&plan, &result, &refused, &n); err != nil {
			return nil, err
		}
		c := out[plan]
		switch result {
		case stir.Pass:
			c.pass += n
		case stir.Fail:
			c.fail += n
		case stir.None:
			c.none += n
		case stir.Unchecked:
			c.unchecked += n
		}
		if refused {
			c.refused += n
		}
		out[plan] = c
	}
	return out, rows.Err()
}

// stirInbound is the incoming side of the STIR/SHAKEN overview.
func (a *API) stirInbound(ctx context.Context) (map[string]any, error) {
	var on, refusing int
	if err := a.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(stir_verify=1),0), COALESCE(SUM(stir_verify=1 AND stir_verify_action<>'none'),0) FROM rate_plans`).Scan(&on, &refusing); err != nil {
		return nil, err
	}
	cas, err := a.stirCACount(ctx)
	if err != nil {
		return nil, err
	}
	var tool int
	if err := a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM stir_verifications WHERE source='tool' AND at > NOW() - INTERVAL 1 DAY`).Scan(&tool); err != nil {
		return nil, err
	}
	out := map[string]any{"enabled": on > 0, "plans_on": on, "plans_refusing": refusing, "trusted_cas": cas, "tool_24h": tool,
		"pass_24h": nil, "fail_24h": nil, "none_24h": nil, "unchecked_24h": nil, "refused_24h": nil} // null when they cannot be counted
	if day := a.stirLastDay(ctx); day != nil {
		var n stirCounts
		for _, c := range day {
			n.pass, n.fail, n.none, n.unchecked, n.refused = n.pass+c.pass, n.fail+c.fail, n.none+c.none, n.unchecked+c.unchecked, n.refused+c.refused
		}
		out["pass_24h"], out["fail_24h"], out["none_24h"], out["unchecked_24h"], out["refused_24h"] = n.pass, n.fail, n.none, n.unchecked, n.refused
	}
	return out, nil
}

// ---------------------------------------------------------------- trusted authorities

// stirCACount counts the authorities whose signers are believed today.
func (a *API) stirCACount(ctx context.Context) (n int, err error) {
	err = a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM stir_cas WHERE not_after > NOW()`).Scan(&n)
	return n, err
}

func (a *API) stirCARows(ctx context.Context) ([]map[string]any, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT id, name, subject, fingerprint, not_after, created_at, created_by FROM stir_cas ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	now := time.Now()
	for rows.Next() {
		var id int64
		var name, subject, fp, by string
		var end, at time.Time
		if err := rows.Scan(&id, &name, &subject, &fp, &end, &at, &by); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"id": id, "name": name, "subject": subject, "fingerprint": fp, "not_after": end,
			"days_left": int(end.Sub(now).Hours() / 24), "expired": now.After(end), "created_at": at, "created_by": by})
	}
	return out, rows.Err()
}

func (a *API) stirCAs(w http.ResponseWriter, r *http.Request) {
	rows, err := a.stirCARows(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows})
}

func caName(c stir.CertInfo) string {
	if c.CommonName != "" {
		return c.CommonName
	}
	return c.Subject
}

// stirCAAdd takes one or more CA certificates. One that cannot be used refuses the whole paste; those of a list
// that are here already are left out, so a newer list can be pasted over an old one.
func (a *API) stirCAAdd(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		PEM  string `json:"pem"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if strings.Contains(in.PEM, "PRIVATE KEY-----") {
		fail(w, http.StatusBadRequest, "This contains a private key. Paste only the certificates of the authorities.")
		return
	}
	certs, err := stir.ParseCerts([]byte(in.PEM))
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, now := r.Context(), time.Now()
	for _, c := range certs {
		switch {
		case !c.IsCA || c.Cert.KeyUsage != 0 && c.Cert.KeyUsage&x509.KeyUsageCertSign == 0:
			fail(w, http.StatusBadRequest, fmt.Sprintf("%s is not a CA certificate. Add the certificate of the authority, not one that signs calls.", caName(c)))
			return
		case now.After(c.NotAfter):
			fail(w, http.StatusBadRequest, fmt.Sprintf("%s expired on %s.", caName(c), c.NotAfter.Format("2006-01-02")))
			return
		}
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	var added, had []string
	seen := map[string]bool{}
	for _, c := range certs {
		name := strings.TrimSpace(in.Name)
		if name == "" || len(certs) > 1 {
			name = caName(c)
		}
		name = trimTo(name, 120)
		var x int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM stir_cas WHERE fingerprint=?`, c.Fingerprint).Scan(&x)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			serverError(w, err)
			return
		}
		if err == nil || seen[c.Fingerprint] {
			had = append(had, caName(c))
			continue
		}
		seen[c.Fingerprint] = true
		if _, err := tx.ExecContext(ctx, `INSERT INTO stir_cas (name, subject, fingerprint, not_after, pem, created_by) VALUES (?,?,?,?,?,?)`,
			name, trimTo(c.Subject, 255), c.Fingerprint, c.NotAfter, c.PEM, trimTo(stirUser(r), 60)); err != nil {
			dbError(w, err)
			return
		}
		added = append(added, name+" "+c.Fingerprint[:16])
	}
	if len(added) == 0 {
		fail(w, http.StatusConflict, stirPick(len(had) == 1, "This authority is already on the list.", "These authorities are already on the list."))
		return
	}
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	a.stirInvalidate()
	for _, n := range added {
		a.audit(r, currentUser(r), "stir_ca_add", n, "")
	}
	rows, err := a.stirCARows(ctx)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows, "added": len(added), "already": len(had)})
}

func (a *API) stirCADelete(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var name, fp string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT name, fingerprint FROM stir_cas WHERE id=?`, id).Scan(&name, &fp); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, http.StatusNotFound, "That authority does not exist.")
			return
		}
		serverError(w, err)
		return
	}
	if _, err := a.DB.ExecContext(r.Context(), `DELETE FROM stir_cas WHERE id=?`, id); err != nil {
		serverError(w, err)
		return
	}
	a.stirInvalidate()
	a.audit(r, currentUser(r), "stir_ca_delete", name+" "+trimTo(fp, 16), "")
	a.stirCAs(w, r)
}
