package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"anycall-switch/internal/anycall"
	"anycall-switch/internal/dialer"
	"anycall-switch/internal/money"
	"anycall-switch/internal/store"
)

var (
	reVoiceID = regexp.MustCompile(`^[A-Za-z0-9_.:-]{0,80}$`) // Any Call voices look like "windows:ava_hd"
	reLLM     = regexp.MustCompile(`^[a-z0-9][a-z0-9._:-]{0,59}$`)
	reLang    = regexp.MustCompile(`^[a-z]{2}(-[a-zA-Z]{2,4})?$`)
	reAIHost  = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,118}[A-Za-z0-9])?(:\d{1,5})?$`)
	reSIPURI  = regexp.MustCompile(`^sip:([A-Za-z0-9+._-]{1,64})@([A-Za-z0-9.-]{1,120})(:\d{1,5})?(;transport=(udp|tcp|tls))?$`)
)

// AI languages offered in the agent form (ElevenLabs codes).
var aiLanguages = []string{"en", "es", "fr", "de", "it", "pt", "nl", "pl", "hi", "ar", "tr", "ru", "ja", "zh", "ko", "id", "sv", "da", "fi", "no", "cs", "ro", "uk", "el", "hu", "bg", "hr", "sk", "ta", "fil", "ms", "vi"}

func (a *API) el(ctx context.Context) *dialer.ElevenLabs {
	set, _ := store.Settings(ctx, a.DB)
	return dialer.NewElevenLabs(set)
}

// ac is the Any Call client for AI provider "anycall" (the key in Settings → Default provider).
func (a *API) ac(set map[string]string) (*anycall.Client, error) {
	if strings.TrimSpace(set["anycall_api_key"]) == "" {
		return nil, badInput("Connect an Any Call API key in Settings → Default provider first. Any Call AI uses that key.")
	}
	return anycall.New(set["anycall_api_url"], set["anycall_api_key"]), nil
}

// acError turns an Any Call refusal into an answer the panel shows.
func (a *API) acError(w http.ResponseWriter, err error) {
	var e *anycall.APIError
	if errors.As(err, &e) {
		msg := e.Message
		if msg == "" {
			msg = "Any Call refused the request."
		}
		fail(w, http.StatusBadGateway, "Any Call: "+msg)
		return
	}
	a.dlError(w, err)
}

func setOr(set map[string]string, k, def string) string {
	if v := strings.TrimSpace(set[k]); v != "" {
		return v
	}
	return def
}

// ---------------------------------------------------------------- AI Setup

var aiSetupKeys = []string{"ai_provider", "elevenlabs_api_key", "elevenlabs_base_url", "elevenlabs_model", "elevenlabs_llm", "ai_default_voice",
	"ai_sell_per_min", "ai_cost_per_min", "ai_sip_host", "ai_customers", "campaign_customers", "campaign_fee_per_1k", "campaign_max_cps",
	"campaign_max_concurrent", "webrtc_ws_url", "webrtc_asterisk_ws", "webrtc_ice_servers", "dialer_hook_url",
	"ivr_voice_chars_day"}

func (a *API) aiSetupGet(w http.ResponseWriter, r *http.Request, s dscope) {
	set, err := store.Settings(r.Context(), a.DB)
	if err != nil {
		serverError(w, err)
		return
	}
	out := map[string]any{}
	for _, k := range aiSetupKeys {
		if k == "elevenlabs_api_key" {
			out["has_elevenlabs_api_key"] = set[k] != ""
			continue
		}
		out[k] = set[k]
	}
	if s.hideCost() {
		delete(out, "ai_cost_per_min")
	}
	out["defaults"] = map[string]string{
		"ai_provider": "elevenlabs", "elevenlabs_base_url": dialer.DefaultElevenLabsAPI, "elevenlabs_model": "eleven_multilingual_v2",
		"elevenlabs_llm": "gpt-4o-mini", "ai_sip_host": defaultAISIPHost, "campaign_max_cps": "5", "campaign_max_concurrent": "20",
		"ivr_voice_chars_day": strconv.Itoa(defVoiceChars),
		"dialer_hook_url":     dialer.HookBase(map[string]string{}), "webrtc_ws_url": "(this panel's address)/api/dialer/ws",
		"webrtc_asterisk_ws": "ws://127.0.0.1:8088/ws",
	}
	out["has_anycall_key"] = strings.TrimSpace(set["anycall_api_key"]) != ""
	out["base_url_from_env"] = os.Getenv("ANYCALL_ELEVENLABS_API") != ""
	out["languages"] = aiLanguages
	ok(w, out)
}

func hostOnly(h string) string {
	if i := strings.LastIndex(h, ":"); i > 0 && !strings.Contains(h[i:], "]") {
		return h[:i]
	}
	return h
}

func (a *API) aiSetupPut(w http.ResponseWriter, r *http.Request, s dscope) {
	var in map[string]string
	if !readJSON(w, r, &in) {
		return
	}
	allowed := map[string]bool{}
	for _, k := range aiSetupKeys {
		allowed[k] = true
	}
	save := map[string]string{}
	for k, v := range in {
		if !allowed[k] {
			fail(w, http.StatusBadRequest, "Unknown setting "+k+".")
			return
		}
		v = strings.TrimSpace(v)
		bad := ""
		switch k {
		case "ai_provider":
			if v != "elevenlabs" && v != "anycall" && v != "off" {
				bad = "The AI provider must be Any Call, ElevenLabs or off."
			}
		case "elevenlabs_api_key":
			if v == "" {
				continue // empty keeps the saved key
			}
			if v == "-" {
				v = ""
			} else if len(v) > 200 || strings.ContainsAny(v, " \r\n\t") {
				bad = "That does not look like an ElevenLabs API key."
			}
		case "elevenlabs_base_url", "dialer_hook_url":
			if v != "" && !strings.HasPrefix(v, "https://") && !strings.HasPrefix(v, "http://") {
				bad = aiKeyLabel(k) + " must start with https:// or http://"
			}
			v = strings.TrimRight(trimTo(v, 200), "/")
		case "webrtc_ws_url", "webrtc_asterisk_ws":
			if v != "" && !strings.HasPrefix(v, "wss://") && !strings.HasPrefix(v, "ws://") {
				bad = aiKeyLabel(k) + " must start with wss:// or ws:// (for example wss://switch.example.com/api/dialer/ws). Leave it empty to use the default."
			}
			v = trimTo(v, 200)
		case "webrtc_ice_servers":
			for _, u := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
				if !strings.HasPrefix(u, "stun:") && !strings.HasPrefix(u, "turn:") && !strings.HasPrefix(u, "turns:") {
					bad = "ICE servers must start with stun: or turn:"
				}
			}
			v = trimTo(v, 400)
		case "elevenlabs_model", "elevenlabs_llm":
			if v != "" && !reLLM.MatchString(v) {
				bad = aiKeyLabel(k) + " has characters that are not allowed."
			}
		case "ai_default_voice":
			if !reVoiceID.MatchString(v) {
				bad = "That is not a voice id."
			}
		case "ai_sip_host":
			if v != "" && !reAIHost.MatchString(v) {
				bad = "The AI SIP host must be a host name such as " + defaultAISIPHost + "."
			}
		case "ai_sell_per_min", "ai_cost_per_min", "campaign_fee_per_1k":
			m, err := money.Parse(orZero(v))
			if err != nil || m < 0 {
				bad = aiKeyLabel(k) + " must be an amount like 0.10."
			}
			v = m.String()
		case "campaign_max_cps", "campaign_max_concurrent":
			if n, err := strconv.Atoi(v); v != "" && (err != nil || n <= 0 || n > 500) {
				bad = aiKeyLabel(k) + " must be a whole number from 1 to 500."
			}
		case "ivr_voice_chars_day":
			if n, err := strconv.Atoi(v); v != "" && (err != nil || n < 0 || n > 10_000_000) {
				bad = aiKeyLabel(k) + " must be a whole number up to 10,000,000. 0 reads out no new texts."
			}
		case "ai_customers", "campaign_customers":
			if v != "0" && v != "1" {
				bad = aiKeyLabel(k) + " must be 0 or 1."
			}
		}
		if bad != "" {
			fail(w, http.StatusBadRequest, bad)
			return
		}
		save[k] = v
	}
	if s.hideCost() {
		delete(save, "ai_cost_per_min")
	}
	for k, v := range save {
		if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO settings (k, v) VALUES (?, ?) ON DUPLICATE KEY UPDATE v=VALUES(v)`, k, v); err != nil {
			serverError(w, err)
			return
		}
		shown := v
		if k == "elevenlabs_api_key" {
			shown = "(changed)"
		}
		a.dlAudit(s, "ai.setting", k, shown)
	}
	voiceCache.clear()
	a.aiSetupGet(w, r, s)
}

