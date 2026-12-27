package api

// eSIM and SMS for the Any Call app on this Switch (see mobile_app.go). Both follow
// this server's own module switches (esim_enabled, sms_enabled): when one is off the
// app is told {available:false, message} and hides the section. Purchases and texts
// go through the portal's own handlers, so prices and refusals are the portal's.

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/currency"
	"anycall-switch/internal/messaging"
	"anycall-switch/internal/store"
)

// ---------------------------------------------------------------- eSIM

func mbCountries(s string) []string {
	out := []string{}
	for _, c := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '|' }) {
		if c = strings.ToUpper(strings.TrimSpace(c)); c != "" {
			out = append(out, c)
		}
	}
	return out
}

// mbCoverage: one country, a named region, or global.
func mbCoverage(region string, countries []string) string {
	switch {
	case strings.EqualFold(strings.TrimSpace(region), "global") || strings.EqualFold(strings.TrimSpace(region), "world"):
		return "global"
	case len(countries) == 1:
		return "country"
	case region != "" || len(countries) > 1:
		return "region"
	}
	return "global"
}

func (a *API) mbEsimCatalog(ctx context.Context, cur string) []map[string]any {
	rows, _ := dlRows(ctx, a.DB, `SELECT p.id, p.name, p.region, p.countries, p.data_mb, p.days, p.price,
		IF(v.kind='manual', (SELECT COUNT(*) FROM esim_stock s WHERE s.package_id=p.id AND s.status='available'), -1) AS stock
		FROM esim_packages p JOIN esim_providers v ON v.id=p.provider_id WHERE p.status='active' AND v.status='active' ORDER BY p.price`)
	out := []map[string]any{}
	for _, p := range rows {
		if mbI(p["stock"]) == 0 {
			continue // nothing to hand out
		}
		cc := mbCountries(asStr(p["countries"]))
		region := strings.TrimSpace(asStr(p["region"]))
		var reg any
		if region != "" {
			reg = region
		}
		out = append(out, map[string]any{"id": mbI(p["id"]), "name": asStr(p["name"]), "coverage": mbCoverage(region, cc), "countries": cc, "region": reg,
			"dataMb": mbI(p["data_mb"]), "days": mbI(p["days"]), "price": mbMoney(p["price"]), "currency": cur,
			"voiceMinutes": nil, "smsCount": nil, "hasNumber": false, "dailyGb": nil, "noRefund": false, "needsStartDate": false,
			"networks": []string{}, "speed": nil})
	}
	return out
}

func (a *API) mbEsimMine(o map[string]any, cur string) map[string]any {
	status := asStr(o["status"])
	var code any
	if status == "ready" {
		status = "active"
		if l := asStr(o["lpa"]); l != "" {
			code = l // shown as our own QR, never the supplier's QR address
		}
	}
	var note any
	if status == "failed" {
		note = "This eSIM could not be issued."
	}
	region := strings.TrimSpace(asStr(o["region"]))
	var reg any
	if region != "" {
		reg = region
	}
	return map[string]any{"id": mbI(o["id"]), "name": asStr(o["name"]), "status": status, "dataMb": mbI(o["data_mb"]), "usedMb": nil, "leftMb": nil,
		"days": mbI(o["days"]), "expiresAt": nil, "boughtAt": mbTime(o["created_at"]), "price": mbMoney(o["price"]), "currency": cur,
		"installCode": code, "phoneNumber": nil, "startsOn": nil, "countries": mbCountries(asStr(o["countries"])), "region": reg, "note": note}
}

func (a *API) mbEsimOrders(ctx context.Context, cust int64, id int64) []map[string]any {
	q := `SELECT o.id, p.name, p.region, p.countries, p.data_mb, p.days, o.price, o.status, o.lpa, o.created_at
		FROM esim_orders o JOIN esim_packages p ON p.id=o.package_id WHERE o.customer_id=?`
	args := []any{cust}
	if id > 0 {
		q, args = q+" AND o.id=?", append(args, id)
	}
	rows, _ := dlRows(ctx, a.DB, q+" ORDER BY o.id DESC LIMIT 200", args...)
	return rows
}

