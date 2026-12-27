package voicemail

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeDB answers by a part of the query and remembers what was executed.
type fakeDB struct {
	rows  map[string][]driver.Value
	fail  error
	done  []string
	args  []driver.NamedValue // of the last message stored
	heard int                 // messages that can make room
}

func (f *fakeDB) Connect(context.Context) (driver.Conn, error) { return conn{f}, nil }
func (f *fakeDB) Driver() driver.Driver                        { return nil }

type conn struct{ f *fakeDB }

func (c conn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not used") }
func (c conn) Close() error                        { return nil }
func (c conn) Begin() (driver.Tx, error)           { return nil, errors.New("not used") }
func (c conn) ExecContext(_ context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	if c.f.fail != nil {
		return nil, c.f.fail
	}
	if c.f.done = append(c.f.done, q); strings.Contains(q, "INTO voicemails") {
		c.f.args = args
	}
	if strings.Contains(q, "DELETE FROM voicemails") {
		if c.f.heard == 0 {
			return driver.RowsAffected(0), nil
		}
		row := c.f.rows["COUNT(*)"]
		c.f.heard--
		c.f.rows["COUNT(*)"] = []driver.Value{row[0].(int64) - 1, row[1].(int64) - 60}
	}
	return driver.RowsAffected(1), nil
}
func (c conn) QueryContext(_ context.Context, q string, _ []driver.NamedValue) (driver.Rows, error) {
	for part, row := range c.f.rows {
		if strings.Contains(q, part) {
			return &rows{row}, nil
		}
	}
	return &rows{}, nil
}

type rows struct{ row []driver.Value }

func (r *rows) Columns() []string { return make([]string, max(1, len(r.row))) }
func (r *rows) Close() error      { return nil }
func (r *rows) Next(d []driver.Value) error {
	if r.row == nil {
		return io.EOF
	}
	copy(d, r.row)
	r.row = nil
	return nil
}

func setup(t *testing.T, stored int64) (*fakeDB, *sql.DB) {
	old := Dir
	Dir = t.TempDir()
	t.Cleanup(func() { Dir = old })
	f := &fakeDB{rows: map[string][]driver.Value{"COUNT(*)": {stored, stored * 20}}}
	db := sql.OpenDB(f)
	t.Cleanup(func() { db.Close() })
	return f, db
}

// file writes a recording as Asterisk leaves it when it is killed: the header says it is empty.
func file(t *testing.T, name string, secs int, age time.Duration) string {
	b := make([]byte, header+secs*bytesSec+1) // and half a sample
	copy(b, "RIFF")
	copy(b[8:], "WAVE")
	copy(b[36:], "data")
	path := filepath.Join(Dir, name)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-age)
	os.Chtimes(path, at, at)
	return path
}

func gone(path string) bool { _, err := os.Lstat(path); return os.IsNotExist(err) }

func TestName(t *testing.T) {
	if n := Name("1798381551.44", 7, "v1"); n != "1798381551.44_7_v1.wav" {
		t.Fatal(n)
	}
	for _, uid := range []string{"", "../x", "a/b", "a_b", strings.Repeat("1", 61)} {
		if n := Name(uid, 7, "v"); n != "" {
			t.Errorf("%q made %q", uid, n)
		}
	}
}

func TestKeep(t *testing.T) {
	f, db := setup(t, 0)
	path := file(t, "1.2_7_v.wav", 5, 0)
	m := Message{File: "1.2_7_v.wav", CustomerID: 3, IVRID: 7, UID: "1.2", At: time.Now()}
	f.fail = errors.New("away")
	if Keep(context.Background(), db, m) == nil || gone(path) {
		t.Fatal("a message that is not stored must keep its file")
	}
	f.fail = nil
	if err := Keep(context.Background(), db, m); err != nil || !gone(path) {
		t.Fatal(err, gone(path))
	}
	audio := f.args[6].Value.([]byte)
	if f.args[5].Value != int64(5) || len(audio) != header+5*bytesSec || int(binary.LittleEndian.Uint32(audio[40:])) != 5*bytesSec || int(binary.LittleEndian.Uint32(audio[4:])) != len(audio)-8 {
		t.Fatalf("%v seconds, %d bytes, header %d", f.args[5].Value, len(audio), binary.LittleEndian.Uint32(audio[40:]))
	}
	if err := Keep(context.Background(), db, m); err != nil {
		t.Fatalf("no file: %v", err)
	}
}

