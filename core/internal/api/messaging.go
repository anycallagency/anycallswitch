package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/clock"
	"anycall-switch/internal/messaging"
	"anycall-switch/internal/money"
	"anycall-switch/internal/store"
)

func init() {
	settingKeys["sms_enabled"] = "bool"
	settingKeys["esim_enabled"] = "bool"
	settingKeys["sms_default_sender"] = "str"
	settingKeys["sms_stop_words"] = "str"
	settingKeys["sms_daily_limit"] = "str"
	settingKeys["sms_max_parts"] = "str"
}

// hookLim slows down anyone guessing webhook tokens.
var hookLim = &limiter{hits: map[string][]time.Time{}}

func httpURL(field string) func(context.Context, *http.Request, int64, map[string]any) error {
	return func(_ context.Context, _ *http.Request, _ int64, v map[string]any) error {
		if s, ok := v[field].(string); ok && s != "" && !strings.HasPrefix(s, "https://") && !strings.HasPrefix(s, "http://") {
			return badInput("The address must start with https://")
		}
		return nil
	}
}

func prefixCheck(required bool) func(context.Context, *http.Request, int64, map[string]any) error {
	return func(_ context.Context, _ *http.Request, _ int64, v map[string]any) error {
		if s, ok := v["prefix"].(string); ok {
			s = strings.TrimPrefix(s, "+")
			if (s != "" || required) && !reDigits.MatchString(s) {
				return badInput("A prefix is digits only, like 44 or 1212.")
			}
			v["prefix"] = s
		}
		return nil
	}
}

// secretFollowsAddress: a provider's stored secret is sent to its addresses. Changing an address
// without typing the secret again would let anyone allowed to edit the row send the stored secret
// (for the Any Call rows, the Any Call API key) to a server of their own, so it is refused.
func (a *API) secretFollowsAddress(table string, next func(context.Context, *http.Request, int64, map[string]any) error, urlCols ...string) func(context.Context, *http.Request, int64, map[string]any) error {
	return func(ctx context.Context, r *http.Request, id int64, v map[string]any) error {
		if _, typed := v["auth_value"]; !typed && id > 0 {
			for _, col := range urlCols {
				nu, ok := v[col]
				if !ok {
					continue
				}
				var old, secret string
				err := a.DB.QueryRowContext(ctx, "SELECT COALESCE("+col+",''), COALESCE(auth_value,'') FROM "+table+" WHERE id=?", id).Scan(&old, &secret)
				if err == nil && addressMoves(old, fmt.Sprint(nu), secret) {
					return badInput("Type the auth value again when you change the address: the stored one is never sent to a new address.")
				}
			}
		}
		if next != nil {
			return next(ctx, r, id, v)
		}
		return nil
	}
}

// addressMoves: a row that holds a secret is being pointed somewhere else.
func addressMoves(old, next, secret string) bool {
	return strings.TrimSpace(secret) != "" && strings.TrimSpace(old) != strings.TrimSpace(next)
}

