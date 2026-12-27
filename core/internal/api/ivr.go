package api

// Voice menus (IVR) of incoming numbers: list, builder, save, copy, delete. The flow itself (steps, checks,
// the walk through it) is package ivr; ivr_audio.go has the recordings, ivr_simulate.go the simulator.
// Staff work for a customer they name (customer_id); a customer works on what is theirs. An id that belongs
// to somebody else is answered like one that does not exist.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"anycall-switch/internal/ivr"
	"anycall-switch/internal/store"
)

const (
	maxIVRs    = 100 // per customer
	maxIVRName = 80
	// All IVRs of a customer are read together to see what is missing, so their size is kept small.
	maxFlowBytes  = 64 << 10 // one IVR as it is stored
	maxFlowsBytes = 1 << 20  // all IVRs of a customer
	stockReads    = 2        // such reads of one customer at the same time
)

func (a *API) ivrRoutes(mux *http.ServeMux) {
	both := func(method, path string, h dhandler) {
		mux.HandleFunc(method+" /api/"+path, a.guard("numbers", func(w http.ResponseWriter, r *http.Request) { h(w, r, dscope{r: r}) }))
		mux.HandleFunc(method+" /api/portal/"+path, a.portalGuard(func(w http.ResponseWriter, r *http.Request) { h(w, r, dscope{cust: portalCustomer(r), r: r}) }))
	}
	both("GET", "ivrs", a.ivrList)
	both("POST", "ivrs", a.ivrCreate)
	both("POST", "ivrs/simulate", a.ivrSimulate)
	both("GET", "ivrs/{id}", a.ivrGet)
	both("PUT", "ivrs/{id}", a.ivrSave)
	both("DELETE", "ivrs/{id}", a.ivrDelete)
	both("POST", "ivrs/{id}/duplicate", a.ivrDuplicate)

	both("GET", "ivr-audio", a.ivrAudioList)
	both("POST", "ivr-audio", a.ivrAudioUpload)
	both("PUT", "ivr-audio/{id}", a.ivrAudioRename)
	both("DELETE", "ivr-audio/{id}", a.ivrAudioDelete)
	both("GET", "ivr-audio/{id}/play", a.ivrAudioPlay)

	both("GET", "voicemails", a.vmList)
	both("GET", "voicemails/{id}/audio", a.vmAudio)
	both("PUT", "voicemails/{id}", a.vmHeard)
	both("DELETE", "voicemails/{id}", a.vmDelete)
	both("POST", "voicemails/delete", a.vmDeleteMany)

	// Asterisk's side: the random token of the recording is the password
	mux.HandleFunc("GET /api/ivr/audio/{id}/{file}", a.ivrAudioForCall)
}

// base is the address the caller's API paths start with.
func (s dscope) base() string {
	if s.cust > 0 {
		return "/api/portal/"
	}
	return "/api/"
}

// ivrCustomer is the customer a new thing is made for: a customer's own account, or the one staff named.
func (a *API) ivrCustomer(ctx context.Context, s dscope, given int64) (int64, error) {
	if s.cust > 0 {
		return s.cust, nil
	}
	if given <= 0 {
		return 0, badInput("Choose a customer.")
	}
	return given, s.mayUse(ctx, a.DB, given)
}

// forCustomer runs fn in a transaction that holds the customer's row. Changes of IVRs and recordings go
// through it one at a time, so what fn checked is still true when it writes.
func (a *API) forCustomer(ctx context.Context, cust int64, fn func(tx *sql.Tx) error) error {
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := tx.QueryRowContext(ctx, `SELECT id FROM customers WHERE id=? FOR UPDATE`, cust).Scan(&cust); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return badInput("Customer not found.")
		}
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// conflict is a refusal with 409; problems, when there are some, go with it.
type conflict struct {
	msg      string
	problems []ivr.Problem
}

func (c conflict) Error() string { return c.msg }

