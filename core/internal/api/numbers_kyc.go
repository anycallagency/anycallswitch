package api

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// KYC: some numbers may only be used once staff have checked who the customer is. The customer sends
// their use case and documents from the portal; staff approve or reject them. A KYC number bought or
// given to a customer stays reserved until staff activate it: it never goes live by itself.

const (
	kycMaxFile  = 10 << 20
	kycMaxFiles = 10
)

var kycTypes = map[string]string{
	".pdf": "application/pdf", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif", ".webp": "image/webp",
	".doc": "application/msword", ".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
}

// kycDir is where documents are kept: inside the data directory, never the web root.
func (a *API) kycDir(custID int64) string {
	return filepath.Join(a.DataDir, "kyc", strconv.FormatInt(custID, 10))
}

func (a *API) kycStatus(r *http.Request, custID int64) string {
	st := "none"
	a.DB.QueryRowContext(r.Context(), `SELECT status FROM kyc_submissions WHERE customer_id=?`, custID).Scan(&st)
	return st
}

func (a *API) kycDocs(r *http.Request, custID int64) []map[string]any {
	docs, err := queryRows(r.Context(), a.DB, `SELECT id, original_name, mime, size_bytes, created_at FROM kyc_documents WHERE customer_id=? ORDER BY id`, custID)
	if err != nil {
		return []map[string]any{}
	}
	for _, d := range docs {
		d["size_bytes"] = num(d["size_bytes"])
	}
	return docs
}

// ---------------------------------------------------------------- portal

