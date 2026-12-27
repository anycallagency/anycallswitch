package api

// The AI section of the Any Call app on this Switch (see mobile_app.go).
//
// ai.php is the app's read-only AI summary. ai-portal.php is the app's bridge onto
// "portal customer endpoints" by name (?ep=customer-ai-agents ...). On a Switch each
// name is mapped onto this server's own portal handlers (AI agents, AI calls, AI
// plans, contact lists, campaigns, caller ID), and the reply is reshaped into the
// {success, data} form the app reads. A name this server has no equivalent for
// answers 404 {"error", "code":"NOT_AVAILABLE", "success":false, "message"}.
// Transcripts are read from this server's database; no AI provider is called for
// them, and no provider name, cost or remote address is returned.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/clock"
	"anycall-switch/internal/currency"
	"anycall-switch/internal/store"
)

func mbAIDir(d string) string {
	if d == "in" || d == "inbound" {
		return "inbound"
	}
	return "outbound"
}

// mbAIOn: customers may use AI on this server (AI Setup switch) and it has a plan to offer.
func (a *API) mbAIOn(r *http.Request) bool {
	if !a.dlGate(r.Context(), "ai") {
		return false
	}
	return dlCount(r.Context(), a.DB, `SELECT COUNT(*) FROM ai_plans WHERE status='enabled'`) > 0
}

func mbAIPlanRow(p map[string]any, cur string) map[string]any {
	id := mbI(p["plan_id"])
	if id == 0 {
		id = mbI(p["id"])
	}
	name := asStr(p["plan"])
	if name == "" {
		name = asStr(p["name"])
	}
	return map[string]any{"id": id, "name": name, "monthlyFee": mbMoney(p["monthly_fee"]), "perMinute": mbMoney(p["per_min_rate"]),
		"includedMinutes": mbI(p["included_minutes"]), "maxConcurrent": mbI(p["max_concurrent"]), "currency": cur}
}

func (a *API) mbCurrency(r *http.Request, cust int64) string {
	cur := ""
	a.DB.QueryRowContext(r.Context(), `SELECT currency FROM customers WHERE id=?`, cust).Scan(&cur)
	if cur == "" {
		cur = currency.Code()
	}
	return cur
}

const mbAICallCols = `c.id, c.direction, c.caller, c.called, c.status, c.started_at, c.duration, c.billed,
	(c.transcript IS NOT NULL AND c.transcript<>'') AS has_transcript, COALESCE(g.name,'') AS agent, cp.name AS campaign`

const mbAICallJoins = ` FROM ai_calls c LEFT JOIN ai_agents g ON g.id=c.agent_id LEFT JOIN campaigns cp ON cp.id=c.campaign_id AND cp.customer_id=c.customer_id`

// mbTurns reads a stored transcript ([{role, message, time_in_call_secs}]).
func mbTurns(raw string) []map[string]any {
	var turns []struct {
		Role    string `json:"role"`
		Message string `json:"message"`
		Secs    int    `json:"time_in_call_secs"`
	}
	json.Unmarshal([]byte(raw), &turns)
	out := []map[string]any{}
	for i, t := range turns {
		out = append(out, map[string]any{"seq": i + 1, "role": t.Role, "text": t.Message, "ts": nil})
	}
	return out
}

