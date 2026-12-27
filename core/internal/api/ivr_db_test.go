package api

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"anycall-switch/internal/ivr"
)

// ivrDB answers the queries of these tests. Its rows are found by a part of the query.
type ivrDB struct {
	mu   sync.Mutex
	rows map[string][][]driver.Value
	log  []string // every query and write, with its values
}

func (f *ivrDB) open(t *testing.T) *API {
	db := sql.OpenDB(f)
	t.Cleanup(func() { db.Close() })
	return New(db, nil, "test")
}

func (f *ivrDB) ran(part string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if i := slices.IndexFunc(f.log, func(q string) bool { return strings.Contains(q, part) }); i >= 0 {
		return f.log[i]
	}
	return ""
}

func (f *ivrDB) note(q string, args []driver.NamedValue) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, a := range args {
		q += fmt.Sprintf(" | %v", a.Value)
	}
	f.log = append(f.log, q)
}

func (f *ivrDB) Connect(context.Context) (driver.Conn, error) { return f, nil }
func (f *ivrDB) Driver() driver.Driver                        { return nil }
func (f *ivrDB) Prepare(string) (driver.Stmt, error)          { return nil, errors.New("not used") }
func (f *ivrDB) Close() error                                 { return nil }
func (f *ivrDB) Begin() (driver.Tx, error)                    { f.note("BEGIN", nil); return f, nil }
func (f *ivrDB) Commit() error                                { f.note("COMMIT", nil); return nil }
func (f *ivrDB) Rollback() error                              { return nil }

func (f *ivrDB) ExecContext(_ context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	f.note(q, args)
	return driver.RowsAffected(1), nil
}

func (f *ivrDB) QueryContext(_ context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	f.note(q, args)
	for part, rows := range f.rows {
		if strings.Contains(q, part) {
			return &ivrRows{rows}, nil
		}
	}
	return &ivrRows{}, nil
}

type ivrRows struct{ rows [][]driver.Value }

func (r *ivrRows) Columns() []string {
	if len(r.rows) == 0 {
		return []string{""}
	}
	return make([]string, len(r.rows[0]))
}
func (r *ivrRows) Close() error { return nil }
func (r *ivrRows) Next(d []driver.Value) error {
	if len(r.rows) == 0 {
		return io.EOF
	}
	copy(d, r.rows[0])
	r.rows = r.rows[1:]
	return nil
}

const lockCustomer = "FROM customers WHERE id=? FOR UPDATE"

// Somebody deletes the IVR between the check of a number and its write.
func TestNumberNeverKeepsAMissingIVR(t *testing.T) {
	const back = "UPDATE dids SET dest_type=?"
	flow := `{"entry":"a","steps":[{"id":"a","type":"sip","members":[7]}]}`
	f := &ivrDB{rows: map[string][][]driver.Value{
		"dest_type='ivr' AND customer_id IS NOT NULL": {{int64(4), int64(5)}},
		lockCustomer:         {{int64(4)}},
		"FROM sip_accounts":  {{int64(7), "alice", "", "active"}},
		"FROM ivrs WHERE cu": {{int64(6), "Other", true, flow}},
	}}
	a := f.open(t)
	old := map[string]any{"customer_id": int64(4), "dest_type": "sip", "sip_account_id": int64(7), "ivr_id": nil, "forward_to": "", "forward_ip": ""}
	if err := a.numberIVRSaved(context.Background(), 9, old); err == nil {
		t.Error("a number points at an IVR that is gone, and nobody is told")
	}
	if got := f.ran(back); !strings.Contains(got, "| sip | 7 | <nil>") || !strings.HasSuffix(got, "| 9 | 5") || f.ran("COMMIT") == "" {
		t.Errorf("not set back: %s", got)
	}

	// it is there
	f.log, f.rows["FROM ivrs WHERE cu"] = nil, [][]driver.Value{{int64(5), "Main", true, flow}}
	if err := a.numberIVRSaved(context.Background(), 9, old); err != nil || f.ran(back) != "" {
		t.Errorf("%v %s", err, f.ran(back))
	}
}

func portalRequest(method, body string, vals map[portalKey]any) *http.Request {
	r := httptest.NewRequest(method, "/x", strings.NewReader(body))
	r.SetPathValue("id", "9")
	ctx := context.WithValue(r.Context(), custKey, int64(4))
	for k, v := range vals {
		ctx = context.WithValue(ctx, k, v)
	}
	return r.WithContext(ctx)
}

