package api

// Default provider (Settings → Any Call): paste the Any Call account's API key and the switch sets up SMS and
// eSIM from Any Call by itself (internal/anycall). Staff with the settings screen
// see and change it.

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"anycall-switch/internal/anycall"
	"anycall-switch/internal/store"
)

func (a *API) anycallRoutes(mux *http.ServeMux) {
	g := a.guard
	mux.HandleFunc("GET /api/anycall", g("settings", a.anycallStatus))
	// every signed-in user: the panel shows a bar when calls are stopped for want of a valid key
	mux.HandleFunc("GET /api/license", g("", func(w http.ResponseWriter, r *http.Request) {
		l := anycall.CurrentLicense()
		ok(w, map[string]any{"active": l.Active, "reason": l.Reason})
	}))
	mux.HandleFunc("POST /api/anycall/connect", g("settings", a.anycallConnect))
	mux.HandleFunc("POST /api/anycall/sync", g("settings", a.anycallSync))
	mux.HandleFunc("PUT /api/anycall/markups", g("settings", a.anycallMarkups))
	mux.HandleFunc("PUT /api/anycall/parts", g("settings", a.anycallParts))
	mux.HandleFunc("POST /api/anycall/disconnect", g("settings", a.anycallDisconnect))
}

func (a *API) anycallView(r *http.Request) map[string]any {
	set, _ := store.Settings(r.Context(), a.DB)
	key := set["anycall_api_key"]
	hint := ""
	if len(key) > 8 {
		hint = key[:4] + "…" + key[len(key)-4:]
	}
	var tok string
	a.DB.QueryRowContext(r.Context(), `SELECT webhook_token FROM sms_providers WHERE source=? AND status='active' LIMIT 1`, anycall.Source).Scan(&tok)
	hook := ""
	if tok != "" {
		hook = "/api/sms/dlr/" + tok
	}
	shown := showSecrets(r, "settings")
	if !shown {
		hint, hook = "", "" // the address holds the token that lets anyone post delivery reports
	}
	return map[string]any{
		"connected": key != "", "secret_hidden": !shown, "key_hint": hint, "api_url": set["anycall_api_url"],
		"sms_markup": anycall.Markup(set, "anycall_sms_markup"), "esim_markup": anycall.Markup(set, "anycall_esim_markup"),
		"numbers_markup": anycall.Markup(set, "anycall_numbers_markup"),
		"running":        anycall.Running(), "state": anycall.LoadState(r.Context(), a.DB), "hook_path": hook,
		"sms_enabled": set["sms_enabled"] == "1", "esim_enabled": set["esim_enabled"] == "1",
		"license": anycall.CurrentLicense(),
		"uses":    map[string]bool{"sms": anycall.Uses(set, "sms"), "numbers": anycall.Uses(set, "numbers"), "esim": anycall.Uses(set, "esim")},
	}
}

// PUT /api/anycall/parts {"sms": true, "numbers": false, "esim": true}: which parts of the Any Call link to use.
// Switching a part off takes its Any Call stock off sale at once; switching one on loads it.
func (a *API) anycallParts(w http.ResponseWriter, r *http.Request) {
	var in map[string]bool
	if !readJSON(w, r, &in) {
		return
	}
	set, _ := store.Settings(r.Context(), a.DB)
	kv := map[string]string{}
	var turnedOn, turnedOff []string
	for k, on := range in {
		known := false
		for _, p := range anycall.PartNames {
			known = known || p == k
		}
		if !known {
			fail(w, http.StatusBadRequest, "Unknown part: "+k)
			return
		}
		if on == anycall.Uses(set, k) {
			continue
		}
		kv["anycall_use_"+k] = map[bool]string{true: "1", false: "0"}[on]
		if on {
			turnedOn = append(turnedOn, k)
		} else {
			turnedOff = append(turnedOff, k)
		}
	}
	if len(kv) > 0 {
		if err := a.saveSettings(r, kv); err != nil {
			serverError(w, err)
			return
		}
		for _, p := range turnedOff {
			anycall.StopPart(r.Context(), a.DB, p)
		}
		a.audit(r, nil, "anycall_parts", "Any Call link", fmt.Sprintf("on %v, off %v", turnedOn, turnedOff))
		if len(turnedOn) > 0 && set["anycall_api_key"] != "" {
			set, _ = store.Settings(r.Context(), a.DB)
			anycall.Start(a.DB, set)
		}
	}
	ok(w, a.anycallView(r))
}

func (a *API) anycallStatus(w http.ResponseWriter, r *http.Request) {
	ok(w, a.anycallView(r))
}

func parseMarkup(v *string, def float64) (float64, bool) {
	if v == nil || strings.TrimSpace(*v) == "" {
		return def, true
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(*v), 64)
	return f, err == nil && f >= 0 && f <= 1000
}