func (a *API) messagingResources() []*resource {
	return []*resource{
		{Path: "sms-providers", Table: "sms_providers", Screen: "messaging", HasCreated: true, Search: []string{"name", "url"},
			Fields: []field{
				{Name: "name", Kind: kStr, Required: true, Max: 80},
				{Name: "method", Kind: kEnum, Enum: []string{"POST", "GET"}},
				{Name: "url", Kind: kStr, Required: true, Max: 500, EditOnly: true},
				{Name: "content_type", Kind: kEnum, Enum: []string{"form", "json"}},
				{Name: "body_template", Kind: kStr, Max: 2000, EditOnly: true},
				{Name: "headers", Kind: kStr, Max: 2000, EditOnly: true},
				{Name: "auth_header", Kind: kStr, Max: 80},
				{Name: "auth_value", Kind: kStr, Max: 500, Secret: true},
				{Name: "success_contains", Kind: kStr, Max: 120},
				{Name: "id_path", Kind: kStr, Max: 120},
				{Name: "cost", Kind: kMoney},
				{Name: "max_per_second", Kind: kInt},
				{Name: "webhook_token", Kind: kStr, ReadOnly: true, EditOnly: true},
				{Name: "source", Kind: kStr, ReadOnly: true}, // "anycall": set up from the Any Call account key
				{Name: "dlr_id_field", Kind: kStr, Max: 60},
				{Name: "dlr_status_field", Kind: kStr, Max: 60},
				{Name: "dlr_delivered", Kind: kStr, Max: 120},
				{Name: "dlr_failed", Kind: kStr, Max: 120},
				{Name: "in_from_field", Kind: kStr, Max: 60},
				{Name: "in_to_field", Kind: kStr, Max: 60},
				{Name: "in_text_field", Kind: kStr, Max: 60},
				{Name: "in_id_field", Kind: kStr, Max: 60},
				{Name: "status", Kind: kEnum, Enum: []string{"active", "disabled"}, Filter: true},
			},
			Check: a.secretFollowsAddress("sms_providers", httpURL("url"), "url"),
			OnSaved: func(ctx context.Context, id int64, old map[string]any) error {
				_, err := a.DB.ExecContext(ctx, `UPDATE sms_providers SET webhook_token=? WHERE id=? AND webhook_token=''`,
					randomString(32, "abcdefghijkmnopqrstuvwxyz23456789"), id)
				return err
			}},
		{Path: "sms-routes", Table: "sms_routes", Screen: "messaging", Order: "prefix",
			Fields: []field{
				{Name: "prefix", Kind: kStr, Max: 16},
				{Name: "provider_id", Kind: kInt, Required: true, Filter: true},
			}, Check: prefixCheck(false)},
		{Path: "sms-prices", Table: "sms_prices", Screen: "messaging", Import: true, Batch: true, Search: []string{"prefix", "country"}, Order: "prefix",
			Fields: []field{
				{Name: "prefix", Kind: kStr, Required: true, Max: 16},
				{Name: "country", Kind: kStr, Max: 80},
				{Name: "price", Kind: kMoney, Required: true},
			}, Check: prefixCheck(true)},
		{Path: "esim-providers", Table: "esim_providers", Screen: "messaging", HasCreated: true, Search: []string{"name"},
			Fields: []field{
				{Name: "name", Kind: kStr, Required: true, Max: 80},
				{Name: "kind", Kind: kEnum, Enum: []string{"manual", "http"}, Filter: true},
				{Name: "order_url", Kind: kStr, Max: 500, EditOnly: true},
				{Name: "method", Kind: kEnum, Enum: []string{"POST", "GET"}},
				{Name: "content_type", Kind: kEnum, Enum: []string{"json", "form"}},
				{Name: "body_template", Kind: kStr, Max: 2000, EditOnly: true},
				{Name: "headers", Kind: kStr, Max: 2000, EditOnly: true},
				{Name: "auth_header", Kind: kStr, Max: 80},
				{Name: "auth_value", Kind: kStr, Max: 500, Secret: true},
				{Name: "path_order_id", Kind: kStr, Max: 120},
				{Name: "path_iccid", Kind: kStr, Max: 120},
				{Name: "path_lpa", Kind: kStr, Max: 120},
				{Name: "path_qr_url", Kind: kStr, Max: 120},
				{Name: "status_url", Kind: kStr, Max: 500, EditOnly: true},
				{Name: "source", Kind: kStr, ReadOnly: true},
				{Name: "status", Kind: kEnum, Enum: []string{"active", "disabled"}, Filter: true},
			},
			Check: a.secretFollowsAddress("esim_providers", func(ctx context.Context, r *http.Request, id int64, v map[string]any) error {
				if err := httpURL("order_url")(ctx, r, id, v); err != nil {
					return err
				}
				if err := httpURL("status_url")(ctx, r, id, v); err != nil {
					return err
				}
				if k, _ := v["kind"].(string); k == "http" {
					if u, _ := v["order_url"].(string); u == "" {
						return badInput("An API supplier needs the order address.")
					}
				}
				return nil
			}, "order_url", "status_url")},
		{Path: "esim-packages", Table: "esim_packages", Screen: "messaging", HasCreated: true, Import: true, Batch: true,
			Search: []string{"name", "region", "provider_code"},
			Fields: []field{
				{Name: "provider_id", Kind: kInt, Required: true, Filter: true},
				{Name: "name", Kind: kStr, Required: true, Max: 120},
				{Name: "region", Kind: kStr, Max: 80},
				{Name: "data_mb", Kind: kInt},
				{Name: "days", Kind: kInt},
				{Name: "provider_code", Kind: kStr, Max: 80},
				{Name: "cost", Kind: kMoney},
				{Name: "price", Kind: kMoney, Required: true},
				{Name: "description", Kind: kStr, Max: 255},
				{Name: "status", Kind: kEnum, Enum: []string{"active", "disabled"}, Filter: true},
			}},
		{Path: "esim-stock", Table: "esim_stock", Screen: "messaging", HasCreated: true, Import: true, Batch: true, Search: []string{"iccid", "lpa"},
			Fields: []field{
				{Name: "package_id", Kind: kInt, Required: true, Filter: true},
				{Name: "iccid", Kind: kStr, Max: 32},
				{Name: "lpa", Kind: kStr, Required: true, Max: 255, EditOnly: true},
				{Name: "status", Kind: kEnum, Enum: []string{"available", "sold", "void"}, Filter: true},
			},
			Check: func(_ context.Context, _ *http.Request, _ int64, v map[string]any) error {
				if s, ok := v["lpa"].(string); ok && !strings.HasPrefix(strings.ToUpper(s), "LPA:") {
					return badInput("The activation code must start with LPA: (for example LPA:1$smdp.example.com$CODE).")
				}
				return nil
			}},
	}
}