func (a *API) mbAI(w http.ResponseWriter, r *http.Request, au mbAuth) {
	ctx := r.Context()
	view := r.URL.Query().Get("view")
	on := a.mbAIOn(r)
	cur := a.mbCurrency(r, au.Cust)
	switch view {
	case "", "summary":
		if !on {
			mbJSON(w, http.StatusOK, map[string]any{"current": nil, "plans": []any{}, "note": "AI is not offered on this server."})
			return
		}
		var current any
		if c := a.currentAISub(r, au.Cust); c != nil {
			row := mbAIPlanRow(c, cur)
			row["status"], row["usedSeconds"] = asStr(c["status"]), mbI(c["minutes_used"])*60
			row["periodStart"], row["nextBill"], row["activeCalls"] = mbTime(c["period_start"]), mbTime(c["next_bill_at"]), mbI(c["active_calls"])
			current = row
		}
		plans := []map[string]any{}
		rows, _ := dlRows(ctx, a.DB, `SELECT id, name, monthly_fee, per_min_rate, included_minutes, max_concurrent FROM ai_plans
			WHERE status='enabled' AND self_service=1 ORDER BY monthly_fee, name`)
		for _, p := range rows {
			plans = append(plans, mbAIPlanRow(p, cur))
		}
		mbJSON(w, http.StatusOK, map[string]any{"current": current, "plans": plans, "note": "To change your AI plan or set up agents, use the website."})
	case "agents":
		out := []map[string]any{}
		if on {
			rows, _ := dlRows(ctx, a.DB, `SELECT id, name, status, voice_name, language, first_message, prompt, transfer_number, max_seconds
				FROM ai_agents WHERE customer_id=? ORDER BY id DESC`, au.Cust)
			for _, g := range rows {
				voice := asStr(g["voice_name"])
				if voice == "" {
					voice = "Default voice"
				}
				out = append(out, map[string]any{"id": mbI(g["id"]), "name": asStr(g["name"]), "enabled": asStr(g["status"]) == "enabled", "engine": "Standard",
					"voice": voice, "language": asStr(g["language"]), "greeting": asStr(g["first_message"]), "instructions": asStr(g["prompt"]),
					"transferTo": asStr(g["transfer_number"]), "maxMinutes": (mbI(g["max_seconds"]) + 59) / 60, "numbers": []string{}})
			}
		}
		mbJSON(w, http.StatusOK, map[string]any{"agents": out})
	case "calls", "call":
		row := func(c map[string]any) map[string]any {
			in := asStr(c["direction"]) == "in"
			num, ours := asStr(c["called"]), asStr(c["caller"])
			if in {
				num, ours = ours, num
			}
			var camp any
			if s, isS := c["campaign"].(string); isS {
				camp = s
			}
			return map[string]any{"id": mbI(c["id"]), "direction": mbAIDir(asStr(c["direction"])), "number": num, "ourNumber": ours, "agent": asStr(c["agent"]),
				"campaign": camp, "status": asStr(c["status"]), "startedAt": mbTime(c["started_at"]), "seconds": mbI(c["duration"]),
				"charge": mbMoneyOrNil(c["billed"]), "hasTranscript": mbI(c["has_transcript"]) == 1}
		}
		if view == "call" {
			id, _ := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
			rows, _ := dlRows(ctx, a.DB, `SELECT `+mbAICallCols+`, c.transcript`+mbAICallJoins+` WHERE c.id=? AND c.customer_id=?`, id, au.Cust)
			if len(rows) == 0 {
				mbFail(w, http.StatusNotFound, "That call was not found.", "NOT_FOUND")
				return
			}
			lines := []map[string]any{}
			for _, t := range mbTurns(asStr(rows[0]["transcript"])) {
				lines = append(lines, map[string]any{"role": t["role"], "text": t["text"]})
			}
			mbJSON(w, http.StatusOK, map[string]any{"call": row(rows[0]), "transcript": lines})
			return
		}
		n := clampInt(r.URL.Query().Get("page_size"), 100, 1, 200)
		rows, _ := dlRows(ctx, a.DB, `SELECT `+mbAICallCols+mbAICallJoins+` WHERE c.customer_id=? ORDER BY c.started_at DESC, c.id DESC LIMIT ?`, au.Cust, n)
		out := []map[string]any{}
		for _, c := range rows {
			out = append(out, row(c))
		}
		mbJSON(w, http.StatusOK, map[string]any{"calls": out})
	default:
		mbFail(w, http.StatusUnprocessableEntity, "Unknown view.", "BAD_VIEW")
	}
}

// ---------------------------------------------------------------- ai-portal.php

// mbPortalOK / mbPortalFail are the portal reply shapes the app reads through the bridge.
func mbPortalOK(w http.ResponseWriter, data any, msg string) {
	body := map[string]any{"success": true}
	if data != nil {
		body["data"] = data
	}
	if msg != "" {
		body["message"] = msg
	}
	mbJSON(w, http.StatusOK, body)
}

func mbPortalFail(w http.ResponseWriter, status int, msg, code string) {
	if status == http.StatusBadRequest {
		status = http.StatusUnprocessableEntity
	}
	body := map[string]any{"success": false, "message": msg, "error": msg}
	if code != "" {
		body["code"] = code
	}
	mbJSON(w, status, body)
}