func TestKeepRefuses(t *testing.T) {
	f, db := setup(t, most)
	path := file(t, "1.2_7_v.wav", 5, 0)
	if err := Keep(context.Background(), db, Message{File: "1.2_7_v.wav", CustomerID: 3}); err != nil || !gone(path) || len(f.done) != 2 || !strings.Contains(f.done[1], "system_events") {
		t.Fatalf("full mailbox: %v %v", err, f.done)
	}
	f.done, f.heard, f.rows["COUNT(*)"] = nil, 9, []driver.Value{int64(700), int64(mostSecs)}
	file(t, "1.2_7_v.wav", 65, 0) // few messages, but long ones: two that somebody heard make room
	if err := Keep(context.Background(), db, Message{File: "1.2_7_v.wav", CustomerID: 3}); err != nil || f.heard != 7 || f.args == nil {
		t.Fatalf("no room made: %v %v", err, f.done)
	}
	f.done, f.heard, f.rows["COUNT(*)"] = nil, 0, []driver.Value{int64(0), int64(0)}
	path = file(t, "1.3_7_v.wav", 1, 0)
	if err := Keep(context.Background(), db, Message{File: "1.3_7_v.wav", CustomerID: 3}); err != nil || !gone(path) || len(f.done) != 0 {
		t.Fatalf("too short: %v %v", err, f.done)
	}
	// a link out of the folder is not followed
	secret := filepath.Join(t.TempDir(), "x.wav")
	os.Rename(file(t, "1.4_7_v.wav", 5, 0), secret)
	os.Symlink(secret, filepath.Join(Dir, "1.4_7_v.wav"))
	if Keep(context.Background(), db, Message{File: "1.4_7_v.wav", CustomerID: 3}) == nil || len(f.done) != 0 || gone(secret) {
		t.Fatal("link followed")
	}
}

func TestCollect(t *testing.T) {
	f, db := setup(t, 0)
	running := file(t, "1.1_7_v.wav", 5, time.Minute)
	left := file(t, "1.2_7_v.wav", 5, 5*time.Minute)
	other := file(t, "note.txt", 1, 48*time.Hour)
	ctx := context.Background()
	if err := Collect(ctx, db, time.Now()); err != nil || gone(running) || gone(left) || len(f.done) != 0 {
		t.Fatalf("no record yet: %v %v", err, f.done)
	}
	f.rows["FROM cdrs d"] = []driver.Value{int64(3), int64(9), "12075550100", "12125550123", time.Now()}
	f.rows["SELECT flow FROM ivrs"] = []driver.Value{[]byte(`{"entry":"v","steps":[{"id":"v","type":"voicemail","email":"a@example.com"}]}`)}
	if err := Collect(ctx, db, time.Now()); err != nil || gone(running) || !gone(left) || gone(other) {
		t.Fatalf("%v", err)
	}
	if a := f.args; a[9].Value != int64(3) || a[0].Value != int64(7) || a[1].Value != int64(9) || a[2].Value != "12075550100" || a[4].Value != "1.2" || a[7].Value != "a@example.com" {
		t.Fatalf("%v", a)
	}
	delete(f.rows, "FROM cdrs d")
	old := file(t, "1.3_7_v.wav", 5, 25*time.Hour)
	if err := Collect(ctx, db, time.Now()); err != nil || !gone(old) {
		t.Fatalf("a file without a call must go after a day: %v", err)
	}
	Dir += "/none"
	if err := Collect(ctx, db, time.Now()); err != nil {
		t.Fatalf("no folder: %v", err)
	}
}
