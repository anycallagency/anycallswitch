package api

// Recordings of the IVRs: files a customer uploads, and prompts made from text by the ElevenLabs voice of
// AI → Setup. A text is made into speech once per customer: a later save finds the recording by its key.

import (
	"bytes"
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net/http"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"anycall-switch/internal/dialer"
	"anycall-switch/internal/ivr"
	"anycall-switch/internal/store"
)

const (
	maxIVRAudio    = 200   // uploaded recordings per customer
	maxVoicesDay   = 100   // new texts per customer in 24 hours
	maxVoiceChars  = 10000 // their characters: the switch owner pays the provider for each
	maxVoiceQueue  = 5     // saves of one customer that wait for voices
	voiceAllowance = 3 * time.Minute
	uploadWait     = 30 * time.Second // for the turn of a sound file
)

// defVoiceChars is ivr_voice_chars_day when it is not set: what all customers together may have read out in 24 hours.
const defVoiceChars = 100000

var errVoicesUsedUp = badInput("No more texts can be read out today. Upload a recording, or try again tomorrow.")

// voiceWait is how long a save waits for the voices. They are finished and kept after that too.
var voiceWait = 25 * time.Second

func (s dscope) clipURL(id int64) string { return fmt.Sprintf("%sivr-audio/%d/play", s.base(), id) }

// ---------------------------------------------------------------- text to speech

// voiceGate lets one save at a time make voices for a customer.
type voiceGate struct {
	turn     chan struct{}
	waiting  atomic.Int32
	failedAt time.Time // guarded by turn
	why      string
}

// noVoice says why texts cannot be read out, or "" when they can. Customers are not told how the switch is set up.
func noVoice(set map[string]string, s dscope) string {
	voice := set["ai_default_voice"]
	switch {
	case set["elevenlabs_api_key"] != "" && voice != "" && !strings.Contains(voice, ":"): // "x:y" is a voice of Any Call
		return ""
	case s.portal():
		return "Texts cannot be read out on this switch. Upload a recording instead."
	case set["elevenlabs_api_key"] == "":
		return "Texts cannot be read out: add the ElevenLabs API key on AI Setup, or upload a recording."
	}
	return "Texts cannot be read out: choose an ElevenLabs voice as the default voice on AI Setup, or upload a recording."
}

// noVoiceFor is noVoice for a customer's IVR. A customer makes voices, which the switch owner pays for, once
// there is a number or money on the account; staff decide for themselves.
func (a *API) noVoiceFor(ctx context.Context, set map[string]string, s dscope, cust int64) string {
	if why := noVoice(set, s); why != "" || !s.portal() {
		return why
	}
	var may bool
	if err := a.DB.QueryRowContext(ctx, `SELECT c.balance + IF(c.billing='postpaid', c.credit_limit, 0) > 0 OR EXISTS (SELECT 1 FROM dids d WHERE d.customer_id=c.id)
		FROM customers c WHERE c.id=?`, cust).Scan(&may); err != nil {
		log.Printf("ivr: voices of customer %d: %v", cust, err)
	}
	if !may {
		return "Texts are read out once your account has a number or a balance. Until then, upload a recording instead."
	}
	return ""
}

// missingVoices are the texts the customer has no recording of yet.
func missingVoices(ctx context.Context, q store.Querier, cust int64, texts []string) ([]string, error) {
	var out []string
	for _, t := range texts {
		var id int64
		err := q.QueryRowContext(ctx, `SELECT id FROM ivr_audio WHERE customer_id=? AND text_key=? LIMIT 1`, cust, ivr.TextKey(t)).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			out = append(out, t)
		} else if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// makeVoices makes the recordings the texts still need. It returns a sentence for the person when some are
// missing afterwards; that never stops a save, the prompts are then listed as problems.
func (a *API) makeVoices(ctx context.Context, s dscope, cust int64, texts []string) string {
	todo, err := missingVoices(ctx, a.DB, cust, texts)
	if err != nil {
		log.Printf("ivr: texts of customer %d: %v", cust, err)
		return "The texts could not be read out. Save again in a moment."
	}
	if len(todo) == 0 {
		return ""
	}
	set, err := store.Settings(ctx, a.DB)
	if err != nil {
		log.Printf("ivr: settings: %v", err)
		return "The texts could not be read out. Save again in a moment."
	}
	if why := a.noVoiceFor(ctx, set, s, cust); why != "" {
		return why
	}
	const later = "The voice is still being made. Save again in a minute."
	v, _ := a.voices.LoadOrStore(cust, &voiceGate{turn: make(chan struct{}, 1)})
	g := v.(*voiceGate)
	if g.waiting.Add(1) > maxVoiceQueue {
		g.waiting.Add(-1)
		return later
	}
	start := time.Now()
	done := make(chan error, 1)
	bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), voiceAllowance)
	go func() { // a browser that gives up must not waste a voice that is paid for
		defer cancel()
		defer g.waiting.Add(-1)
		done <- a.speakTexts(bg, g, cust, todo, set, start)
	}()
	t := time.NewTimer(voiceWait)
	defer t.Stop()
	select {
	case err = <-done:
	case <-t.C:
		return later
	case <-ctx.Done():
		return later
	}
	var ce checkError
	switch {
	case err == nil:
		return ""
	case errors.Is(err, errVoicesUsedUp) && !s.portal():
		return err.Error() + " The daily limit is set on AI Setup."
	case errors.As(err, &ce):
		return ce.msg
	case s.portal():
		return "The voice could not be made right now. Try again later, or upload a recording."
	}
	return "The voice could not be made: " + err.Error()
}