// The portal checks the IVR and writes the number while it holds the customer's row.
func TestPortalNumberToIVR(t *testing.T) {
	f := &ivrDB{rows: map[string][][]driver.Value{
		"SELECT customer_id, ivr_id FROM dids": {{int64(4), nil}},
		lockCustomer:                           {{int64(4)}},
	}}
	a := f.open(t)
	set := func() int {
		f.log = nil
		w := httptest.NewRecorder()
		a.portalNumberSet(w, portalRequest("PATCH", `{"dest_type":"ivr","ivr_id":5,"failover_to":"12025550103"}`, nil))
		return w.Code
	}
	if code := set(); code != http.StatusBadRequest || f.ran("UPDATE dids") != "" {
		t.Errorf("an IVR that is gone: %d", code)
	}
	at := func(part string) int {
		return slices.IndexFunc(f.log, func(q string) bool { return strings.Contains(q, part) })
	}
	if lock := at(lockCustomer); lock < 0 || at("FROM ivrs WHERE cu") < lock {
		t.Errorf("checked before the customer's row was held: %q", f.log)
	}
	// it went there before: a new failover number is saved without a check
	f.rows["SELECT customer_id, ivr_id FROM dids"] = [][]driver.Value{{int64(4), int64(5)}}
	if code := set(); code != http.StatusOK || !strings.Contains(f.ran("UPDATE dids"), "12025550103") {
		t.Errorf("new failover: %d", code)
	}
}

func TestWhoHearsVoicemail(t *testing.T) {
	f := &ivrDB{rows: map[string][][]driver.Value{"SELECT audio FROM voicemails": {{[]byte("RIFF....WAVE")}}}}
	a := f.open(t)
	listen := func(s dscope) (code int, heard bool) {
		f.log = nil
		w := httptest.NewRecorder()
		a.vmAudio(w, s.r, s)
		return w.Code, f.ran("heard_at") != ""
	}
	staff := func(level string) dscope {
		r := portalRequest("GET", "", nil)
		return dscope{r: r.WithContext(context.WithValue(r.Context(), userKey, &adminUser{Perms: map[string]string{"numbers": level}}))}
	}
	if code, heard := listen(dscope{cust: 4, r: portalRequest("GET", "", nil)}); code != 200 || !heard {
		t.Errorf("customer: %d %v", code, heard)
	}
	if code, _ := listen(staff("view")); code != 403 {
		t.Errorf("view-only staff: %d", code)
	}
	if code, heard := listen(staff("edit")); code != 200 || heard {
		t.Errorf("staff: %d %v", code, heard)
	}
	opened := dscope{cust: 4, r: portalRequest("GET", "", map[portalKey]any{staffKey: "carol"})}
	if code, _ := listen(opened); code != 403 {
		t.Errorf("staff who are gone, in the opened portal: %d", code)
	}
	f.rows["FROM admin_users"] = [][]driver.Value{{int64(2), "carol", "support", false, false, "active", "Helpers", `{"numbers":"view"}`, false}}
	if code, _ := listen(opened); code != 403 {
		t.Errorf("view-only staff in the opened portal: %d", code)
	}
	f.rows["FROM admin_users"][0][7] = `{"numbers":"edit"}`
	if code, heard := listen(opened); code != 200 || heard {
		t.Errorf("staff in the opened portal: %d %v", code, heard)
	}
}

func TestAudioTokenIsCheckedFirst(t *testing.T) {
	f := &ivrDB{rows: map[string][][]driver.Value{"SELECT token FROM ivr_audio": {{"0123456789abcdef"}}, "SELECT audio FROM ivr_audio": {{make([]byte, 60)}}}}
	a := f.open(t)
	get := func(token string) int {
		f.log = nil
		r := httptest.NewRequest("GET", "/x", nil)
		r.SetPathValue("id", "7")
		r.SetPathValue("file", token+".wav")
		w := httptest.NewRecorder()
		a.ivrAudioForCall(w, r)
		return w.Code
	}
	if code := get("0123456789abcdef"); code != 200 {
		t.Errorf("right token: %d", code)
	}
	if code := get("aaaaaaaaaaaaaaaa"); code != 404 || f.ran("SELECT audio") != "" {
		t.Errorf("wrong token: %d, sound read: %v", code, f.ran("SELECT audio") != "")
	}
	if code := get("short"); code != 404 || len(f.log) > 0 {
		t.Errorf("short token: %d, %d queries", code, len(f.log))
	}
}