func (a *API) mbEsim(w http.ResponseWriter, r *http.Request, au mbAuth) {
	ctx := r.Context()
	set, _ := store.Settings(ctx, a.DB)
	if set["esim_enabled"] != "1" {
		mbJSON(w, http.StatusOK, map[string]any{"available": false, "message": "eSIM is not offered on this server."})
		return
	}
	acc, _ := a.portalAccount(ctx, au.Cust)
	cur := acc.Currency
	if cur == "" {
		cur = currency.Code()
	}
	if r.Method == "POST" {
		d := mbBody(r)
		switch mbStr(d, "action") {
		case "buy":
			key := mbIdemKey(d, "esim")
			if a.mbReplay(w, r, au.Cust, key) {
				return
			}
			st, v, _ := a.mbCall(r, "POST", "/api/portal/esim/buy", map[string]any{"package_id": mbInt(d, "packageId")}, nil, a.portalESIMBuy)
			if st != http.StatusOK {
				code := http.StatusUnprocessableEntity
				if st == http.StatusNotFound {
					code = http.StatusNotFound
				}
				mbFail(w, code, mbErrText(v, "That plan could not be bought."), "BUY_REFUSED")
				return
			}
			rows := a.mbEsimOrders(ctx, au.Cust, mbInt(mbObj(v), "id"))
			if len(rows) == 0 {
				mbServerError(w, nil)
				return
			}
			out := map[string]any{"available": true, "esim": a.mbEsimMine(rows[0], cur)}
			a.mbRemember(r, au.Cust, key, http.StatusOK, out)
			mbJSON(w, http.StatusOK, out)
		case "topup":
			mbFail(w, http.StatusUnprocessableEntity, "Top-ups for an eSIM are not offered on this server.", "TOPUP_REFUSED")
		default:
			mbFail(w, http.StatusUnprocessableEntity, "Unknown action.", "BAD_ACTION")
		}
		return
	}
	q := r.URL.Query()
	switch q.Get("view") {
	case "", "countries":
		type place struct {
			from      string
			plans     int
			countries int
		}
		countries, regions := map[string]*place{}, map[string]*place{}
		var global *place
		cheaper := func(p *place, price string) {
			if p.from == "" || moneyOf(price) < moneyOf(p.from) {
				p.from = price
			}
			p.plans++
		}
		for _, p := range a.mbEsimCatalog(ctx, cur) {
			price := p["price"].(string)
			switch p["coverage"] {
			case "global":
				if global == nil {
					global = &place{}
				}
				cheaper(global, price)
			case "region":
				n := fmt.Sprint(p["region"])
				if p["region"] == nil {
					n = "Region"
				}
				if regions[n] == nil {
					regions[n] = &place{}
				}
				cheaper(regions[n], price)
				regions[n].countries = len(p["countries"].([]string))
			default:
				for _, c := range p["countries"].([]string) {
					if countries[c] == nil {
						countries[c] = &place{}
					}
					cheaper(countries[c], price)
				}
			}
		}
		list := func(m map[string]*place, region bool) []map[string]any {
			keys := make([]string, 0, len(m))
			for k := range m {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			out := []map[string]any{}
			for _, k := range keys {
				e := map[string]any{"code": k, "name": "", "from": m[k].from, "plans": m[k].plans, "countries": 0}
				if region {
					e["code"], e["name"], e["countries"] = "", k, m[k].countries
				}
				out = append(out, e)
			}
			return out
		}
		var g any
		if global != nil {
			g = map[string]any{"from": global.from, "plans": global.plans}
		}
		mbJSON(w, http.StatusOK, map[string]any{"available": true, "currency": cur, "countries": list(countries, false), "regions": list(regions, true), "global": g})
	case "plans":
		cc := strings.ToUpper(strings.TrimSpace(q.Get("country")))
		region := strings.TrimSpace(q.Get("region"))
		global := q.Get("global") != "" && q.Get("global") != "0"
		if cc == "" && region == "" && !global {
			mbFail(w, http.StatusUnprocessableEntity, "Choose a country or region.", "PLACE_MISSING")
			return
		}
		out := []map[string]any{}
		for _, p := range a.mbEsimCatalog(ctx, cur) {
			hit := false
			switch {
			case global:
				hit = p["coverage"] == "global"
			case region != "":
				hit = p["coverage"] == "region" && p["region"] == region
			default:
				hit = p["coverage"] == "country" && sysHas(p["countries"].([]string), cc)
			}
			if hit {
				out = append(out, p)
			}
		}
		mbJSON(w, http.StatusOK, map[string]any{"available": true, "plans": out})
	case "mine":
		out := []map[string]any{}
		for _, o := range a.mbEsimOrders(ctx, au.Cust, 0) {
			out = append(out, a.mbEsimMine(o, cur))
		}
		mbJSON(w, http.StatusOK, map[string]any{"available": true, "esims": out})
	case "esim", "topups":
		id, _ := strconv.ParseInt(q.Get("id"), 10, 64)
		rows := []map[string]any{}
		if id > 0 {
			rows = a.mbEsimOrders(ctx, au.Cust, id)
		}
		if len(rows) == 0 {
			mbFail(w, http.StatusNotFound, "That eSIM was not found.", "ESIM_NOT_FOUND")
			return
		}
		if q.Get("view") == "topups" {
			mbJSON(w, http.StatusOK, map[string]any{"available": true, "options": []any{}, "bought": []any{}})
			return
		}
		mbJSON(w, http.StatusOK, map[string]any{"available": true, "esim": a.mbEsimMine(rows[0], cur)})
	default:
		mbFail(w, http.StatusUnprocessableEntity, "Unknown view.", "BAD_VIEW")
	}
}

// ---------------------------------------------------------------- SMS

func mbSMSMsg(m map[string]any) map[string]any {
	st := asStr(m["status"])
	if st == "sending" {
		st = "queued"
	}
	var errText any
	if st == "failed" {
		// a provider's own error text never reaches the customer
		errText = "Could not be delivered."
		if mbI(m["refunded"]) == 1 {
			errText = "Could not be sent. The money was returned."
		}
	}
	var text any
	if b, isS := m["body"].(string); isS {
		text = b
	}
	return map[string]any{"id": mbI(m["id"]), "direction": asStr(m["direction"]), "from": asStr(m["sender"]), "to": asStr(m["recipient"]), "text": text,
		"status": st, "price": mbMoneyOrNil(m["price"]), "error": errText, "at": mbTime(m["created_at"])}
}

func (a *API) mbSMS(w http.ResponseWriter, r *http.Request, au mbAuth) {
	ctx := r.Context()
	set, _ := store.Settings(ctx, a.DB)
	if set["sms_enabled"] != "1" {
		if r.Method == "GET" {
			mbJSON(w, http.StatusOK, map[string]any{"available": false, "message": "Texting is not offered on this server."})
			return
		}
		mbFail(w, http.StatusForbidden, "Texting is not offered on this server.", "BLOCKED")
		return
	}
	if r.Method == "POST" {
		d := mbBody(r)
		if mbStr(d, "action") != "send" {
			mbFail(w, http.StatusUnprocessableEntity, "Unknown action.", "BAD_ACTION")
			return
		}
		key := mbIdemKey(d, "sms")
		if a.mbReplay(w, r, au.Cust, key) {
			return
		}
		to := strings.TrimSpace(mbStr(d, "to"))
		if strings.ContainsAny(to, ",;\n") {
			mbFail(w, http.StatusUnprocessableEntity, "Send to one number at a time.", "REFUSED")
			return
		}
		var before int64
		a.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(id),0) FROM sms_messages WHERE customer_id=?`, au.Cust).Scan(&before)
		st, v, _ := a.mbCall(r, "POST", "/api/portal/sms/send", map[string]any{"to": to, "from": mbStr(d, "from"), "text": mbStr(d, "text")}, nil, a.portalSMSSend)
		if st != http.StatusOK {
			mbFail(w, http.StatusUnprocessableEntity, "The text could not be sent: "+mbErrText(v, "refused")+" You were not charged.", "REFUSED")
			return
		}
		if res := mbObj(v); mbInt(res, "queued") == 0 {
			why := "refused"
			if p := mbArr(res["problems"]); len(p) > 0 {
				why = mbStr(p[0], "reason")
			}
			mbFail(w, http.StatusUnprocessableEntity, "The text could not be sent: "+why+" You were not charged.", "REFUSED")
			return
		}
		rows, _ := dlRows(ctx, a.DB, `SELECT id, direction, sender, recipient, body, status, price, refunded, created_at FROM sms_messages
			WHERE customer_id=? AND id>? ORDER BY id DESC LIMIT 1`, au.Cust, before)
		out := map[string]any{"message": "Text sent."}
		if len(rows) > 0 {
			out["sms"] = mbSMSMsg(rows[0])
		}
		a.mbRemember(r, au.Cust, key, http.StatusOK, out)
		mbJSON(w, http.StatusOK, out)
		return
	}
	q := r.URL.Query()
	switch q.Get("view") {
	case "", "summary":
		lim := messaging.LoadLimits(ctx, a.DB)
		from, numbers := []map[string]any{}, []map[string]any{}
		nums, _ := dlRows(ctx, a.DB, `SELECT number, number_type, country, sms_enabled FROM dids WHERE customer_id=? AND status='active' ORDER BY number`, au.Cust)
		for _, n := range nums {
			on := mbI(n["sms_enabled"]) == 1
			var why any
			if !on {
				why = "Texting is off for this number"
			}
			numbers = append(numbers, map[string]any{"number": mbPlus(asStr(n["number"])), "type": strings.ToUpper(asStr(n["number_type"])),
				"country": asStr(n["country"]), "canSend": on, "smsOn": on, "why": why})
			if on {
				from = append(from, map[string]any{"value": asStr(n["number"]), "label": mbPlus(asStr(n["number"])), "kind": "number"})
			}
		}
		names, _ := dlRows(ctx, a.DB, `SELECT sender FROM sms_senders WHERE customer_id=? AND status='approved' ORDER BY sender`, au.Cust)
		for _, s := range names {
			from = append(from, map[string]any{"value": asStr(s["sender"]), "label": asStr(s["sender"]), "kind": "name"})
		}
		mbJSON(w, http.StatusOK, map[string]any{"available": true,
			"unread":    countRows(ctx, a.DB, `SELECT COUNT(*) FROM sms_messages WHERE customer_id=? AND direction='in' AND read_at IS NULL`, au.Cust),
			"sentToday": messaging.SentToday(ctx, a.DB, au.Cust), "dailyLimit": lim.DailyLimit, "maxSegments": lim.MaxParts,
			"from": from, "numbers": numbers})
	case "threads":
		rows, _ := dlRows(ctx, a.DB, `SELECT id, direction, sender, recipient, body, read_at, created_at FROM sms_messages WHERE customer_id=? ORDER BY id DESC LIMIT 2000`, au.Cust)
		type thread struct {
			mine, other, last, dir string
			at                     any
			count, unread          int
		}
		seen := map[string]*thread{}
		order := []string{}
		for _, m := range rows {
			mine, other := asStr(m["sender"]), asStr(m["recipient"])
			if asStr(m["direction"]) == "in" {
				mine, other = other, mine
			}
			k := mine + "|" + other
			t := seen[k]
			if t == nil {
				t = &thread{mine: mine, other: other, last: asStr(m["body"]), dir: asStr(m["direction"]), at: mbTime(m["created_at"])}
				seen[k] = t
				order = append(order, k)
			}
			t.count++
			if asStr(m["direction"]) == "in" && m["read_at"] == nil {
				t.unread++
			}
		}
		out := []map[string]any{}
		for _, k := range order {
			t := seen[k]
			out = append(out, map[string]any{"mine": t.mine, "other": t.other, "name": nil, "unread": t.unread, "count": t.count,
				"last": t.last, "lastDirection": t.dir, "at": t.at})
		}
		mbJSON(w, http.StatusOK, map[string]any{"threads": out})
	case "thread":
		mine, other := strings.TrimSpace(q.Get("mine")), strings.TrimSpace(q.Get("other"))
		rows, _ := dlRows(ctx, a.DB, `SELECT id, direction, sender, recipient, body, status, price, refunded, created_at FROM sms_messages
			WHERE customer_id=? AND ((direction='out' AND sender=? AND recipient=?) OR (direction='in' AND recipient=? AND sender=?)) ORDER BY id LIMIT 500`,
			au.Cust, mine, other, mine, other)
		out := []map[string]any{}
		for _, m := range rows {
			out = append(out, mbSMSMsg(m))
		}
		a.DB.ExecContext(ctx, `UPDATE sms_messages SET read_at=? WHERE customer_id=? AND direction='in' AND read_at IS NULL AND recipient=? AND sender=?`,
			time.Now().UTC(), au.Cust, mine, other)
		opted := countRows(ctx, a.DB, `SELECT COUNT(*) FROM sms_optouts WHERE number=?`, messaging.Normalize(other)) > 0
		mbJSON(w, http.StatusOK, map[string]any{"messages": out, "optedOut": opted})
	default:
		mbFail(w, http.StatusUnprocessableEntity, "Unknown view.", "BAD_VIEW")
	}
}