// messagingRoutes: SMS (providers, prices, send, receive, log) and eSIM (suppliers, packages, stock, orders).
func (a *API) messagingRoutes(mux *http.ServeMux) {
	for _, res := range a.messagingResources() {
		a.mount(mux, res)
	}
	a.messagingMoreRoutes(mux) // messaging_more.go
	g := a.guard
	mux.HandleFunc("GET /api/sms/overview", g("messaging", a.smsOverview))
	mux.HandleFunc("GET /api/sms/messages", g("messaging", a.smsMessages))
	mux.HandleFunc("POST /api/sms/send", g("messaging", a.smsStaffSend))
	mux.HandleFunc("POST /api/sms/messages/{id}/refund", g("messaging", a.smsRefund))
	mux.HandleFunc("GET /api/messaging/switches", g("messaging", a.msgSwitches))
	mux.HandleFunc("PUT /api/messaging/switches", g("messaging", a.msgSwitches))
	mux.HandleFunc("GET /api/esim/stock-counts", g("messaging", a.esimStockCounts))
	mux.HandleFunc("GET /api/esim/orders", g("messaging", a.esimOrders))
	mux.HandleFunc("GET /api/esim/orders/{id}/qr.svg", g("messaging", a.esimStaffQR))
	mux.HandleFunc("POST /api/esim/orders/{id}/refund", g("messaging", a.esimRefund))
	// provider webhooks: the secret token in the address is the password
	for _, m := range []string{"GET", "POST"} {
		mux.HandleFunc(m+" /api/sms/dlr/{token}", a.smsHook(false))
		mux.HandleFunc(m+" /api/sms/inbound/{token}", a.smsHook(true))
	}

	p := a.portalGuard
	mux.HandleFunc("GET /api/portal/sms/info", p(a.portalSMSInfo))
	mux.HandleFunc("POST /api/portal/sms/quote", p(a.portalSMSQuote))
	mux.HandleFunc("POST /api/portal/sms/send", p(a.portalSMSSend))
	mux.HandleFunc("GET /api/portal/sms/messages", p(a.portalSMSMessages))
	mux.HandleFunc("GET /api/portal/sms/prices", p(a.portalSMSPrices))
	mux.HandleFunc("GET /api/portal/esim/packages", p(a.portalESIMPackages))
	mux.HandleFunc("POST /api/portal/esim/buy", p(a.portalESIMBuy))
	mux.HandleFunc("GET /api/portal/esim/orders", p(a.portalESIMOrders))
	mux.HandleFunc("GET /api/portal/esim/orders/{id}/qr.svg", p(a.portalESIMQR))
}

func (a *API) msgError(w http.ResponseWriter, err error) {
	var ue messaging.UserError
	if errors.As(err, &ue) {
		code := http.StatusBadRequest
		if messaging.NoMoney(err) {
			code = http.StatusPaymentRequired
		}
		fail(w, code, string(ue))
		return
	}
	serverError(w, err)
}

var intCols = map[string]bool{"id": true, "parts": true, "attempts": true, "data_mb": true, "days": true, "available": true, "refunded": true}