func (a *API) ivrError(w http.ResponseWriter, err error) {
	var c conflict
	switch {
	case errors.Is(err, sql.ErrNoRows):
		fail(w, http.StatusNotFound, "Not found.")
	case errors.As(err, &c):
		out := map[string]any{"error": c.msg}
		if len(c.problems) > 0 {
			out["problems"] = c.problems
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusConflict)
		json.NewEncoder(w).Encode(out)
	default:
		a.writeError(w, err)
	}
}

// ---------------------------------------------------------------- what a customer has

type ivrInfo struct {
	id       int64
	name     string
	enabled  bool
	flow     *ivr.Flow
	numbers  []string // numbers whose calls go here
	updated  time.Time
	custID   int64
	customer string
	rev      int
}

type ivrSIP struct {
	id                 int64
	user, name, status string
}

type ivrClip struct {
	id      int64
	name    string
	seconds int
}

// ivrStock is everything of one customer a flow can point at.
type ivrStock struct {
	sip   map[int64]ivrSIP
	clips map[int64]ivrClip
	texts map[string]int64 // ivr.TextKey -> the recording made from the text
	ivrs  map[int64]*ivrInfo
}

func readFlow(id int64, raw string) *ivr.Flow {
	f, err := ivr.Parse([]byte(raw))
	if err != nil {
		log.Printf("ivr #%d: %v", id, err)
		return &ivr.Flow{}
	}
	return f
}

// ivrStockOf loads what a customer has. q is the transaction that is about to write; without one, use
// readStock.
func ivrStockOf(ctx context.Context, q store.Querier, cust int64) (*ivrStock, error) {
	st := &ivrStock{sip: map[int64]ivrSIP{}, clips: map[int64]ivrClip{}, texts: map[string]int64{}, ivrs: map[int64]*ivrInfo{}}
	each := func(query string, read func(rows *sql.Rows) error) error {
		rows, err := q.QueryContext(ctx, query, cust)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := read(rows); err != nil {
				return err
			}
		}
		return rows.Err()
	}
	if err := each(`SELECT id, username, description, status FROM sip_accounts WHERE customer_id=?`, func(rows *sql.Rows) error {
		var x ivrSIP
		err := rows.Scan(&x.id, &x.user, &x.name, &x.status)
		st.sip[x.id] = x
		return err
	}); err != nil {
		return nil, err
	}
	if err := each(`SELECT id, name, text_key, seconds FROM ivr_audio WHERE customer_id=?`, func(rows *sql.Rows) error {
		var x ivrClip
		var key string
		err := rows.Scan(&x.id, &x.name, &key, &x.seconds)
		if key == "" {
			st.clips[x.id] = x
		} else {
			st.texts[key] = x.id
		}
		return err
	}); err != nil {
		return nil, err
	}
	if err := each(`SELECT id, name, enabled, flow FROM ivrs WHERE customer_id=?`, func(rows *sql.Rows) error {
		x := &ivrInfo{custID: cust, numbers: []string{}}
		var raw string
		if err := rows.Scan(&x.id, &x.name, &x.enabled, &raw); err != nil {
			return err
		}
		x.flow = readFlow(x.id, raw)
		st.ivrs[x.id] = x
		return nil
	}); err != nil {
		return nil, err
	}
	return st, each(`SELECT ivr_id, number FROM dids WHERE dest_type='ivr' AND ivr_id IS NOT NULL AND customer_id=? ORDER BY number`, func(rows *sql.Rows) error {
		var id int64
		var number string
		err := rows.Scan(&id, &number)
		if x := st.ivrs[id]; x != nil {
			x.numbers = append(x.numbers, number)
		}
		return err
	})
}

