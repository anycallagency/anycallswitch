package api

import (
	"net/http"

	"anycall-switch/internal/store"
)

// v03Routes: the public brand endpoint the sign-in screens and panel read before anyone signs in.
// It keeps name and version and adds the Branding page values (title, accent colour, logo, favicon, support email).
func (a *API) v03Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/brand", func(w http.ResponseWriter, r *http.Request) {
		set, _ := store.Settings(r.Context(), a.DB)
		if set == nil {
			set = map[string]string{}
		}
		ok(w, a.brandView(set))
	})
}