// speakTexts makes the recordings one after the other and stops at the first refusal.
func (a *API) speakTexts(ctx context.Context, g *voiceGate, cust int64, texts []string, set map[string]string, start time.Time) error {
	select {
	case g.turn <- struct{}{}:
		defer func() { <-g.turn }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if g.failedAt.After(start) { // the provider refused while this save waited: do not ask again at once
		return errors.New(g.why)
	}
	todo, err := missingVoices(ctx, a.DB, cust, texts) // a save before this one may have made them
	if err != nil {
		return err
	}
	var today, chars, all int
	if err := a.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(customer_id=?),0), COALESCE(SUM(IF(customer_id=?, CHAR_LENGTH(text), 0)),0), COALESCE(SUM(CHAR_LENGTH(text)),0)
		FROM ivr_audio WHERE text_key<>'' AND created_at > UTC_TIMESTAMP() - INTERVAL 1 DAY`, cust, cust).Scan(&today, &chars, &all); err != nil {
		return err
	}
	most, err := strconv.Atoi(set["ivr_voice_chars_day"])
	if err != nil {
		most = defVoiceChars
	}
	for _, t := range todo {
		n := utf8.RuneCountInString(t)
		today, chars, all = today+1, chars+n, all+n
		switch {
		case today > maxVoicesDay:
			return badInput("Up to %d new texts can be read out in 24 hours. Upload a recording, or try again tomorrow.", maxVoicesDay)
		case chars > maxVoiceChars:
			return badInput("Up to %d characters of new text can be read out in 24 hours. Upload a recording, or try again tomorrow.", maxVoiceChars)
		case all > most:
			return errVoicesUsedUp
		}
		wav, err := dialer.NewElevenLabs(set).Speech(ctx, set["ai_default_voice"], setOr(set, "elevenlabs_model", "eleven_multilingual_v2"), t)
		if err == nil {
			// from the customers table: no recording is left behind for a customer who was just deleted
			_, err = a.DB.ExecContext(ctx, `INSERT INTO ivr_audio (customer_id, text_key, text, seconds, token, audio, created_at)
				SELECT id, ?, ?, ?, ?, ?, UTC_TIMESTAMP() FROM customers WHERE id=?`, ivr.TextKey(t), t, dialer.WAVSeconds(wav), dialer.RandHex(16), wav, cust)
		}
		if err != nil {
			log.Printf("ivr: voice for customer %d: %v", cust, err)
			g.failedAt, g.why = time.Now(), err.Error()
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------- uploaded recordings

func (a *API) ivrAudioList(w http.ResponseWriter, r *http.Request, s dscope) {
	ctx, qv := r.Context(), r.URL.Query()
	where, args := s.filter("x.customer_id")
	if s.cust == 0 {
		mf := newMF(qv).in("customer_id", "x.customer_id", mfID)
		if mf.refuse(w) {
			return
		}
		where, args = where+mf.sql, append(args, mf.args...)
	}
	if q := strings.TrimSpace(qv.Get("q")); q != "" {
		if s.cust > 0 {
			where, args = where+" AND x.name LIKE ?", append(args, "%"+q+"%")
		} else {
			where, args = where+" AND (x.name LIKE ? OR c.name LIKE ?)", append(args, "%"+q+"%", "%"+q+"%")
		}
	}
	from := ` FROM ivr_audio x LEFT JOIN customers c ON c.id=x.customer_id WHERE x.text_key=''` + where
	var total int64
	if err := a.DB.QueryRowContext(ctx, `SELECT COUNT(*)`+from, args...).Scan(&total); err != nil {
		serverError(w, err)
		return
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT x.id, x.customer_id, COALESCE(c.name,''), x.name, x.seconds, x.created_at`+from+` ORDER BY x.name, x.id LIMIT ? OFFSET ?`,
		append(args, clampInt(qv.Get("limit"), 200, 1, 200), clampInt(qv.Get("offset"), 0, 0, 1<<30))...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	var custs []int64
	for rows.Next() {
		var id, cust int64
		var customer, name string
		var secs int
		var at time.Time
		if err := rows.Scan(&id, &cust, &customer, &name, &secs, &at); err != nil {
			serverError(w, err)
			return
		}
		out = append(out, map[string]any{"id": id, "customer_id": cust, "customer": customer, "name": name, "seconds": secs, "url": s.clipURL(id), "created_at": at})
		if !slices.Contains(custs, cust) {
			custs = append(custs, cust)
		}
	}
	rows.Close()
	for _, c := range custs {
		st, err := a.readStock(ctx, c)
		if err != nil {
			serverError(w, err)
			return
		}
		for _, x := range out {
			if x["customer_id"] == c {
				x["used"] = st.clipUsers(x["id"].(int64))
			}
		}
	}
	ok(w, map[string]any{"rows": out, "total": total, "limit": maxIVRAudio})
}