func (a *API) saveSettings(r *http.Request, kv map[string]string) error {
	for k, v := range kv {
		if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO settings (k, v) VALUES (?, ?) ON DUPLICATE KEY UPDATE v=VALUES(v)`, k, v); err != nil {
			return err
		}
	}
	return nil
}

func (a *API) anycallConnect(w http.ResponseWriter, r *http.Request) {
	var in struct {
		APIKey     string  `json:"api_key"`
		APIURL     string  `json:"api_url"`
		SMSMarkup  *string `json:"sms_markup"`
		ESIMMarkup *string `json:"esim_markup"`
		NumMarkup  *string `json:"numbers_markup"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	key := strings.TrimSpace(in.APIKey)
	if key == "" || len(key) > 200 || strings.ContainsAny(key, " \r\n\t") {
		fail(w, http.StatusBadRequest, "Paste the Any Call API key (it starts with ack_).")
		return
	}
	base := strings.TrimRight(strings.TrimSpace(in.APIURL), "/")
	if base == "" {
		base = anycall.DefaultURL
	}
	if !strings.HasPrefix(base, "https://") {
		fail(w, http.StatusBadRequest, "The Any Call API address must start with https://.")
		return
	}
	sm, ok1 := parseMarkup(in.SMSMarkup, 30)
	em, ok2 := parseMarkup(in.ESIMMarkup, 30)
	nm, ok3 := parseMarkup(in.NumMarkup, 30)
	if !ok1 || !ok2 || !ok3 {
		fail(w, http.StatusBadRequest, "A markup is a per cent between 0 and 1000.")
		return
	}
	acct, err := anycall.New(base, key).Account(r.Context())
	if err != nil {
		if anycall.IsAuth(err) {
			fail(w, http.StatusBadRequest, "Any Call did not accept this key. Make a key with write access in your Any Call portal (API keys) and paste it here.")
			return
		}
		fail(w, http.StatusBadGateway, "Any Call could not check the key: "+err.Error())
		return
	}
	if err := a.saveSettings(r, map[string]string{"anycall_api_url": base, "anycall_api_key": key,
		"anycall_sms_markup": strconv.FormatFloat(sm, 'f', -1, 64), "anycall_esim_markup": strconv.FormatFloat(em, 'f', -1, 64),
		"anycall_numbers_markup": strconv.FormatFloat(nm, 'f', -1, 64)}); err != nil {
		serverError(w, err)
		return
	}
	anycall.UpdateState(r.Context(), a.DB, func(s *anycall.State) { s.Account, s.KeyError = &acct, "" })
	set, _ := store.Settings(r.Context(), a.DB)
	anycall.Start(a.DB, set)
	anycall.RecheckLicense()
	u := currentUser(r)
	a.audit(r, u, "anycall_connect", acct.Name, "")
	a.sysEvent(r.Context(), "info", "anycall", "Connected to Any Call account "+acct.Name+"; loading SMS prices and eSIM plans.")
	ok(w, a.anycallView(r))
}

func (a *API) anycallSync(w http.ResponseWriter, r *http.Request) {
	set, _ := store.Settings(r.Context(), a.DB)
	if set["anycall_api_key"] == "" {
		fail(w, http.StatusConflict, "Connect Any Call first.")
		return
	}
	if !anycall.Start(a.DB, set) {
		fail(w, http.StatusConflict, "A sync is already running. Wait for it to finish.")
		return
	}
	a.audit(r, currentUser(r), "anycall_sync", "", "")
	ok(w, a.anycallView(r))
}

func (a *API) anycallMarkups(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SMSMarkup  *string `json:"sms_markup"`
		ESIMMarkup *string `json:"esim_markup"`
		NumMarkup  *string `json:"numbers_markup"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	set, _ := store.Settings(r.Context(), a.DB)
	sm, ok1 := parseMarkup(in.SMSMarkup, anycall.Markup(set, "anycall_sms_markup"))
	em, ok2 := parseMarkup(in.ESIMMarkup, anycall.Markup(set, "anycall_esim_markup"))
	nm, ok3 := parseMarkup(in.NumMarkup, anycall.Markup(set, "anycall_numbers_markup"))
	if !ok1 || !ok2 || !ok3 {
		fail(w, http.StatusBadRequest, "A markup is a per cent between 0 and 1000.")
		return
	}
	if err := a.saveSettings(r, map[string]string{"anycall_sms_markup": strconv.FormatFloat(sm, 'f', -1, 64),
		"anycall_esim_markup": strconv.FormatFloat(em, 'f', -1, 64), "anycall_numbers_markup": strconv.FormatFloat(nm, 'f', -1, 64)}); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, currentUser(r), "anycall_markups", "", strconv.FormatFloat(sm, 'f', -1, 64)+"% / "+strconv.FormatFloat(em, 'f', -1, 64)+"%")
	if set["anycall_api_key"] != "" {
		set, _ = store.Settings(r.Context(), a.DB)
		anycall.Start(a.DB, set) // reprice now
	}
	ok(w, a.anycallView(r))
}

func (a *API) anycallDisconnect(w http.ResponseWriter, r *http.Request) {
	if anycall.Running() {
		fail(w, http.StatusConflict, "A sync is running. Wait for it to finish, then disconnect.")
		return
	}
	anycall.Disconnect(r.Context(), a.DB)
	anycall.RecheckLicense()
	a.audit(r, currentUser(r), "anycall_disconnect", "", "")
	a.sysEvent(r.Context(), "warning", "anycall", "Disconnected from Any Call: its SMS provider and eSIM supplier are switched off.")
	ok(w, a.anycallView(r))
}
