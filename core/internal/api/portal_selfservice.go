package api

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/jobs"
	"anycall-switch/internal/money"
	"anycall-switch/internal/pjsip"
	"anycall-switch/internal/store"
)

// Customer portal self-service: a customer creates, edits, enables, disables and deletes
// their own SIP accounts; cancels a bank-transfer report they made; and plays the
// recording of one of their own calls. Plan and capacity stay with the operator.

func init() {
	settingKeys["portal_sip_self"] = "bool" // customers manage their own SIP accounts (on unless set to 0)
}

func (a *API) portalSelfRoutes(mux *http.ServeMux) {
	p := a.portalGuard
	mux.HandleFunc("GET /api/portal/sip-policy", p(a.portalSIPPolicy))
	mux.HandleFunc("POST /api/portal/sip-accounts", p(sipEditor(a.portalSIPCreate)))
	mux.HandleFunc("PUT /api/portal/sip-accounts/{user}", p(sipEditor(a.portalSIPUpdate)))
	mux.HandleFunc("DELETE /api/portal/sip-accounts/{user}", p(sipEditor(a.portalSIPDelete)))
	mux.HandleFunc("POST /api/portal/payments/{id}/cancel", p(a.portalPaymentCancel))
	mux.HandleFunc("GET /api/portal/calls/{id}/recording", p(a.portalRecording))
}

func sipSelfOn(set map[string]string) bool { return set["portal_sip_self"] != "0" }

// sipPolicy is what the SIP page needs to know: whether the customer may change lines,
// how many they may have, and what each line inherits from the account.
func (a *API) sipPolicy(ctx context.Context, cust int64) map[string]any {
	set, _ := store.Settings(ctx, a.DB)
	var limit, have, chans, cps int
	var plan sql.NullString
	a.DB.QueryRowContext(ctx, `SELECT c.max_sip_accounts, (SELECT COUNT(*) FROM sip_accounts WHERE customer_id=c.id), c.max_channels, c.cps_limit, p.name
		FROM customers c LEFT JOIN rate_plans p ON p.id=c.rate_plan_id WHERE c.id=?`, cust).Scan(&limit, &have, &chans, &cps, &plan)
	return map[string]any{"self_service": sipSelfOn(set), "limit": limit, "have": have, "max_channels": chans, "cps": cps, "plan": plan.String}
}

func (a *API) portalSIPPolicy(w http.ResponseWriter, r *http.Request) {
	ok(w, a.sipPolicy(r.Context(), portalCustomer(r)))
}

type portalSIPInput struct {
	Username *string `json:"username"`
	Secret   *string `json:"secret"`
	AuthType *string `json:"auth_type"`
	IPAllow  *string `json:"ip_allow"`
	CallerID *string `json:"callerid"`
	Status   *string `json:"status"`
}

// sipValues checks what a customer sent and returns the columns to write.
func sipValues(in portalSIPInput) (map[string]any, error) {
	v := map[string]any{}
	if in.Username != nil {
		u := strings.TrimSpace(*in.Username)
		if !reUsername.MatchString(u) {
			return nil, badInput("SIP username must be 3 to 40 letters, digits, dots, dashes or underscores.")
		}
		if pjsip.ReservedName(u) {
			return nil, badInput(errSIPReserved)
		}
		v["username"] = u
	}
	if in.Secret != nil && *in.Secret != "" {
		if len(*in.Secret) < 8 || len(*in.Secret) > 64 {
			return nil, badInput("Use 8 to 64 characters for the SIP password.")
		}
		v["secret"] = *in.Secret
	}
	if in.AuthType != nil {
		if *in.AuthType != "password" && *in.AuthType != "ip" {
			return nil, badInput("IP mode must be Dynamic or Dedicated IP.")
		}
		v["auth_type"] = *in.AuthType
	}
	if in.IPAllow != nil {
		s := strings.TrimSpace(*in.IPAllow)
		if s != "" {
			ip := net.ParseIP(s)
			if ip == nil || strings.Contains(s, "/") {
				return nil, badInput("Enter one IP address, such as 203.0.113.25. Ranges are not accepted.")
			}
			if ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
				return nil, badInput("Use the public address your calls come from. Private and local addresses never reach the switch.")
			}
			s = ip.String()
		}
		v["ip_allow"] = s
	}
	if in.CallerID != nil {
		c := strings.TrimSpace(*in.CallerID)
		if c != "" && !reNumber.MatchString(c) {
			return nil, badInput("Caller ID must be a phone number of 2 to 20 digits.")
		}
		v["callerid"] = c
	}
	if in.Status != nil {
		if *in.Status != "active" && *in.Status != "disabled" {
			return nil, badInput("Status must be enabled or disabled.")
		}
		v["status"] = *in.Status
	}
	return v, nil
}