// clipUsers names the IVRs that play a recording.
func (st *ivrStock) clipUsers(id int64) []string {
	out := []string{}
	for _, x := range sorted(st.ivrs, func(x *ivrInfo) string { return x.name }) {
		if slices.Contains(x.flow.Refs().Audio, id) {
			out = append(out, x.name)
		}
	}
	return out
}

func clipName(s string) string { return trimTo(strings.TrimSpace(s), 80) }

// wavUpload is a sound file from a browser. Every write of the panel is JSON, so the file is in it as base64.
type wavUpload struct {
	CustomerID int64  `json:"customer_id"`
	Name       string `json:"name"`
	Data       string `json:"data"`
}

// readWAV reads a sound file and makes it ready for calls. When good is false it has answered. A file takes
// up to ten times its size in memory on the way, and the whole switch has 200 MB: a customer sends one at a
// time, two are read at once and one is converted.
func (a *API) readWAV(w http.ResponseWriter, r *http.Request, s dscope) (in wavUpload, wav []byte, secs int, good bool) {
	if s.cust > 0 {
		if _, busy := a.uploads.LoadOrStore(s.cust, true); busy {
			fail(w, http.StatusTooManyRequests, "Upload one file at a time. Try again when the other upload is done.")
			return
		}
		defer a.uploads.Delete(s.cust)
	}
	enter := func(turn chan struct{}) bool {
		wait, cancel := context.WithTimeout(r.Context(), uploadWait)
		defer cancel()
		select {
		case turn <- struct{}{}:
			return true
		case <-wait.Done():
			fail(w, http.StatusServiceUnavailable, "Other files are being uploaded right now. Try again in a minute.")
			return false
		}
	}
	if !enter(a.wavReads) {
		return
	}
	defer func() { <-a.wavReads }()
	if !readBody(w, r, 12<<20, &in) || !enter(a.wavTurn) {
		return
	}
	defer func() { <-a.wavTurn }()
	if i := strings.Index(in.Data, "base64,"); i >= 0 {
		in.Data = in.Data[i+7:]
	}
	raw, err := base64.StdEncoding.DecodeString(in.Data)
	in.Data = ""
	if err != nil || len(raw) == 0 {
		fail(w, http.StatusBadRequest, "The file did not arrive. Pick it again.")
		return
	}
	if len(raw) > 8<<20 {
		fail(w, http.StatusBadRequest, "The file is too large (8 MB at most).")
		return
	}
	defer debug.FreeOSMemory() // or the next file comes on top of what this one left behind
	if wav, secs, err = dialer.NormalizeWAV(raw); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	return in, wav, secs, true
}

func (a *API) ivrAudioUpload(w http.ResponseWriter, r *http.Request, s dscope) {
	in, wav, secs, good := a.readWAV(w, r, s)
	if !good {
		return
	}
	ctx := r.Context()
	cust, err := a.ivrCustomer(ctx, s, in.CustomerID)
	if err != nil {
		a.ivrError(w, err)
		return
	}
	name := clipName(in.Name)
	if name == "" {
		name = "Recording"
	}
	var id int64
	err = a.forCustomer(ctx, cust, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM ivr_audio WHERE customer_id=? AND text_key=''`, cust).Scan(&n); err != nil {
			return err
		}
		if n >= maxIVRAudio {
			return conflict{msg: fmt.Sprintf("An account can have up to %d recordings. Delete one first.", maxIVRAudio)}
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO ivr_audio (customer_id, name, text, seconds, token, audio, created_at) VALUES (?,?,'',?,?,?,UTC_TIMESTAMP())`,
			cust, name, secs, dialer.RandHex(16), wav)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		a.ivrError(w, err)
		return
	}
	a.dlAudit(s, "ivr.audio", fmt.Sprintf("ivr-audio:%d", id), fmt.Sprintf("customer #%d", cust))
	ok(w, map[string]any{"id": id, "name": name, "seconds": secs, "url": s.clipURL(id)})
}