func (a *API) portalKYC(w http.ResponseWriter, r *http.Request) {
	cid := portalCustomer(r)
	sub, _ := queryRows(r.Context(), a.DB, `SELECT status, use_case, business_name, business_details, contact, decision_note, submitted_at, reviewed_at
		FROM kyc_submissions WHERE customer_id=?`, cid)
	var reserved int64
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM dids WHERE customer_id=? AND status='reserved'`, cid).Scan(&reserved)
	out := map[string]any{"status": "none", "submission": nil, "documents": a.kycDocs(r, cid), "reserved": reserved,
		"max_files": kycMaxFiles, "max_mb": kycMaxFile >> 20, "types": "PDF, JPG, PNG, GIF, WEBP, DOC, DOCX"}
	if len(sub) == 1 {
		out["status"], out["submission"] = sub[0]["status"], sub[0]
	}
	ok(w, out)
}

// kycLocked: documents cannot change while staff look at them or after approval.
func (a *API) kycLocked(w http.ResponseWriter, r *http.Request, cid int64) bool {
	switch a.kycStatus(r, cid) {
	case "submitted":
		fail(w, http.StatusConflict, "Your KYC is being checked. You can change it if it is rejected.")
		return true
	case "approved":
		fail(w, http.StatusConflict, "Your KYC is already approved.")
		return true
	}
	return false
}

func (a *API) portalKYCUpload(w http.ResponseWriter, r *http.Request) {
	cid := portalCustomer(r)
	if a.kycLocked(w, r, cid) {
		return
	}
	var n int
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM kyc_documents WHERE customer_id=?`, cid).Scan(&n)
	if n >= kycMaxFiles {
		fail(w, http.StatusBadRequest, fmt.Sprintf("You can keep at most %d documents. Remove one first.", kycMaxFiles))
		return
	}
	// the portal takes JSON only, so the file comes base64-encoded: {"name": "...", "data": "..."}
	var in struct {
		Name string `json:"name"`
		Data string `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, kycMaxFile*4/3+(64<<10))).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, fmt.Sprintf("Choose a file of at most %d MB.", kycMaxFile>>20))
		return
	}
	hdrName := strings.TrimSpace(in.Name)
	ext := strings.ToLower(filepath.Ext(hdrName))
	mime, okT := kycTypes[ext]
	if !okT {
		fail(w, http.StatusBadRequest, "Send a PDF, JPG, PNG, GIF, WEBP, DOC or DOCX file.")
		return
	}
	if i := strings.Index(in.Data, ","); i >= 0 && strings.HasPrefix(in.Data, "data:") {
		in.Data = in.Data[i+1:]
	}
	data, err := base64.StdEncoding.DecodeString(in.Data)
	if err != nil || len(data) == 0 {
		fail(w, http.StatusBadRequest, "The file is empty or could not be read.")
		return
	}
	if len(data) > kycMaxFile {
		fail(w, http.StatusBadRequest, fmt.Sprintf("The file is larger than %d MB.", kycMaxFile>>20))
		return
	}
	// the content must match the name: a picture is a picture, a PDF is a PDF
	sniff := http.DetectContentType(data)
	switch {
	case strings.HasPrefix(mime, "image/") && !strings.HasPrefix(sniff, mime):
		fail(w, http.StatusBadRequest, "The file is not the picture its name says.")
		return
	case mime == "application/pdf" && sniff != "application/pdf":
		fail(w, http.StatusBadRequest, "The file is not a PDF.")
		return
	case ext == ".docx" && sniff != "application/zip":
		fail(w, http.StatusBadRequest, "The file is not a Word document.")
		return
	case ext == ".doc" && !strings.HasPrefix(string(data), "\xd0\xcf\x11\xe0"):
		fail(w, http.StatusBadRequest, "The file is not a Word document.")
		return
	}
	rnd := make([]byte, 16)
	rand.Read(rnd)
	stored := hex.EncodeToString(rnd) + ext
	dir := a.kycDir(cid)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		serverError(w, err)
		return
	}
	if err := os.WriteFile(filepath.Join(dir, stored), data, 0o600); err != nil {
		serverError(w, err)
		return
	}
	name := filepath.Base(hdrName)
	name = strings.Map(func(c rune) rune {
		if c < 32 || c == '"' || c == '\\' || c == '/' {
			return '_'
		}
		return c
	}, name)
	if len(name) > 150 {
		name = name[len(name)-150:]
	}
	res, err := a.DB.ExecContext(r.Context(), `INSERT INTO kyc_documents (customer_id, original_name, stored_name, mime, size_bytes) VALUES (?,?,?,?,?)`,
		cid, name, stored, mime, len(data))
	if err != nil {
		os.Remove(filepath.Join(dir, stored))
		serverError(w, err)
		return
	}
	id, _ := res.LastInsertId()
	ok(w, map[string]any{"id": id, "original_name": name, "size_bytes": len(data)})
}

func (a *API) portalKYCDelete(w http.ResponseWriter, r *http.Request) {
	cid := portalCustomer(r)
	id, okID := pathID(w, r)
	if !okID || a.kycLocked(w, r, cid) {
		return
	}
	var stored string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT stored_name FROM kyc_documents WHERE id=? AND customer_id=?`, id, cid).Scan(&stored); err != nil {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	if _, err := a.DB.ExecContext(r.Context(), `DELETE FROM kyc_documents WHERE id=? AND customer_id=?`, id, cid); err != nil {
		serverError(w, err)
		return
	}
	os.Remove(filepath.Join(a.kycDir(cid), filepath.Base(stored)))
	ok(w, map[string]bool{"ok": true})
}

func (a *API) portalKYCDownload(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	a.sendKYCDoc(w, r, id, portalCustomer(r))
}

func (a *API) portalKYCSubmit(w http.ResponseWriter, r *http.Request) {
	cid := portalCustomer(r)
	var in struct {
		UseCase         string `json:"use_case"`
		BusinessName    string `json:"business_name"`
		BusinessDetails string `json:"business_details"`
		Contact         string `json:"contact"`
	}
	if !readJSON(w, r, &in) || a.kycLocked(w, r, cid) {
		return
	}
	in.UseCase, in.BusinessDetails = strings.TrimSpace(in.UseCase), strings.TrimSpace(in.BusinessDetails)
	if in.UseCase == "" || in.BusinessDetails == "" {
		fail(w, http.StatusBadRequest, "Tell us how you will use the number and about your business.")
		return
	}
	if len(in.UseCase) > 4000 || len(in.BusinessDetails) > 4000 {
		fail(w, http.StatusBadRequest, "Please keep each answer under 4000 characters.")
		return
	}
	var docs int
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM kyc_documents WHERE customer_id=?`, cid).Scan(&docs)
	if docs == 0 {
		fail(w, http.StatusBadRequest, "Add at least one document first, like an ID or a company registration.")
		return
	}
	if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO kyc_submissions (customer_id, status, use_case, business_name, business_details, contact, submitted_at)
		VALUES (?, 'submitted', ?, ?, ?, ?, UTC_TIMESTAMP())
		ON DUPLICATE KEY UPDATE status='submitted', use_case=VALUES(use_case), business_name=VALUES(business_name), business_details=VALUES(business_details),
			contact=VALUES(contact), decision_note='', reviewed_by='', reviewed_at=NULL, submitted_at=UTC_TIMESTAMP()`,
		cid, in.UseCase, numTrim(strings.TrimSpace(in.BusinessName), 160), in.BusinessDetails, numTrim(strings.TrimSpace(in.Contact), 160)); err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"ok": true, "status": "submitted"})
}