func TestVoiceLimits(t *testing.T) {
	const day = "INTERVAL 1 DAY"
	f := &ivrDB{rows: map[string][][]driver.Value{day: {{int64(2), int64(maxVoiceChars - 3), int64(20000)}}}}
	a := f.open(t)
	set := map[string]string{"elevenlabs_api_key": "k", "ai_default_voice": "v"}
	speak := func() error {
		// the address answers nothing: a text within the limits fails there
		set["elevenlabs_base_url"] = "http://127.0.0.1:1"
		return a.speakTexts(context.Background(), &voiceGate{turn: make(chan struct{}, 1)}, 4, []string{"Hello"}, set, time.Now())
	}
	if err := speak(); err == nil || !strings.Contains(err.Error(), "characters") {
		t.Errorf("customer over the limit: %v", err)
	}
	f.rows[day] = [][]driver.Value{{int64(2), int64(100), int64(20000)}}
	set["ivr_voice_chars_day"] = "20004"
	if err := speak(); !errors.Is(err, errVoicesUsedUp) {
		t.Errorf("switch over the limit: %v", err)
	}
	set["ivr_voice_chars_day"] = "20005"
	if err := speak(); err == nil || errors.Is(err, errVoicesUsedUp) {
		t.Errorf("within the limits: %v", err)
	}
	customer := dscope{cust: 4}
	if why := a.noVoiceFor(context.Background(), set, customer, 4); !strings.Contains(why, "a number or a balance") {
		t.Errorf("customer with nothing: %q", why)
	}
	if why := a.noVoiceFor(context.Background(), set, dscope{}, 4); why != "" {
		t.Errorf("staff: %q", why)
	}
	f.rows["OR EXISTS"] = [][]driver.Value{{int64(1)}}
	if why := a.noVoiceFor(context.Background(), set, customer, 4); why != "" {
		t.Errorf("customer with a number: %q", why)
	}
}

func TestReadWAV(t *testing.T) {
	a := (&ivrDB{}).open(t)
	wav := append([]byte("RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x40\x1f\x00\x00\x80\x3e\x00\x00\x02\x00\x10\x00data"), binary.LittleEndian.AppendUint32(nil, 16000)...)
	body := `{"name":"Hi","data":"data:audio/wav;base64,` + base64.StdEncoding.EncodeToString(append(wav, make([]byte, 16000)...)) + `"}`
	send := func() (int, int) {
		w := httptest.NewRecorder()
		in, _, secs, good := a.readWAV(w, portalRequest("POST", body, nil), dscope{cust: 4})
		if good && (in.Name != "Hi" || in.Data != "") {
			t.Errorf("%+v", in)
		}
		return w.Code, secs
	}
	for range 3 { // every turn is given back
		if code, secs := send(); code != 200 || secs != 1 {
			t.Fatalf("%d, %d s", code, secs)
		}
	}
	a.uploads.Store(int64(4), true)
	if code, _ := send(); code != http.StatusTooManyRequests {
		t.Errorf("a second file at the same time: %d", code)
	}
}

func TestDeletedCustomerLeavesNoVoicemailNotices(t *testing.T) {
	f := &ivrDB{rows: map[string][][]driver.Value{
		"SELECT DISTINCT email FROM voicemails":        {{"old@example.com"}, {""}},
		"SELECT flow FROM ivrs":                        {{`{"entry":"a","steps":[{"id":"a","type":"voicemail","email":"desk@example.com"}]}`}},
		"SELECT id FROM notifications WHERE recipient": {{int64(3)}},
	}}
	a := f.open(t)
	tx, err := a.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := voicemailNotices(context.Background(), tx, 4); err != nil {
		t.Fatal(err)
	}
	log := strings.Join(f.log, "\n")
	for _, want := range []string{"| old@example.com | New voicemail from %", "| desk@example.com | New voicemail from %", "DELETE FROM notifications WHERE id IN (?) | 3"} {
		if !strings.Contains(log, want) {
			t.Errorf("missing %q in\n%s", want, log)
		}
	}
	if strings.Contains(log, "|  | New") {
		t.Error("looked for notices without an address")
	}
}

// The IVRs of a customer stay small together, however they are saved.
func TestFlowRoom(t *testing.T) {
	f := &ivrDB{rows: map[string][][]driver.Value{lockCustomer: {{int64(4)}}, "COUNT(*) FROM ivrs": {{int64(3)}}, "SUM(LENGTH(flow))": {{int64(maxFlowsBytes - 10)}}}}
	a := f.open(t)
	var full conflict
	if _, err := a.ivrInsert(context.Background(), 4, "Copy", &ivr.Flow{}, false); !errors.As(err, &full) || f.ran("INSERT INTO ivrs") != "" {
		t.Errorf("stored over the limit: %v", err)
	}
}
