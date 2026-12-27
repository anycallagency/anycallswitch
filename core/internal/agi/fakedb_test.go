package agi

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	"anycall-switch/internal/rating"
)

// fakeDB answers the queries of these tests. It has one connection, so a second one asked for inside a
// transaction never comes.
type fakeDB struct {
	mu   sync.Mutex
	rows map[string][]driver.Value                                 // by a part of the query
	many func(q string, args []driver.NamedValue) [][]driver.Value // asked first; nil = see rows
	fail func(q string, args []driver.NamedValue) error
	deny string // questions with this part fail
	down bool
	done []fakeExec // what was executed and committed
	open []fakeExec
	log  []fakeExec // everything executed, committed or not
}

type fakeExec struct {
	q    string
	args []driver.NamedValue
}

// executed is what was committed (log: at all) with this part in the query.
func executed(list []fakeExec, part string) (out []fakeExec) {
	for _, x := range list {
		if strings.Contains(x.q, part) {
			out = append(out, x)
		}
	}
	return out
}

func newFakeDB(t *testing.T, f *fakeDB) *sql.DB {
	db := sql.OpenDB(f)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	return db
}

func (f *fakeDB) Connect(context.Context) (driver.Conn, error) { return fakeConn{f}, f.away() }
func (f *fakeDB) Driver() driver.Driver                        { return nil }
func (f *fakeDB) away() error {
	if f.down {
		return errors.New("connection refused")
	}
	return nil
}

type fakeConn struct{ f *fakeDB }

func (c fakeConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not used") }
func (c fakeConn) Close() error                        { return nil }
func (c fakeConn) Begin() (driver.Tx, error)           { c.f.open = nil; return c, c.f.away() }
func (c fakeConn) Commit() error                       { c.f.done = append(c.f.done, c.f.open...); return nil }
func (c fakeConn) Rollback() error                     { return nil }
func (c fakeConn) Ping(context.Context) error          { return c.f.away() }

func (c fakeConn) ExecContext(_ context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	if c.f.fail != nil {
		if err := c.f.fail(q, args); err != nil {
			return nil, err
		}
	}
	c.f.mu.Lock()
	c.f.open, c.f.log = append(c.f.open, fakeExec{q, args}), append(c.f.log, fakeExec{q, args})
	c.f.mu.Unlock()
	return driver.RowsAffected(1), nil
}

func (c fakeConn) QueryContext(_ context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	if c.f.deny != "" && strings.Contains(q, c.f.deny) {
		return nil, errors.New("connection refused")
	}
	if c.f.many != nil {
		if rows := c.f.many(q, args); rows != nil {
			return &fakeRows{rows: rows}, nil
		}
	}
	for part, row := range c.f.rows {
		if strings.Contains(q, part) {
			return &fakeRows{rows: [][]driver.Value{row}}, nil
		}
	}
	return &fakeRows{}, nil
}

type fakeRows struct{ rows [][]driver.Value }

func (r *fakeRows) Columns() []string {
	if len(r.rows) == 0 {
		return []string{""}
	}
	return make([]string, len(r.rows[0]))
}
func (r *fakeRows) Close() error { return nil }
func (r *fakeRows) Next(d []driver.Value) error {
	if len(r.rows) == 0 {
		return io.EOF
	}
	copy(d, r.rows[0])
	r.rows = r.rows[1:]
	return nil
}

type noPBX struct{}

func (noPBX) Connected() bool                                 { return false }
func (noPBX) Command(context.Context, string) (string, error) { return "", errors.New("away") }

func lostCall(e *Engine, uid string) *LiveCall {
	l := testCall()
	l.uid, l.rec.uniqueid, l.saved, l.orphan, l.seen = uid, uid, true, true, l.StartedAt
	l.final = l.vanished()
	e.begin(l)
	return l
}

func TestSweepPassesARefusedRecord(t *testing.T) {
	f := &fakeDB{fail: func(q string, args []driver.NamedValue) error {
		if strings.Contains(q, "INTO cdrs") && args[0].Value == "bad" {
			return &mysql.MySQLError{Number: 1366, Message: "Incorrect string value"}
		}
		return nil
	}}
	e := New(newFakeDB(t, f))
	bad := lostCall(e, "bad")
	for i := 0; i < 5; i++ {
		lostCall(e, "good"+string(rune('0'+i)))
	}
	e.sweep(context.Background(), noPBX{}, false)
	if len(e.live) != 1 || e.live[bad.ID] != bad || e.custCh[7] != 1 {
		t.Fatalf("%d calls left, want only the refused one", len(e.live))
	}
	for i := 1; i < setAsideAfter; i++ {
		bad.retry = time.Time{}
		e.sweep(context.Background(), noPBX{}, false)
	}
	if len(e.live) != 0 || e.custCh[7] != 0 || e.byUID["bad"] != bad {
		t.Fatal("the refused call still takes a channel, or was forgotten")
	}
	f.fail, bad.retry = nil, time.Time{} // the cause was repaired
	e.sweep(context.Background(), noPBX{}, false)
	if len(e.byUID) != 0 || len(e.reserved) != 0 {
		t.Fatal("not written after the repair")
	}
}

func TestSweepStopsWhenTheDatabaseIsAway(t *testing.T) {
	f := &fakeDB{}
	e := New(newFakeDB(t, f))
	a, b := lostCall(e, "a"), lostCall(e, "b")
	f.down = true
	e.sweep(context.Background(), noPBX{}, false)
	if a.fails+b.fails != 0 || len(e.live) != 2 {
		t.Fatal("an absent database is no reason to give up on a call")
	}
}

// Twelve calls that end together each hold a connection: none may need a second one.
func TestOneConnectionPerTransaction(t *testing.T) {
	price := []driver.Value{"44", "UK", "0.010000", "0", int64(1), int64(0), int64(0), nil}
	f := &fakeDB{rows: map[string][]driver.Value{
		"FROM resellers r":    {int64(5), int64(9)},
		"FROM rates":          price,
		"SELECT id FROM cdrs": {int64(1)},
		"rate_plan_id FROM":   {int64(3)},
	}}
	e := New(newFakeDB(t, f))
	l := testCall()
	e.begin(l)
	r := l.rec
	r.disposition, r.billsec, r.ended = "ANSWERED", 60, l.StartedAt.Add(time.Minute)
	start := time.Now()
	if err := e.settle(l, []callRecord{r}); err != nil {
		t.Fatalf("after %v: %v", time.Since(start), err)
	}
	if n := len(executed(f.done, "INTO reseller_charges")); n != 1 {
		t.Fatalf("%d reseller charges", n)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	tx, err := e.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if got := e.FirstMinute(ctx, tx, 7, "4401"); got != rating.Charge(rating.Rate{RatePerMin: 10000, Increment: 1}, 60+2*aiTail) {
		t.Fatalf("first minute costs %d", got)
	}
}
