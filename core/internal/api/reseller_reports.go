package api

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"anycall-switch/internal/clock"
)

// Reseller reports (Summary, CDR, Failed Calls, Blocked Calls) and white-label (Branding, Custom Domain).
// A call belongs to the reseller whose customer placed it.

const rpCallFrom = ` FROM cdrs d LEFT JOIN customers cu ON cu.id=d.customer_id LEFT JOIN deleted_customers dx ON dx.id=d.customer_id
	LEFT JOIN reseller_charges x ON x.cdr_id=d.id
	LEFT JOIN sip_accounts s ON s.id=d.sip_account_id LEFT JOIN reseller_plans rp ON rp.rate_plan_id=d.rate_plan_id `

func (a *API) rpSummary(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, to := dateRange(q.Get("from"), q.Get("to"))
	group := q.Get("group")
	at := clock.SQLLocal("d.started_at", from, to)
	groups := map[string][2]string{
		"day":            {"DATE(" + at + ") AS day", "day"},
		"month":          {"DATE_FORMAT(" + at + ",'%Y-%m') AS month", "month"},
		"customer":       {custNameSQL("cu", "d.customer_id") + " AS customer", "customer"},
		"day_customer":   {"DATE(" + at + ") AS day, " + custNameSQL("cu", "d.customer_id") + " AS customer", "day, customer"},
		"month_customer": {"DATE_FORMAT(" + at + ",'%Y-%m') AS month, " + custNameSQL("cu", "d.customer_id") + " AS customer", "month, customer"},
	}
	k, has := groups[group]
	if !has {
		group, k = "day", groups["day"]
	}
	agg := `COUNT(*) AS attempts, COALESCE(SUM(d.disposition='ANSWERED'),0) AS answered, ROUND(COALESCE(SUM(d.billsec),0)/60,2) AS minutes,
		COALESCE(SUM(d.charge),0) AS sell, COALESCE(SUM(x.cost),0) AS buy, COALESCE(SUM(d.charge),0)-COALESCE(SUM(x.cost),0) AS profit,
		ROUND(100*COALESCE(SUM(d.disposition='ANSWERED'),0)/NULLIF(COUNT(*),0),1) AS asr,
		ROUND(COALESCE(SUM(d.billsec),0)/NULLIF(SUM(d.disposition='ANSWERED'),0)/60,2) AS acd`
	where := `WHERE COALESCE(cu.reseller_id, dx.reseller_id)=? AND d.started_at>=? AND d.started_at<?`
	args := []any{resellerID(r), from, to}
	if c := q.Get("customer_id"); c != "" {
		where, args = where+" AND d.customer_id=?", append(args, intOf(c))
	}
	rows, err := cliRows(r.Context(), a.DB, `SELECT `+k[0]+`, `+agg+rpCallFrom+where+` GROUP BY `+k[1]+` ORDER BY `+k[1]+` DESC LIMIT 2000`, args...)
	if err != nil {
		serverError(w, err)
		return
	}
	totals, _ := cliRow(r.Context(), a.DB, `SELECT `+agg+rpCallFrom+where, args...)
	ok(w, map[string]any{"group": group, "rows": rows, "totals": totals})
}