// ---------------------------------------------------------------- staff

func (a *API) kycList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sw, sa := custScope(r, "k.customer_id")
	subs, err := queryRows(ctx, a.DB, `SELECT k.customer_id, c.name AS customer_name, c.email, k.status, k.use_case, k.business_name, k.business_details,
			k.contact, k.decision_note, k.reviewed_by, k.reviewed_at, k.submitted_at,
			(SELECT COUNT(*) FROM dids d WHERE d.customer_id=k.customer_id AND d.status='reserved') AS reserved_numbers
		FROM kyc_submissions k JOIN customers c ON c.id=k.customer_id WHERE 1=1`+sw+`
		ORDER BY k.status='submitted' DESC, k.submitted_at DESC LIMIT 500`, sa...)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, s := range subs {
		s["reserved_numbers"] = num(s["reserved_numbers"])
		s["documents"] = a.kycDocs(r, intOf(s["customer_id"]))
	}
	sw2, sa2 := custScope(r, "d.customer_id")
	reserved, err := queryRows(ctx, a.DB, `SELECT d.id, d.number, d.number_type, d.customer_id, c.name AS customer_name, c.email,
			COALESCE(k.status,'none') AS kyc_status, d.reserved_at,
			(SELECT COUNT(*) FROM did_orders o WHERE o.did_id=d.id AND o.customer_id=d.customer_id AND o.action='buy' AND o.created_at>=d.reserved_at - INTERVAL 1 MINUTE) AS paid
		FROM dids d JOIN customers c ON c.id=d.customer_id LEFT JOIN kyc_submissions k ON k.customer_id=d.customer_id
		WHERE d.status='reserved'`+sw2+` ORDER BY d.reserved_at`, sa2...)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, x := range reserved {
		x["paid"] = num(x["paid"]) > 0
	}
	ok(w, map[string]any{"submissions": subs, "reserved_pending": reserved})
}