// readStock is ivrStockOf for what only reads. A customer who opens the page many times at once waits in
// line here, instead of filling the memory of the whole switch.
func (a *API) readStock(ctx context.Context, cust int64) (*ivrStock, error) {
	v, _ := a.stockTurns.LoadOrStore(cust, make(chan struct{}, stockReads))
	turn := v.(chan struct{})
	select {
	case turn <- struct{}{}:
		defer func() { <-turn }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return ivrStockOf(ctx, a.DB, cust)
}

// follow lists the IVRs a caller can reach from f, the flow of IVR self.
func (st *ivrStock) follow(self int64, f *ivr.Flow) map[int64]bool {
	seen := map[int64]bool{}
	var visit func(f *ivr.Flow)
	visit = func(f *ivr.Flow) {
		for _, m := range f.Refs().Menus {
			if seen[m] {
				continue
			}
			seen[m] = true
			if x := st.ivrs[m]; x != nil && m != self {
				visit(x.flow)
			}
		}
	}
	visit(f)
	return seen
}

// liveNumbers are the numbers whose callers can come to an IVR, directly or through other IVRs.
func (st *ivrStock) liveNumbers(id int64) []string {
	out := []string{}
	for _, x := range st.ivrs {
		if len(x.numbers) > 0 && (x.id == id || st.follow(x.id, x.flow)[id]) {
			out = append(out, x.numbers...)
		}
	}
	slices.Sort(out)
	return out
}

// problems adds to the flow's own problems what is wrong with the things it uses. self is the IVR the flow
// belongs to (0 for a new one).
func (st *ivrStock) problems(self int64, f *ivr.Flow) []ivr.Problem {
	out := f.Problems()
	for i := range f.Steps {
		s := &f.Steps[i]
		add := func(text string) { out = append(out, ivr.Problem{Step: s.ID, Text: s.Name() + ": " + text}) }
		for _, m := range s.Members {
			if _, has := st.sip[m]; !has {
				add("a SIP account it rings does not exist any more.")
				break
			}
		}
		if id := s.Prompt.AudioID; id > 0 {
			if _, has := st.clips[id]; !has {
				add("its recording does not exist any more. Choose another one.")
			}
		} else if t := strings.TrimSpace(s.Prompt.Text); t != "" && st.texts[ivr.TextKey(t)] == 0 {
			add("the text has no voice yet. Save the IVR to try again, or choose a recording.")
		}
		if m := s.MenuID; m > 0 && m != self {
			// two IVRs that lead to each other are switched on one after the other
			if x := st.ivrs[m]; x == nil {
				add("the IVR it goes to does not exist any more.")
			} else if !x.enabled && !(self > 0 && st.follow(m, x.flow)[self]) {
				add(fmt.Sprintf("the IVR %q it goes to is switched off.", x.name))
			}
		}
	}
	return out
}

// foreign finds the first thing in f that is not the customer's. What the saved flow already had is let
// through: it was theirs once and is gone now, which problems reports.
func (st *ivrStock) foreign(f, saved *ivr.Flow) error {
	was := saved.Refs()
	for i := range f.Steps {
		s := &f.Steps[i]
		for _, m := range s.Members {
			if _, has := st.sip[m]; !has && !slices.Contains(was.SIP, m) {
				return badInput("%s: that SIP account does not exist. Choose another one.", s.Name())
			}
		}
		if id := s.Prompt.AudioID; id > 0 {
			if _, has := st.clips[id]; !has && !slices.Contains(was.Audio, id) {
				return badInput("%s: that recording does not exist. Choose another one.", s.Name())
			}
		}
		if m := s.MenuID; m > 0 && st.ivrs[m] == nil && !slices.Contains(was.Menus, m) {
			return badInput("%s: that IVR does not exist. Choose another one.", s.Name())
		}
	}
	return nil
}

func ivrExists(ctx context.Context, q store.Querier, cust, id int64) error {
	err := q.QueryRowContext(ctx, `SELECT id FROM ivrs WHERE id=? AND customer_id=?`, id, cust).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return badInput("Choose an IVR of the same customer.")
	}
	return err
}