// rpCDRs lists calls: kind=all (CDR), failed (routed, never connected) or blocked (stopped before routing).
func (a *API) rpCDRs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, to := dateRange(q.Get("from"), q.Get("to"))
	where := `WHERE COALESCE(cu.reseller_id, dx.reseller_id)=? AND d.started_at>=? AND d.started_at<?`
	args := []any{resellerID(r), from, to}
	switch q.Get("kind") {
	case "failed":
		where += ` AND d.disposition NOT IN ('ANSWERED','BLOCKED','ON-NET')`
	case "blocked":
		where += ` AND d.disposition='BLOCKED'`
	case "answered":
		where += ` AND d.disposition='ANSWERED'`
	}
	if s := strings.TrimSpace(q.Get("q")); s != "" {
		like := "%" + s + "%"
		where += ` AND (d.dst LIKE ? OR d.src LIKE ? OR ` + custNameSQL("cu", "d.customer_id") + ` LIKE ? OR s.username LIKE ? OR d.destination LIKE ?)`
		args = append(args, strings.TrimPrefix(s, "+")+"%", like, like, like, like)
	}
	if c := q.Get("customer_id"); c != "" {
		where, args = where+" AND d.customer_id=?", append(args, intOf(c))
	}
	if c := q.Get("sip_code"); c != "" {
		where, args = where+" AND d.sip_code=?", append(args, intOf(c))
	}
	limit := clampInt(q.Get("limit"), 100, 1, 5000)
	rows, err := cliRows(r.Context(), a.DB, `SELECT d.id, d.started_at, d.direction, d.customer_id, `+custNameSQL("cu", "d.customer_id")+` AS customer, s.username AS sip_account,
		d.src, d.dst, d.destination, d.duration, d.billsec, d.disposition, d.sip_code, d.hangup_cause, d.reason, rp.name AS plan,
		d.sell_rate, d.charge, x.buy_rate, x.cost, d.charge-COALESCE(x.cost,0) AS profit`+rpCallFrom+where+
		` ORDER BY d.started_at DESC, d.id DESC LIMIT ? OFFSET ?`, append(args, limit, clampInt(q.Get("offset"), 0, 0, 1<<30))...)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, row := range rows {
		// routing notes about carriers stay internal; refusals explain themselves
		if d, _ := row["disposition"].(string); d != "BLOCKED" && d != "NO CREDIT" && d != "NO ROUTE" {
			row["reason"] = ""
		}
	}
	tiles, _ := cliRow(r.Context(), a.DB, `SELECT COUNT(*) AS total, COALESCE(SUM(d.billsec),0) AS seconds, COALESCE(SUM(d.charge),0) AS sell,
		COALESCE(SUM(x.cost),0) AS buy, COUNT(DISTINCT d.reason) AS rules`+rpCallFrom+where, args...)
	if q.Get("kind") == "blocked" && tiles != nil {
		top, _ := cliRow(r.Context(), a.DB, `SELECT d.reason, COUNT(*) AS n`+rpCallFrom+where+` GROUP BY d.reason ORDER BY n DESC LIMIT 1`, args...)
		tiles["most_frequent"] = top
	}
	ok(w, map[string]any{"rows": rows, "tiles": tiles, "limit": limit})
}

// ---------------------------------------------------------------- branding

func (a *API) rpBranding(w http.ResponseWriter, r *http.Request) {
	row, err := cliRow(r.Context(), a.DB, `SELECT name, brand_name, page_title, primary_color, accent_color, logo, support_email, support_phone
		FROM resellers WHERE id=?`, resellerID(r))
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, row)
}

