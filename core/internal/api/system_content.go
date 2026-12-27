package api

// Announcements (news cards in the portal), promotions (promo codes and the
// signup bonus) and branding (name, title, colour, logo and favicon).

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"anycall-switch/internal/clock"
	"anycall-switch/internal/currency"
	"anycall-switch/internal/money"
	"anycall-switch/internal/store"
)

var sysRePromoCode = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{2,31}$`)

func (a *API) contentResources() []*resource {
	return []*resource{
		{Path: "announcements", Table: "announcements", Screen: "system", HasCreated: true, Order: "pinned DESC, id DESC",
			Search: []string{"title", "message"},
			Fields: []field{
				{Name: "title", Kind: kStr, Required: true, Max: 120},
				{Name: "message", Kind: kStr, Required: true, Max: 4000},
				{Name: "tone", Kind: kEnum, Enum: []string{"info", "success", "warning"}, Filter: true},
				{Name: "link_url", Kind: kStr, Max: 255},
				{Name: "link_label", Kind: kStr, Max: 60},
				{Name: "audience", Kind: kEnum, Enum: []string{"customers", "resellers", "all"}, Filter: true},
				{Name: "status", Kind: kEnum, Enum: []string{"active", "archived"}, Filter: true},
				{Name: "pinned", Kind: kBool},
				{Name: "starts_at", Kind: kStr, Max: 40},
				{Name: "ends_at", Kind: kStr, Max: 40},
				{Name: "image", Kind: kStr, ReadOnly: true},
				{Name: "created_by", Kind: kStr, ReadOnly: true},
			},
			Check: func(ctx context.Context, r *http.Request, id int64, v map[string]any) error {
				if u, has := v["link_url"].(string); has && u != "" && !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
					return badInput("The link must start with https://")
				}
				// show from / hide after: a time (UTC) or a day; empty means no limit
				for _, k := range []string{"starts_at", "ends_at"} {
					raw, has := v[k]
					if !has {
						continue
					}
					t, msg := sysAnnounceTime(fmt.Sprint(raw), k == "ends_at")
					if msg != "" {
						return badInput("%s", msg)
					}
					if t == "" {
						v[k] = nil
					} else {
						v[k] = t
					}
				}
				st, _ := v["starts_at"].(string)
				en, _ := v["ends_at"].(string)
				if id > 0 && (st == "" || en == "") {
					var ost, oen sql.NullString
					a.DB.QueryRowContext(ctx, `SELECT DATE_FORMAT(starts_at,'%Y-%m-%d %H:%i:%s'), DATE_FORMAT(ends_at,'%Y-%m-%d %H:%i:%s') FROM announcements WHERE id=?`, id).Scan(&ost, &oen)
					if _, has := v["starts_at"]; !has {
						st = ost.String
					}
					if _, has := v["ends_at"]; !has {
						en = oen.String
					}
				}
				if st != "" && en != "" && en <= st {
					return badInput("Hide after must be later than Show from.")
				}
				return nil
			},
			OnSaved: func(ctx context.Context, id int64, old map[string]any) error {
				if old == nil {
					if u := sysCurrentUserCtx(ctx); u != nil {
						a.DB.ExecContext(ctx, `UPDATE announcements SET created_by=? WHERE id=?`, u.Username, id)
					}
				}
				return nil
			},
		},
		{Path: "promo-codes", Table: "promo_codes", Screen: "system", HasCreated: true, Search: []string{"code", "label"},
			Fields: []field{
				{Name: "code", Kind: kStr, Required: true, Max: 32},
				{Name: "label", Kind: kStr, Max: 120},
				{Name: "bonus_credit", Kind: kMoney},
				{Name: "max_uses", Kind: kInt},
				{Name: "active", Kind: kBool, Filter: true},
				{Name: "expires_on", Kind: kDate},
			},
			Check: func(ctx context.Context, r *http.Request, id int64, v map[string]any) error {
				if c, has := v["code"].(string); has {
					c = strings.ToUpper(c)
					v["code"] = c
					if id > 0 {
						var cur string
						a.DB.QueryRowContext(ctx, `SELECT code FROM promo_codes WHERE id=?`, id).Scan(&cur)
						if cur != c {
							return badInput("The code cannot change once it is made: it may already be shared. Make a new code instead.")
						}
					}
					if !sysRePromoCode.MatchString(c) {
						return badInput("A code is 3 to 32 letters, digits, - or _, like SPRING25.")
					}
				}
				if s, has := v["bonus_credit"].(string); has {
					if m, _ := money.Parse(s); m > currency.Limit(1000) {
						return badInput("The bonus credit can be at most %d.", currency.Limit(1000)/1000000)
					}
				}
				return nil
			},
		},
	}
}

func (a *API) contentRoutes(mux *http.ServeMux) {
	for _, res := range a.contentResources() {
		a.mount(mux, res)
	}
	g := a.guard
	mux.HandleFunc("GET /api/announcement-reads", g("system", a.announcementReads))
	mux.HandleFunc("GET /api/promo-stats", g("system", a.promoStats))
	mux.HandleFunc("GET /api/promo-codes/{id}/customers", g("system", a.promoCustomers))
	mux.HandleFunc("POST /api/branding/{kind}", g("system", a.brandUpload))
	mux.HandleFunc("DELETE /api/branding/{kind}", g("system", a.brandRemove))
	mux.HandleFunc("GET /api/brand/{kind}", a.brandFile)

	p := a.portalGuard
	mux.HandleFunc("POST /api/announcements/{id}/image", g("system", a.announceImageUpload))
	mux.HandleFunc("DELETE /api/announcements/{id}/image", g("system", a.announceImageRemove))
	mux.HandleFunc("GET /api/announcement-image/{name}", a.announceImageFile)
	mux.HandleFunc("GET /api/reseller/announcements", a.resellerGuard(a.resellerAnnouncements))
	mux.HandleFunc("GET /api/portal/announcements", p(a.portalAnnouncements))
	mux.HandleFunc("POST /api/portal/announcements/{id}/read", p(a.portalAnnouncementRead))
	mux.HandleFunc("POST /api/portal/promo", p(a.portalPromo))
}

func sysCurrentUserCtx(ctx context.Context) *adminUser {
	u, _ := ctx.Value(userKey).(*adminUser)
	return u
}

// ---------------------------------------------------------------- announcements

func (a *API) announcementReads(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT announcement_id, COUNT(*) FROM announcement_reads GROUP BY announcement_id`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var id, n int64
		rows.Scan(&id, &n)
		out[fmt.Sprint(id)] = n
	}
	ok(w, out)
}

