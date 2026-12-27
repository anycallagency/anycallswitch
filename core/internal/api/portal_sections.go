package api

// Customer portal sections the admin can switch off.
// Settings → Customer portal lists them; the choice is the setting portal_off (menu paths, comma
// separated). An off section leaves the customer's menu, search and page tabs, and its portal API
// answers 403, so hiding is not just cosmetic. A service the admin has switched off elsewhere (SMS,
// eSIM, AI, campaigns) is also hidden from the menu.

import (
	"context"
	"net/http"
	"sort"
	"strings"

	"anycall-switch/internal/store"
)

type portalSection struct {
	Path  string `json:"path"`
	Label string `json:"label"`
	Group string `json:"group"`
}

// The customer menu as portal.js draws it. Dashboard, Profile and Security always stay.
var portalSections = []portalSection{
	{"dialer", "Web Dialer", "Client"}, {"sip-users", "My SIP Users", "Client"}, {"live-calls", "Live Calls", "Client"},
	{"buy-number", "Buy Number", "Numbers"}, {"numbers", "My Numbers", "Numbers"},
	{"ivr", "IVR", "Numbers"}, {"voicemail", "Voicemail", "Numbers"},
	{"billing", "Balance (top up)", "Billing"}, {"transactions", "Wallet", "Billing"}, {"balance", "Payment Info", "Billing"},
	{"ai-plans", "AI plans", "AI"}, {"ai-agents", "AI agents", "AI"}, {"ai-campaigns", "Campaigns", "AI"},
	{"ai-cdr", "AI call history", "AI"}, {"ai-subscription", "AI subscription", "AI"},
	{"sms", "SMS", "SMS & eSIM"}, {"esim", "eSIM", "SMS & eSIM"},
	{"plan", "My Plan", "Rates"}, {"change-plan", "Change Plan", "Rates"}, {"rates", "My Rates", "Rates"},
	{"cdr", "CDR", "Calls"}, {"cdr-failed", "Failed Calls", "Calls"}, {"cdr-blocked", "Blocked Calls", "Calls"},
	{"support", "Tickets", "Support"},
	{"delete-account", "Delete account", "Account"},
}

func knownSection(p string) bool {
	for _, s := range portalSections {
		if s.Path == p {
			return true
		}
	}
	return false
}

// adminOff: the sections the admin switched off on Settings → Customer portal.
func adminOff(set map[string]string) map[string]bool {
	off := map[string]bool{}
	for _, p := range strings.Split(set["portal_off"], ",") {
		if p = strings.TrimSpace(p); knownSection(p) {
			off[p] = true
		}
	}
	return off
}

// serviceOff: sections hidden because the service itself is off, with the reason shown to the admin.
func serviceOff(set map[string]string) map[string]string {
	why := map[string]string{}
	if set["sms_enabled"] != "1" {
		why["sms"] = "SMS is off (SMS → Settings)."
	}
	if set["esim_enabled"] != "1" {
		why["esim"] = "eSIM is off (eSIM → Settings)."
	}
	if set["ai_customers"] == "0" {
		for _, p := range []string{"ai-plans", "ai-agents", "ai-cdr", "ai-subscription"} {
			why[p] = "AI for customers is off (AI → Setup)."
		}
	}
	if set["campaign_customers"] == "0" {
		why["ai-campaigns"] = "Campaigns for customers are off (AI → Setup)."
	}
	return why
}

