package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"anycall-switch/internal/clock"
	"anycall-switch/internal/store"
)

// The Google Website Translate button (static/translate.js) in the staff panel and the customer portal.
// Settings → General → "Google Translate button" (translate_button, on unless set to "0"). Off: /api/brand says
// translate:false, no button is drawn and the Content-Security-Policy stays 'self'. On: the policy also allows the
// few Google hosts the translate element loads from, and nothing broader (never 'unsafe-inline' or 'unsafe-eval' for
// scripts). Nothing is fetched from Google until a user picks a language.

func init() {
	settingKeys["translate_button"] = "bool"
	settingDefaults["translate_button"] = "1"
}

// settingDefaults: what the Settings screen shows for a key that was never saved.
var settingDefaults = map[string]string{}

const cspSelf = "default-src 'self'; img-src 'self' data: blob:; style-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

const cspTranslate = "default-src 'self'; img-src 'self' data: blob: https://www.gstatic.com https://www.google.com https://translate.google.com https://translate.googleapis.com; " +
	"style-src 'self' https://translate.googleapis.com https://www.gstatic.com; " +
	"script-src 'self' https://translate.google.com https://translate.googleapis.com https://translate-pa.googleapis.com https://www.gstatic.com; " +
	"connect-src 'self' https://translate.googleapis.com https://translate-pa.googleapis.com; " +
	"frame-src https://translate.google.com https://translate.googleapis.com; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

func translateOn(set map[string]string) bool { return set["translate_button"] != "0" }

// loadTranslate reads the setting once at start-up; putSettings keeps it current after that.
func (a *API) loadTranslate() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if set, err := store.Settings(ctx, a.DB); err == nil {
		a.translateOff.Store(!translateOn(set))
	}
}

func (a *API) settingsSaved(in map[string]string) {
	if v, ok := in["timezone"]; ok {
		clock.Set(v)
	}
	if v, ok := in["translate_button"]; ok {
		a.translateOff.Store(v == "0")
	}
}

func (a *API) csp() string {
	if a.translateOff.Load() {
		return cspSelf
	}
	return cspTranslate
}

func (a *API) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", a.csp())
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}
