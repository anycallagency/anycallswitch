package jobs

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

// stirDB answers the questions of ModStir and keeps what it writes.
type stirDB struct {
	certs, cas [][]driver.Value
	noCAs      bool // the table cannot be read
	deleted    int64
	wrote      []string
}

func (d *stirDB) Connect(context.Context) (driver.Conn, error) { return stirConn{d}, nil }
func (d *stirDB) Driver() driver.Driver                        { return nil }

type stirConn struct{ d *stirDB }

func (stirConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not used") }
func (stirConn) Begin() (driver.Tx, error)           { return nil, errors.New("not used") }
func (stirConn) Close() error                        { return nil }
func (c stirConn) ExecContext(_ context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	for _, a := range args {
		if s, ok := a.Value.(string); ok {
			q += "|" + s
		}
	}
	c.d.wrote = append(c.d.wrote, q)
	n := min(c.d.deleted, 50000)
	c.d.deleted -= n
	return driver.RowsAffected(n), nil
}
func (c stirConn) QueryContext(_ context.Context, q string, _ []driver.NamedValue) (driver.Rows, error) {
	if strings.Contains(q, "FROM stir_cas") {
		if c.d.noCAs {
			return nil, errors.New("no such table")
		}
		return &stirRows{c.d.cas}, nil
	}
	return &stirRows{c.d.certs}, nil
}

type stirRows struct{ rows [][]driver.Value }

func (r *stirRows) Columns() []string {
	if len(r.rows) == 0 {
		return []string{""}
	}
	return make([]string, len(r.rows[0]))
}
func (r *stirRows) Close() error { return nil }
func (r *stirRows) Next(d []driver.Value) error {
	if len(r.rows) == 0 {
		return io.EOF
	}
	copy(d, r.rows[0])
	r.rows = r.rows[1:]
	return nil
}

func TestStirWarnings(t *testing.T) {
	now := time.Date(2026, 12, 27, 0, 7, 0, 0, time.UTC)
	in := func(days int) time.Time { return now.AddDate(0, 0, days).Add(time.Hour) }
	run := func(d *stirDB, now time.Time, set map[string]string) string {
		db := sql.OpenDB(d)
		defer db.Close()
		if err := (&Runner{DB: db}).ModStir(context.Background(), now, set); err != nil {
			t.Fatal(err)
		}
		return strings.Join(d.wrote, "\n")
	}
	for days := -2; days <= 40; days++ {
		got := run(&stirDB{cas: [][]driver.Value{{"Authority One", in(days)}}}, now, nil)
		want := days == 30 || days == 7 || days == 1
		if strings.Contains(got, "Trusted authority Authority One ends in") != want || strings.Contains(got, "stir_alert_sent") != want {
			t.Errorf("%d days: %q", days, got)
		}
	}
	// both kinds on one day go out together, once
	both := func() *stirDB {
		return &stirDB{certs: [][]driver.Value{{"Mine", in(30), "active"}}, cas: [][]driver.Value{{"One", in(7)}, {"Two", in(8)}}}
	}
	got := run(both(), now, nil)
	if !strings.Contains(got, "|warning|") || !strings.Contains(got, "Mine expires in 30 day(s)") || !strings.Contains(got, "One ends in 7 day(s), on 2027-01-03") || strings.Contains(got, "Two") {
		t.Error(got)
	}
	if got := run(both(), now, map[string]string{"stir_alert_sent": "2026-12-27"}); got != "" {
		t.Error("warned twice:", got)
	}
	d := both()
	d.noCAs = true
	if got := run(d, now, nil); !strings.Contains(got, "Mine expires") {
		t.Error("the certificate warning is lost:", got)
	}
}

func TestStirTrim(t *testing.T) {
	d := &stirDB{deleted: 120000}
	db := sql.OpenDB(d)
	defer db.Close()
	(&Runner{DB: db}).ModStir(context.Background(), time.Date(2026, 12, 27, 3, 7, 0, 0, time.UTC), nil)
	if d.deleted != 0 || len(d.wrote) != 4 { // three steps for the first table, one for the second
		t.Errorf("%d rows left after %d steps", d.deleted, len(d.wrote))
	}
}