// checkNumberIVR says whether a number of the customer can send its calls to an IVR: it and every IVR it
// leads to must be switched on and complete.
func checkNumberIVR(ctx context.Context, q store.Querier, cust, id int64) error {
	st, err := ivrStockOf(ctx, q, cust)
	if err != nil {
		return err
	}
	x := st.ivrs[id]
	if x == nil {
		return badInput("Choose an IVR of the same customer.")
	}
	ids := []int64{id}
	for m := range st.follow(id, x.flow) {
		if m != id {
			ids = append(ids, m)
		}
	}
	for _, m := range ids {
		y := st.ivrs[m]
		if y == nil {
			continue // a problem of the IVR that leads there
		}
		if !y.enabled {
			return badInput("The IVR %q is switched off. Switch it on first.", y.name)
		}
		if p := st.problems(m, y.flow); len(p) > 0 {
			return badInput("The IVR %q is not ready for calls. %s", y.name, p[0].Text)
		}
	}
	return nil
}

// ---------------------------------------------------------------- list, get

// ivrLoad reads one IVR the person may see; anything else is sql.ErrNoRows.
func (a *API) ivrLoad(ctx context.Context, q store.Querier, s dscope, id int64) (*ivrInfo, error) {
	where, args := s.filter("i.customer_id")
	x := &ivrInfo{id: id}
	var raw string
	err := q.QueryRowContext(ctx, `SELECT i.customer_id, COALESCE(c.name,''), i.name, i.enabled, i.flow, i.rev, i.updated_at
		FROM ivrs i LEFT JOIN customers c ON c.id=i.customer_id WHERE i.id=?`+where, append([]any{id}, args...)...).
		Scan(&x.custID, &x.customer, &x.name, &x.enabled, &raw, &x.rev, &x.updated)
	if err != nil {
		return nil, err
	}
	x.flow = readFlow(id, raw)
	return x, nil
}