func (a *API) aiTest(w http.ResponseWriter, r *http.Request, s dscope) {
	if set, _ := store.Settings(r.Context(), a.DB); set["ai_provider"] == "anycall" {
		c, err := a.ac(set)
		if err != nil {
			a.dlError(w, err)
			return
		}
		info, err := c.AI(r.Context())
		if err != nil {
			a.acError(w, err)
			return
		}
		out := map[string]any{"ok": true, "provider": "anycall", "plan_active": info.PlanActive, "agents": len(info.Agents), "voices": len(info.Voices)}
		if info.Plan != nil {
			out["tier"] = info.Plan.Name
			out["plan"] = info.Plan
		}
		ok(w, out)
		return
	}
	acct, err := a.el(r.Context()).Check(r.Context())
	if err != nil {
		a.dlError(w, err)
		return
	}
	ok(w, map[string]any{"ok": true, "tier": acct.Tier, "characters_used": acct.CharacterCount, "characters_limit": acct.CharacterLimit})
}

// voices are cached for a few minutes: the list rarely changes and every form asks for it.
type voiceStore struct {
	mu   sync.Mutex
	at   time.Time
	prov string
	list []dialer.Voice
}

var voiceCache = &voiceStore{}

func (v *voiceStore) clear() { v.mu.Lock(); v.list = nil; v.mu.Unlock() }

func (a *API) aiVoices(w http.ResponseWriter, r *http.Request, s dscope) {
	set, _ := store.Settings(r.Context(), a.DB)
	prov := setOr(set, "ai_provider", "elevenlabs")
	if q := r.URL.Query().Get("provider"); q == "anycall" || q == "elevenlabs" {
		prov = q // an agent keeps the provider it was made with
	}
	voiceCache.mu.Lock()
	list, fresh := voiceCache.list, time.Since(voiceCache.at) < 10*time.Minute && voiceCache.prov == prov
	voiceCache.mu.Unlock()
	if list == nil || !fresh || r.URL.Query().Get("fresh") == "1" {
		var err error
		if prov == "anycall" {
			list, err = a.acVoices(r.Context(), set)
		} else {
			list, err = a.el(r.Context()).Voices(r.Context())
		}
		if err != nil {
			a.acError(w, err)
			return
		}
		voiceCache.mu.Lock()
		voiceCache.list, voiceCache.at, voiceCache.prov = list, time.Now(), prov
		voiceCache.mu.Unlock()
	}
	out := []map[string]any{}
	for _, v := range list {
		out = append(out, map[string]any{"id": v.ID, "name": v.Name, "category": v.Category, "labels": v.Labels, "preview_url": v.PreviewURL})
	}
	ok(w, map[string]any{"voices": out})
}

// acVoices lists the voices of the connected Any Call account in the ElevenLabs shape the page knows.
func (a *API) acVoices(ctx context.Context, set map[string]string) ([]dialer.Voice, error) {
	c, err := a.ac(set)
	if err != nil {
		return nil, err
	}
	info, err := c.AI(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]dialer.Voice, 0, len(info.Voices))
	for _, v := range info.Voices {
		out = append(out, dialer.Voice{ID: v.ID, Name: v.Name, Category: "Any Call", Labels: map[string]string{"accent": v.Accent}, PreviewURL: v.PreviewURL})
	}
	return out, nil
}

// voicePreview caches one short sample per voice, so the agent sheet's play button does not spend credits each time.
var voicePreview = struct {
	mu sync.Mutex
	m  map[string][]byte
}{m: map[string][]byte{}}

