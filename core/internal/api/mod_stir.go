package api

import "net/http"

// stirRoutes: STIR/SHAKEN, servers, security center, abuse, deletion requests. Owned by the stir module.
func (a *API) stirRoutes(mux *http.ServeMux) {
	g := a.guard
	// STIR/SHAKEN
	mux.HandleFunc("GET /api/stir/overview", g("stir", a.stirOverview))
	mux.HandleFunc("PUT /api/stir/settings", g("stir", a.stirSettings))
	mux.HandleFunc("PUT /api/stir/trunks/{id}", g("stir", a.stirTrunk))
	mux.HandleFunc("GET /api/stir/keys", g("stir", a.stirKeys))
	mux.HandleFunc("POST /api/stir/keys", g("stir", a.stirKeyUpload))
	mux.HandleFunc("POST /api/stir/keys/generate", g("stir", a.stirKeyGenerate))
	mux.HandleFunc("POST /api/stir/keys/check", g("stir", a.stirKeyCheck))
	mux.HandleFunc("POST /api/stir/keys/purge", g("stir", a.stirKeyPurge))
	mux.HandleFunc("POST /api/stir/keys/{id}/activate", g("stir", a.stirKeyActivate))
	mux.HandleFunc("DELETE /api/stir/keys/{id}", g("stir", a.stirKeyDelete))
	mux.HandleFunc("GET /api/stir/certs", g("stir", a.stirCerts))
	mux.HandleFunc("POST /api/stir/certs", g("stir", a.stirCertAdd))
	mux.HandleFunc("POST /api/stir/certs/test", g("stir", a.stirCertTest))
	mux.HandleFunc("PUT /api/stir/certs/{id}", g("stir", a.stirCertUpdate))
	mux.HandleFunc("POST /api/stir/certs/{id}/activate", g("stir", a.stirCertActivate))
	mux.HandleFunc("DELETE /api/stir/certs/{id}", g("stir", a.stirCertDelete))
	mux.HandleFunc("GET /api/stir/cas", g("stir", a.stirCAs))
	mux.HandleFunc("POST /api/stir/cas", g("stir", a.stirCAAdd))
	mux.HandleFunc("DELETE /api/stir/cas/{id}", g("stir", a.stirCADelete))
	mux.HandleFunc("GET /api/stir/tns", g("stir", a.stirTNs))
	mux.HandleFunc("POST /api/stir/tns", g("stir", a.stirTNCreate))
	mux.HandleFunc("POST /api/stir/tns/import", g("stir", a.stirTNImport))
	mux.HandleFunc("PUT /api/stir/tns/{id}", g("stir", a.stirTNUpdate))
	mux.HandleFunc("DELETE /api/stir/tns/{id}", g("stir", a.stirTNDelete))
	mux.HandleFunc("POST /api/stir/identity-test", g("stir", a.stirIdentityTest))
	mux.HandleFunc("POST /api/stir/verify", g("stir", a.stirVerify))
	mux.HandleFunc("GET /api/stir/verifications", g("stir", a.stirVerifications))
	mux.HandleFunc("GET /api/stir/sign-log", g("stir", a.stirSignLog))
	// the certificate address (x5u) verifiers download from; certificates are public
	mux.HandleFunc("GET /stir/cert/{name}", a.stirCertPublic)

	// system
	mux.HandleFunc("GET /api/system/servers", g("system", a.systemServers))
	mux.HandleFunc("GET /api/system/security-center", g("system", a.securityCenter))
	mux.HandleFunc("POST /api/system/security-center/unban", g("system", a.unban))
	mux.HandleFunc("POST /api/system/security-center/ban", g("system", a.scBan))
	mux.HandleFunc("GET /api/system/security-center/trusted", g("system", a.scTrusted))
	mux.HandleFunc("POST /api/system/security-center/trusted", g("system", a.scTrustedAdd))
	mux.HandleFunc("DELETE /api/system/security-center/trusted/{id}", g("system", a.scTrustedDelete))

	// abuse reports: public form plus staff triage
	mux.HandleFunc("GET /abuse", a.abuseForm)
	mux.HandleFunc("POST /api/public/abuse", a.abusePublic)
	mux.HandleFunc("GET /api/abuse", g("system", a.abuseList))
	mux.HandleFunc("GET /api/abuse/{id}", g("system", a.abuseGet))
	mux.HandleFunc("PUT /api/abuse/{id}", g("system", a.abuseUpdate))
	mux.HandleFunc("GET /api/abuse/{id}/calls", g("system", a.abuseCalls))
	mux.HandleFunc("GET /api/abuse/{id}/evidence", g("system", a.abuseEvidence))
	mux.HandleFunc("POST /api/abuse/{id}/evidence", g("system", a.abuseEvidenceAdd))

	// account deletion requests
	mux.HandleFunc("GET /api/deletion-requests", g("system", a.deletionList))
	mux.HandleFunc("POST /api/deletion-requests/{id}/approve", g("system", a.deletionDecide(true)))
	mux.HandleFunc("POST /api/deletion-requests/{id}/reject", g("system", a.deletionDecide(false)))
	p := a.portalGuard
	mux.HandleFunc("GET /api/portal/deletion-request", p(a.portalDeletionGet))
	mux.HandleFunc("POST /api/portal/deletion-request", p(a.portalDeletionCreate))
	mux.HandleFunc("POST /api/portal/deletion-request/cancel", p(a.portalDeletionCancel))
}
