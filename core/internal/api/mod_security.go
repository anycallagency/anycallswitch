package api

import "net/http"

func init() {
	// days of sign-in events and ended sessions kept for Account Security (0 keeps them forever)
	settingKeys["security_log_keep_days"] = "int0"
}

// securityRoutes: security lists, groups, caller-ID pools, account security. Owned by the security module.
func (a *API) securityRoutes(mux *http.ServeMux) {
	g := a.guard
	const s = "security"
	// lists: callerid-block, callerid-allow, calling-block, npanxx-allow, npanxx-block, pool
	mux.HandleFunc("GET /api/security/lists/{kind}", g(s, a.secEntryList))
	mux.HandleFunc("POST /api/security/lists/{kind}", g(s, a.secEntryCreate))
	mux.HandleFunc("POST /api/security/lists/{kind}/batch", g(s, a.secEntryBatch))
	mux.HandleFunc("POST /api/security/lists/{kind}/import", g(s, a.secEntryImport))
	mux.HandleFunc("GET /api/security/lists/{kind}/{id}", g(s, a.secEntryGet))
	mux.HandleFunc("PATCH /api/security/lists/{kind}/{id}", g(s, a.secEntryUpdate))
	mux.HandleFunc("DELETE /api/security/lists/{kind}/{id}", g(s, a.secEntryDelete))
	// groups and the plans / customers they apply to
	mux.HandleFunc("GET /api/security/groups/{kind}", g(s, a.secGroupList))
	mux.HandleFunc("POST /api/security/groups/{kind}", g(s, a.secGroupSave))
	mux.HandleFunc("GET /api/security/groups/{kind}/{id}", g(s, a.secGroupGet))
	mux.HandleFunc("PATCH /api/security/groups/{kind}/{id}", g(s, a.secGroupSave))
	mux.HandleFunc("DELETE /api/security/groups/{kind}/{id}", g(s, a.secGroupDelete))
	mux.HandleFunc("GET /api/security/group-options/{kind}", g(s, a.secGroupOptions))
	// named caller-ID pools
	mux.HandleFunc("GET /api/security/pools", g(s, a.secPoolList))
	mux.HandleFunc("POST /api/security/pools", g(s, a.secPoolSave))
	mux.HandleFunc("GET /api/security/pools/{id}", g(s, a.secPoolGet))
	mux.HandleFunc("PATCH /api/security/pools/{id}", g(s, a.secPoolSave))
	mux.HandleFunc("DELETE /api/security/pools/{id}", g(s, a.secPoolDelete))
	mux.HandleFunc("GET /api/security/pool-options", g(s, a.secPoolOptions))
	// screening switches per list: global, plan and customer
	mux.HandleFunc("GET /api/security/policy/{kind}", g(s, a.secPolicyGet))
	mux.HandleFunc("PUT /api/security/policy/{kind}", g(s, a.secPolicyPut))
	mux.HandleFunc("DELETE /api/security/policy/{kind}/{scope}/{sid}", g(s, a.secPolicyDelete))
	// account security
	mux.HandleFunc("GET /api/security/overview", g(s, a.secOverview))
	mux.HandleFunc("GET /api/security/activity", g(s, a.secActivity))
	mux.HandleFunc("GET /api/security/sessions", g(s, a.secSessions))
	mux.HandleFunc("POST /api/security/sessions/{id}/revoke", g(s, a.secRevoke))
	mux.HandleFunc("POST /api/security/sessions/revoke-all", g(s, a.secRevokeAll))
	mux.HandleFunc("GET /api/security/account/{actor}/{id}", g(s, a.secAccount))
	mux.HandleFunc("POST /api/security/account/{actor}/{id}/revoke-all", g(s, a.secAccountRevokeAll))
	// reports
	mux.HandleFunc("GET /api/security/cdr-failed", g("cdrs", a.cdrFailed))
	mux.HandleFunc("GET /api/security/cdr-blocked", g("cdrs", a.cdrBlocked))
}