// aiVoicePreview plays a short sample of a voice ("default" is the AI Setup default voice).
func (a *API) aiVoicePreview(w http.ResponseWriter, r *http.Request, s dscope) {
	ctx := r.Context()
	set, _ := store.Settings(ctx, a.DB)
	voice := r.PathValue("id")
	if voice == "default" || voice == "" {
		voice = set["ai_default_voice"]
	}
	if voice == "" || len(voice) > 64 {
		fail(w, 404, "Pick a voice first.")
		return
	}
	if strings.Contains(voice, ":") || r.URL.Query().Get("provider") == "anycall" {
		a.acVoicePreview(w, r, set, voice)
		return
	}
	voicePreview.mu.Lock()
	wav := voicePreview.m[voice]
	voicePreview.mu.Unlock()
	if wav == nil {
		var err error
		wav, err = a.el(ctx).Speech(ctx, voice, setOr(set, "elevenlabs_model", "eleven_multilingual_v2"), "Hello! This is how I sound on a call.")
		if err != nil {
			a.dlError(w, err)
			return
		}
		voicePreview.mu.Lock()
		if len(voicePreview.m) > 200 {
			voicePreview.m = map[string][]byte{}
		}
		voicePreview.m[voice] = wav
		voicePreview.mu.Unlock()
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Write(wav)
}

// acVoicePreview plays an Any Call voice sample, fetched once from Any Call's own address.
func (a *API) acVoicePreview(w http.ResponseWriter, r *http.Request, set map[string]string, voice string) {
	ctx := r.Context()
	key := "ac:" + voice
	voicePreview.mu.Lock()
	wav := voicePreview.m[key]
	voicePreview.mu.Unlock()
	if wav == nil {
		c, err := a.ac(set)
		if err != nil {
			a.dlError(w, err)
			return
		}
		list, err := a.acVoices(ctx, set)
		if err != nil {
			a.acError(w, err)
			return
		}
		src := ""
		for _, v := range list {
			if v.ID == voice {
				src = v.PreviewURL
			}
		}
		if src == "" || !strings.HasPrefix(src, c.Site()+"/") {
			fail(w, http.StatusNotFound, "This voice has no sample.")
			return
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
		if strings.HasPrefix(src, c.Site()+"/api/customer/v1/") {
			req.Header.Set("Authorization", "Bearer "+c.Key) // samples behind the customer API need the key
		}
		res, err := c.HTTP.Do(req)
		if err != nil {
			fail(w, http.StatusBadGateway, "Any Call could not be reached for the voice sample.")
			return
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		if res.StatusCode != http.StatusOK || len(b) < 100 {
			fail(w, http.StatusBadGateway, "Any Call has no sample for this voice.")
			return
		}
		wav = b
		voicePreview.mu.Lock()
		if len(voicePreview.m) > 200 {
			voicePreview.m = map[string][]byte{}
		}
		voicePreview.m[key] = wav
		voicePreview.mu.Unlock()
	}
	w.Header().Set("Content-Type", http.DetectContentType(wav))
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Write(wav)
}

func (a *API) aiInfo(w http.ResponseWriter, r *http.Request, s dscope) {
	set, _ := store.Settings(r.Context(), a.DB)
	fee, _ := money.Parse(orZero(set["campaign_fee_per_1k"]))
	ok(w, map[string]any{
		"provider": setOr(set, "ai_provider", "elevenlabs"), "has_key": aiHasKey(set),
		"ai_enabled": set["ai_customers"] != "0", "campaigns_enabled": set["campaign_customers"] != "0",
		"fee_per_1k": fee.String(), "fee_per_call": (fee / 1000).String(), "default_voice": set["ai_default_voice"],
		"sell_per_min": moneyOf(orZero(set["ai_sell_per_min"])).String(), "sip_host": setOr(set, "ai_sip_host", defaultAISIPHost),
		"languages": aiLanguages,
	})
}

// ---------------------------------------------------------------- overview

func (a *API) aiOverview(w http.ResponseWriter, r *http.Request, s dscope) {
	ctx := r.Context()
	where, args := s.filter("c.customer_id")
	day := time.Now().UTC().Truncate(24 * time.Hour)
	kpi := func(extra string, xargs ...any) map[string]any {
		var calls, secs int64
		var rev, cost string
		a.DB.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(duration),0), COALESCE(SUM(billed),0), COALESCE(SUM(cost),0) FROM ai_calls c WHERE 1=1`+where+extra,
			append(append([]any{}, args...), xargs...)...).Scan(&calls, &secs, &rev, &cost)
		m := map[string]any{"calls": calls, "minutes": (secs + 59) / 60, "revenue": rev}
		if !s.hideCost() {
			m["cost"], m["margin"] = cost, (moneyOf(rev) - moneyOf(cost)).String()
		}
		return m
	}
	agents, err := dlRows(ctx, a.DB, `SELECT g.id, g.name, COALESCE(cu.name,'') AS owner, COUNT(c.id) AS calls, COALESCE(SUM(c.duration),0) AS secs,
			COALESCE(SUM(c.direction='in'),0) AS calls_in, COALESCE(SUM(c.direction='out'),0) AS calls_out,
			COALESCE(SUM(c.billed),0) AS revenue, COALESCE(SUM(c.cost),0) AS cost
		FROM ai_agents g LEFT JOIN customers cu ON cu.id=g.customer_id LEFT JOIN ai_calls c ON c.agent_id=g.id
		WHERE 1=1`+strings.ReplaceAll(where, "c.customer_id", "g.customer_id")+` GROUP BY g.id ORDER BY calls DESC, g.name LIMIT 50`, args...)
	if err != nil {
		serverError(w, err)
		return
	}
	recent, _ := dlRows(ctx, a.DB, `SELECT c.id, c.started_at, c.direction, c.caller, c.called, c.duration, c.status, c.billed, c.included_min, c.rate, COALESCE(g.name,'') AS agent,
			`+custNameSQL("cu", "c.customer_id")+` AS customer FROM ai_calls c LEFT JOIN ai_agents g ON g.id=c.agent_id LEFT JOIN customers cu ON cu.id=c.customer_id
		WHERE 1=1`+where+` ORDER BY c.started_at DESC LIMIT 10`, args...)
	if s.hideCost() {
		for _, g := range agents {
			delete(g, "cost")
		}
	}
	cw, cargs := s.filter("customer_id")
	camps := map[string]any{
		"running": dlCount(ctx, a.DB, `SELECT COUNT(*) FROM campaigns WHERE status='running'`+cw, cargs...),
		"calls_today": dlCount(ctx, a.DB, `SELECT COUNT(*) FROM campaign_calls cc JOIN campaigns c ON c.id=cc.campaign_id WHERE cc.dialed_at>=?`+where,
			append([]any{day}, args...)...),
		"pressed_today": dlCount(ctx, a.DB, `SELECT COUNT(*) FROM campaign_calls cc JOIN campaigns c ON c.id=cc.campaign_id WHERE cc.status='pressed' AND cc.dialed_at>=?`+where,
			append([]any{day}, args...)...),
	}
	set, _ := store.Settings(ctx, a.DB)
	all := kpi("")
	for k, q := range map[string]string{"calls_in": " AND c.direction='in'", "calls_out": " AND c.direction='out'", "completed": " AND c.status='done'",
		"abandoned": " AND c.status='failed'"} {
		all[k] = dlCount(ctx, a.DB, `SELECT COUNT(*) FROM ai_calls c WHERE 1=1`+where+q, args...)
	}
	// money: AI minutes, the phone legs of AI campaign calls, and plan fees
	pw, pargs := s.filter("g.customer_id")
	var planFees, telephony string
	a.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(g.amount),0) FROM ai_plan_charges g WHERE 1=1`+pw, pargs...).Scan(&planFees)
	a.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(d.charge),0) FROM campaign_calls cc JOIN campaigns c ON c.id=cc.campaign_id AND c.answer_with='ai'
		JOIN cdrs d ON d.customer_id=c.customer_id AND d.sip_account_id=c.sip_account_id AND d.dst=cc.number
			AND d.started_at BETWEEN cc.dialed_at - INTERVAL 5 SECOND AND cc.dialed_at + INTERVAL 90 SECOND
		WHERE cc.dialed_at IS NOT NULL`+where, args...).Scan(&telephony)
	money := map[string]any{"ai_minutes": all["revenue"], "telephony": telephony, "plan_fees": planFees,
		"total": (moneyOf(all["revenue"]) + moneyOf(telephony) + moneyOf(planFees)).String()}
	if !s.hideCost() {
		money["cost"], money["margin"] = all["cost"], all["margin"]
	}
	sw, sargs := s.filter("x.customer_id")
	var mrr string
	a.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(p.monthly_fee),0) FROM ai_subscriptions x JOIN ai_plans p ON p.id=x.plan_id WHERE x.status='active'`+sw, sargs...).Scan(&mrr)
	var nextBill sql.NullTime
	a.DB.QueryRowContext(ctx, `SELECT MIN(x.next_bill_at) FROM ai_subscriptions x WHERE x.status='active'`+sw, sargs...).Scan(&nextBill)
	subs := map[string]any{
		"active":    dlCount(ctx, a.DB, `SELECT COUNT(*) FROM ai_subscriptions x WHERE x.status='active'`+sw, sargs...),
		"suspended": dlCount(ctx, a.DB, `SELECT COUNT(*) FROM ai_subscriptions x WHERE x.status='suspended'`+sw, sargs...),
		"mrr":       mrr, "next_bill_at": nil,
	}
	if nextBill.Valid {
		subs["next_bill_at"] = nextBill.Time
	}
	plans, _ := dlRows(ctx, a.DB, `SELECT p.id, p.name, p.monthly_fee, p.per_min_rate, p.included_minutes, p.max_concurrent, p.status,
			(SELECT COUNT(*) FROM ai_subscriptions x WHERE x.plan_id=p.id AND x.status='active'`+sw+`) AS subscribers
		FROM ai_plans p ORDER BY p.status='enabled' DESC, p.monthly_fee, p.name LIMIT 20`, sargs...)
	pipeline := map[string]any{
		"unbilled": dlCount(ctx, a.DB, `SELECT COUNT(*) FROM ai_calls c WHERE c.charged=0 AND c.status IN ('done','failed') AND c.customer_id IS NOT NULL`+where, args...),
		"stuck": dlCount(ctx, a.DB, `SELECT COUNT(*) FROM ai_calls c JOIN ai_agents g ON g.id=c.agent_id WHERE c.status IN ('initiated','in-progress','processing')
			AND c.started_at < UTC_TIMESTAMP() - INTERVAL (g.max_seconds + 600) SECOND`+where, args...),
		"sync_errors": dlCount(ctx, a.DB, `SELECT COUNT(*) FROM ai_agents g WHERE g.sync_error<>''`+pw, pargs...),
	}
	ok(w, map[string]any{
		"today": kpi(" AND c.started_at>=?", day), "all": all, "agents": agents, "recent": recent, "campaigns": camps,
		"money": money, "subscriptions": subs, "plans": plans, "pipeline": pipeline,
		"live":     dlCount(ctx, a.DB, `SELECT COUNT(*) FROM ai_calls c WHERE c.status IN ('initiated','in-progress','processing')`+where, args...),
		"unbilled": dlCount(ctx, a.DB, `SELECT COUNT(*) FROM ai_calls c WHERE c.charged=0 AND c.status IN ('done','failed') AND c.customer_id IS NOT NULL`+where, args...),
		"has_key":  aiHasKey(set), "provider": setOr(set, "ai_provider", "elevenlabs"),
	})
}