func (a *API) portalAnnouncements(w http.ResponseWriter, r *http.Request) {
	cid := portalCustomer(r)
	rows, err := a.DB.QueryContext(r.Context(), `SELECT a.id, a.title, a.message, a.tone, a.link_url, a.link_label, a.pinned, a.created_at,
			EXISTS(SELECT 1 FROM announcement_reads x WHERE x.announcement_id=a.id AND x.customer_id=?), a.image
		FROM announcements a
		WHERE a.status='active' AND a.audience IN ('customers','all')
		  AND (a.starts_at IS NULL OR a.starts_at <= UTC_TIMESTAMP()) AND (a.ends_at IS NULL OR a.ends_at > UTC_TIMESTAMP())
		ORDER BY a.pinned DESC, a.id DESC LIMIT 20`, cid)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id int64
		var title, msg, tone, url, ll, img string
		var pinned, read bool
		var at time.Time
		if err := rows.Scan(&id, &title, &msg, &tone, &url, &ll, &pinned, &at, &read, &img); err != nil {
			serverError(w, err)
			return
		}
		list = append(list, map[string]any{"id": id, "title": title, "message": msg, "tone": tone, "link_url": url, "link_label": ll,
			"pinned": pinned, "read": read, "created_at": at.Format(time.RFC3339), "image_url": sysAnnounceImageURL(img)})
	}
	ok(w, list)
}

func (a *API) portalAnnouncementRead(w http.ResponseWriter, r *http.Request) {
	id, okid := pathID(w, r)
	if !okid {
		return
	}
	res, err := a.DB.ExecContext(r.Context(), `INSERT IGNORE INTO announcement_reads (announcement_id, customer_id)
		SELECT id, ? FROM announcements WHERE id=? AND status='active' AND audience IN ('customers','all')`, portalCustomer(r), id)
	if err != nil {
		serverError(w, err)
		return
	}
	n, _ := res.RowsAffected()
	ok(w, map[string]any{"ok": true, "marked": n})
}