// ipTaken is true when another SIP account already accepts calls from this address:
// two accounts on one address would make it impossible to know whose call it is.
func (a *API) ipTaken(ctx context.Context, ip string, exceptID int64) bool {
	var n int
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sip_accounts WHERE auth_type='ip' AND ip_allow=? AND id<>?`, ip, exceptID).Scan(&n)
	return n > 0
}

func (a *API) sipSelfAllowed(w http.ResponseWriter, r *http.Request) bool {
	set, _ := store.Settings(r.Context(), a.DB)
	if !sipSelfOn(set) {
		fail(w, http.StatusForbidden, "SIP accounts are managed by your provider. Open a ticket to ask for a change.")
		return false
	}
	return true
}

func (a *API) portalSIPCreate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !a.sipSelfAllowed(w, r) {
		return
	}
	cust := portalCustomer(r)
	var in portalSIPInput
	if !readJSON(w, r, &in) {
		return
	}
	if in.Username == nil || strings.TrimSpace(*in.Username) == "" {
		fail(w, http.StatusBadRequest, "SIP username is required.")
		return
	}
	if in.AuthType == nil {
		s := "password"
		in.AuthType = &s
	}
	generated := ""
	if *in.AuthType == "password" && (in.Secret == nil || *in.Secret == "") {
		s := genSecretGo(16)
		in.Secret, generated = &s, s
	}
	v, err := sipValues(in)
	if err != nil {
		a.writeError(w, err)
		return
	}
	if v["auth_type"] == "ip" {
		ip, _ := v["ip_allow"].(string)
		if ip == "" {
			fail(w, http.StatusBadRequest, "A dedicated-IP account needs the address its calls come from.")
			return
		}
		if a.ipTaken(ctx, ip, 0) {
			fail(w, http.StatusConflict, "That address is already used by another SIP account. Open a ticket if it is yours.")
			return
		}
		if _, set := v["secret"]; !set {
			v["secret"] = genSecretGo(16) // never used to sign in, but never empty either
		}
	}
	pol := a.sipPolicy(ctx, cust)
	if limit := pol["limit"].(int); limit > 0 && pol["have"].(int) >= limit {
		fail(w, http.StatusBadRequest, fmt.Sprintf("Your account may have at most %d SIP accounts. Delete one, or ask your provider for more.", limit))
		return
	}
	if _, set := v["status"]; !set {
		v["status"] = "active"
	}
	v["customer_id"] = cust
	cols, ph, args := []string{}, []string{}, []any{}
	for k, val := range v {
		cols, ph, args = append(cols, quoteCol(k)), append(ph, "?"), append(args, val)
	}
	res, err := a.DB.ExecContext(ctx, `INSERT INTO sip_accounts (`+strings.Join(cols, ",")+`) VALUES (`+strings.Join(ph, ",")+`)`, args...)
	if err != nil {
		if strings.Contains(err.Error(), "1062") {
			fail(w, http.StatusConflict, "That SIP username is taken. Choose another.")
			return
		}
		dbError(w, err)
		return
	}
	id, _ := res.LastInsertId()
	if err := pjsip.SyncSIPAccount(ctx, a.DB, id, ""); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, nil, "portal_sip_create", fmt.Sprint(v["username"]), "customer "+strconv.FormatInt(cust, 10))
	ok(w, map[string]any{"ok": true, "username": v["username"], "secret": generated})
}

// ownSIP finds one of the customer's SIP accounts by username.
func (a *API) ownSIP(ctx context.Context, cust int64, user string) (id int64, auth, ip string, found bool) {
	err := a.DB.QueryRowContext(ctx, `SELECT id, auth_type, ip_allow FROM sip_accounts WHERE username=? AND customer_id=?`, user, cust).Scan(&id, &auth, &ip)
	return id, auth, ip, err == nil
}

func (a *API) portalSIPUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !a.sipSelfAllowed(w, r) {
		return
	}
	cust, user := portalCustomer(r), r.PathValue("user")
	id, auth, ip, found := a.ownSIP(ctx, cust, user)
	if !found {
		fail(w, http.StatusNotFound, "No such SIP account on your account.")
		return
	}
	var in portalSIPInput
	if !readJSON(w, r, &in) {
		return
	}
	in.Username = nil // the username is the endpoint name the device registers with
	v, err := sipValues(in)
	if err != nil {
		a.writeError(w, err)
		return
	}
	if len(v) == 0 {
		fail(w, http.StatusBadRequest, "Nothing to change.")
		return
	}
	if s, set := v["auth_type"].(string); set {
		auth = s
	}
	if s, set := v["ip_allow"].(string); set {
		ip = s
	}
	if auth == "ip" {
		if ip == "" {
			fail(w, http.StatusBadRequest, "A dedicated-IP account needs the address its calls come from.")
			return
		}
		if a.ipTaken(ctx, ip, id) {
			fail(w, http.StatusConflict, "That address is already used by another SIP account. Open a ticket if it is yours.")
			return
		}
	}
	sets, args := []string{}, []any{}
	for k, val := range v {
		sets, args = append(sets, quoteCol(k)+"=?"), append(args, val)
	}
	if _, err := a.DB.ExecContext(ctx, `UPDATE sip_accounts SET `+strings.Join(sets, ",")+` WHERE id=? AND customer_id=?`, append(args, id, cust)...); err != nil {
		dbError(w, err)
		return
	}
	if err := pjsip.SyncSIPAccount(ctx, a.DB, id, user); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, nil, "portal_sip_update", user, strings.Join(keys(v), ","))
	ok(w, map[string]bool{"ok": true})
}

func (a *API) portalSIPDelete(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !a.sipSelfAllowed(w, r) {
		return
	}
	cust, user := portalCustomer(r), r.PathValue("user")
	id, _, _, found := a.ownSIP(ctx, cust, user)
	if !found {
		fail(w, http.StatusNotFound, "No such SIP account on your account.")
		return
	}
	if _, err := a.DB.ExecContext(ctx, `DELETE FROM sip_accounts WHERE id=? AND customer_id=?`, id, cust); err != nil {
		dbError(w, err)
		return
	}
	pjsip.RemoveEndpoint(ctx, a.DB, user)
	a.audit(r, nil, "portal_sip_delete", user, "customer "+strconv.FormatInt(cust, 10))
	ok(w, map[string]bool{"ok": true})
}

// portalPaymentCancel withdraws a bank-transfer report that is still waiting. Online payments
// are left alone: the provider may still confirm them, and a cancelled one could not be credited.
func (a *API) portalPaymentCancel(w http.ResponseWriter, r *http.Request) {
	pid, okID := pathID(w, r)
	if !okID {
		return
	}
	res, err := a.DB.ExecContext(r.Context(), `UPDATE payments SET status='cancelled' WHERE id=? AND customer_id=? AND status='pending' AND provider='manual'`,
		pid, portalCustomer(r))
	if err != nil {
		serverError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, http.StatusBadRequest, "Only a bank transfer you told us about, and that is still waiting, can be cancelled.")
		return
	}
	a.audit(r, nil, "portal_payment_cancel", fmt.Sprint(pid), "customer "+strconv.FormatInt(portalCustomer(r), 10))
	ok(w, map[string]bool{"ok": true})
}

// paymentRows lists the customer's payments with the balance before and after each credit.
func (a *API) paymentRows(ctx context.Context, cust int64) ([]map[string]any, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT p.id, COALESCE(m.name, p.provider), p.provider, COALESCE(m.manual_kind,'bank'), COALESCE(p.provider_ref,''), p.amount, p.fee, p.status, p.note,
			p.created_at, p.paid_at, l.amount, l.balance_after
		FROM payments p LEFT JOIN payment_methods m ON m.id=p.payment_method_id LEFT JOIN ledger l ON l.id=p.ledger_id
		WHERE p.customer_id=? ORDER BY p.id DESC LIMIT 100`, cust)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var method, provider, manualKind, ref, amt, fee, status, note string
		var at time.Time
		var paidAt sql.NullTime
		var lAmt, lAfter sql.NullString
		if err := rows.Scan(&id, &method, &provider, &manualKind, &ref, &amt, &fee, &status, &note, &at, &paidAt, &lAmt, &lAfter); err != nil {
			return nil, err
		}
		reference := note
		if provider != "manual" {
			reference = ref
		}
		row := map[string]any{"id": id, "method": method, "kind": provider, "source": paySource(provider, manualKind), "reference": reference,
			"amount": microStr(amt), "fee": microStr(fee), "status": status, "note": note, "created_at": at, "paid_at": nil,
			"balance_before": nil, "balance_after": nil, "cancellable": status == "pending" && provider == "manual"}
		if paidAt.Valid {
			row["paid_at"] = paidAt.Time
		}
		if lAfter.Valid {
			af, _ := money.Parse(lAfter.String)
			m, _ := money.Parse(lAmt.String)
			row["balance_after"], row["balance_before"] = af.String(), (af - m).String()
		}
		out = append(out, row)
	}
	return out, nil
}

