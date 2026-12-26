package api

// Log in as customer: staff open a customer's portal already signed in, to see exactly what the customer sees.
// The session is short (1 hour), is named "Staff: <user>" on the customer's Security page, and is audited.

import (
	"net/http"
	"strconv"
	"time"
)

const staffPortalTTL = time.Hour

func (a *API) portalLoginAs(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, http.StatusBadRequest, "Unknown customer.")
		return
	}
	// staff limited to their own customers may only open those customers' portals
	if !a.ownsCustomer(r, id) {
		fail(w, http.StatusNotFound, "Unknown customer.")
		return
	}
	var name, status string
	var portal bool
	if err := a.DB.QueryRowContext(r.Context(), `SELECT name, status, portal_enabled FROM customers WHERE id=?`, id).Scan(&name, &status, &portal); err != nil {
		fail(w, http.StatusNotFound, "Unknown customer.")
		return
	}
	if !portal {
		fail(w, http.StatusConflict, "The portal is off for this customer. Turn it on under Portal first.")
		return
	}
	if status != "active" {
		fail(w, http.StatusConflict, "This customer is disabled, so the portal is closed to them. Enable the customer first.")
		return
	}
	u := currentUser(r)
	who := "staff"
	if u != nil {
		who = u.Username
	}
	token := newToken()
	if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO portal_sessions (token_hash, customer_id, ip, user_agent, last_seen, expires_at) VALUES (?,?,?,?,UTC_TIMESTAMP(),?)`,
		hashToken(token), id, clientIP(r), trimTo("Staff: "+who, 200), time.Now().UTC().Add(staffPortalTTL)); err != nil {
		serverError(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: portalCookie, Value: token, Path: "/", HttpOnly: true, Secure: isHTTPS(r),
		SameSite: http.SameSiteStrictMode, MaxAge: int(staffPortalTTL.Seconds())})
	a.audit(r, u, "portal_login_as", name, "customer "+strconv.FormatInt(id, 10))
	ok(w, map[string]any{"url": "/portal/", "expires_in": int(staffPortalTTL.Seconds())})
}