// sysAnnounceTime reads a show/hide value: RFC 3339, 2027-01-31T14:05 or 2027-01-31 14:05 (UTC), or a day
// (the start of it, or the end of it for "hide after"). It returns "YYYY-MM-DD HH:MM:SS" or "" for none.
func sysAnnounceTime(v string, end bool) (string, string) {
	v = strings.TrimSpace(v)
	if v == "" || v == "<nil>" {
		return "", ""
	}
	for _, f := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if t, err := time.Parse(f, v); err == nil {
			return t.UTC().Format("2006-01-02 15:04:05"), ""
		}
	}
	if t, err := clock.Parse(v); err == nil {
		if end {
			t = clock.DayStart(t, 1).Add(-time.Second)
		}
		return t.UTC().Format("2006-01-02 15:04:05"), ""
	}
	return "", "Show from and Hide after must be a date and time, like 2027-01-31 14:05."
}

func (a *API) announceDir() string { return filepath.Join(a.DataDir, "announcements") }

func sysAnnounceImageURL(name string) string {
	if name == "" {
		return ""
	}
	return "/api/announcement-image/" + name
}

// announceImageUpload stores a picture for one announcement (PNG, JPEG, GIF or WEBP, up to 1 MB).
func (a *API) announceImageUpload(w http.ResponseWriter, r *http.Request) {
	id, okid := pathID(w, r)
	if !okid {
		return
	}
	ctx := r.Context()
	var old string
	if err := a.DB.QueryRowContext(ctx, `SELECT image FROM announcements WHERE id=?`, id).Scan(&old); err != nil {
		fail(w, http.StatusNotFound, "No such announcement.")
		return
	}
	var in struct {
		Data string `json:"data"`
	}
	if !sysReadJSONLarge(w, r, &in, 2<<20) {
		return
	}
	data := in.Data
	if i := strings.Index(data, ","); strings.HasPrefix(data, "data:") && i > 0 {
		data = data[i+1:]
	}
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil || len(b) == 0 {
		fail(w, http.StatusBadRequest, "The file could not be read.")
		return
	}
	if len(b) > 1<<20 {
		fail(w, http.StatusRequestEntityTooLarge, "The picture is larger than 1024 KB.")
		return
	}
	ext, _ := sysImageType(b, false)
	if ext == "" {
		fail(w, http.StatusUnsupportedMediaType, "Upload a PNG, JPEG, GIF or WEBP image. SVG is not accepted.")
		return
	}
	if err := os.MkdirAll(a.announceDir(), 0o750); err != nil {
		serverError(w, err)
		return
	}
	sum := sha256.Sum256(b)
	name := fmt.Sprintf("a%d-%s.%s", id, hex.EncodeToString(sum[:6]), ext)
	tmp := filepath.Join(a.announceDir(), name+".tmp")
	if err := os.WriteFile(tmp, b, 0o640); err != nil {
		serverError(w, err)
		return
	}
	if err := os.Rename(tmp, filepath.Join(a.announceDir(), name)); err != nil {
		serverError(w, err)
		return
	}
	a.DB.ExecContext(ctx, `UPDATE announcements SET image=? WHERE id=?`, name, id)
	if old != "" && old != name && filepath.Base(old) == old {
		os.Remove(filepath.Join(a.announceDir(), old))
	}
	a.audit(r, currentUser(r), "announcement_image", fmt.Sprint(id), name)
	ok(w, map[string]any{"image": name, "image_url": sysAnnounceImageURL(name)})
}