func (a *API) ivrList(w http.ResponseWriter, r *http.Request, s dscope) {
	ctx, qv := r.Context(), r.URL.Query()
	where, args := s.filter("i.customer_id")
	if s.cust == 0 {
		mf := newMF(qv).in("customer_id", "i.customer_id", mfID)
		if mf.refuse(w) {
			return
		}
		where, args = where+mf.sql, append(args, mf.args...)
	}
	if q := strings.TrimSpace(qv.Get("q")); q != "" {
		or := "i.name LIKE ?"
		args = append(args, "%"+q+"%")
		if s.cust == 0 {
			or, args = or+" OR c.name LIKE ?", append(args, "%"+q+"%")
		}
		if n := cleanNumber(q); n != "" {
			or, args = or+" OR i.id IN (SELECT ivr_id FROM dids WHERE dest_type='ivr' AND number LIKE ?)", append(args, "%"+n+"%")
		}
		where += " AND (" + or + ")"
	}
	from := ` FROM ivrs i LEFT JOIN customers c ON c.id=i.customer_id WHERE 1=1` + where
	var total int64
	if err := a.DB.QueryRowContext(ctx, `SELECT COUNT(*)`+from, args...).Scan(&total); err != nil {
		serverError(w, err)
		return
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT i.id, i.customer_id, COALESCE(c.name,''), i.updated_at`+from+` ORDER BY i.name, i.id LIMIT ? OFFSET ?`,
		append(args, clampInt(qv.Get("limit"), 50, 1, 200), clampInt(qv.Get("offset"), 0, 0, 1<<30))...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	var list []*ivrInfo
	var custs []int64
	for rows.Next() {
		x := &ivrInfo{}
		if err := rows.Scan(&x.id, &x.custID, &x.customer, &x.updated); err != nil {
			serverError(w, err)
			return
		}
		list = append(list, x)
		if !slices.Contains(custs, x.custID) {
			custs = append(custs, x.custID)
		}
	}
	rows.Close()
	found := map[int64]map[string]any{}
	for _, c := range custs { // one customer after the other: what they have is not kept in memory together
		st, err := a.readStock(ctx, c)
		if err != nil {
			serverError(w, err)
			return
		}
		for _, x := range list {
			y := st.ivrs[x.id]
			if y == nil {
				continue // somebody else's, or deleted a moment ago
			}
			found[x.id] = map[string]any{"id": x.id, "customer_id": x.custID, "customer": x.customer, "name": y.name, "enabled": y.enabled,
				"steps": len(y.flow.Steps), "problems": len(st.problems(x.id, y.flow)), "numbers": y.numbers, "updated_at": x.updated}
		}
	}
	out := []map[string]any{}
	for _, x := range list {
		if row := found[x.id]; row != nil {
			out = append(out, row)
		}
	}
	ok(w, map[string]any{"rows": out, "total": total})
}

func (a *API) ivrGet(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	a.ivrShow(w, r, s, id, nil)
}

// ivrShow answers with one IVR and everything the builder offers for it.
func (a *API) ivrShow(w http.ResponseWriter, r *http.Request, s dscope, id int64, warnings []string) {
	ctx := r.Context()
	x, err := a.ivrLoad(ctx, a.DB, s, id)
	if err != nil {
		a.ivrError(w, err)
		return
	}
	st, err := a.readStock(ctx, x.custID)
	if err != nil {
		serverError(w, err)
		return
	}
	numbers := []string{}
	if y := st.ivrs[id]; y != nil {
		numbers = y.numbers
	}
	if x.flow.Steps == nil {
		x.flow.Steps = []ivr.Step{}
	}
	sips, ivrs, clips := []map[string]any{}, []map[string]any{}, []map[string]any{}
	for _, y := range sorted(st.sip, func(y ivrSIP) string { return y.user }) {
		sips = append(sips, map[string]any{"id": y.id, "username": y.user, "name": y.name, "status": y.status})
	}
	for _, y := range sorted(st.ivrs, func(y *ivrInfo) string { return y.name }) {
		if y.id != id {
			ivrs = append(ivrs, map[string]any{"id": y.id, "name": y.name, "enabled": y.enabled})
		}
	}
	for _, y := range sorted(st.clips, func(y ivrClip) string { return y.name }) {
		clips = append(clips, map[string]any{"id": y.id, "name": y.name, "seconds": y.seconds, "url": s.clipURL(y.id)})
	}
	set, _ := store.Settings(ctx, a.DB)
	reason := a.noVoiceFor(ctx, set, s, x.custID)
	out := map[string]any{
		"ivr": map[string]any{"id": id, "customer_id": x.custID, "customer": x.customer, "name": x.name, "enabled": x.enabled, "rev": x.rev,
			"flow": x.flow, "problems": st.problems(id, x.flow), "numbers": numbers, "updated_at": x.updated},
		"choices": map[string]any{"sip": sips, "ivrs": ivrs, "audio": clips},
		"tts":     map[string]any{"available": reason == "", "reason": reason},
	}
	if len(warnings) > 0 {
		out["warnings"] = warnings
	}
	ok(w, out)
}

// sorted returns the values of m by name, without looking at upper and lower case.
func sorted[T any](m map[int64]T, name func(T) string) []T {
	ids := make([]int64, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b int64) int {
		if c := strings.Compare(strings.ToLower(name(m[a])), strings.ToLower(name(m[b]))); c != 0 {
			return c
		}
		return int(a - b)
	})
	out := make([]T, len(ids))
	for i, id := range ids {
		out[i] = m[id]
	}
	return out
}

// ---------------------------------------------------------------- create, save, copy, delete

func ivrName(s string) (string, error) {
	s = strings.TrimSpace(strings.ToValidUTF8(s, ""))
	if s == "" {
		return "", badInput("Give the IVR a name.")
	}
	if utf8.RuneCountInString(s) > maxIVRName {
		return "", badInput("Keep the name under %d characters.", maxIVRName+1)
	}
	return s, nil
}

const (
	textGreeting = "Hello and welcome. Press 1 to talk to us, or press 2 to leave a message."
	textLeave    = "Please leave a message after the tone. Press the hash key when you are done."
	textClosed   = "Hello. We are closed at the moment. Please leave a message after the tone. Press the hash key when you are done."
)

// ivrTemplate is the flow a new IVR starts with. sip is the account that rings; 0 leaves it to choose. The
// office hours go by the clock of tz, the time zone of the person's browser.
func ivrTemplate(name string, sip int64, tz string) (*ivr.Flow, error) {
	ring := ivr.Step{ID: "s2", Type: ivr.SIP, X: 360, Y: 40, Links: map[string]string{ivr.LinkNext: "s3"}}
	if sip > 0 {
		ring.Members = []int64{sip}
	}
	message := ivr.Step{ID: "s3", Type: ivr.Voicemail, X: 680, Y: 180, Prompt: ivr.Prompt{Text: textLeave}}
	switch name {
	case "", "menu":
		menu := ivr.Step{ID: "s1", Type: ivr.Digits, X: 40, Y: 120, Prompt: ivr.Prompt{Text: textGreeting},
			Links: map[string]string{"1": "s2", "2": "s3", ivr.LinkNoKey: "s3", ivr.LinkBadKey: "s3"}}
		return &ivr.Flow{Entry: "s1", Steps: []ivr.Step{menu, ring, message}}, nil
	case "hours":
		week := map[string][][2]string{}
		for _, d := range ivr.Days[:5] {
			week[d] = [][2]string{{"09:00", "17:00"}}
		}
		if _, err := time.LoadLocation(tz); err != nil || tz == "Local" {
			tz = "" // a zone only the browser knows: UTC, which the step shows
		}
		hours := ivr.Step{ID: "s1", Type: ivr.Hours, X: 40, Y: 120, TZ: tz, Week: week, Links: map[string]string{ivr.LinkOpen: "s2", ivr.LinkClosed: "s4"}}
		closed := ivr.Step{ID: "s4", Type: ivr.Voicemail, X: 360, Y: 320, Prompt: ivr.Prompt{Text: textClosed}}
		return &ivr.Flow{Entry: "s1", Steps: []ivr.Step{hours, ring, message, closed}}, nil
	case "empty":
		return &ivr.Flow{Steps: []ivr.Step{}}, nil
	}
	return nil, badInput("Start from: menu, hours or empty.")
}

func (a *API) ivrCreate(w http.ResponseWriter, r *http.Request, s dscope) {
	var in struct {
		CustomerID int64  `json:"customer_id"`
		Name       string `json:"name"`
		Template   string `json:"template"`
		TZ         string `json:"tz"` // for the template with office hours
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	cust, err := a.ivrCustomer(ctx, s, in.CustomerID)
	if err != nil {
		a.ivrError(w, err)
		return
	}
	name, err := ivrName(in.Name)
	if err != nil {
		a.ivrError(w, err)
		return
	}
	if err := ivrRoom(ctx, a.DB, cust); err != nil { // before a voice is made for nothing
		a.ivrError(w, err)
		return
	}
	var sip int64
	a.DB.QueryRowContext(ctx, `SELECT id FROM sip_accounts WHERE customer_id=? AND status='active' ORDER BY id LIMIT 1`, cust).Scan(&sip)
	f, err := ivrTemplate(in.Template, sip, strings.TrimSpace(in.TZ))
	if err == nil {
		err = f.Clean()
	}
	if err != nil {
		a.ivrError(w, err)
		return
	}
	a.makeVoices(ctx, s, cust, f.Refs().Texts)
	id, err := a.ivrInsert(ctx, cust, name, f, true)
	if err != nil {
		a.ivrError(w, err)
		return
	}
	a.dlAudit(s, "ivr.create", fmt.Sprintf("ivr:%d", id), fmt.Sprintf("customer #%d", cust))
	ok(w, map[string]any{"id": id})
}

func ivrRoom(ctx context.Context, q store.Querier, cust int64) error {
	var n int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM ivrs WHERE customer_id=?`, cust).Scan(&n); err != nil {
		return err
	}
	if n >= maxIVRs {
		return conflict{msg: fmt.Sprintf("An account can have up to %d IVRs. Delete one first.", maxIVRs)}
	}
	return nil
}