func queryRows(ctx context.Context, db *sql.DB, q string, args ...any) ([]map[string]any, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	out := []map[string]any{}
	for rows.Next() {
		raw := make([]sql.NullString, len(cols))
		ptrs := make([]any, len(cols))
		for i := range raw {
			ptrs[i] = &raw[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := map[string]any{}
		for i, c := range cols {
			if !raw[i].Valid {
				m[c] = nil
				continue
			}
			if intCols[c] || strings.HasSuffix(c, "_id") {
				n, _ := strconv.ParseInt(raw[i].String, 10, 64)
				m[c] = n
				continue
			}
			m[c] = raw[i].String
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func hidePricesFor(r *http.Request) bool {
	u := currentUser(r)
	return u != nil && u.HidePrices
}

// ---------------------------------------------------------------- staff: SMS

func (a *API) smsOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var sent, delivered, failed, received, queued, providers, routes, prices int64
	var revenue, cost string
	a.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(direction='out' AND status IN ('sent','delivered','failed')),0), COALESCE(SUM(status='delivered'),0),
		COALESCE(SUM(status='failed'),0), COALESCE(SUM(direction='in'),0), COALESCE(SUM(IF(refunded=0, price, 0)),0), COALESCE(SUM(cost),0)
		FROM sms_messages WHERE created_at >= `+clock.SQLDayStart(0)).Scan(&sent, &delivered, &failed, &received, &revenue, &cost)
	a.DB.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM sms_messages WHERE status IN ('queued','sending')),
		(SELECT COUNT(*) FROM sms_providers WHERE status='active'), (SELECT COUNT(*) FROM sms_routes), (SELECT COUNT(*) FROM sms_prices)`).
		Scan(&queued, &providers, &routes, &prices)
	set, _ := store.Settings(ctx, a.DB)
	today := map[string]any{"sent": sent, "delivered": delivered, "failed": failed, "received": received, "revenue": revenue, "cost": cost,
		"pending": sent - delivered - failed, "delivered_pct": nil, "profit": (mic(revenue) - mic(cost)).String()}
	if sent > 0 {
		today["delivered_pct"] = float64(delivered*1000/sent) / 10
	}
	var allProviders int64
	var monthN int64
	var monthRev, monthCost string
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sms_providers`).Scan(&allProviders)
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(IF(refunded=0, price, 0)),0), COALESCE(SUM(cost),0) FROM sms_messages
		WHERE direction='out' AND created_at >= `+clock.SQLDayStart(29)).Scan(&monthN, &monthRev, &monthCost)

	// the last 14 days, one column each
	byDay := make([]map[string]any, 14)
	idx := map[string]int{}
	start, since := clock.Date(time.Now()).AddDate(0, 0, -13), clock.DayStart(time.Now(), -13)
	local := "DATE(" + clock.SQLLocal("created_at", since, time.Now()) + ")"
	for i := range byDay {
		d := start.AddDate(0, 0, i).Format("2006-01-02")
		idx[d] = i
		byDay[i] = map[string]any{"day": d, "sent": int64(0), "delivered": int64(0), "failed": int64(0), "pending": int64(0), "received": int64(0)}
	}
	if rows, err := queryRows(ctx, a.DB, `SELECT `+local+` AS day, SUM(direction='out') AS sent, SUM(status='delivered') AS delivered,
			SUM(status='failed') AS failed, SUM(direction='out' AND status IN ('queued','sending','sent')) AS pending, SUM(direction='in') AS received
		FROM sms_messages WHERE created_at >= ? GROUP BY `+local, since); err == nil {
		for _, x := range rows {
			day := fmt.Sprint(x["day"])
			if len(day) > 10 {
				day = day[:10]
			}
			if i, okD := idx[day]; okD {
				for _, k := range []string{"sent", "delivered", "failed", "pending", "received"} {
					byDay[i][k] = num(x[k])
				}
			}
		}
	}
	// each provider over 30 days
	provs, _ := queryRows(ctx, a.DB, `SELECT p.id, p.name, p.status, COUNT(m.id) AS sent, COALESCE(SUM(m.status='delivered'),0) AS delivered,
			COALESCE(SUM(IF(m.refunded=0, m.price, 0)),0) - COALESCE(SUM(m.cost),0) AS profit
		FROM sms_providers p LEFT JOIN sms_messages m ON m.provider_id=p.id AND m.direction='out' AND m.created_at >= `+clock.SQLDayStart(29)+`
		GROUP BY p.id ORDER BY p.name`)
	for _, p := range provs {
		p["enabled"] = p["status"] == "active"
		p["usage_30d"] = map[string]any{"sent": num(p["sent"]), "delivered": num(p["delivered"]), "profit": p["profit"]}
		delete(p, "sent")
		delete(p, "delivered")
		delete(p, "profit")
	}
	// where texts go: the longest price prefix names the country
	dests := []map[string]any{}
	if rows, err := queryRows(ctx, a.DB, `SELECT recipient, COUNT(*) AS n FROM sms_messages WHERE direction='out' AND created_at >= `+clock.SQLDayStart(29)+`
			GROUP BY recipient ORDER BY n DESC LIMIT 5000`); err == nil {
		names, _ := queryRows(ctx, a.DB, `SELECT prefix, country FROM sms_prices`)
		count := map[string]int64{}
		for _, x := range rows {
			to, best, name := fmt.Sprint(x["recipient"]), 0, "Other"
			for _, p := range names {
				pre := fmt.Sprint(p["prefix"])
				if len(pre) > best && strings.HasPrefix(to, pre) {
					best, name = len(pre), fmt.Sprint(p["country"])
					if name == "" {
						name = pre
					}
				}
			}
			count[name] += num(x["n"])
		}
		for k, v := range count {
			dests = append(dests, map[string]any{"country": k, "n": v})
		}
		sort.Slice(dests, func(i, j int) bool { return dests[i]["n"].(int64) > dests[j]["n"].(int64) })
		if len(dests) > 8 {
			dests = dests[:8]
		}
	}
	out := map[string]any{"today": today, "queued": queued, "by_day": byDay, "providers": provs, "destinations": dests,
		"month":    map[string]any{"messages": monthN, "revenue": monthRev, "profit": (mic(monthRev) - mic(monthCost)).String()},
		"setup":    map[string]any{"providers": providers, "providers_all": allProviders, "routes": routes, "prices": prices, "enabled": set["sms_enabled"] == "1"},
		"settings": map[string]any{"enabled": set["sms_enabled"] == "1", "esim_enabled": set["esim_enabled"] == "1"}}
	if hidePricesFor(r) {
		stripCosts(out)
	}
	ok(w, out)
}

func (a *API) smsMessages(w http.ResponseWriter, r *http.Request) {
	qv := r.URL.Query()
	where, args := []string{"1=1"}, []any{}
	if q := strings.TrimSpace(qv.Get("q")); q != "" {
		num := messaging.Normalize(q)
		if num == "" {
			num = q
		}
		id, _ := strconv.ParseInt(strings.TrimPrefix(q, "#"), 10, 64)
		where = append(where, "(m.recipient LIKE ? OR m.sender LIKE ? OR m.body LIKE ? OR m.id=? OR m.customer_id IN ("+withDeleted("name LIKE ?")+"))")
		args = append(args, "%"+num+"%", "%"+num+"%", "%"+q+"%", id, "%"+q+"%", "%"+q+"%")
	}
	// direction, status, customer, provider and job take comma lists (ANY of the values)
	mf := newMF(qv).in("direction", "m.direction", mfEnum("out", "in")).in("status", "m.status", mfEnum(smsStatuses...)).
		in("customer_id", "m.customer_id", mfID).in("provider_id", "m.provider_id", mfID).in("job_id", "m.job_id", mfID)
	if mf.refuse(w) {
		return
	}
	where, args = append(where, "1=1"+mf.sql), append(args, mf.args...)
	if v := qv.Get("problem"); v == "1" {
		where = append(where, "m.status='failed'")
	}
	if t, err := clock.Parse(qv.Get("from")); err == nil {
		where, args = append(where, "m.created_at >= ?"), append(args, t)
	}
	if t, err := clock.Parse(qv.Get("to")); err == nil {
		where, args = append(where, "m.created_at < ?"), append(args, clock.DayStart(t, 1))
	}
	sw, sa := custScope(r, "m.customer_id")
	args = append(args, sa...)
	w2 := " WHERE " + strings.Join(where, " AND ") + sw
	var total, outN, delN, failN int64
	var paid, spent string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*), COALESCE(SUM(m.direction='out'),0), COALESCE(SUM(m.status='delivered'),0),
		COALESCE(SUM(m.status='failed'),0), COALESCE(SUM(IF(m.refunded=0, m.price, 0)),0), COALESCE(SUM(m.cost),0) FROM sms_messages m`+w2, args...).
		Scan(&total, &outN, &delN, &failN, &paid, &spent); err != nil {
		serverError(w, err)
		return
	}
	limit, offset := clampInt(qv.Get("limit"), 50, 1, 1000), clampInt(qv.Get("offset"), 0, 0, 1<<30)
	rows, err := queryRows(r.Context(), a.DB, `SELECT m.id, m.customer_id, `+custNameSQL("c", "m.customer_id")+` AS customer, m.direction, m.sender, m.recipient, m.body,
		m.encoding, m.parts, m.status, COALESCE(p.name,'') AS provider, m.provider_ref, m.attempts, m.price, m.cost, m.refunded, m.refund_reason, m.job_id, m.error, m.created_by,
		m.created_at, m.sent_at, m.done_at FROM sms_messages m LEFT JOIN customers c ON c.id=m.customer_id LEFT JOIN sms_providers p ON p.id=m.provider_id`+
		w2+" ORDER BY m.id DESC LIMIT ? OFFSET ?", append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	if hidePricesFor(r) {
		for _, m := range rows {
			delete(m, "cost")
			delete(m, "provider")
		}
	}
	sum := map[string]any{"texts": total, "sent": outN, "received": total - outN, "delivered": delN, "failed": failN,
		"paid": paid, "cost": spent, "profit": (mic(paid) - mic(spent)).String()}
	if hidePricesFor(r) {
		delete(sum, "cost")
		delete(sum, "profit")
	}
	ok(w, map[string]any{"rows": rows, "total": total, "summary": sum})
}

// smsStaffSend sends a test message from the panel. Nobody is charged.
func (a *API) smsStaffSend(w http.ResponseWriter, r *http.Request) {
	var in struct{ To, From, Text string }
	if !readJSON(w, r, &in) {
		return
	}
	u := currentUser(r)
	q, err := messaging.Queue(r.Context(), a.DB, messaging.Outgoing{Sender: in.From, To: in.To, Text: in.Text, By: "staff " + u.Username})
	if err != nil {
		a.msgError(w, err)
		return
	}
	a.audit(r, u, "sms test", q.To, "")
	ok(w, q)
}

// smsHook takes delivery reports and inbound messages from a provider.
func (a *API) smsHook(inbound bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r)
		if hookLim.blocked(ip) {
			fail(w, http.StatusTooManyRequests, "Too many bad requests. Try later.")
			return
		}
		var pid int64
		token := r.PathValue("token")
		if len(token) < 20 || a.DB.QueryRowContext(r.Context(), `SELECT id FROM sms_providers WHERE webhook_token=? AND status='active'`, token).Scan(&pid) != nil {
			hookLim.fail(ip)
			fail(w, http.StatusNotFound, "Unknown address.")
			return
		}
		f := messaging.Fields{Form: url.Values{}}
		for k, v := range r.URL.Query() {
			f.Form[k] = v
		}
		if r.Method == http.MethodPost {
			body, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
			if strings.Contains(r.Header.Get("Content-Type"), "json") || (len(body) > 0 && (body[0] == '{' || body[0] == '[')) {
				json.Unmarshal(body, &f.JSON)
			} else if vals, err := url.ParseQuery(string(body)); err == nil {
				for k, v := range vals {
					f.Form[k] = v
				}
			}
		}
		// one webhook for both kinds (Any Call sends {"event":"inbound"|"status","message":{...}} to a single address)
		if !inbound && f.Get("event") == "inbound" {
			inbound = true
		}
		if inbound {
			id, err := messaging.Inbound(r.Context(), a.DB, pid, f)
			if err != nil {
				a.msgError(w, err)
				return
			}
			ok(w, map[string]any{"ok": true, "id": id})
			return
		}
		st, err := messaging.DeliveryReport(r.Context(), a.DB, pid, f)
		if err != nil {
			a.msgError(w, err)
			return
		}
		ok(w, map[string]any{"ok": true, "status": st})
	}
}

// ---------------------------------------------------------------- staff: eSIM

func (a *API) esimStockCounts(w http.ResponseWriter, r *http.Request) {
	rows, err := queryRows(r.Context(), a.DB, `SELECT package_id, COUNT(*) AS available FROM esim_stock WHERE status='available' GROUP BY package_id`)
	if err != nil {
		serverError(w, err)
		return
	}
	out := map[string]int64{}
	for _, m := range rows {
		out[strconv.FormatInt(m["package_id"].(int64), 10)] = m["available"].(int64)
	}
	ok(w, out)
}

var esimOrderSQL = `SELECT o.id, o.customer_id, ` + custNameSQL("c", "o.customer_id") + ` AS customer, o.package_id, p.name AS package, p.region, p.data_mb, p.days, o.price, o.cost,
	o.status, o.provider_ref, o.iccid, o.lpa, o.qr_url, o.error, o.refund_reason, o.price - o.cost AS profit, o.created_at, o.ready_at
	FROM esim_orders o LEFT JOIN customers c ON c.id=o.customer_id JOIN esim_packages p ON p.id=o.package_id`

func (a *API) esimOrders(w http.ResponseWriter, r *http.Request) {
	qv := r.URL.Query()
	where, args := []string{"1=1"}, []any{}
	mf := newMF(qv).in("status", "o.status", mfEnum("pending", "ready", "failed", "refunded")).in("customer_id", "o.customer_id", mfID).
		in("package_id", "o.package_id", mfID)
	if mf.refuse(w) {
		return
	}
	where, args = append(where, "1=1"+mf.sql), append(args, mf.args...)
	if q := strings.TrimSpace(qv.Get("q")); q != "" {
		where = append(where, "("+custNameSQL("c", "o.customer_id")+" LIKE ? OR p.name LIKE ? OR o.iccid LIKE ?)")
		args = append(args, "%"+q+"%", "%"+q+"%", "%"+q+"%")
	}
	sw, sa := custScope(r, "o.customer_id")
	args = append(args, sa...)
	w2 := " WHERE " + strings.Join(where, " AND ") + sw
	var total int64
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM esim_orders o LEFT JOIN customers c ON c.id=o.customer_id JOIN esim_packages p ON p.id=o.package_id`+w2, args...).Scan(&total)
	limit, offset := clampInt(qv.Get("limit"), 50, 1, 1000), clampInt(qv.Get("offset"), 0, 0, 1<<30)
	rows, err := queryRows(r.Context(), a.DB, esimOrderSQL+w2+" ORDER BY o.id DESC LIMIT ? OFFSET ?", append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	if hidePricesFor(r) {
		for _, m := range rows {
			delete(m, "cost")
		}
	}
	if !showSecrets(r, "messaging") {
		hideCols([]string{"lpa", "qr_url"}, rows...)
	}
	ok(w, map[string]any{"rows": rows, "total": total})
}