// mbAIPortalNames are the endpoint names the app uses; the ones mapped here are listed in mbAIPortal.
var mbAIPortalNames = map[string]string{
	"customer-ai-agents": "ai", "customer-ai-plans": "ai", "customer-ai-subscription": "ai", "customer-ai-cdr": "ai",
	"customer-ai-recording": "ai", "customer-ai-live": "ai", "customer-campaigns": "campaigns", "customer-contact-lists": "campaigns",
	"customer-ivr-audio": "", "customer-sip-callerid": "", "customer-ai-agent-save": "ai", "customer-ai-agent-delete": "ai",
	"customer-ai-subscribe": "ai", "customer-contact-list-save": "campaigns", "customer-campaign-save": "campaigns", "customer-campaign-control": "campaigns",
}

func (a *API) mbAIPortal(w http.ResponseWriter, r *http.Request, au mbAuth) {
	ep := r.URL.Query().Get("ep")
	gate, known := mbAIPortalNames[ep]
	if !known {
		mbFail(w, http.StatusNotFound, "Unknown AI endpoint.", "NOT_FOUND")
		return
	}
	notHere := func(what string) {
		mbPortalFail(w, http.StatusNotFound, what+" is not offered on this server.", "NOT_AVAILABLE")
	}
	if gate != "" && (!a.mbAIOn(r) || !a.dlGate(r.Context(), gate)) {
		notHere("AI")
		return
	}
	var d map[string]any
	if r.Method == "POST" && !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		d = mbBody(r)
	}
	q := r.URL.Query()
	idQ, _ := strconv.ParseInt(q.Get("id"), 10, 64)
	pv := func(id int64) map[string]string { return map[string]string{"id": strconv.FormatInt(id, 10)} }
	relay := func(st int, v any, okMsg string) {
		if st != http.StatusOK && st != http.StatusCreated {
			mbPortalFail(w, st, mbErrText(v, "That did not work."), "")
			return
		}
		m := mbObj(v)
		data := map[string]any{}
		if id := mbInt(m, "id"); id > 0 {
			data["id"] = id
		}
		mbPortalOK(w, data, okMsg)
	}
	ctx := r.Context()
	cur := a.mbCurrency(r, au.Cust)

	switch ep {
	case "customer-ivr-audio":
		notHere("Custom audio")
	case "customer-ai-live":
		// AI calls in progress, from this server's AI call log (no live transcript is kept here)
		where, args := ` WHERE c.customer_id=? AND c.status IN ('initiated','in-progress','processing') AND c.started_at > NOW() - INTERVAL 3 HOUR`, []any{au.Cust}
		if idQ > 0 {
			where, args = ` WHERE c.customer_id=? AND c.id=?`, []any{au.Cust, idQ}
		}
		rows, _ := dlRows(ctx, a.DB, `SELECT `+mbAICallCols+mbAICallJoins+where+` ORDER BY c.id DESC LIMIT 100`, args...)
		live := func(c map[string]any) map[string]any {
			secs := mbI(c["duration"])
			if t, isT := c["started_at"].(time.Time); isT && secs == 0 {
				secs = int64(time.Since(t).Seconds())
			}
			st := asStr(c["status"])
			return map[string]any{"id": mbI(c["id"]), "did": asStr(c["called"]), "caller": asStr(c["caller"]), "status": st, "direction": mbAIDir(asStr(c["direction"])),
				"started_at": mbTime(c["started_at"]), "seconds": secs, "agent": asStr(c["agent"]), "live": st != "done" && st != "failed",
				"turns": 0, "last": nil, "end_reason": nil}
		}
		if idQ > 0 {
			if len(rows) == 0 {
				mbPortalFail(w, http.StatusNotFound, "That call was not found.", "NOT_FOUND")
				return
			}
			mbPortalOK(w, map[string]any{"call": live(rows[0]), "turns": []any{}}, "")
			return
		}
		out := []map[string]any{}
		for _, c := range rows {
			out = append(out, live(c))
		}
		mbPortalOK(w, map[string]any{"calls": out}, "")
	case "customer-sip-callerid":
		if r.Method == "POST" {
			st, v := a.mbSetCallerID(r, au, strings.TrimSpace(mbStr(d, "sip_username")), strings.TrimSpace(mbStr(d, "callerid_number")))
			if st != http.StatusOK {
				mbPortalFail(w, st, mbErrText(v, "The caller ID was not saved."), "")
				return
			}
			mbPortalOK(w, map[string]any{"sip_username": mbStr(d, "sip_username"), "callerid_number": mbStr(mbObj(v), "callerid")}, "Caller ID saved.")
			return
		}
		var cid string
		if a.DB.QueryRowContext(ctx, `SELECT callerid FROM sip_accounts WHERE customer_id=? AND username=?`, au.Cust, q.Get("username")).Scan(&cid) != nil {
			mbPortalFail(w, http.StatusNotFound, "That SIP account is not on your account.", "NOT_FOUND")
			return
		}
		mbPortalOK(w, map[string]any{"sip_username": q.Get("username"), "callerid_number": strings.TrimSpace(cid)}, "")
	case "customer-ai-agents":
		rows, _ := dlRows(ctx, a.DB, `SELECT id, name, voice_id, language, llm, first_message, prompt, transfer_number, max_seconds, status
			FROM ai_agents WHERE customer_id=? ORDER BY id DESC`, au.Cust)
		agents := []map[string]any{}
		for _, g := range rows {
			en := 0
			if asStr(g["status"]) == "enabled" {
				en = 1
			}
			agents = append(agents, map[string]any{"id": mbI(g["id"]), "name": asStr(g["name"]), "provider": "standard", "voice_id": asStr(g["voice_id"]),
				"language": asStr(g["language"]), "llm_model": asStr(g["llm"]), "first_message": asStr(g["first_message"]), "system_prompt": asStr(g["prompt"]),
				"transfer_number": asStr(g["transfer_number"]), "transfer_sip": "", "max_duration_sec": mbI(g["max_seconds"]), "enabled": en, "did_count": 0})
		}
		voices := []map[string]any{}
		if st, v, _ := a.mbCall(r, "GET", "/api/portal/ai/voices", nil, nil, a.dsc(a.aiVoices)); st == http.StatusOK {
			for _, x := range mbArr(mbObj(v)["voices"]) {
				voices = append(voices, map[string]any{"voice_id": mbStr(x, "id"), "name": mbStr(x, "name"), "category": "", "accent": "", "preview_url": ""})
			}
		}
		sips, _ := dlRows(ctx, a.DB, `SELECT username FROM sip_accounts WHERE customer_id=? AND status='active' ORDER BY username`, au.Cust)
		users := []string{}
		for _, s := range sips {
			users = append(users, asStr(s["username"]))
		}
		set, _ := store.Settings(ctx, a.DB)
		models := []map[string]any{}
		if m := strings.TrimSpace(set["elevenlabs_llm"]); m != "" {
			models = append(models, map[string]any{"id": m, "label": "Default"})
		}
		var plan any
		active := false
		if c := a.currentAISub(r, au.Cust); c != nil {
			incl := mbI(c["included_minutes"])
			left := incl - mbI(c["minutes_used"])
			if left < 0 {
				left = 0
			}
			plan = map[string]any{"name": asStr(c["plan"]), "status": asStr(c["status"]), "monthly_fee": mbMoney(c["monthly_fee"]), "per_min_rate": mbMoney(c["per_min_rate"]),
				"included_minutes": incl, "included_minutes_left": left, "next_bill_date": mbTime(c["next_bill_at"]), "currency": cur}
			active = asStr(c["status"]) == "active"
		}
		mbPortalOK(w, map[string]any{"agents": agents, "voices": voices, "models": models, "sip_users": users, "plan": plan,
			"plan_active": active, "self_service": true, "configured": true, "max": 10, "custom_enabled": 0, "custom_label": ""}, "")
	case "customer-ai-agent-save":
		id := mbInt(d, "id")
		status := "enabled"
		if s := mbStr(d, "enabled"); s == "0" || s == "false" {
			status = "disabled"
		}
		body := map[string]any{"name": mbStr(d, "name"), "voice_id": mbStr(d, "voice_id"), "language": mbStr(d, "language"), "llm": mbStr(d, "llm_model"),
			"first_message": mbStr(d, "first_message"), "prompt": mbStr(d, "system_prompt"), "transfer_number": mbStr(d, "transfer_number"),
			"max_seconds": mbInt(d, "max_duration_sec"), "status": status}
		if id > 0 {
			st, v, _ := a.mbCall(r, "PUT", fmt.Sprintf("/api/portal/ai-agents/%d", id), body, pv(id), a.dsc(a.agentSave))
			relay(st, v, "Agent updated.")
			return
		}
		st, v, _ := a.mbCall(r, "POST", "/api/portal/ai-agents", body, nil, a.dsc(a.agentSave))
		relay(st, v, "Agent created.")
	case "customer-ai-agent-delete":
		id := mbInt(d, "id")
		st, v, _ := a.mbCall(r, "DELETE", fmt.Sprintf("/api/portal/ai-agents/%d", id), nil, pv(id), a.dsc(a.agentDelete))
		relay(st, v, "Agent deleted.")
	case "customer-ai-cdr":
		call := func(c map[string]any) map[string]any {
			var camp any
			if s, isS := c["campaign"].(string); isS {
				camp = s
			}
			return map[string]any{"id": mbI(c["id"]), "direction": mbAIDir(asStr(c["direction"])), "did": asStr(c["called"]), "caller": asStr(c["caller"]),
				"status": asStr(c["status"]), "started_at": mbTime(c["started_at"]), "answered_at": nil, "ended_at": nil, "billsec": mbI(c["duration"]),
				"charge": mbMoneyOrNil(c["billed"]), "telephony_charge": nil, "total_charge": mbMoneyOrNil(c["billed"]),
				"has_transcript": mbI(c["has_transcript"]), "has_recording": 0, "campaign_name": camp, "agent_name": asStr(c["agent"])}
		}
		if idQ > 0 {
			rows, _ := dlRows(ctx, a.DB, `SELECT `+mbAICallCols+`, c.transcript`+mbAICallJoins+` WHERE c.id=? AND c.customer_id=?`, idQ, au.Cust)
			if len(rows) == 0 {
				mbPortalFail(w, http.StatusNotFound, "That call was not found.", "NOT_FOUND")
				return
			}
			mbPortalOK(w, map[string]any{"call": call(rows[0]), "transcript": mbTurns(asStr(rows[0]["transcript"]))}, "")
			return
		}
		where, args := ` WHERE c.customer_id=?`, []any{au.Cust}
		switch q.Get("direction") {
		case "inbound":
			where += " AND c.direction='in'"
		case "outbound":
			where += " AND c.direction='out'"
		}
		if t, err := clock.Parse(q.Get("date_from")); err == nil {
			where, args = where+" AND c.started_at>=?", append(args, t)
		}
		if t, err := clock.Parse(q.Get("date_to")); err == nil {
			where, args = where+" AND c.started_at<?", append(args, clock.DayStart(t, 1))
		}
		total := dlCount(ctx, a.DB, `SELECT COUNT(*) FROM ai_calls c`+where, args...)
		rows, _ := dlRows(ctx, a.DB, `SELECT `+mbAICallCols+mbAICallJoins+where+` ORDER BY c.started_at DESC, c.id DESC LIMIT ?`,
			append(args, clampInt(q.Get("page_size"), 50, 1, 200))...)
		out := []map[string]any{}
		for _, c := range rows {
			out = append(out, call(c))
		}
		mbPortalOK(w, map[string]any{"calls": out, "pagination": map[string]any{"total": total}}, "")
	case "customer-ai-recording":
		st, v, rec := a.mbCall(r, "GET", fmt.Sprintf("/api/portal/ai-calls/%d/audio", idQ), nil, pv(idQ), a.dsc(a.aiCallAudio))
		if st != http.StatusOK || strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
			if st == http.StatusOK {
				st = http.StatusNotFound
			}
			mbPortalFail(w, st, mbErrText(v, "There is no recording for this call."), "")
			return
		}
		w.Header().Set("Content-Type", rec.Header().Get("Content-Type"))
		w.Header().Set("Cache-Control", "no-store")
		w.Write(rec.Body.Bytes())
	case "customer-ai-plans":
		rows, _ := dlRows(ctx, a.DB, `SELECT id, name, monthly_fee, per_min_rate, included_minutes, max_concurrent FROM ai_plans
			WHERE status='enabled' AND self_service=1 ORDER BY monthly_fee, name`)
		plans := []map[string]any{}
		for _, p := range rows {
			incl := mbI(p["included_minutes"])
			has := 0
			if incl > 0 {
				has = 1
			}
			plans = append(plans, map[string]any{"id": mbI(p["id"]), "name": asStr(p["name"]), "monthly_fee": mbMoney(p["monthly_fee"]), "per_min_rate": mbMoney(p["per_min_rate"]),
				"included_minutes": incl, "minutes_included": has, "max_concurrent": mbI(p["max_concurrent"]), "currency": cur, "max_contacts": 0})
		}
		var current any
		if c := a.currentAISub(r, au.Cust); c != nil {
			current = map[string]any{"plan_id": mbI(c["plan_id"]), "plan_name": asStr(c["plan"]), "status": asStr(c["status"]), "next_bill_date": mbTime(c["next_bill_at"])}
		}
		acc, _ := a.portalAccount(ctx, au.Cust)
		self := 0
		if len(plans) > 0 {
			self = 1
		}
		mbPortalOK(w, map[string]any{"self_service": self, "plans": plans, "current": current, "available": mbMoney(acc.available()), "currency": cur}, "")
	case "customer-ai-subscribe":
		if mbStr(d, "action") == "cancel" {
			st, v, _ := a.mbCall(r, "POST", "/api/portal/ai-subscription/cancel", map[string]any{}, nil, a.dsc(a.portalAICancel))
			relay(st, v, "Your AI plan has been cancelled.")
			return
		}
		id := mbInt(d, "plan_id")
		st, v, _ := a.mbCall(r, "POST", fmt.Sprintf("/api/portal/ai-plans/%d/subscribe", id), map[string]any{}, pv(id), a.dsc(a.portalAISubscribe))
		relay(st, v, "Subscribed.")
	case "customer-ai-subscription":
		var sub any
		if c := a.currentAISub(r, au.Cust); c != nil {
			sub = map[string]any{"status": asStr(c["status"]), "plan_name": asStr(c["plan"]), "period_start": mbTime(c["period_start"]), "next_bill_date": mbTime(c["next_bill_at"]),
				"period_seconds_used": mbI(c["minutes_used"]) * 60, "monthly_fee": mbMoney(c["monthly_fee"]), "per_min_rate": mbMoney(c["per_min_rate"]),
				"included_minutes": mbI(c["included_minutes"]), "max_concurrent": mbI(c["max_concurrent"]), "active_calls": mbI(c["active_calls"]), "currency": cur}
		}
		rows, _ := dlRows(ctx, a.DB, `SELECT g.id, g.created_at, g.kind, g.amount, g.balance_before, g.balance_after, COALESCE(p.name,'') AS plan
			FROM ai_plan_charges g LEFT JOIN ai_plans p ON p.id=g.plan_id WHERE g.customer_id=? ORDER BY g.id DESC LIMIT ?`, au.Cust, clampInt(q.Get("page_size"), 25, 1, 200))
		charges := []map[string]any{}
		for _, c := range rows {
			charges = append(charges, map[string]any{"id": mbI(c["id"]), "txn_type": asStr(c["kind"]), "amount": mbMoney(c["amount"]),
				"balance_before": mbMoney(c["balance_before"]), "balance_after": mbMoney(c["balance_after"]),
				"description": strings.TrimSpace(asStr(c["plan"]) + " " + asStr(c["kind"])), "created_at": mbTime(c["created_at"])})
		}
		mbPortalOK(w, map[string]any{"subscription": sub, "charges": charges}, "")
	case "customer-contact-lists":
		list := func(l map[string]any) map[string]any {
			return map[string]any{"id": mbI(l["id"]), "name": asStr(l["name"]), "description": asStr(l["description"]), "contact_count": mbI(l["contacts"]),
				"created_at": mbTime(l["created_at"])}
		}
		if idQ > 0 {
			rows, _ := dlRows(ctx, a.DB, `SELECT l.id, l.name, l.description, l.created_at, (SELECT COUNT(*) FROM contacts x WHERE x.list_id=l.id) AS contacts
				FROM contact_lists l WHERE l.id=? AND l.customer_id=?`, idQ, au.Cust)
			if len(rows) == 0 {
				mbPortalFail(w, http.StatusNotFound, "Contact list not found.", "NOT_FOUND")
				return
			}
			cs, _ := dlRows(ctx, a.DB, `SELECT id, number, name, extra, created_at FROM contacts WHERE list_id=? ORDER BY id LIMIT 1000`, idQ)
			entries := []map[string]any{}
			for _, c := range cs {
				fields := map[string]any{}
				json.Unmarshal([]byte(asStr(c["extra"])), &fields)
				entries = append(entries, map[string]any{"id": mbI(c["id"]), "number": asStr(c["number"]), "name": asStr(c["name"]), "fields": fields, "created_at": mbTime(c["created_at"])})
			}
			mbPortalOK(w, map[string]any{"list": list(rows[0]), "entries": entries, "shown": len(entries)}, "")
			return
		}
		rows, _ := dlRows(ctx, a.DB, `SELECT l.id, l.name, l.description, l.created_at, (SELECT COUNT(*) FROM contacts x WHERE x.list_id=l.id) AS contacts
			FROM contact_lists l WHERE l.customer_id=? ORDER BY l.id DESC`, au.Cust)
		lists := []map[string]any{}
		var total int64
		for _, l := range rows {
			lists = append(lists, list(l))
			total += mbI(l["contacts"])
		}
		mbPortalOK(w, map[string]any{"lists": lists, "limits": map[string]any{"max_lists": 100, "max_contacts_per_list": 100000, "max_contacts_total": 0,
			"contacts_total": total, "limit_from": "account"}}, "")
	case "customer-contact-list-save":
		id := mbInt(d, "id")
		switch mbStr(d, "action") {
		case "create":
			st, v, _ := a.mbCall(r, "POST", "/api/portal/contact-lists", map[string]any{"name": mbStr(d, "name"), "description": mbStr(d, "description"), "text": mbStr(d, "text")},
				nil, a.dsc(a.listSave))
			relay(st, v, "List created.")
		case "rename":
			st, v, _ := a.mbCall(r, "PUT", fmt.Sprintf("/api/portal/contact-lists/%d", id), map[string]any{"name": mbStr(d, "name"), "description": mbStr(d, "description")},
				pv(id), a.dsc(a.listSave))
			relay(st, v, "List renamed.")
		case "delete":
			st, v, _ := a.mbCall(r, "DELETE", fmt.Sprintf("/api/portal/contact-lists/%d", id), nil, pv(id), a.dsc(a.listDelete))
			relay(st, v, "List deleted.")
		case "clear":
			st, v, _ := a.mbCall(r, "DELETE", fmt.Sprintf("/api/portal/contact-lists/%d/contacts", id), nil, pv(id), a.dsc(a.contactClear))
			relay(st, v, "List cleared.")
		case "add":
			st, v, _ := a.mbCall(r, "POST", fmt.Sprintf("/api/portal/contact-lists/%d/contacts", id), map[string]any{"text": mbStr(d, "text")}, pv(id), a.dsc(a.contactAdd))
			msg := "Contacts added."
			if st == http.StatusOK {
				msg = fmt.Sprintf("%d added, %d skipped.", mbInt(mbObj(v), "added"), mbInt(mbObj(v), "skipped"))
			}
			relay(st, v, msg)
		case "remove":
			if _, err := a.listInScope(ctx, dscope{cust: au.Cust, r: r}, id); err != nil {
				mbPortalFail(w, http.StatusNotFound, "Contact list not found.", "NOT_FOUND")
				return
			}
			ids := []any{id}
			ph := []string{}
			if l, isL := d["entry_ids"].([]any); isL {
				for _, e := range l {
					if n, err := strconv.ParseInt(fmt.Sprint(e), 10, 64); err == nil && len(ids) <= 1000 {
						ids, ph = append(ids, n), append(ph, "?")
					}
				}
			}
			if len(ph) == 0 {
				mbPortalFail(w, http.StatusUnprocessableEntity, "Choose the contacts to remove.", "")
				return
			}
			res, err := a.DB.ExecContext(ctx, `DELETE FROM contacts WHERE list_id=? AND id IN (`+strings.Join(ph, ",")+`)`, ids...)
			if err != nil {
				mbServerError(w, err)
				return
			}
			n, _ := res.RowsAffected()
			mbPortalOK(w, map[string]any{"removed": n}, fmt.Sprintf("%d removed.", n))
		default:
			mbPortalFail(w, http.StatusUnprocessableEntity, "Unknown action.", "BAD_ACTION")
		}
	case "customer-campaigns":
		if idQ > 0 {
			if _, err := a.campLoad(ctx, dscope{cust: au.Cust, r: r}, idQ); err != nil {
				mbPortalFail(w, http.StatusNotFound, "Campaign not found.", "NOT_FOUND")
				return
			}
			rows, _ := dlRows(ctx, a.DB, `SELECT id, number, name, status, attempts, dialed_at FROM campaign_calls WHERE campaign_id=? ORDER BY id LIMIT 2000`, idQ)
			out := []map[string]any{}
			for _, c := range rows {
				out = append(out, map[string]any{"id": mbI(c["id"]), "number": asStr(c["number"]), "name": asStr(c["name"]), "status": asStr(c["status"]),
					"attempts": mbI(c["attempts"]), "last_status": asStr(c["status"]), "dialed_at": mbTime(c["dialed_at"])})
			}
			mbPortalOK(w, map[string]any{"contacts": out}, "")
			return
		}
		st, v, _ := a.mbCall(r, "GET", "/api/portal/campaigns?limit=500", nil, nil, a.dsc(a.campList))
		if st != http.StatusOK {
			mbPortalFail(w, st, mbErrText(v, "Could not load campaigns."), "")
			return
		}
		out := []map[string]any{}
		for _, c := range mbArr(mbObj(v)["rows"]) {
			target := "agent"
			if mbStr(c, "answer_with") == "ivr" {
				target = "ivr"
			}
			out = append(out, map[string]any{"id": mbInt(c, "id"), "name": mbStr(c, "name"), "status": mbStr(c, "status"), "target_type": target,
				"created_at": mbStr(c, "created_at"), "total": mbInt(c, "numbers"), "pending": mbInt(c, "pending"), "dialing": mbInt(c, "active"),
				"answered": mbInt(c, "answered"), "failed": mbInt(c, "failed"), "target_id": mbInt(c, "agent_id"), "agent_name": mbStr(c, "agent"),
				"list_id": mbInt(c, "list_id"), "list_name": mbStr(c, "list_name"), "dial_as": mbStr(c, "sip_username"), "caller_id": mbStr(c, "caller_id"),
				"max_concurrency": mbInt(c, "max_concurrent"), "max_attempts": mbInt(c, "attempts"), "updated_at": nil})
		}
		// the app reads data as a list here
		mbJSON(w, http.StatusOK, map[string]any{"success": true, "data": out})
	case "customer-campaign-save":
		id := mbInt(d, "id")
		// the app makes AI-agent campaigns; on a new one nothing happens on "press 1"
		body := map[string]any{"answer_with": "ai"}
		if id == 0 {
			body["press1_action"] = "none"
		}
		for k, src := range map[string]string{"name": "name", "caller_id": "caller_id"} {
			if _, has := d[src]; has || id == 0 {
				body[k] = strings.TrimSpace(mbStr(d, src))
			}
		}
		if v := mbInt(d, "max_concurrency"); v > 0 {
			body["max_concurrent"] = v
		}
		if v := mbInt(d, "max_attempts"); v > 0 {
			body["attempts"] = v
		}
		if v := mbInt(d, "agent_id"); v > 0 {
			body["agent_id"] = v
		}
		if v := mbInt(d, "list_id"); v > 0 {
			body["list_id"] = v
		}
		if u := strings.TrimSpace(mbStr(d, "dial_as")); u != "" {
			var sid int64
			if a.DB.QueryRowContext(ctx, `SELECT id FROM sip_accounts WHERE customer_id=? AND username=?`, au.Cust, u).Scan(&sid) != nil {
				mbPortalFail(w, http.StatusUnprocessableEntity, "Choose one of your own SIP accounts to dial as.", "")
				return
			}
			body["sip_account_id"] = sid
		}
		if id > 0 {
			st, v, _ := a.mbCall(r, "PUT", fmt.Sprintf("/api/portal/campaigns/%d", id), body, pv(id), a.dsc(a.campSave))
			relay(st, v, "Campaign updated.")
			return
		}
		st, v, _ := a.mbCall(r, "POST", "/api/portal/campaigns", body, nil, a.dsc(a.campSave))
		relay(st, v, "Campaign created.")
	case "customer-campaign-control":
		id, action := mbInt(d, "id"), mbStr(d, "action")
		if action != "start" && action != "pause" && action != "resume" && action != "stop" {
			mbPortalFail(w, http.StatusUnprocessableEntity, "Choose start or pause.", "BAD_ACTION")
			return
		}
		st, v, _ := a.mbCall(r, "POST", fmt.Sprintf("/api/portal/campaigns/%d/%s", id, action), map[string]any{},
			map[string]string{"id": strconv.FormatInt(id, 10), "action": action}, a.dsc(a.campControl))
		relay(st, v, mbStr(mbObj(v), "message"))
	}
}