// paySource names how a payment was made, without naming the company that processed it.
func paySource(provider, manualKind string) string {
	switch provider {
	case "manual":
		if manualKind == "crypto" {
			return "Crypto"
		}
		return "Bank transfer"
	case "stripe":
		return "Card"
	case "paypal":
		return "PayPal"
	case "":
		return "—"
	}
	return "Online"
}

// portalRecording plays the recording of one of the customer's own calls.
func (a *API) portalRecording(w http.ResponseWriter, r *http.Request) {
	cid, okID := pathID(w, r)
	if !okID {
		return
	}
	var file string
	err := a.DB.QueryRowContext(r.Context(), `SELECT rc.file FROM cdrs d JOIN recordings rc ON rc.uniqueid=d.uniqueid AND rc.customer_id=d.customer_id
		WHERE d.id=? AND d.customer_id=?`, cid, portalCustomer(r)).Scan(&file)
	if err != nil {
		fail(w, http.StatusNotFound, "This call has no recording.")
		return
	}
	full, okp := jobs.RecordingPath(jobs.RecordingDir(mustSettings(r, a)), file)
	if !okp {
		fail(w, http.StatusNotFound, "This call has no recording.")
		return
	}
	f, err := os.Open(full)
	if err != nil {
		fail(w, http.StatusNotFound, "The recording is no longer kept.")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		fail(w, http.StatusNotFound, "The recording is no longer kept.")
		return
	}
	name := fmt.Sprintf("call-%d.wav", cid)
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	disp := "inline"
	if r.URL.Query().Get("download") == "1" {
		disp = "attachment"
	}
	w.Header().Set("Content-Disposition", disp+`; filename="`+name+`"`)
	http.ServeContent(w, r, name, st.ModTime(), f)
}

func mustSettings(r *http.Request, a *API) map[string]string {
	set, _ := store.Settings(r.Context(), a.DB)
	return set
}