// aiHasKey: the chosen AI provider has its key (Any Call uses the Default provider key).
func aiHasKey(set map[string]string) bool {
	if set["ai_provider"] == "anycall" {
		return strings.TrimSpace(set["anycall_api_key"]) != ""
	}
	return set["elevenlabs_api_key"] != ""
}

// ---------------------------------------------------------------- agents

func (a *API) agentList(w http.ResponseWriter, r *http.Request, s dscope) {
	ctx := r.Context()
	q := r.URL.Query()
	where, args := s.filter("g.customer_id")
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		where += " AND g.name LIKE ?"
		args = append(args, "%"+v+"%")
	}
	// customer (staff only) and status take comma lists (ANY of the values)
	mf := newMF(q)
	if !s.portal() {
		mf.in("customer_id", "g.customer_id", mfID)
	}
	if mf.in("status", "g.status", mfEnum("enabled", "disabled")).in("voice_id", "g.voice_id", mfMaxLen(80)).refuse(w) {
		return
	}
	where, args = where+mf.sql, append(args, mf.args...)
	total := dlCount(ctx, a.DB, `SELECT COUNT(*) FROM ai_agents g WHERE 1=1`+where, args...)
	limit, offset := clampInt(q.Get("limit"), 100, 1, 500), clampInt(q.Get("offset"), 0, 0, 1<<30)
	rows, err := dlRows(ctx, a.DB, `SELECT g.id, g.customer_id, COALESCE(c.name,'') AS owner, g.name, g.provider, g.remote_id, g.voice_id, g.voice_name, g.language,
			g.llm, g.first_message, g.prompt, g.transfer_number, g.max_seconds, g.sell_per_min, g.cost_per_min, g.sip_uri, g.status, g.sync_error,
			g.synced_at, g.created_at,
			(SELECT COUNT(*) FROM ai_calls x WHERE x.agent_id=g.id) AS calls,
			(SELECT COUNT(*) FROM campaigns x WHERE x.agent_id=g.id OR x.press1_agent_id=g.id) AS campaigns
		FROM ai_agents g LEFT JOIN customers c ON c.id=g.customer_id WHERE 1=1`+where+` ORDER BY g.name LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	if s.hideCost() {
		for _, g := range rows {
			delete(g, "cost_per_min")
		}
	}
	ok(w, map[string]any{"rows": rows, "total": total})
}

type agentIn struct {
	CustomerID     *int64  `json:"customer_id"`
	Name           string  `json:"name"`
	VoiceID        string  `json:"voice_id"`
	VoiceName      string  `json:"voice_name"`
	Language       string  `json:"language"`
	LLM            string  `json:"llm"`
	FirstMessage   string  `json:"first_message"`
	Prompt         string  `json:"prompt"`
	TransferNumber string  `json:"transfer_number"`
	MaxSeconds     int     `json:"max_seconds"`
	SellPerMin     *string `json:"sell_per_min"`
	CostPerMin     *string `json:"cost_per_min"`
	SIP            string  `json:"sip_uri"`
	Status         string  `json:"status"`
}

// aiSIPURI turns a phone number or a SIP address into the address calls are sent to.
func aiSIPURI(v, host string, strictHost bool) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	if d := dlDigits(v); d != "" && len(d) >= 5 && len(d) <= 20 {
		return "sip:+" + d + "@" + host + ";transport=tcp", nil
	}
	m := reSIPURI.FindStringSubmatch(v)
	if m == nil {
		return "", badInput("The AI SIP address must be a phone number (the number in ElevenLabs) or an address like sip:+15551234567@%s.", host)
	}
	if strictHost && !strings.EqualFold(m[2], hostOnly(host)) {
		return "", badInput("The AI SIP address must point at %s.", host)
	}
	return v, nil
}

func (a *API) agentSave(w http.ResponseWriter, r *http.Request, s dscope) {
	ctx := r.Context()
	var id int64
	if r.PathValue("id") != "" {
		var good bool
		if id, good = pathID(w, r); !good {
			return
		}
	}
	var in agentIn
	if !readBody(w, r, 256<<10, &in) {
		return
	}
	set, _ := store.Settings(ctx, a.DB)
	type cur struct {
		cust     sql.NullInt64
		remote   string
		sell     string
		cost     string
		provider string
	}
	old := cur{provider: setOr(set, "ai_provider", "elevenlabs")}
	if old.provider == "off" {
		old.provider = "elevenlabs"
	}
	if id > 0 {
		where, args := s.filter("customer_id")
		if err := a.DB.QueryRowContext(ctx, `SELECT customer_id, remote_id, sell_per_min, cost_per_min, provider FROM ai_agents WHERE id=?`+where, append([]any{id}, args...)...).
			Scan(&old.cust, &old.remote, &old.sell, &old.cost, &old.provider); err != nil {
			fail(w, http.StatusNotFound, "AI agent not found.")
			return
		}
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Prompt = strings.TrimSpace(in.Prompt)
	in.FirstMessage = strings.TrimSpace(in.FirstMessage)
	in.Language = strings.TrimSpace(in.Language)
	if in.Language == "" {
		in.Language = "en"
	}
	if in.VoiceID == "" {
		in.VoiceID = set["ai_default_voice"]
	}
	acAgent := old.provider == "anycall"
	if in.LLM == "" && !acAgent { // an Any Call agent with no model uses Any Call's default
		in.LLM = setOr(set, "elevenlabs_llm", "gpt-4o-mini")
	}
	if in.MaxSeconds == 0 {
		in.MaxSeconds = 600
	}
	if in.Status == "" {
		in.Status = "enabled"
	}
	bad := ""
	switch {
	case in.Name == "" || len(in.Name) > 80:
		bad = "Give the agent a name (up to 80 characters)."
	case in.Prompt == "":
		bad = "Write the system prompt: what the agent is and how it should talk."
	case len(in.Prompt) > 20000:
		bad = "The system prompt is too long (20,000 characters at most)."
	case len(in.FirstMessage) > 1000:
		bad = "The first message is too long (1,000 characters at most)."
	case !reLang.MatchString(in.Language):
		bad = "Pick a language."
	case !reVoiceID.MatchString(in.VoiceID):
		bad = "Pick a voice."
	case in.LLM != "" && !reLLM.MatchString(in.LLM):
		bad = "The AI model name has characters that are not allowed."
	case in.MaxSeconds < 30 || in.MaxSeconds > 7200:
		bad = "Max call length must be between 30 and 7200 seconds."
	case in.Status != "enabled" && in.Status != "disabled":
		bad = "Status must be enabled or disabled."
	case len(in.VoiceName) > 80:
		bad = "Voice name is too long."
	}
	transfer := ""
	if strings.TrimSpace(in.TransferNumber) != "" {
		if transfer = dlDigits(in.TransferNumber); len(transfer) < 5 || len(transfer) > 20 {
			bad = "The transfer number must be a full phone number with country code."
		}
	}
	if bad != "" {
		fail(w, http.StatusBadRequest, bad)
		return
	}
	sipURI, err := "", error(nil)
	if !acAgent {
		if sipURI, err = aiSIPURI(in.SIP, setOr(set, "ai_sip_host", defaultAISIPHost), s.portal()); err != nil {
			a.dlError(w, err)
			return
		}
	}
	// owner and prices: staff choose; customers own their agents at the default price
	var cust sql.NullInt64
	sell, cost := moneyOf(orZero(set["ai_sell_per_min"])), moneyOf(orZero(set["ai_cost_per_min"]))
	if id > 0 {
		cust, sell, cost = old.cust, moneyOf(old.sell), moneyOf(old.cost)
	}
	if s.portal() {
		cust = sql.NullInt64{Int64: s.cust, Valid: true}
	} else {
		if in.CustomerID != nil {
			if *in.CustomerID > 0 {
				if err := s.mayUse(ctx, a.DB, *in.CustomerID); err != nil {
					a.dlError(w, err)
					return
				}
				cust = sql.NullInt64{Int64: *in.CustomerID, Valid: true}
			} else {
				cust = sql.NullInt64{}
			}
		}
		if in.SellPerMin != nil {
			if sell, err = money.Parse(orZero(*in.SellPerMin)); err != nil || sell < 0 {
				fail(w, http.StatusBadRequest, "Sell price per minute must be an amount like 0.12.")
				return
			}
		}
		if in.CostPerMin != nil && !s.hideCost() {
			if cost, err = money.Parse(orZero(*in.CostPerMin)); err != nil || cost < 0 {
				fail(w, http.StatusBadRequest, "Your cost per minute must be an amount like 0.08.")
				return
			}
		}
	}
	// the provider first, so the switch never keeps an agent the provider does not have
	spec := dialer.AgentSpec{Name: in.Name, Prompt: in.Prompt, FirstMessage: in.FirstMessage, Language: in.Language, VoiceID: in.VoiceID,
		LLM: in.LLM, TransferNumber: transfer, MaxSeconds: in.MaxSeconds}
	el := dialer.NewElevenLabs(set)
	remote := old.remote
	if acAgent {
		var rid int64
		if rid, err = a.acSaveAgent(ctx, set, anycall.RemoteAIID(old.remote), spec, in.Status == "enabled"); err != nil {
			if id > 0 {
				a.DB.ExecContext(ctx, `UPDATE ai_agents SET sync_error=? WHERE id=?`, trimTo(err.Error(), 255), id)
			}
			a.acError(w, err)
			return
		}
		remote, sipURI = fmt.Sprintf("ac:%d", rid), fmt.Sprintf("AI%d", rid)
	} else if remote == "" {
		if remote, err = el.CreateAgent(ctx, spec); err != nil {
			a.dlError(w, err)
			return
		}
	} else if err := el.UpdateAgent(ctx, remote, spec); err != nil {
		a.DB.ExecContext(ctx, `UPDATE ai_agents SET sync_error=? WHERE id=?`, trimTo(err.Error(), 255), id)
		a.dlError(w, err)
		return
	}
	vals := []any{cust, in.Name, remote, in.VoiceID, trimTo(in.VoiceName, 80), in.Language, in.LLM, in.FirstMessage, in.Prompt, transfer,
		in.MaxSeconds, sell.String(), cost.String(), sipURI, in.Status}
	if id == 0 {
		res, err := a.DB.ExecContext(ctx, `INSERT INTO ai_agents (customer_id, name, remote_id, voice_id, voice_name, language, llm, first_message, prompt,
			transfer_number, max_seconds, sell_per_min, cost_per_min, sip_uri, status, provider, synced_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,UTC_TIMESTAMP())`,
			append(vals, old.provider)...)
		if err != nil {
			if acAgent {
				if c, cerr := a.ac(set); cerr == nil {
					c.DeleteAIAgent(ctx, anycall.RemoteAIID(remote))
				}
			} else {
				el.DeleteAgent(ctx, remote)
			}
			a.dlError(w, err)
			return
		}
		id, _ = res.LastInsertId()
		a.dlAudit(s, "ai_agent.create", fmt.Sprintf("ai_agent:%d", id), in.Name)
		w.WriteHeader(http.StatusCreated)
	} else {
		if _, err := a.DB.ExecContext(ctx, `UPDATE ai_agents SET customer_id=?, name=?, remote_id=?, voice_id=?, voice_name=?, language=?, llm=?, first_message=?,
			prompt=?, transfer_number=?, max_seconds=?, sell_per_min=?, cost_per_min=?, sip_uri=?, status=?, sync_error='', synced_at=UTC_TIMESTAMP() WHERE id=?`,
			append(vals, id)...); err != nil {
			a.dlError(w, err)
			return
		}
		a.dlAudit(s, "ai_agent.update", fmt.Sprintf("ai_agent:%d", id), in.Name)
	}
	ok(w, map[string]any{"id": id, "remote_id": remote})
}

func (a *API) agentSync(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	ctx := r.Context()
	where, args := s.filter("customer_id")
	var spec dialer.AgentSpec
	var remote, prov, status string
	err := a.DB.QueryRowContext(ctx, `SELECT name, prompt, first_message, language, voice_id, llm, transfer_number, max_seconds, remote_id, provider, status FROM ai_agents WHERE id=?`+where,
		append([]any{id}, args...)...).Scan(&spec.Name, &spec.Prompt, &spec.FirstMessage, &spec.Language, &spec.VoiceID, &spec.LLM, &spec.TransferNumber, &spec.MaxSeconds, &remote, &prov, &status)
	if err != nil {
		fail(w, http.StatusNotFound, "AI agent not found.")
		return
	}
	if prov == "anycall" {
		set, _ := store.Settings(ctx, a.DB)
		rid, err := a.acSaveAgent(ctx, set, anycall.RemoteAIID(remote), spec, status == "enabled")
		var e *anycall.APIError
		if errors.As(err, &e) && e.Status == http.StatusNotFound { // deleted at Any Call: make it again
			rid, err = a.acSaveAgent(ctx, set, 0, spec, status == "enabled")
		}
		if err != nil {
			a.DB.ExecContext(ctx, `UPDATE ai_agents SET sync_error=? WHERE id=?`, trimTo(err.Error(), 255), id)
			a.acError(w, err)
			return
		}
		remote = fmt.Sprintf("ac:%d", rid)
		a.DB.ExecContext(ctx, `UPDATE ai_agents SET remote_id=?, sip_uri=?, sync_error='', synced_at=UTC_TIMESTAMP() WHERE id=?`, remote, fmt.Sprintf("AI%d", rid), id)
		ok(w, map[string]any{"id": id, "remote_id": remote})
		return
	}
	el := a.el(ctx)
	if remote == "" {
		remote, err = el.CreateAgent(ctx, spec)
	} else {
		err = el.UpdateAgent(ctx, remote, spec)
		var pe dialer.ProviderError
		if errors.As(err, &pe) && pe.Status == http.StatusNotFound { // deleted at ElevenLabs: make it again
			remote, err = el.CreateAgent(ctx, spec)
		}
	}
	if err != nil {
		a.DB.ExecContext(ctx, `UPDATE ai_agents SET sync_error=? WHERE id=?`, trimTo(err.Error(), 255), id)
		a.dlError(w, err)
		return
	}
	a.DB.ExecContext(ctx, `UPDATE ai_agents SET remote_id=?, sync_error='', synced_at=UTC_TIMESTAMP() WHERE id=?`, remote, id)
	ok(w, map[string]any{"id": id, "remote_id": remote})
}

func (a *API) agentDelete(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	ctx := r.Context()
	where, args := s.filter("customer_id")
	var remote, name, prov string
	if err := a.DB.QueryRowContext(ctx, `SELECT remote_id, name, provider FROM ai_agents WHERE id=?`+where, append([]any{id}, args...)...).Scan(&remote, &name, &prov); err != nil {
		fail(w, http.StatusNotFound, "AI agent not found.")
		return
	}
	if n := dlCount(ctx, a.DB, `SELECT COUNT(*) FROM campaigns WHERE (agent_id=? OR press1_agent_id=?) AND status IN ('running','paused')`, id, id); n > 0 {
		fail(w, http.StatusConflict, "A running or paused campaign uses this agent. Stop the campaign first.")
		return
	}
	if prov == "anycall" && remote != "" && r.URL.Query().Get("local") != "1" {
		set, _ := store.Settings(ctx, a.DB)
		c, err := a.ac(set)
		if err == nil {
			err = c.DeleteAIAgent(ctx, anycall.RemoteAIID(remote))
		}
		var e *anycall.APIError
		if err != nil && !(errors.As(err, &e) && e.Status == http.StatusNotFound) {
			a.acError(w, err)
			return
		}
	} else if remote != "" && r.URL.Query().Get("local") != "1" {
		if err := a.el(ctx).DeleteAgent(ctx, remote); err != nil && !errors.Is(err, dialer.ErrNoKey) {
			a.dlError(w, err)
			return
		}
	}
	if _, err := a.DB.ExecContext(ctx, `DELETE FROM ai_agents WHERE id=?`, id); err != nil {
		serverError(w, err)
		return
	}
	a.DB.ExecContext(ctx, `UPDATE campaigns SET agent_id=NULL WHERE agent_id=?`, id)
	a.DB.ExecContext(ctx, `UPDATE campaigns SET press1_agent_id=NULL WHERE press1_agent_id=?`, id)
	a.dlAudit(s, "ai_agent.delete", fmt.Sprintf("ai_agent:%d", id), name)
	ok(w, map[string]any{"deleted": true})
}

// ---------------------------------------------------------------- AI call log

func (a *API) aiCallList(w http.ResponseWriter, r *http.Request, s dscope) {
	ctx := r.Context()
	q := r.URL.Query()
	where, args := s.filter("c.customer_id")
	// agent, customer (staff only), direction and status take comma lists (ANY of the values)
	mf := newMF(q).in("agent_id", "c.agent_id", mfID)
	if !s.portal() {
		mf.in("customer_id", "c.customer_id", mfID)
	}
	mf.in("direction", "c.direction", mfEnum("in", "out")).oneOf("status", map[string]string{
		"live":   "c.status IN ('initiated','in-progress','processing') AND c.started_at > NOW() - INTERVAL 3 HOUR",
		"done":   "c.status='done'",
		"failed": "c.status='failed'",
	}, true)
	if mf.refuse(w) {
		return
	}
	where, args = where+mf.sql, append(args, mf.args...)
	if v := q.Get("from"); v != "" {
		if t, err := time.Parse("2006-01-02", v); err == nil {
			where += " AND c.started_at>=?"
			args = append(args, t)
		}
	}
	if v := q.Get("to"); v != "" {
		if t, err := time.Parse("2006-01-02", v); err == nil {
			where += " AND c.started_at<?"
			args = append(args, t.Add(24*time.Hour))
		}
	}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		where += " AND (c.caller LIKE ? OR c.called LIKE ? OR c.conversation_id=?)"
		args = append(args, "%"+v+"%", "%"+v+"%", v)
	}
	var total int64
	var billed, cost string
	var secs int64
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(duration),0), COALESCE(SUM(billed),0), COALESCE(SUM(cost),0) FROM ai_calls c WHERE 1=1`+where, args...).
		Scan(&total, &secs, &billed, &cost)
	limit, offset := clampInt(q.Get("limit"), 50, 1, 500), clampInt(q.Get("offset"), 0, 0, 1<<30)
	rows, err := dlRows(ctx, a.DB, `SELECT c.id, c.started_at, c.direction, c.caller, c.called, c.duration, c.status, c.billed, c.cost, c.charged,
			c.included_min, c.rate, c.transcript IS NOT NULL AND c.transcript<>'' AS has_transcript,
			c.conversation_id, c.summary, c.campaign_id, COALESCE(g.name,'') AS agent, `+custNameSQL("cu", "c.customer_id")+` AS customer, COALESCE(cp.name,'') AS campaign
		FROM ai_calls c LEFT JOIN ai_agents g ON g.id=c.agent_id LEFT JOIN customers cu ON cu.id=c.customer_id LEFT JOIN campaigns cp ON cp.id=c.campaign_id
		WHERE 1=1`+where+` ORDER BY c.started_at DESC, c.id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	sum := map[string]any{"calls": total, "minutes": (secs + 59) / 60, "billed": billed}
	if s.hideCost() {
		for _, c := range rows {
			delete(c, "cost")
		}
	} else {
		sum["cost"], sum["margin"] = cost, (moneyOf(billed) - moneyOf(cost)).String()
	}
	ok(w, map[string]any{"rows": rows, "total": total, "sum": sum})
}

func (a *API) aiCallGet(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	ctx := r.Context()
	where, args := s.filter("c.customer_id")
	rows, err := dlRows(ctx, a.DB, `SELECT c.id, c.started_at, c.direction, c.caller, c.called, c.duration, c.status, c.billed, c.cost, c.charged,
			IF(c.customer_id IS NOT NULL AND cu.id IS NULL, '', c.conversation_id) AS conversation_id, c.summary, c.transcript, COALESCE(g.name,'') AS agent, `+custNameSQL("cu", "c.customer_id")+` AS customer, COALESCE(g.sell_per_min,0) AS sell_per_min,
			c.included_min, c.rate, COALESCE(pl.name,'') AS plan, COALESCE(cp.name,'') AS campaign
		FROM ai_calls c LEFT JOIN ai_agents g ON g.id=c.agent_id LEFT JOIN customers cu ON cu.id=c.customer_id
			LEFT JOIN ai_plans pl ON pl.id=c.plan_id LEFT JOIN campaigns cp ON cp.id=c.campaign_id WHERE c.id=?`+where, append([]any{id}, args...)...)
	if err != nil || len(rows) == 0 {
		fail(w, http.StatusNotFound, "AI call not found.")
		return
	}
	c := rows[0]
	conv, _ := c["conversation_id"].(string)
	transcript, _ := c["transcript"].(string)
	var turns []dialer.Turn
	note := ""
	if transcript == "" && conv != "" {
		d, err := a.el(ctx).ConversationInfo(ctx, conv)
		if err == nil {
			b, _ := json.Marshal(d.Transcript)
			pc := d.Metadata.PhoneCall
			caller, called := pc.ExternalNumber, pc.AgentNumber
			if pc.Direction == "outbound" {
				caller, called = pc.AgentNumber, pc.ExternalNumber
			}
			a.DB.ExecContext(ctx, `UPDATE ai_calls SET transcript=?, summary=IF(?<>'', ?, summary), caller=IF(caller='', ?, caller), called=IF(called='', ?, called) WHERE id=?`,
				string(b), trimTo(d.Analysis.Summary, 500), trimTo(d.Analysis.Summary, 500), trimTo(caller, 40), trimTo(called, 40), id)
			turns = d.Transcript
			c["end_reason"] = d.Metadata.TerminationReason
			if d.Analysis.Summary != "" {
				c["summary"] = d.Analysis.Summary
			}
		} else {
			note = "The transcript could not be loaded from ElevenLabs: " + err.Error()
		}
	} else if transcript != "" {
		json.Unmarshal([]byte(transcript), &turns)
	}
	delete(c, "transcript")
	if s.hideCost() {
		delete(c, "cost")
	}
	if turns == nil {
		turns = []dialer.Turn{}
	}
	ok(w, map[string]any{"call": c, "transcript": turns, "note": note})
}

func (a *API) aiCallsSync(w http.ResponseWriter, r *http.Request, s dscope) {
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	set, _ := store.Settings(ctx, a.DB)
	n, err := 0, error(nil)
	if set["elevenlabs_api_key"] != "" || set["anycall_api_key"] == "" {
		n, err = dialer.SyncAICalls(ctx, a.DB, a.el(ctx), time.Now().UTC())
	}
	if err == nil && set["anycall_api_key"] != "" {
		var m int
		m, err = dialer.SyncAnyCallAI(ctx, a.DB, anycall.New(set["anycall_api_url"], set["anycall_api_key"]), time.Now().UTC())
		n += m
	}
	if err != nil {
		a.acError(w, err)
		return
	}
	ok(w, map[string]any{"added": n})
}

// aiKeyLabel names an AI Setup field the way the page labels it, for error messages.
func aiKeyLabel(k string) string {
	if n, ok := map[string]string{
		"elevenlabs_base_url":     "The API address",
		"webrtc_ws_url":           "The browser WebSocket address",
		"webrtc_asterisk_ws":      "The Asterisk WebSocket address",
		"dialer_hook_url":         "The call events address",
		"elevenlabs_model":        "The voice model",
		"elevenlabs_llm":          "The default AI model",
		"ai_sell_per_min":         "AI sell price / min",
		"ai_cost_per_min":         "AI cost / min",
		"campaign_fee_per_1k":     "Campaign fee per 1,000 numbers",
		"campaign_max_cps":        "Most calls per second",
		"campaign_max_concurrent": "Most calls at once",
		"ivr_voice_chars_day":     "IVR texts read out a day",
		"ai_customers":            "Customers may create AI agents",
		"campaign_customers":      "Customers may run campaigns",
	}[k]; ok {
		return n
	}
	return label(k)
}

// aiCallAudio streams a call's recording from ElevenLabs (never stored here).
func (a *API) aiCallAudio(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	ctx := r.Context()
	where, args := s.filter("c.customer_id")
	var conv sql.NullString
	if err := a.DB.QueryRowContext(ctx, `SELECT c.conversation_id FROM ai_calls c WHERE c.id=?`+where, append([]any{id}, args...)...).Scan(&conv); err != nil {
		fail(w, http.StatusNotFound, "AI call not found.")
		return
	}
	if !conv.Valid || conv.String == "" {
		fail(w, http.StatusNotFound, "This call has no recording.")
		return
	}
	raw, err := a.el(ctx).ConversationAudio(ctx, conv.String)
	if err != nil {
		a.dlError(w, err)
		return
	}
	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Write(raw)
}

// acSaveAgent creates (rid 0) or changes an agent in the connected Any Call account.
func (a *API) acSaveAgent(ctx context.Context, set map[string]string, rid int64, s dialer.AgentSpec, enabled bool) (int64, error) {
	c, err := a.ac(set)
	if err != nil {
		return 0, err
	}
	return c.SaveAIAgent(ctx, rid, anycall.AIAgentSpec{Name: s.Name, Prompt: s.Prompt, FirstMessage: s.FirstMessage, Language: s.Language,
		VoiceID: s.VoiceID, Model: s.LLM, Transfer: s.TransferNumber, MaxSeconds: min(s.MaxSeconds, 3600), Enabled: enabled})
}