func (a *API) writeQR(w http.ResponseWriter, lpa string) {
	if lpa == "" {
		fail(w, http.StatusNotFound, "This eSIM has no activation code yet.")
		return
	}
	svg, err := messaging.QRSVG(lpa)
	if err != nil {
		serverError(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Write(svg)
}

func (a *API) esimStaffQR(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	if !showSecrets(r, "messaging") {
		fail(w, http.StatusForbidden, msgHidden) // the code installs the eSIM
		return
	}
	var lpa string
	var cid int64
	a.DB.QueryRowContext(r.Context(), `SELECT lpa, customer_id FROM esim_orders WHERE id=? AND status='ready'`, id).Scan(&lpa, &cid)
	if cid > 0 && !a.ownsCustomer(r, cid) {
		fail(w, http.StatusForbidden, errNotOwn.Error())
		return
	}
	a.writeQR(w, lpa)
}

func (a *API) esimRefund(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var cid int64
	if a.DB.QueryRowContext(r.Context(), `SELECT customer_id FROM esim_orders WHERE id=?`, id).Scan(&cid) != nil {
		fail(w, http.StatusNotFound, "Order not found.")
		return
	}
	if !a.ownsCustomer(r, cid) {
		fail(w, http.StatusForbidden, errNotOwn.Error())
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength > 0 && !readJSON(w, r, &in) {
		return
	}
	why := strings.TrimSpace(in.Reason)
	if why == "" {
		why = "Refunded by staff"
	}
	u := currentUser(r)
	if err := messaging.Refund(r.Context(), a.DB, id, why, "staff "+u.Username, "refunded"); err != nil {
		a.msgError(w, err)
		return
	}
	a.audit(r, u, "esim refund", "order "+strconv.FormatInt(id, 10), in.Reason)
	ok(w, map[string]any{"ok": true})
}

// ---------------------------------------------------------------- portal

func (a *API) moduleOn(w http.ResponseWriter, r *http.Request, key, name string) bool {
	set, _ := store.Settings(r.Context(), a.DB)
	if set[key] != "1" {
		fail(w, http.StatusForbidden, name+" is not available on this service yet.")
		return false
	}
	return true
}

func (a *API) portalSMSInfo(w http.ResponseWriter, r *http.Request) {
	set, _ := store.Settings(r.Context(), a.DB)
	ok(w, map[string]any{"enabled": set["sms_enabled"] == "1", "numbers": messaging.CustomerNumbers(r.Context(), a.DB, portalCustomer(r)),
		"default_sender": set["sms_default_sender"]})
}

type smsIn struct {
	To   string `json:"to"`
	From string `json:"from"`
	Text string `json:"text"`
}

func splitNumbers(s string) []string {
	f := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '\n' || r == '\r' || r == '\t' })
	seen, out := map[string]bool{}, []string{}
	for _, n := range f {
		n = strings.TrimSpace(n)
		if k := messaging.Normalize(n); n != "" && !seen[k] {
			seen[k] = true
			out = append(out, n)
		}
	}
	return out
}

func (a *API) portalSMSQuote(w http.ResponseWriter, r *http.Request) {
	var in smsIn
	if !readJSON(w, r, &in) {
		return
	}
	enc, parts, units := messaging.Parts(strings.TrimSpace(in.Text))
	var total money.Micro
	unpriced := []string{}
	nums := splitNumbers(in.To)
	for _, n := range nums {
		p, _, found := messaging.Price(r.Context(), a.DB, messaging.Normalize(n))
		if !found {
			unpriced = append(unpriced, n)
			continue
		}
		total += p * money.Micro(parts)
	}
	ok(w, map[string]any{"encoding": enc, "parts": parts, "units": units, "recipients": len(nums), "total": total.String(), "unpriced": unpriced})
}

func (a *API) portalSMSSend(w http.ResponseWriter, r *http.Request) {
	if !a.moduleOn(w, r, "sms_enabled", "SMS") {
		return
	}
	var in smsIn
	if !readJSON(w, r, &in) {
		return
	}
	cid := portalCustomer(r)
	from := strings.TrimSpace(in.From)
	if from != "" && reDigits.MatchString(strings.TrimPrefix(from, "+")) {
		allowed := false
		for _, n := range messaging.CustomerNumbers(r.Context(), a.DB, cid) {
			if messaging.Normalize(n) == messaging.Normalize(from) {
				allowed = true
			}
		}
		if !allowed {
			fail(w, http.StatusBadRequest, "You can send only from one of your own numbers.")
			return
		}
	}
	nums := splitNumbers(in.To)
	if len(nums) == 0 {
		fail(w, http.StatusBadRequest, "Enter at least one phone number.")
		return
	}
	if len(nums) > 100 {
		fail(w, http.StatusBadRequest, "Send to 100 numbers at most at a time.")
		return
	}
	queued := 0
	var total money.Micro
	problems := []map[string]string{}
	for _, n := range nums {
		q, err := messaging.Queue(r.Context(), a.DB, messaging.Outgoing{CustomerID: cid, Sender: from, To: n, Text: in.Text, By: "portal"})
		if err != nil {
			var ue messaging.UserError
			if !errors.As(err, &ue) {
				serverError(w, err)
				return
			}
			if len(nums) == 1 {
				a.msgError(w, err)
				return
			}
			problems = append(problems, map[string]string{"number": n, "reason": string(ue)})
			if messaging.NoMoney(err) {
				break
			}
			continue
		}
		queued++
		total += q.Price
	}
	ok(w, map[string]any{"queued": queued, "total": total.String(), "problems": problems})
}

func (a *API) portalSMSMessages(w http.ResponseWriter, r *http.Request) {
	qv := r.URL.Query()
	cid := portalCustomer(r)
	where, args := " WHERE customer_id=?", []any{cid}
	// direction (default out; "all" = both), status and job take comma lists (ANY of the values)
	mf := newMF(qv)
	switch dirs := mf.list("direction", mfEnum("in", "out", "all")); {
	case len(dirs) == 0:
		where += " AND direction='out'"
	case len(dirs) == 1 && dirs[0] != "all":
		where += " AND direction=?"
		args = append(args, dirs[0])
	}
	if qv.Get("unread") == "1" {
		where += " AND direction='in' AND read_at IS NULL"
	}
	mf.in("status", "status", mfEnum(smsStatuses...)).in("job_id", "job_id", mfID)
	if mf.refuse(w) {
		return
	}
	where, args = where+mf.sql, append(args, mf.args...)
	if q := strings.TrimSpace(qv.Get("q")); q != "" {
		num := messaging.Normalize(q)
		if num == "" {
			num = q
		}
		where += " AND (recipient LIKE ? OR sender LIKE ? OR body LIKE ?)"
		args = append(args, "%"+num+"%", "%"+num+"%", "%"+q+"%")
	}
	limit, offset := clampInt(qv.Get("limit"), 50, 1, 500), clampInt(qv.Get("offset"), 0, 0, 1<<30)
	var total int64
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM sms_messages`+where, args...).Scan(&total)
	rows, err := queryRows(r.Context(), a.DB, `SELECT id, direction, sender, recipient, body, parts, status, price, refunded, refund_reason, error, job_id, read_at, created_at
		FROM sms_messages`+where+` ORDER BY id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, m := range rows {
		if m["status"] == "sending" {
			m["status"] = "queued"
		}
		// a provider's own error text never reaches the customer
		if m["status"] == "failed" {
			m["error"] = "Could not be delivered."
			if m["refunded"] == int64(1) {
				m["error"] = "Could not be sent. The money was returned."
			}
		} else {
			m["error"] = ""
		}
	}
	ok(w, map[string]any{"rows": rows, "total": total})
}

func (a *API) portalSMSPrices(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	rows, err := queryRows(r.Context(), a.DB, `SELECT prefix, country, price FROM sms_prices WHERE ?='' OR country LIKE ? OR prefix LIKE ?
		ORDER BY country, prefix LIMIT 500`, q, "%"+q+"%", strings.TrimPrefix(q, "+")+"%")
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, rows)
}