func (a *API) rpBrandingSave(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BrandName    *string `json:"brand_name"`
		PageTitle    *string `json:"page_title"`
		PrimaryColor *string `json:"primary_color"`
		AccentColor  *string `json:"accent_color"`
		Logo         *string `json:"logo"`
		SupportEmail *string `json:"support_email"`
		SupportPhone *string `json:"support_phone"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	v := map[string]any{}
	for col, p := range map[string]*string{"brand_name": in.BrandName, "page_title": in.PageTitle, "support_phone": in.SupportPhone} {
		if p != nil {
			v[col] = trimTo(strings.TrimSpace(*p), map[string]int{"brand_name": 120, "page_title": 120, "support_phone": 40}[col])
		}
	}
	if in.SupportEmail != nil {
		e := strings.TrimSpace(*in.SupportEmail)
		if e != "" && !strings.Contains(e, "@") {
			fail(w, http.StatusBadRequest, "Support email must be an address like help@example.com.")
			return
		}
		v["support_email"] = trimTo(e, 160)
	}
	for col, p := range map[string]*string{"primary_color": in.PrimaryColor, "accent_color": in.AccentColor} {
		if p != nil {
			c := strings.TrimSpace(*p)
			if c != "" && !reCliColor.MatchString(c) {
				fail(w, http.StatusBadRequest, "Colours must look like #1f6feb.")
				return
			}
			v[col] = c
		}
	}
	if in.Logo != nil {
		l := strings.TrimSpace(*in.Logo)
		if l != "" {
			okType := false
			for _, t := range []string{"data:image/png;base64,", "data:image/jpeg;base64,", "data:image/svg+xml;base64,", "data:image/webp;base64,"} {
				okType = okType || strings.HasPrefix(l, t)
			}
			if !okType {
				fail(w, http.StatusBadRequest, "The logo must be a PNG, JPG, SVG or WEBP image.")
				return
			}
			if len(l) > 1_400_000 {
				fail(w, http.StatusBadRequest, "The logo must be 1 MB or smaller.")
				return
			}
			v["logo"] = l
		} else {
			v["logo"] = nil
		}
	}
	if len(v) == 0 {
		fail(w, http.StatusBadRequest, "Nothing to change.")
		return
	}
	sets, args := []string{}, []any{}
	for k, val := range v {
		sets, args = append(sets, quoteCol(k)+"=?"), append(args, val)
	}
	if _, err := a.DB.ExecContext(r.Context(), `UPDATE resellers SET `+strings.Join(sets, ",")+` WHERE id=?`, append(args, resellerID(r))...); err != nil {
		dbError(w, err)
		return
	}
	a.audit(r, nil, "reseller_branding", fmt.Sprintf("reseller #%d", resellerID(r)), strings.Join(keys(v), ","))
	ok(w, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------- custom domain

// cliLookupHost resolves a domain; tests may replace it.
var cliLookupHost = func(ctx context.Context, host string) ([]string, error) {
	return net.DefaultResolver.LookupHost(ctx, host)
}

func (a *API) rpDomain(w http.ResponseWriter, r *http.Request) {
	row, err := cliRow(r.Context(), a.DB, `SELECT custom_domain AS domain, domain_status AS status, domain_note AS note, domain_checked_at AS checked_at,
		(SELECT v FROM settings WHERE k='reseller_domain_target') AS target FROM resellers WHERE id=?`, resellerID(r))
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, row)
}

func (a *API) rpDomainSave(w http.ResponseWriter, r *http.Request) {
	var in struct{ Domain string }
	if !readJSON(w, r, &in) {
		return
	}
	d := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(in.Domain)), ".")
	d = strings.TrimPrefix(strings.TrimPrefix(d, "https://"), "http://")
	d, _, _ = strings.Cut(d, "/")
	if !reCliDomain.MatchString(d) || len(d) > 190 {
		fail(w, http.StatusBadRequest, "Enter a domain you control, like portal.yourcompany.com.")
		return
	}
	var n int
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM resellers WHERE custom_domain=? AND id<>?`, d, resellerID(r)).Scan(&n)
	if n > 0 {
		fail(w, http.StatusConflict, "That domain is already connected to another account.")
		return
	}
	if _, err := a.DB.ExecContext(r.Context(), `UPDATE resellers SET custom_domain=?, domain_status='pending', domain_note='', domain_checked_at=NULL WHERE id=?`, d, resellerID(r)); err != nil {
		dbError(w, err)
		return
	}
	a.audit(r, nil, "reseller_domain", fmt.Sprintf("reseller #%d", resellerID(r)), d)
	a.rpDomainCheck(w, r)
}

// rpDomainCheck connects the domain once its DNS points at this server.
func (a *API) rpDomainCheck(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var domain *string
	var target string
	a.DB.QueryRowContext(ctx, `SELECT custom_domain, COALESCE((SELECT v FROM settings WHERE k='reseller_domain_target'),'') FROM resellers WHERE id=?`, resellerID(r)).Scan(&domain, &target)
	if domain == nil || *domain == "" {
		fail(w, http.StatusBadRequest, "Enter a domain first.")
		return
	}
	status, note := "failed", ""
	lctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	addrs, err := cliLookupHost(lctx, *domain)
	cancel()
	switch {
	case strings.TrimSpace(target) == "":
		status, note = "pending", "Your provider has not set this server's address yet (Settings: reseller_domain_target). Ask them to finish the setup."
	case err != nil:
		note = "The domain does not resolve yet. Add an A record pointing to " + target + " and check again."
	default:
		note = "The domain points to " + strings.Join(addrs, ", ") + ", not to " + target + "."
		for _, ip := range addrs {
			if ip == strings.TrimSpace(target) {
				status, note = "active", "Connected. Your sign-in page on this domain shows your branding."
			}
		}
	}
	a.DB.ExecContext(ctx, `UPDATE resellers SET domain_status=?, domain_note=?, domain_checked_at=UTC_TIMESTAMP() WHERE id=?`, status, note, resellerID(r))
	a.rpDomain(w, r)
}

func (a *API) rpDomainRemove(w http.ResponseWriter, r *http.Request) {
	a.DB.ExecContext(r.Context(), `UPDATE resellers SET custom_domain=NULL, domain_status='none', domain_note='', domain_checked_at=NULL WHERE id=?`, resellerID(r))
	a.audit(r, nil, "reseller_domain_remove", fmt.Sprintf("reseller #%d", resellerID(r)), "")
	ok(w, map[string]bool{"ok": true})
}