func (a *API) announceImageRemove(w http.ResponseWriter, r *http.Request) {
	id, okid := pathID(w, r)
	if !okid {
		return
	}
	var old string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT image FROM announcements WHERE id=?`, id).Scan(&old); err != nil {
		fail(w, http.StatusNotFound, "No such announcement.")
		return
	}
	a.DB.ExecContext(r.Context(), `UPDATE announcements SET image='' WHERE id=?`, id)
	if old != "" && filepath.Base(old) == old {
		os.Remove(filepath.Join(a.announceDir(), old))
	}
	a.audit(r, currentUser(r), "announcement_image_remove", fmt.Sprint(id), "")
	ok(w, map[string]any{"image": "", "image_url": ""})
}

var sysReAnnounceImage = regexp.MustCompile(`^a[0-9]+-[0-9a-f]{12}\.(png|jpg|gif|webp)$`)

// announceImageFile serves a picture by its hashed name (customers and resellers load it in their news cards).
func (a *API) announceImageFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !sysReAnnounceImage.MatchString(name) {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	b, err := os.ReadFile(filepath.Join(a.announceDir(), name))
	if err != nil {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	_, ctype := sysImageType(b, false)
	if ctype == "" {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	w.Header().Set("Cache-Control", "public, max-age=86400, immutable")
	w.Write(b)
}

// resellerAnnouncements: the news cards for the reseller panel (audience resellers or everyone).
func (a *API) resellerAnnouncements(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT id, title, message, tone, link_url, link_label, pinned, created_at, image FROM announcements
		WHERE status='active' AND audience IN ('resellers','all')
		  AND (starts_at IS NULL OR starts_at <= UTC_TIMESTAMP()) AND (ends_at IS NULL OR ends_at > UTC_TIMESTAMP())
		ORDER BY pinned DESC, id DESC LIMIT 20`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id int64
		var title, msg, tone, url, ll, img string
		var pinned bool
		var at time.Time
		if err := rows.Scan(&id, &title, &msg, &tone, &url, &ll, &pinned, &at, &img); err != nil {
			serverError(w, err)
			return
		}
		list = append(list, map[string]any{"id": id, "title": title, "message": msg, "tone": tone, "link_url": url, "link_label": ll,
			"pinned": pinned, "created_at": at.Format(time.RFC3339), "image_url": sysAnnounceImageURL(img)})
	}
	ok(w, list)
}

// ---------------------------------------------------------------- promotions

func (a *API) promoStats(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT promo_id, COUNT(*), COALESCE(SUM(amount),0) FROM promo_redemptions GROUP BY promo_id`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	per := map[string]map[string]any{}
	for rows.Next() {
		var id, n int64
		var sum []byte
		rows.Scan(&id, &n, &sum)
		m, _ := money.Parse(string(sum))
		per[fmt.Sprint(id)] = map[string]any{"uses": n, "credited": m.String()}
	}
	var bonusN int64
	var bonusSum []byte
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*), COALESCE(SUM(amount),0) FROM signup_bonus_paid`).Scan(&bonusN, &bonusSum)
	bs, _ := money.Parse(string(bonusSum))
	ok(w, map[string]any{"codes": per, "signup_bonus_paid": bonusN, "signup_bonus_total": bs.String()})
}