// storedFlow is a flow the way it is saved.
func storedFlow(f *ivr.Flow) (string, error) {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // one "<" would take six bytes
	if err := enc.Encode(f); err != nil {
		return "", err
	}
	raw := strings.TrimSpace(b.String())
	if len(raw) > maxFlowBytes {
		return "", badInput("This IVR is too large to save. Shorten its texts, or move a part of it to another IVR.")
	}
	return raw, nil
}

// flowRoom checks what the IVRs of a customer take together when the flow of IVR id becomes raw.
func flowRoom(ctx context.Context, q store.Querier, cust, id int64, raw string) error {
	var others int
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(LENGTH(flow)),0) FROM ivrs WHERE customer_id=? AND id<>?`, cust, id).Scan(&others); err != nil {
		return err
	}
	if others+len(raw) > maxFlowsBytes {
		return conflict{msg: "The IVRs of this account are too large together. Shorten their texts, or delete one that is not used."}
	}
	return nil
}

// ivrInsert stores a new IVR. It is switched on only when on is set and nothing is missing.
func (a *API) ivrInsert(ctx context.Context, cust int64, name string, f *ivr.Flow, on bool) (int64, error) {
	raw, err := storedFlow(f)
	if err != nil {
		return 0, err
	}
	var id int64
	err = a.forCustomer(ctx, cust, func(tx *sql.Tx) error {
		if err := ivrRoom(ctx, tx, cust); err != nil {
			return err
		}
		if err := flowRoom(ctx, tx, cust, 0, raw); err != nil {
			return err
		}
		if on {
			st, err := ivrStockOf(ctx, tx, cust)
			if err != nil {
				return err
			}
			on = len(st.problems(0, f)) == 0
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO ivrs (customer_id, name, enabled, flow, created_at, updated_at) VALUES (?,?,?,?,UTC_TIMESTAMP(),UTC_TIMESTAMP())`,
			cust, name, on, raw)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