// clipOwner finds an uploaded recording the person may change.
func (a *API) clipOwner(ctx context.Context, s dscope, id int64) (int64, error) {
	where, args := s.filter("customer_id")
	var cust int64
	err := a.DB.QueryRowContext(ctx, `SELECT customer_id FROM ivr_audio WHERE id=? AND text_key=''`+where, append([]any{id}, args...)...).Scan(&cust)
	return cust, err
}

func (a *API) ivrAudioRename(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	name := clipName(in.Name)
	if name == "" {
		fail(w, http.StatusBadRequest, "Give the recording a name.")
		return
	}
	ctx := r.Context()
	if _, err := a.clipOwner(ctx, s, id); err != nil {
		a.ivrError(w, err)
		return
	}
	if _, err := a.DB.ExecContext(ctx, `UPDATE ivr_audio SET name=? WHERE id=?`, name, id); err != nil {
		dbError(w, err)
		return
	}
	ok(w, map[string]any{"id": id, "name": name})
}

func (a *API) ivrAudioDelete(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	ctx := r.Context()
	cust, err := a.clipOwner(ctx, s, id)
	if err != nil {
		a.ivrError(w, err)
		return
	}
	err = a.forCustomer(ctx, cust, func(tx *sql.Tx) error {
		st, err := ivrStockOf(ctx, tx, cust)
		if err != nil {
			return err
		}
		if used := st.clipUsers(id); len(used) > 0 {
			return conflict{msg: "This recording is used by the IVRs " + someOf(used) + ". Choose another one there first."}
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM ivr_audio WHERE id=? AND customer_id=?`, id, cust)
		return err
	})
	if err != nil {
		a.ivrError(w, err)
		return
	}
	a.dlAudit(s, "ivr.audio_delete", fmt.Sprintf("ivr-audio:%d", id), fmt.Sprintf("customer #%d", cust))
	ok(w, map[string]bool{"ok": true})
}

// ivrAudioPlay plays a recording in the panel or portal, also one made from a text.
func (a *API) ivrAudioPlay(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	where, args := s.filter("customer_id")
	var audio []byte
	if err := a.DB.QueryRowContext(r.Context(), `SELECT audio FROM ivr_audio WHERE id=?`+where, append([]any{id}, args...)...).Scan(&audio); err != nil {
		a.ivrError(w, err)
		return
	}
	serveWAV(w, r, fmt.Sprintf("recording-%d", id), audio)
}

// serveWAV sends a sound file to the browser. name holds only what the switch made up itself: no text from
// a customer or a caller gets into the header.
func serveWAV(w http.ResponseWriter, r *http.Request, name string, audio []byte) {
	how := "inline"
	if r.URL.Query().Get("download") == "1" {
		how = "attachment"
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Disposition", how+`; filename="`+name+`.wav"`)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(audio)) // with ranges: Safari plays nothing without
}

// ivrAudioForCall serves a recording to Asterisk (Playback of an http address).
func (a *API) ivrAudioForCall(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	token := strings.TrimSuffix(r.PathValue("file"), ".wav")
	a.audioForCall(w, r, token, `SELECT token FROM ivr_audio WHERE id=?`, `SELECT audio FROM ivr_audio WHERE id=?`, id)
}

// audioForCall answers an address without a sign-in. The token is checked before the sound is read: guessing
// must not cost the database a recording each time.
func (a *API) audioForCall(w http.ResponseWriter, r *http.Request, token, tokenOf, audioOf string, id int64) {
	var stored string
	var audio []byte
	good := len(token) >= 16 && a.DB.QueryRowContext(r.Context(), tokenOf, id).Scan(&stored) == nil &&
		subtle.ConstantTimeCompare([]byte(token), []byte(stored)) == 1 &&
		a.DB.QueryRowContext(r.Context(), audioOf, id).Scan(&audio) == nil && len(audio) > 44 // more than a WAV header
	if !good {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "max-age=3600")
	w.Write(audio)
}