func (a *API) promoCustomers(w http.ResponseWriter, r *http.Request) {
	id, okid := pathID(w, r)
	if !okid {
		return
	}
	var code, lbl string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT code, label FROM promo_codes WHERE id=?`, id).Scan(&code, &lbl); err != nil {
		fail(w, http.StatusNotFound, "No such code.")
		return
	}
	rows, err := a.DB.QueryContext(r.Context(), `SELECT p.customer_id, `+custNameSQL("c", "p.customer_id")+`, COALESCE(c.email,''), COALESCE(c.status,'deleted'),
			COALESCE(c.balance,0), COALESCE(c.currency,''), p.amount, p.ip, p.created_at
		FROM promo_redemptions p LEFT JOIN customers c ON c.id=p.customer_id WHERE p.promo_id=? ORDER BY p.id DESC LIMIT 2000`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var cid int64
		var name, email, status, cur, ip string
		var bal, amt []byte
		var at time.Time
		if err := rows.Scan(&cid, &name, &email, &status, &bal, &cur, &amt, &ip, &at); err != nil {
			serverError(w, err)
			return
		}
		b, _ := money.Parse(string(bal))
		m, _ := money.Parse(string(amt))
		list = append(list, map[string]any{"customer_id": cid, "name": name, "email": email, "status": status, "balance": b.String(), "currency": cur,
			"amount": m.String(), "ip": ip, "created_at": at.Format(time.RFC3339)})
	}
	ok(w, map[string]any{"code": code, "label": lbl, "count": len(list), "customers": list})
}

// portalPromo: a customer enters a promo code once and gets its bonus credit.
func (a *API) portalPromo(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if a.portalLim.blocked(ip) {
		fail(w, http.StatusTooManyRequests, "Too many wrong codes. Wait 15 minutes and try again.")
		return
	}
	var in struct{ Code string }
	if !readJSON(w, r, &in) {
		return
	}
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	ctx := r.Context()
	cid := portalCustomer(r)
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	var id int64
	var bonusRaw []byte
	var maxUses int64
	var active bool
	var expires sql.NullTime
	err = tx.QueryRowContext(ctx, `SELECT id, bonus_credit, max_uses, active, expires_on FROM promo_codes WHERE code=? FOR UPDATE`, code).Scan(&id, &bonusRaw, &maxUses, &active, &expires)
	if err == sql.ErrNoRows || (err == nil && (!active || (expires.Valid && expires.Time.Before(clock.Date(time.Now()))))) {
		// The portal's one code box tries a promo code first and then a voucher, so an unused voucher code
		// lands here on every voucher redemption: it is not a wrong guess and must not count toward the
		// shared code/login lockout.
		var isVoucher int
		_ = tx.QueryRowContext(ctx, `SELECT 1 FROM vouchers WHERE code=? AND used_by IS NULL`, normVoucher(in.Code)).Scan(&isVoucher)
		if isVoucher != 1 {
			a.portalLim.fail(ip)
		}
		fail(w, http.StatusBadRequest, "That promo code is not valid.")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	var used, mine int64
	tx.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(customer_id=?),0) FROM promo_redemptions WHERE promo_id=?`, cid, id).Scan(&used, &mine)
	if mine > 0 {
		fail(w, http.StatusConflict, "You already used this promo code.")
		return
	}
	if maxUses > 0 && used >= maxUses {
		fail(w, http.StatusConflict, "This promo code has been used up.")
		return
	}
	bonus, _ := money.Parse(string(bonusRaw))
	if _, err := tx.ExecContext(ctx, `INSERT INTO promo_redemptions (promo_id, customer_id, amount, ip) VALUES (?,?,?,?)`, id, cid, bonus.String(), trimTo(ip, 64)); err != nil {
		dbError(w, err)
		return
	}
	after := money.Micro(0)
	if bonus > 0 {
		if _, after, err = creditTx(ctx, tx, cid, bonus, "bonus", "Promo code "+code, "portal", true); err != nil {
			serverError(w, err)
			return
		}
	} else {
		var b []byte
		tx.QueryRowContext(ctx, `SELECT balance FROM customers WHERE id=?`, cid).Scan(&b)
		after, _ = money.Parse(string(b))
	}
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	a.portalLim.clear(ip)
	msg := "Promo code applied."
	if bonus > 0 {
		msg = "Promo code applied: " + money2(bonus) + " added to your balance."
	}
	ok(w, map[string]any{"message": msg, "amount": bonus.String(), "balance": after.String()})
}

// ---------------------------------------------------------------- branding

var sysBrandKinds = map[string]struct {
	setting string
	maxSize int
	ico     bool
}{
	"logo":    {"brand_logo", 1 << 20, false},
	"favicon": {"brand_favicon", 256 << 10, true},
}

// imageType sniffs the bytes. SVG is refused: it can carry script.
func sysImageType(b []byte, ico bool) (string, string) {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "png", "image/png"
	case bytes.HasPrefix(b, []byte{0xFF, 0xD8, 0xFF}):
		return "jpg", "image/jpeg"
	case bytes.HasPrefix(b, []byte("GIF87a")) || bytes.HasPrefix(b, []byte("GIF89a")):
		return "gif", "image/gif"
	case len(b) > 12 && bytes.Equal(b[:4], []byte("RIFF")) && bytes.Equal(b[8:12], []byte("WEBP")):
		return "webp", "image/webp"
	case ico && bytes.HasPrefix(b, []byte{0, 0, 1, 0}):
		return "ico", "image/x-icon"
	}
	return "", ""
}

func (a *API) brandDir() string { return filepath.Join(a.DataDir, "brand") }