func (a *API) portalESIMPackages(w http.ResponseWriter, r *http.Request) {
	set, _ := store.Settings(r.Context(), a.DB)
	rows, err := queryRows(r.Context(), a.DB, `SELECT p.id, p.name, p.region, p.data_mb, p.days, p.price, p.description, p.countries,
		IF(v.kind='manual', (SELECT COUNT(*) FROM esim_stock s WHERE s.package_id=p.id AND s.status='available'), -1) AS available
		FROM esim_packages p JOIN esim_providers v ON v.id=p.provider_id WHERE p.status='active' AND v.status='active' ORDER BY p.region, p.price`)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, m := range rows {
		m["in_stock"] = m["available"].(int64) != 0
		delete(m, "available")
	}
	ok(w, map[string]any{"enabled": set["esim_enabled"] == "1", "packages": rows})
}

func (a *API) portalESIMBuy(w http.ResponseWriter, r *http.Request) {
	if !a.moduleOn(w, r, "esim_enabled", "eSIM") {
		return
	}
	var in struct {
		PackageID int64 `json:"package_id"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	oid, err := messaging.Buy(r.Context(), a.DB, portalCustomer(r), in.PackageID, "portal")
	if err != nil {
		a.msgError(w, err)
		return
	}
	var st, why string
	a.DB.QueryRowContext(r.Context(), `SELECT status, error FROM esim_orders WHERE id=?`, oid).Scan(&st, &why)
	ok(w, map[string]any{"id": oid, "status": st, "error": why})
}

func (a *API) portalESIMOrders(w http.ResponseWriter, r *http.Request) {
	rows, err := queryRows(r.Context(), a.DB, `SELECT o.id, p.name AS package, p.region, p.data_mb, p.days, o.price, o.status, o.iccid, o.lpa,
		o.created_at, o.ready_at FROM esim_orders o JOIN esim_packages p ON p.id=o.package_id WHERE o.customer_id=? ORDER BY o.id DESC LIMIT 200`, portalCustomer(r))
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, rows)
}

func (a *API) portalESIMQR(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var lpa string
	a.DB.QueryRowContext(r.Context(), `SELECT lpa FROM esim_orders WHERE id=? AND customer_id=? AND status='ready'`, id, portalCustomer(r)).Scan(&lpa)
	a.writeQR(w, lpa)
}

// msgSwitches reads or sets the few SMS and eSIM settings, so staff with the messaging
// screen need not have the Settings screen too.
func (a *API) msgSwitches(w http.ResponseWriter, r *http.Request) {
	keys := []string{"sms_enabled", "esim_enabled", "sms_default_sender", "sms_daily_limit", "sms_max_parts", "sms_stop_words"}
	if r.Method == http.MethodPut {
		var in map[string]string
		if !readJSON(w, r, &in) {
			return
		}
		for _, k := range keys {
			v, ok := in[k]
			if !ok {
				continue
			}
			v = strings.TrimSpace(v)
			switch k {
			case "sms_enabled", "esim_enabled":
				if v != "0" && v != "1" {
					fail(w, http.StatusBadRequest, "Use 1 for on and 0 for off.")
					return
				}
			case "sms_daily_limit":
				if n, err := strconv.Atoi(v); v != "" && (err != nil || n < 0 || n > 1000000) {
					fail(w, http.StatusBadRequest, "Daily limit must be a whole number (0 = no limit).")
					return
				}
			case "sms_max_parts":
				if n, err := strconv.Atoi(v); v != "" && (err != nil || n < 1 || n > 10) {
					fail(w, http.StatusBadRequest, "Parts per text must be 1 to 10.")
					return
				}
			case "sms_stop_words":
				if len(v) > 200 {
					fail(w, http.StatusBadRequest, "Stop words are 200 characters at most.")
					return
				}
			}
			if k == "sms_default_sender" && len(v) > 16 {
				fail(w, http.StatusBadRequest, "The default sender is 16 characters at most.")
				return
			}
			if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO settings (k, v) VALUES (?, ?) ON DUPLICATE KEY UPDATE v=VALUES(v)`, k, v); err != nil {
				serverError(w, err)
				return
			}
			a.audit(r, currentUser(r), "setting", k, v)
		}
	}
	set, _ := store.Settings(r.Context(), a.DB)
	out := map[string]string{}
	for _, k := range keys {
		out[k] = set[k]
	}
	ok(w, out)
}

// smsRefund returns what one sent message cost to its customer (staff decision, audited).
func (a *API) smsRefund(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var cid sql.NullInt64
	if a.DB.QueryRowContext(r.Context(), `SELECT customer_id FROM sms_messages WHERE id=?`, id).Scan(&cid) != nil {
		fail(w, http.StatusNotFound, "Message not found.")
		return
	}
	if cid.Valid && !a.ownsCustomer(r, cid.Int64) {
		fail(w, http.StatusForbidden, errNotOwn.Error())
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength > 0 && !readJSON(w, r, &in) {
		return
	}
	u := currentUser(r)
	if _, err := messaging.RefundSMS(r.Context(), a.DB, id, "staff "+u.Username, in.Reason); err != nil {
		a.msgError(w, err)
		return
	}
	a.audit(r, u, "sms refund", "message "+strconv.FormatInt(id, 10), in.Reason)
	ok(w, map[string]any{"ok": true, "message": "Refunded to the customer's balance."})
}