// portalOffList: everything the customer does not see, for /api/portal/me.
func portalOffList(set map[string]string) []string {
	m := adminOff(set)
	for p := range serviceOff(set) {
		m[p] = true
	}
	out := make([]string, 0, len(m))
	for p := range m {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// portalOwners: the menu sections a portal API path serves. The call is refused only when every one of
// them is off (one API can serve two pages). nil = always allowed (sign-in, dashboard, balance, …).
func portalOwners(rest, method string) []string {
	seg := rest
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		seg = rest[:i]
	}
	get := method == http.MethodGet
	switch seg {
	case "sms":
		return []string{"sms"}
	case "esim":
		return []string{"esim"}
	case "numbers":
		if rest == "numbers/available" || strings.HasSuffix(rest, "/buy") {
			return []string{"buy-number"}
		}
		return []string{"numbers", "buy-number"}
	case "ivrs", "ivr-audio":
		return []string{"ivr"}
	case "voicemails":
		return []string{"voicemail"}
	case "kyc", "number-orders":
		return []string{"buy-number", "numbers"}
	case "tickets":
		return []string{"support"}
	case "ai-plans", "ai-subscription":
		return []string{"ai-plans", "ai-subscription"}
	case "ai-agents", "ai-calls":
		return []string{"ai-agents", "ai-cdr", "ai-campaigns"}
	case "ai":
		if strings.HasPrefix(rest, "ai/voices") {
			return []string{"ai-agents", "ai-campaigns"}
		}
	case "contact-lists", "campaigns", "dnc":
		return []string{"ai-campaigns"}
	case "dialer":
		return []string{"dialer"}
	case "live":
		return []string{"live-calls"}
	case "cdr", "calls":
		return []string{"cdr", "cdr-failed", "cdr-blocked"}
	case "rates":
		return []string{"rates"}
	case "plan":
		if !get {
			return []string{"change-plan"}
		}
		return []string{"plan", "change-plan", "rates"}
	case "deletion-request":
		return []string{"delete-account"}
	case "sip-accounts", "sip-policy":
		if !get { // the dashboard and the dialer read the lines; changing them belongs to My SIP Users
			return []string{"sip-users"}
		}
	case "pay", "methods", "voucher", "promo":
		return []string{"billing"}
	case "payments":
		if get {
			return []string{"billing", "balance"}
		}
		return []string{"billing"}
	case "invoice":
		return []string{"billing", "transactions", "balance"}
	}
	return nil
}

// portalBlocked: true when the request's portal section is switched off.
func (a *API) portalBlocked(ctx context.Context, r *http.Request) bool {
	rest := strings.TrimPrefix(r.URL.Path, "/api/portal/")
	owners := portalOwners(rest, r.Method)
	if len(owners) == 0 {
		return false
	}
	set, err := store.Settings(ctx, a.DB)
	if err != nil {
		return false
	}
	off := adminOff(set)
	for p := range serviceOff(set) {
		off[p] = true
	}
	for _, o := range owners {
		if !off[o] {
			return false
		}
	}
	return true
}

// sectionOff: true when the admin switched one portal section off.
func (a *API) sectionOff(ctx context.Context, path string) bool {
	set, err := store.Settings(ctx, a.DB)
	return err == nil && adminOff(set)[path]
}

// GET /api/portal-sections: every section, whether customers see it, and why not.
func (a *API) portalSectionsGet(w http.ResponseWriter, r *http.Request) {
	set, err := store.Settings(r.Context(), a.DB)
	if err != nil {
		serverError(w, err)
		return
	}
	off, why := adminOff(set), serviceOff(set)
	out := make([]map[string]any, 0, len(portalSections))
	for _, s := range portalSections {
		out = append(out, map[string]any{"path": s.Path, "label": s.Label, "group": s.Group, "on": !off[s.Path], "service_off": why[s.Path]})
	}
	ok(w, map[string]any{"sections": out})
}

// PUT /api/portal-sections {"off": ["sms", …]}: the full list of sections the admin switches off.
func (a *API) portalSectionsPut(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Off []string `json:"off"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	seen := map[string]bool{}
	var keep []string
	for _, p := range in.Off {
		p = strings.TrimSpace(p)
		if !knownSection(p) {
			fail(w, http.StatusBadRequest, "Unknown portal section: "+p)
			return
		}
		if !seen[p] {
			seen[p] = true
			keep = append(keep, p)
		}
	}
	sort.Strings(keep)
	v := strings.Join(keep, ",")
	if err := a.saveSettings(r, map[string]string{"portal_off": v}); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, currentUser(r), "portal_sections", "customer portal", "off: "+map[bool]string{true: "none", false: v}[v == ""])
	a.portalSectionsGet(w, r)
}