const errOldRev = "Somebody else saved this IVR while you were working on it. Open it again to see the new version."

func (a *API) ivrSave(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	var in struct {
		Name    string          `json:"name"`
		Enabled any             `json:"enabled"` // true/false, or 1/0 like other records
		Rev     int             `json:"rev"`
		Flow    json.RawMessage `json:"flow"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	old, err := a.ivrLoad(ctx, a.DB, s, id)
	if err != nil {
		a.ivrError(w, err)
		return
	}
	name, err := ivrName(in.Name)
	if err != nil {
		a.ivrError(w, err)
		return
	}
	if len(in.Flow) == 0 || string(in.Flow) == "null" {
		fail(w, http.StatusBadRequest, "Send the whole flow.")
		return
	}
	f, err := ivr.Parse(in.Flow)
	if err != nil {
		fail(w, http.StatusBadRequest, "The flow cannot be read.")
		return
	}
	if err := f.Clean(); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if in.Rev != old.rev {
		a.ivrError(w, conflict{msg: errOldRev})
		return
	}
	st, err := a.readStock(ctx, old.custID)
	if err == nil {
		err = st.foreign(f, old.flow)
	}
	if err != nil {
		a.ivrError(w, err)
		return
	}
	raw, err := storedFlow(f)
	if err != nil {
		a.ivrError(w, err)
		return
	}
	on := in.Enabled == float64(1) || truthy(in.Enabled)
	warnings := []string{}
	// Before the transaction: the provider can be slow, and a voice that was made is kept whatever happens next.
	if why := a.makeVoices(ctx, s, old.custID, f.Refs().Texts); why != "" {
		warnings = append(warnings, why)
	}
	err = a.forCustomer(ctx, old.custID, func(tx *sql.Tx) error {
		st, err := ivrStockOf(ctx, tx, old.custID)
		if err != nil {
			return err
		}
		if err := st.foreign(f, old.flow); err != nil {
			return err
		}
		if err := flowRoom(ctx, tx, old.custID, id, raw); err != nil {
			return err
		}
		live := st.liveNumbers(id)
		problems := st.problems(id, f)
		switch {
		case on && len(problems) > 0 && len(live) > 0:
			// callers would run into it at once; what they hear now stays
			msg := "Not saved: calls to " + someOf(live) + " use this IVR, and it is not complete."
			if len(warnings) > 0 {
				msg += " " + strings.Join(warnings, " ")
			}
			return conflict{msg: msg, problems: problems}
		case on && len(problems) > 0:
			on = false
			warnings = append(warnings, "Saved, but switched off because of the problems. Solve them, then switch it on.")
		case !on && len(live) > 0:
			warnings = append(warnings, "This IVR is switched off. Calls to "+someOf(live)+" that come here are not answered.")
		}
		res, err := tx.ExecContext(ctx, `UPDATE ivrs SET name=?, enabled=?, flow=?, rev=rev+1, updated_at=UTC_TIMESTAMP() WHERE id=? AND customer_id=? AND rev=?`,
			name, on, raw, id, old.custID, in.Rev)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return conflict{msg: errOldRev}
		}
		return nil
	})
	if err != nil {
		a.ivrError(w, err)
		return
	}
	a.dlAudit(s, "ivr.save", fmt.Sprintf("ivr:%d", id), fmt.Sprintf("%d steps", len(f.Steps)))
	a.ivrShow(w, r, s, id, warnings)
}

// someOf names up to five things of a list.
func someOf(list []string) string {
	if len(list) > 5 {
		return strings.Join(list[:5], ", ") + fmt.Sprintf(" and %d more", len(list)-5)
	}
	return strings.Join(list, ", ")
}

func (a *API) ivrDuplicate(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	ctx := r.Context()
	x, err := a.ivrLoad(ctx, a.DB, s, id)
	if err != nil {
		a.ivrError(w, err)
		return
	}
	const copied = " (copy)"
	dup, err := a.ivrInsert(ctx, x.custID, trimTo(x.name, maxIVRName-len(copied))+copied, x.flow, false)
	if err != nil {
		a.ivrError(w, err)
		return
	}
	a.dlAudit(s, "ivr.create", fmt.Sprintf("ivr:%d", dup), fmt.Sprintf("copy of ivr:%d", id))
	ok(w, map[string]any{"id": dup})
}

func (a *API) ivrDelete(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	ctx := r.Context()
	x, err := a.ivrLoad(ctx, a.DB, s, id)
	if err != nil {
		a.ivrError(w, err)
		return
	}
	err = a.forCustomer(ctx, x.custID, func(tx *sql.Tx) error {
		st, err := ivrStockOf(ctx, tx, x.custID)
		if err != nil {
			return err
		}
		cur := st.ivrs[id]
		if cur == nil {
			return sql.ErrNoRows
		}
		var used []string
		if len(cur.numbers) > 0 {
			used = append(used, "the numbers "+someOf(cur.numbers))
		}
		var others []string
		for _, y := range sorted(st.ivrs, func(y *ivrInfo) string { return y.name }) {
			if y.id != id && slices.Contains(y.flow.Refs().Menus, id) {
				others = append(others, y.name)
			}
		}
		if len(others) > 0 {
			used = append(used, "the IVRs "+someOf(others))
		}
		if len(used) > 0 {
			return conflict{msg: "This IVR is used by " + strings.Join(used, " and ") + ". Send those calls somewhere else first."}
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM ivrs WHERE id=? AND customer_id=?`, id, x.custID)
		return err
	})
	if err != nil {
		a.ivrError(w, err)
		return
	}
	a.dlAudit(s, "ivr.delete", fmt.Sprintf("ivr:%d", id), fmt.Sprintf("customer #%d", x.custID))
	ok(w, map[string]bool{"ok": true})
}