// kycDecide approves or rejects a customer's KYC. Approving also activates the KYC numbers the
// customer holds reserved now: that is staff's decision, made here. Numbers bought later wait again.
func (a *API) kycDecide(w http.ResponseWriter, r *http.Request) {
	cid, okID := pathID(w, r)
	if !okID {
		return
	}
	var in struct {
		Decision string `json:"decision"`
		Note     string `json:"note"`
		Activate *bool  `json:"activate_reserved"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !a.ownsCustomer(r, cid) {
		fail(w, http.StatusNotFound, "Customer not found.")
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	status := map[string]string{"approve": "approved", "reject": "rejected"}[in.Decision]
	if status == "" {
		fail(w, http.StatusBadRequest, "Choose approve or reject.")
		return
	}
	if status == "rejected" && in.Note == "" {
		fail(w, http.StatusBadRequest, "Write the reason. The customer sees it.")
		return
	}
	u := currentUser(r)
	by := ""
	if u != nil {
		by = u.Username
	}
	res, err := a.DB.ExecContext(r.Context(), `UPDATE kyc_submissions SET status=?, decision_note=?, reviewed_by=?, reviewed_at=UTC_TIMESTAMP() WHERE customer_id=?`,
		status, numTrim(in.Note, 500), by, cid)
	if err != nil {
		serverError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, http.StatusNotFound, "This customer has not sent KYC.")
		return
	}
	activated := 0
	if status == "approved" && (in.Activate == nil || *in.Activate) {
		rows, _ := queryRows(r.Context(), a.DB, `SELECT id FROM dids WHERE customer_id=? AND status='reserved'`, cid)
		for _, x := range rows {
			if _, err := a.activateNumber(r.Context(), intOf(x["id"]), by, "KYC approved."); err == nil {
				activated++
			}
		}
	}
	a.audit(r, u, "kyc_"+in.Decision, fmt.Sprintf("customers #%d", cid), in.Note)
	var name, email string
	a.DB.QueryRowContext(r.Context(), `SELECT name, email FROM customers WHERE id=?`, cid).Scan(&name, &email)
	if email != "" && a.Notify != nil {
		body := fmt.Sprintf("Hello %s,\n\nYour identity check (KYC) is approved.", name)
		if activated > 0 {
			body += fmt.Sprintf(" %d reserved number(s) now work.", activated)
		}
		if status == "rejected" {
			body = fmt.Sprintf("Hello %s,\n\nYour identity check (KYC) was not approved: %s\nYou can send it again from My Numbers.", name, in.Note)
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			a.Notify.Email(ctx, email, "Your KYC check", body+"\n")
		}()
	}
	msg := "KYC " + status + "."
	if activated > 0 {
		msg += fmt.Sprintf(" %d reserved number(s) activated.", activated)
	}
	ok(w, map[string]any{"ok": true, "status": status, "activated": activated, "message": msg})
}

func (a *API) kycNudge(w http.ResponseWriter, r *http.Request) {
	cid, okID := pathID(w, r)
	if !okID {
		return
	}
	if !a.ownsCustomer(r, cid) {
		fail(w, http.StatusNotFound, "Customer not found.")
		return
	}
	var name, email string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT name, email FROM customers WHERE id=?`, cid).Scan(&name, &email); err != nil || email == "" {
		fail(w, http.StatusBadRequest, "This customer has no email address.")
		return
	}
	if a.Notify == nil {
		fail(w, http.StatusServiceUnavailable, "Email is not set up.")
		return
	}
	if err := a.Notify.Email(r.Context(), email, "Please complete your KYC",
		fmt.Sprintf("Hello %s,\n\nYou hold a number that needs an identity check (KYC) before it can take calls.\nOpen My Numbers in your portal, add your documents and send the form.\n", name)); err != nil {
		fail(w, http.StatusBadGateway, "The email could not be sent: "+err.Error())
		return
	}
	a.audit(r, currentUser(r), "kyc_nudge", fmt.Sprintf("customers #%d", cid), "")
	ok(w, map[string]any{"ok": true, "message": "Reminder sent."})
}

func (a *API) kycDownload(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var cid int64
	if err := a.DB.QueryRowContext(r.Context(), `SELECT customer_id FROM kyc_documents WHERE id=?`, id).Scan(&cid); err != nil || !a.ownsCustomer(r, cid) {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	a.audit(r, currentUser(r), "kyc_document", fmt.Sprintf("kyc document #%d", id), "")
	a.sendKYCDoc(w, r, id, cid)
}

// sendKYCDoc streams one document of one customer, never as a page the browser could run.
func (a *API) sendKYCDoc(w http.ResponseWriter, r *http.Request, id, cid int64) {
	var name, stored, mime string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT original_name, stored_name, mime FROM kyc_documents WHERE id=? AND customer_id=?`, id, cid).
		Scan(&name, &stored, &mime); err != nil {
		if err == sql.ErrNoRows {
			fail(w, http.StatusNotFound, "Not found.")
			return
		}
		serverError(w, err)
		return
	}
	f, err := os.Open(filepath.Join(a.kycDir(cid), filepath.Base(stored)))
	if err != nil {
		fail(w, http.StatusNotFound, "The file is missing on the server.")
		return
	}
	defer f.Close()
	h := w.Header()
	h.Set("Content-Type", mime)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	h.Set("Cache-Control", "private, no-store")
	disp := "attachment"
	if strings.HasPrefix(mime, "image/") || mime == "application/pdf" {
		disp = "inline"
	}
	h.Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disp, strings.Map(func(c rune) rune {
		if c > 126 || c < 32 || c == '"' || c == ';' {
			return '_'
		}
		return c
	}, name)))
	io.Copy(w, f)
}
