package api

import (
	"net/http"
	"net/url"
)

// Stored secrets (SIP and trunk passwords, supplier keys and addresses, voucher and activation codes) are sent
// only to users who may edit the screen they belong to. Everyone else, a "read only" API key included, gets
// an empty value, has_<field> and "secret_hidden": true.

const msgHidden = "Hidden for your role."

// showSecrets says whether the person asking may see the secrets of a screen.
func showSecrets(r *http.Request, screen string) bool {
	u := currentUser(r)
	return u != nil && u.can(screen, "edit")
}

// hideSecrets empties the EditOnly fields of rows for people who may only view.
func (res *resource) hideSecrets(r *http.Request, rows ...map[string]any) {
	if showSecrets(r, res.Screen) {
		return
	}
	var cols []string
	for _, f := range res.Fields {
		if f.EditOnly {
			cols = append(cols, f.Name)
		}
	}
	hideCols(cols, rows...)
}

func hideCols(cols []string, rows ...map[string]any) {
	for _, row := range rows {
		for _, c := range cols {
			v, _ := row[c].(string)
			row[c], row["has_"+c], row["secret_hidden"] = hiddenValue(v), v != "", true
		}
	}
}

// hiddenValue is what a viewer sees of a secret: nothing, or the server name of a web address,
// because the rest of an address often carries a key.
func hiddenValue(v string) string {
	if u, err := url.Parse(v); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" {
		return u.Scheme + "://" + u.Host
	}
	return ""
}

// searchCols are the columns ?q= looks in. Hidden ones are left out, or a search could guess them.
func (res *resource) searchCols(r *http.Request) []string {
	if showSecrets(r, res.Screen) {
		return res.Search
	}
	var out []string
	for _, c := range res.Search {
		if f := res.field(c); f == nil || !f.EditOnly {
			out = append(out, c)
		}
	}
	return out
}

// staffEditor lets through only a signed-in staff member whose role may edit the screen: no API key, whatever
// its access, and nobody who may only view.
func (a *API) staffEditor(screen string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := currentUser(r)
		if u == nil || u.APIKey {
			fail(w, http.StatusForbidden, "An API key cannot do this. Sign in to the panel.")
			return
		}
		if !u.can(screen, "edit") {
			fail(w, http.StatusForbidden, "Your role cannot open this.")
			return
		}
		next(w, r)
	}
}