func (a *API) brandUpload(w http.ResponseWriter, r *http.Request) {
	kind, known := sysBrandKinds[r.PathValue("kind")]
	if !known {
		fail(w, http.StatusNotFound, "Upload a logo or a favicon.")
		return
	}
	var in struct {
		Data string `json:"data"` // base64, optionally a data: URL
	}
	if !sysReadJSONLarge(w, r, &in, 2<<20) {
		return
	}
	data := in.Data
	if i := strings.Index(data, ","); strings.HasPrefix(data, "data:") && i > 0 {
		data = data[i+1:]
	}
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil || len(b) == 0 {
		fail(w, http.StatusBadRequest, "The file could not be read.")
		return
	}
	if len(b) > kind.maxSize {
		fail(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("The file is larger than %d KB.", kind.maxSize>>10))
		return
	}
	ext, _ := sysImageType(b, kind.ico)
	if ext == "" {
		msg := "Upload a PNG, JPEG, GIF or WEBP image. SVG is not accepted."
		if kind.ico {
			msg = "Upload a PNG, JPEG, GIF, WEBP or ICO image. SVG is not accepted."
		}
		fail(w, http.StatusUnsupportedMediaType, msg)
		return
	}
	if err := os.MkdirAll(a.brandDir(), 0o750); err != nil {
		serverError(w, err)
		return
	}
	sum := sha256.Sum256(b)
	name := r.PathValue("kind") + "-" + hex.EncodeToString(sum[:6]) + "." + ext
	tmp := filepath.Join(a.brandDir(), name+".tmp")
	if err := os.WriteFile(tmp, b, 0o640); err != nil {
		serverError(w, err)
		return
	}
	if err := os.Rename(tmp, filepath.Join(a.brandDir(), name)); err != nil {
		serverError(w, err)
		return
	}
	ctx := r.Context()
	var old string
	a.DB.QueryRowContext(ctx, `SELECT v FROM settings WHERE k=?`, kind.setting).Scan(&old)
	if _, err := a.DB.ExecContext(ctx, `INSERT INTO settings (k, v) VALUES (?, ?) ON DUPLICATE KEY UPDATE v=VALUES(v)`, kind.setting, name); err != nil {
		serverError(w, err)
		return
	}
	if old != "" && old != name && filepath.Base(old) == old {
		os.Remove(filepath.Join(a.brandDir(), old))
	}
	a.audit(r, currentUser(r), "brand_upload", r.PathValue("kind"), name)
	set, _ := store.Settings(ctx, a.DB)
	ok(w, a.brandView(set))
}

func (a *API) brandRemove(w http.ResponseWriter, r *http.Request) {
	kind, known := sysBrandKinds[r.PathValue("kind")]
	if !known {
		fail(w, http.StatusNotFound, "Remove a logo or a favicon.")
		return
	}
	ctx := r.Context()
	var old string
	a.DB.QueryRowContext(ctx, `SELECT v FROM settings WHERE k=?`, kind.setting).Scan(&old)
	a.DB.ExecContext(ctx, `INSERT INTO settings (k, v) VALUES (?, '') ON DUPLICATE KEY UPDATE v=''`, kind.setting)
	if old != "" && filepath.Base(old) == old {
		os.Remove(filepath.Join(a.brandDir(), old))
	}
	a.audit(r, currentUser(r), "brand_remove", r.PathValue("kind"), "")
	set, _ := store.Settings(ctx, a.DB)
	ok(w, a.brandView(set))
}

// brandFile serves the uploaded logo or favicon to anyone (sign-in screens need it).
func (a *API) brandFile(w http.ResponseWriter, r *http.Request) {
	kind, known := sysBrandKinds[r.PathValue("kind")]
	if !known {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	var name string
	a.DB.QueryRowContext(r.Context(), `SELECT v FROM settings WHERE k=?`, kind.setting).Scan(&name)
	if name == "" || filepath.Base(name) != name {
		fail(w, http.StatusNotFound, "No file uploaded.")
		return
	}
	b, err := os.ReadFile(filepath.Join(a.brandDir(), name))
	if err != nil {
		fail(w, http.StatusNotFound, "No file uploaded.")
		return
	}
	_, ctype := sysImageType(b, kind.ico)
	if ctype == "" {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Write(b)
}

// brandView is what /api/brand and the Branding page show.
func (a *API) brandView(set map[string]string) map[string]any {
	out := map[string]any{"name": set["company_name"], "version": a.Version, "title": set["brand_title"], "accent": set["brand_accent"],
		"support_email": set["support_email"], "logo_url": "", "favicon_url": "", "translate": translateOn(set), "signup": signupOn(set),
		"timezone": clock.Name(), "currency": currency.Code()}
	if v := set["brand_logo"]; v != "" {
		out["logo_url"] = "/api/brand/logo?v=" + strings.TrimSuffix(v, filepath.Ext(v))
	}
	if v := set["brand_favicon"]; v != "" {
		out["favicon_url"] = "/api/brand/favicon?v=" + strings.TrimSuffix(v, filepath.Ext(v))
	}
	return out
}
