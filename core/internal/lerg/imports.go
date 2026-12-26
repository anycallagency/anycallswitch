package lerg

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/money"
)

// ChunkRows is how many file rows one chunk holds (and one database transaction writes).
const ChunkRows = 2000

// table describes where a kind writes.
type table struct {
	name   string
	target string   // the column holding the job's target id ("" for none)
	key    []string // natural key, including target
	cols   []string // columns written, including key
	money  map[string]bool
}

var tables = map[string]table{
	KindRates: {name: "rates", target: "plan_id", key: []string{"plan_id", "prefix"},
		cols:  []string{"plan_id", "prefix", "description", "rate", "rate_inter", "rate_intra", "rate_indet", "connect_fee", "increment", "min_seconds", "status", "effective_from", "effective_to"},
		money: map[string]bool{"rate": true, "rate_inter": true, "rate_intra": true, "rate_indet": true, "connect_fee": true}},
	KindNPANXX: {name: "npanxx_rates", target: "plan_id", key: []string{"plan_id", "npa", "nxx"},
		cols:  []string{"plan_id", "npa", "nxx", "description", "rate_inter", "rate_intra", "rate_indet", "connect_fee", "increment", "min_seconds", "status", "effective_from", "effective_to"},
		money: map[string]bool{"rate_inter": true, "rate_intra": true, "rate_indet": true, "connect_fee": true}},
	KindProviderRates: {name: "carrier_rates", target: "carrier_id", key: []string{"carrier_id", "prefix"},
		cols:  []string{"carrier_id", "prefix", "description", "rate", "increment", "min_seconds"},
		money: map[string]bool{"rate": true}},
	KindSurcharges: {name: "surcharges", target: "version_id", key: []string{"version_id", "name"},
		cols: []string{"version_id", "annex_id", "name", "kind", "mode", "amount", "priority", "origin_cc", "dest_cc", "dest_prefix", "npa", "nxx",
			"jurisdiction", "billing_type", "effective_from", "effective_to", "status"},
		money: map[string]bool{"amount": true}},
	KindLERG: {name: "lerg", key: []string{"npa", "nxx"},
		cols: []string{"npa", "nxx", "state", "country", "ocn", "company", "rate_center", "lata", "kind", "eff_from", "eff_to", "job_id"}},
}

// Job is an import_jobs row.
type Job struct {
	ID         int64   `json:"id"`
	Kind       string  `json:"kind"`
	FileName   string  `json:"file_name"`
	Status     string  `json:"status"`
	Mode       string  `json:"mode"`
	PlanID     *int64  `json:"plan_id"`
	CarrierID  *int64  `json:"carrier_id"`
	AnnexID    *int64  `json:"annex_id"`
	Dataset    string  `json:"dataset"`
	Total      int     `json:"total_rows"`
	Processed  int     `json:"processed_rows"`
	Written    int     `json:"written"`
	Unchanged  int     `json:"unchanged"`
	Removed    int     `json:"removed"`
	Rejected   int     `json:"rejected"`
	ChunksAll  int     `json:"chunks_total"`
	ChunkNext  int     `json:"chunk_next"`
	Error      string  `json:"error"`
	CreatedBy  string  `json:"created_by"`
	CreatedAt  string  `json:"created_at"`
	StartedAt  *string `json:"started_at"`
	FinishedAt *string `json:"finished_at"`
	RevertedAt *string `json:"reverted_at"`
	RevertedBy string  `json:"reverted_by"`
	Options    Options `json:"options"`
}

// JobCols is the column list matching ScanJob.
const JobCols = `id, kind, file_name, status, mode, plan_id, carrier_id, annex_id, dataset, total_rows, processed_rows, written, unchanged, removed,
	rejected, chunks_total, chunk_next, error, created_by, created_at, started_at, finished_at, reverted_at, reverted_by, options`

type scanner interface{ Scan(...any) error }

// ScanJob reads a row selected with JobCols.
func ScanJob(s scanner) (Job, error) {
	var j Job
	var plan, carrier, annex sql.NullInt64
	var started, finished, reverted sql.NullString
	var opts string
	err := s.Scan(&j.ID, &j.Kind, &j.FileName, &j.Status, &j.Mode, &plan, &carrier, &annex, &j.Dataset, &j.Total, &j.Processed, &j.Written,
		&j.Unchanged, &j.Removed, &j.Rejected, &j.ChunksAll, &j.ChunkNext, &j.Error, &j.CreatedBy, &j.CreatedAt, &started, &finished, &reverted, &j.RevertedBy, &opts)
	if err != nil {
		return j, err
	}
	nInt := func(n sql.NullInt64) *int64 {
		if !n.Valid {
			return nil
		}
		v := n.Int64
		return &v
	}
	nStr := func(n sql.NullString) *string {
		if !n.Valid {
			return nil
		}
		v := n.String
		return &v
	}
	j.PlanID, j.CarrierID, j.AnnexID = nInt(plan), nInt(carrier), nInt(annex)
	j.StartedAt, j.FinishedAt, j.RevertedAt = nStr(started), nStr(finished), nStr(reverted)
	json.Unmarshal([]byte(opts), &j.Options)
	return j, nil
}

func (j Job) targetID() int64 {
	switch {
	case j.Kind == KindSurcharges:
		return j.Options.VersionID
	case j.PlanID != nil:
		return *j.PlanID
	case j.CarrierID != nil:
		return *j.CarrierID
	case j.AnnexID != nil:
		return *j.AnnexID
	}
	return 0
}

// ---------------------------------------------------------------- reading files

// Reader reads a CSV (or semicolon / tab separated) upload. It returns records with their line numbers.
type Reader struct {
	r *csv.Reader
}

// NewReader guesses the separator from the first line.
func NewReader(body []byte) *Reader {
	body = bytes.TrimPrefix(body, []byte("\xef\xbb\xbf"))
	first, _, _ := bytes.Cut(body, []byte("\n"))
	sep := ','
	if c, s, t := bytes.Count(first, []byte(",")), bytes.Count(first, []byte(";")), bytes.Count(first, []byte("\t")); s > c && s >= t {
		sep = ';'
	} else if t > c && t > s {
		sep = '\t'
	}
	r := csv.NewReader(bytes.NewReader(body))
	r.Comma, r.FieldsPerRecord, r.LazyQuotes, r.ReuseRecord = sep, -1, true, false
	return &Reader{r: r}
}

// Next returns the next non-empty record and its line number; io.EOF at the end.
func (rd *Reader) Next() ([]string, int, error) {
	for {
		rec, err := rd.r.Read()
		if err != nil {
			return nil, 0, err
		}
		line, _ := rd.r.FieldPos(0)
		empty := true
		for _, f := range rec {
			if strings.TrimSpace(f) != "" {
				empty = false
				break
			}
		}
		if !empty {
			return rec, line, nil
		}
	}
}

// ---------------------------------------------------------------- preview

// Preview is what the screen shows before anything is written.
type Preview struct {
	Kind      string         `json:"kind"`
	HasHeader bool           `json:"has_header"`
	Header    []string       `json:"header"`
	Map       map[string]int `json:"map"`
	Columns   []Col          `json:"columns"`
	Samples   [][]string     `json:"samples"`
	Rows      int            `json:"rows"`
	Checked   int            `json:"checked"`
	Valid     int            `json:"valid"`
	Rejected  int            `json:"rejected"`
	Missing   []string       `json:"missing"`
	Reasons   map[string]int `json:"reasons"`
	Good      []PreviewRow   `json:"good"`
	Bad       []PreviewBad   `json:"bad"`
	Suggest   string         `json:"suggest,omitempty"` // a better kind for this file
	// Keys are the checked valid rows' natural keys and prices, for the conflict and coverage counts.
	Keys []KeyVal `json:"-"`
	// AllBad holds every rejected row when the whole file was checked (the abort policy records them).
	AllBad []PreviewBad `json:"-"`
}

// KeyVal is a row's key (prefix, or NPA+NXX) and the price it sets.
type KeyVal struct{ Key, Value string }

type PreviewRow struct {
	Line int `json:"line"`
	Row  Row `json:"row"`
}

type PreviewBad struct {
	Line int `json:"line"`
	Reject
	Raw string `json:"raw"`
}

// MakePreview reads the whole file, validates the first 5000 rows and keeps samples.
// A nil o.Map means detect.
func MakePreview(kind string, body []byte, o Options) (Preview, Options, error) {
	p := Preview{Kind: kind, Columns: Columns[kind], Reasons: map[string]int{}, Good: []PreviewRow{}, Bad: []PreviewBad{}, Samples: [][]string{}}
	if _, ok := Columns[kind]; !ok {
		return p, o, errors.New("unknown import type")
	}
	rd := NewReader(body)
	first, firstLine, err := rd.Next()
	if err == io.EOF {
		return p, o, errors.New("the file is empty")
	}
	if err != nil {
		return p, o, fmt.Errorf("the file is not a readable CSV: %v", err)
	}
	detected, isHeader := Detect(kind, first)
	// a first row whose "rate" cell is a number is data, not a header
	if isHeader {
		for _, c := range first {
			if _, err := money.Parse(strings.TrimSpace(c)); err == nil && strings.TrimSpace(c) != "" && reDigits.MatchString(strings.ReplaceAll(strings.TrimSpace(c), ".", "")) {
				isHeader = false
				break
			}
		}
	}
	o.HasHeader = isHeader
	if isHeader {
		o.Header = first
	} else {
		o.Header = nil
	}
	if o.Map == nil {
		if isHeader {
			o.Map = detected
		} else {
			o.Map = Positional(kind, len(first))
		}
	}
	if kind == KindRates && isHeader {
		if _, a := detected["prefix"]; !a {
			if d2, _ := Detect(KindNPANXX, first); hasAny(d2, "npa", "npanxx") {
				p.Suggest = KindNPANXX
			}
		}
	}
	p.HasHeader, p.Header, p.Map, p.Missing = isHeader, o.Header, o.Map, Missing(kind, o.Map)
	seen := map[string]int{}
	handle := func(rec []string, line int) {
		p.Rows++
		if len(p.Samples) < 5 {
			p.Samples = append(p.Samples, rec)
		}
		if (p.Checked >= 5000 && !o.CheckAll) || len(p.Missing) > 0 {
			return
		}
		p.Checked++
		row, bad := Validate(kind, o, rec)
		if bad == nil {
			k := keyOf(kind, row)
			if prev, dup := seen[k]; dup {
				bad = rej("DUPLICATE_KEY", tables[kind].key[len(tables[kind].key)-1], "The same key is already on line %d of this file.", prev)
			} else {
				seen[k] = line
			}
		}
		if bad != nil {
			p.Rejected++
			p.Reasons[bad.Code]++
			if len(p.Bad) < 100 {
				p.Bad = append(p.Bad, PreviewBad{Line: line, Reject: *bad, Raw: raw(rec)})
			}
			if o.CheckAll && len(p.AllBad) < 20000 {
				p.AllBad = append(p.AllBad, PreviewBad{Line: line, Reject: *bad, Raw: raw(rec)})
			}
			return
		}
		p.Valid++
		switch kind {
		case KindRates, KindProviderRates:
			p.Keys = append(p.Keys, KeyVal{row["prefix"], row["rate"]})
		case KindNPANXX:
			p.Keys = append(p.Keys, KeyVal{row["npa"] + row["nxx"], row["rate_inter"]})
		case KindLERG:
			p.Keys = append(p.Keys, KeyVal{row["npa"] + row["nxx"], ""})
		}
		if len(p.Good) < 50 {
			p.Good = append(p.Good, PreviewRow{Line: line, Row: row})
		}
	}
	if !isHeader {
		handle(first, firstLine)
	}
	for {
		rec, line, err := rd.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return p, o, fmt.Errorf("line %d is not readable CSV: %v", line, err)
		}
		handle(rec, line)
	}
	if p.Rows == 0 {
		return p, o, errors.New("the file has a header but no rows")
	}
	return p, o, nil
}

func hasAny(m map[string]int, names ...string) bool {
	for _, n := range names {
		if _, ok := m[n]; ok {
			return true
		}
	}
	return false
}

func raw(rec []string) string {
	s := strings.Join(rec, ",")
	if len(s) > 1000 {
		s = s[:1000]
	}
	return s
}

// keyOf is the natural key of a row without the target column.
func keyOf(kind string, row Row) string {
	var parts []string
	for _, k := range tables[kind].key {
		if k != tables[kind].target {
			parts = append(parts, row[k])
		}
	}
	return strings.Join(parts, "|")
}

// ---------------------------------------------------------------- staging

// Target is what an import writes into.
type Target struct {
	PlanID, CarrierID, AnnexID int64
	Dataset                    string
}

// Stage stores the file in chunks and creates a queued job. Nothing is written to rates yet.
func Stage(ctx context.Context, db *sql.DB, kind, fileName, mode, by string, t Target, o Options, body []byte) (int64, error) {
	if mode != "replace" {
		mode = "merge"
	}
	opts, _ := json.Marshal(o)
	nullID := func(v int64) any {
		if v <= 0 {
			return nil
		}
		return v
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if kind == KindSurcharges {
		// a surcharge import is a new version of the annexe: merge starts from the live rules, replace from none
		v, err := NewVersion(ctx, tx, t.AnnexID, "Imported from "+trim(fileName, 120), by, mode == "merge")
		if err != nil {
			return 0, err
		}
		o.VersionID = v
		opts, _ = json.Marshal(o)
		mode = "merge" // the version is new: there is nothing of its own to clear
	}
	chunkNext := 0
	if mode == "replace" {
		chunkNext = -1 // clear the target first
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO import_jobs (kind, file_name, status, mode, plan_id, carrier_id, annex_id, dataset, options, chunk_next, created_by)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`, kind, trim(fileName, 160), "queued", mode, nullID(t.PlanID), nullID(t.CarrierID), nullID(t.AnnexID), trim(t.Dataset, 80), string(opts), chunkNext, trim(by, 64))
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	rd := NewReader(body)
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	seq, rows, inChunk := 0, 0, 0
	flush := func() error {
		w.Flush()
		if inChunk == 0 {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO import_chunks (job_id, seq, data) VALUES (?,?,?)`, id, seq, buf.Bytes()); err != nil {
			return err
		}
		seq++
		inChunk = 0
		buf.Reset()
		return nil
	}
	skippedHeader := !o.HasHeader
	for {
		rec, line, err := rd.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, fmt.Errorf("line %d is not readable CSV: %v", line, err)
		}
		if !skippedHeader {
			skippedHeader = true
			continue
		}
		w.Write(append([]string{strconv.Itoa(line)}, rec...))
		rows++
		inChunk++
		if inChunk >= ChunkRows {
			if err := flush(); err != nil {
				return 0, err
			}
		}
	}
	if err := flush(); err != nil {
		return 0, err
	}
	if rows == 0 {
		return 0, errors.New("the file has no rows to import")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE import_jobs SET total_rows=?, chunks_total=? WHERE id=?`, rows, seq, id); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// Refuse records an import that the abort policy stopped: a failed job with every rejected row and nothing written.
func Refuse(ctx context.Context, db *sql.DB, kind, fileName, mode, by string, t Target, o Options, p Preview) (int64, error) {
	if mode != "replace" {
		mode = "merge"
	}
	opts, _ := json.Marshal(o)
	nullID := func(v int64) any {
		if v <= 0 {
			return nil
		}
		return v
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	msg := fmt.Sprintf("%d rows were rejected and the policy is Abort, so nothing was written.", p.Rejected)
	res, err := tx.ExecContext(ctx, `INSERT INTO import_jobs (kind, file_name, status, mode, plan_id, carrier_id, annex_id, dataset, options, total_rows, processed_rows,
		rejected, error, created_by, started_at, finished_at) VALUES (?,?,'failed',?,?,?,?,?,?,?,?,?,?,?,NOW(),NOW())`,
		kind, trim(fileName, 160), mode, nullID(t.PlanID), nullID(t.CarrierID), nullID(t.AnnexID), trim(t.Dataset, 80), string(opts), p.Rows, p.Checked, p.Rejected, trim(msg, 255), trim(by, 64))
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	list := p.AllBad
	if len(list) == 0 {
		list = p.Bad
	}
	for i := 0; i < len(list); i += 500 {
		part := list[i:min(i+500, len(list))]
		ph := strings.TrimSuffix(strings.Repeat("(?,?,?,?,?,?),", len(part)), ",")
		args := make([]any, 0, 6*len(part))
		for _, b := range part {
			args = append(args, id, b.Line, b.Code, b.Field, trim(b.Reason, 255), b.Raw)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO import_rejects (job_id, line, code, field, reason, raw) VALUES `+ph, args...); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}

func trim(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// ---------------------------------------------------------------- processing

// claim takes a job for this process for one minute. false: someone else has it or it is finished.
func claim(ctx context.Context, db *sql.DB, id int64) bool {
	res, err := db.ExecContext(ctx, `UPDATE import_jobs SET status='running', lease_until=NOW() + INTERVAL 60 SECOND, started_at=COALESCE(started_at, NOW())
		WHERE id=? AND (status='queued' OR (status='running' AND (lease_until IS NULL OR lease_until < NOW())))`, id)
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n == 1
}

// Run processes one job to the end. Safe to call from several places: only one claims it.
func Run(ctx context.Context, db *sql.DB, id int64) {
	if !claim(ctx, db, id) {
		return
	}
	for ctx.Err() == nil {
		more, err := step(ctx, db, id)
		if err != nil {
			log.Printf("rates import %d: %v", id, err)
			db.ExecContext(ctx, `UPDATE import_jobs SET status='failed', error=?, finished_at=NOW(), lease_until=NULL WHERE id=? AND status='running'`, trim(err.Error(), 255), id)
			Invalidate()
			return
		}
		if !more {
			return
		}
	}
}

// Resume picks up queued jobs and jobs whose worker stopped (for example after a restart).
// It returns when the budget is spent; the next tick continues.
func Resume(ctx context.Context, db *sql.DB, budget time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	rows, err := db.QueryContext(ctx, `SELECT id FROM import_jobs WHERE status='queued' OR (status='running' AND (lease_until IS NULL OR lease_until < NOW())) ORDER BY id LIMIT 20`)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		Run(ctx, db, id)
	}
	return nil
}

func loadJob(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id int64, lock bool) (Job, error) {
	s := `SELECT ` + JobCols + ` FROM import_jobs WHERE id=?`
	if lock {
		s += ` FOR UPDATE`
	}
	return ScanJob(q.QueryRowContext(ctx, s, id))
}

// step does one unit of work. more is false when the job is finished or no longer ours.
func step(ctx context.Context, db *sql.DB, id int64) (more bool, err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	j, err := loadJob(ctx, tx, id, true)
	if err != nil {
		return false, err
	}
	if j.Status != "running" {
		return false, nil // cancelled
	}
	t := tables[j.Kind]
	switch {
	case j.ChunkNext < 0:
		n, err := clearBatch(ctx, tx, j, t)
		if err != nil {
			return false, err
		}
		next := -1
		if n < ChunkRows {
			next = 0
		}
		if _, err := tx.ExecContext(ctx, `UPDATE import_jobs SET removed=removed+?, chunk_next=?, lease_until=NOW() + INTERVAL 60 SECOND WHERE id=?`, n, next, id); err != nil {
			return false, err
		}
	case j.ChunkNext < j.ChunksAll:
		var data []byte
		if err := tx.QueryRowContext(ctx, `SELECT data FROM import_chunks WHERE job_id=? AND seq=?`, id, j.ChunkNext).Scan(&data); err != nil {
			return false, fmt.Errorf("chunk %d: %w", j.ChunkNext, err)
		}
		c, err := writeChunk(ctx, tx, j, t, data)
		if err != nil {
			return false, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE import_jobs SET processed_rows=processed_rows+?, written=written+?, unchanged=unchanged+?, rejected=rejected+?,
			chunk_next=chunk_next+1, lease_until=NOW() + INTERVAL 60 SECOND WHERE id=?`, c.rows, c.written, c.unchanged, c.rejected, id); err != nil {
			return false, err
		}
	default:
		if _, err := tx.ExecContext(ctx, `DELETE FROM import_chunks WHERE job_id=?`, id); err != nil {
			return false, err
		}
		if j.Kind == KindSurcharges && j.Options.VersionID > 0 {
			if err := Publish(ctx, tx, j.Options.VersionID, j.CreatedBy); err != nil {
				return false, err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE import_jobs SET status='done', finished_at=NOW(), lease_until=NULL WHERE id=?`, id); err != nil {
			return false, err
		}
		if err := tx.Commit(); err != nil {
			return false, err
		}
		Invalidate()
		return false, nil
	}
	return true, tx.Commit()
}

type counts struct{ rows, written, unchanged, rejected int }

// selectRows reads existing rows by natural key: key string -> column -> value (NULL as nil).
func selectRows(ctx context.Context, tx *sql.Tx, t table, where string, args ...any) (map[string]map[string]*string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT * FROM `+t.name+` WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	out := map[string]map[string]*string{}
	for rows.Next() {
		vals := make([]sql.NullString, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := map[string]*string{}
		for i, c := range cols {
			if vals[i].Valid {
				v := vals[i].String
				m[c] = &v
			} else {
				m[c] = nil
			}
		}
		out[rowKey(t, m)] = m
	}
	return out, rows.Err()
}

func rowKey(t table, m map[string]*string) string {
	parts := make([]string, len(t.key))
	for i, k := range t.key {
		if v := m[k]; v != nil {
			parts[i] = *v
		}
	}
	return strings.Join(parts, "|")
}

func recordChange(ctx context.Context, tx *sql.Tx, job int64, t table, keyVals map[string]*string, prev map[string]*string) error {
	k := map[string]*string{}
	for _, c := range t.key {
		k[c] = keyVals[c]
	}
	kb, _ := json.Marshal(k)
	var pv any
	if prev != nil {
		b, _ := json.Marshal(prev)
		pv = string(b)
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO import_changes (job_id, rkey, prev) VALUES (?,?,?)`, job, string(kb), pv)
	return err
}

// clearBatch removes up to ChunkRows rows of a replace job's target, recording each for reversal.
func clearBatch(ctx context.Context, tx *sql.Tx, j Job, t table) (int, error) {
	where, args := "1=1", []any{}
	if t.target != "" {
		where, args = t.target+"=?", []any{j.targetID()}
	}
	existing, err := selectRows(ctx, tx, t, where+fmt.Sprintf(" LIMIT %d", ChunkRows), args...)
	if err != nil {
		return 0, err
	}
	for _, prev := range existing {
		if err := recordChange(ctx, tx, j.ID, t, prev, prev); err != nil {
			return 0, err
		}
		w, a := keyWhere(t, prev)
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+t.name+` WHERE `+w, a...); err != nil {
			return 0, err
		}
	}
	return len(existing), nil
}

func keyWhere(t table, m map[string]*string) (string, []any) {
	parts := make([]string, len(t.key))
	args := make([]any, len(t.key))
	for i, k := range t.key {
		parts[i] = "`" + k + "`=?"
		args[i] = m[k]
	}
	return strings.Join(parts, " AND "), args
}

func writeChunk(ctx context.Context, tx *sql.Tx, j Job, t table, data []byte) (counts, error) {
	var c counts
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil {
		return c, err
	}
	type good struct {
		line int
		row  Row
	}
	var rows []good
	seen := map[string]bool{}
	reject := func(line int, rec []string, bad *Reject) error {
		c.rejected++
		_, err := tx.ExecContext(ctx, `INSERT INTO import_rejects (job_id, line, code, field, reason, raw) VALUES (?,?,?,?,?,?)`,
			j.ID, line, bad.Code, bad.Field, trim(bad.Reason, 255), raw(rec))
		return err
	}
	for _, rec := range recs {
		c.rows++
		line, _ := strconv.Atoi(rec[0])
		row, bad := Validate(j.Kind, j.Options, rec[1:])
		if bad == nil {
			k := keyOf(j.Kind, row)
			if seen[k] {
				bad = rej("DUPLICATE_KEY", t.key[len(t.key)-1], "The same key appears earlier in this file.")
			}
			seen[k] = true
		}
		if bad != nil {
			if err := reject(line, rec[1:], bad); err != nil {
				return c, err
			}
			continue
		}
		if t.target != "" {
			row[t.target] = strconv.FormatInt(j.targetID(), 10)
		}
		switch j.Kind {
		case KindSurcharges:
			if j.AnnexID != nil {
				row["annex_id"] = strconv.FormatInt(*j.AnnexID, 10)
			}
		case KindRates, KindNPANXX:
			row["effective_from"], row["effective_to"] = j.Options.EffectiveFrom, j.Options.EffectiveTo
			row["status"] = DatedStatus(j.Options.EffectiveFrom, j.Options.EffectiveTo, time.Now())
		}
		if j.Kind == KindLERG {
			row["job_id"] = strconv.FormatInt(j.ID, 10)
		}
		if _, ok := row["status"]; !ok && contains(t.cols, "status") {
			row["status"] = "active"
		}
		rows = append(rows, good{line, row})
	}
	// existing rows, looked up by natural key in batches
	existing := map[string]map[string]*string{}
	for i := 0; i < len(rows); i += 500 {
		end := min(i+500, len(rows))
		var ph []string
		var args []any
		for _, g := range rows[i:end] {
			p := make([]string, len(t.key))
			for n, k := range t.key {
				p[n] = "?"
				args = append(args, g.row[k])
			}
			ph = append(ph, "("+strings.Join(p, ",")+")")
		}
		m, err := selectRows(ctx, tx, t, "("+quoteCols(t.key)+") IN ("+strings.Join(ph, ",")+")", args...)
		if err != nil {
			return c, err
		}
		for k, v := range m {
			existing[k] = v
		}
	}
	var inserts []Row
	for _, g := range rows {
		km := map[string]*string{}
		for _, k := range t.key {
			v := g.row[k]
			km[k] = &v
		}
		prev, found := existing[rowKey(t, km)]
		if !found {
			inserts = append(inserts, g.row)
			if err := recordChange(ctx, tx, j.ID, t, toPtr(g.row), nil); err != nil {
				return c, err
			}
			continue
		}
		if same(t, prev, g.row) {
			c.unchanged++
			continue
		}
		if err := recordChange(ctx, tx, j.ID, t, prev, prev); err != nil {
			return c, err
		}
		var set []string
		var args []any
		for _, col := range t.cols {
			set = append(set, "`"+col+"`=?")
			args = append(args, nullable(col, g.row[col]))
		}
		w, wa := keyWhere(t, prev)
		if _, err := tx.ExecContext(ctx, `UPDATE `+t.name+` SET `+strings.Join(set, ",")+` WHERE `+w, append(args, wa...)...); err != nil {
			return c, err
		}
		c.written++
	}
	for i := 0; i < len(inserts); i += 500 {
		end := min(i+500, len(inserts))
		var ph []string
		var args []any
		one := "(" + strings.TrimSuffix(strings.Repeat("?,", len(t.cols)), ",") + ")"
		for _, row := range inserts[i:end] {
			ph = append(ph, one)
			for _, col := range t.cols {
				args = append(args, nullable(col, row[col]))
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO `+t.name+` (`+quoteCols(t.cols)+`) VALUES `+strings.Join(ph, ","), args...); err != nil {
			return c, err
		}
		c.written += end - i
	}
	return c, nil
}

// nullable writes empty dates as NULL.
func nullable(col, v string) any {
	if v == "" && (col == "effective_from" || col == "effective_to" || col == "eff_from" || col == "eff_to") {
		return nil
	}
	return v
}

func toPtr(r Row) map[string]*string {
	m := map[string]*string{}
	for k, v := range r {
		v := v
		m[k] = &v
	}
	return m
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func quoteCols(cols []string) string {
	q := make([]string, len(cols))
	for i, c := range cols {
		q[i] = "`" + c + "`"
	}
	return strings.Join(q, ",")
}

// same reports whether an existing row already holds the new values (job_id ignored).
func same(t table, prev map[string]*string, row Row) bool {
	for _, col := range t.cols {
		if col == "job_id" {
			continue
		}
		p := prev[col]
		v := row[col]
		if p == nil {
			if v != "" {
				return false
			}
			continue
		}
		if t.money[col] {
			a, _ := money.Parse(*p)
			b, _ := money.Parse(v)
			if a != b {
				return false
			}
			continue
		}
		if *p != v && !(len(*p) >= 10 && len(v) == 10 && (*p)[:10] == v) {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------- reversal

var reIdent = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// ErrNotLatest means a newer import changed the same target, so this one cannot be reversed safely.
var ErrNotLatest = errors.New("a newer import changed the same data; reverse that one first")

// Revert undoes every change a finished, failed or cancelled job made, newest first.
func Revert(ctx context.Context, db *sql.DB, id int64, by string) (int, error) {
	j, err := loadJob(ctx, db, id, false)
	if err != nil {
		return 0, err
	}
	switch j.Status {
	case "done", "failed", "cancelled":
	case "reverted":
		return 0, errors.New("this import was already reversed")
	default:
		return 0, errors.New("the import is still running; cancel it first")
	}
	t := tables[j.Kind]
	var newer int
	q := `SELECT COUNT(*) FROM import_jobs WHERE id>? AND kind=? AND status IN ('done','failed','cancelled','running','queued')`
	args := []any{id, j.Kind}
	switch {
	case j.Kind == KindSurcharges && j.AnnexID != nil:
		q += ` AND annex_id=?`
		args = append(args, *j.AnnexID)
	case t.target == "plan_id" || t.target == "carrier_id":
		q += ` AND ` + t.target + `=?`
		args = append(args, j.targetID())
	}
	if err := db.QueryRowContext(ctx, q, args...).Scan(&newer); err != nil {
		return 0, err
	}
	if newer > 0 {
		return 0, ErrNotLatest
	}
	undone := 0
	if j.Kind == KindSurcharges && j.Options.VersionID > 0 {
		// the import wrote only into its own version: dropping that version (its rules go with it) undoes it
		// and puts the version that was live before back in place.
		db.QueryRowContext(ctx, `SELECT COUNT(*) FROM surcharges WHERE version_id=?`, j.Options.VersionID).Scan(&undone)
		if err := dropVersion(ctx, db, j.Options.VersionID, by); err != nil {
			return 0, err
		}
		db.ExecContext(ctx, `DELETE FROM import_changes WHERE job_id=?`, id)
		_, err = db.ExecContext(ctx, `UPDATE import_jobs SET status='reverted', reverted_at=NOW(), reverted_by=? WHERE id=?`, trim(by, 64), id)
		Invalidate()
		return undone, err
	}
	for {
		n, err := revertBatch(ctx, db, j, t)
		if err != nil {
			return undone, err
		}
		undone += n
		if n == 0 {
			break
		}
	}
	_, err = db.ExecContext(ctx, `UPDATE import_jobs SET status='reverted', reverted_at=NOW(), reverted_by=? WHERE id=?`, trim(by, 64), id)
	Invalidate()
	return undone, err
}

func revertBatch(ctx context.Context, db *sql.DB, j Job, t table) (int, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT id, rkey, prev FROM import_changes WHERE job_id=? ORDER BY id DESC LIMIT 1000`, j.ID)
	if err != nil {
		return 0, err
	}
	type change struct {
		id   int64
		key  map[string]*string
		prev map[string]*string
	}
	var list []change
	for rows.Next() {
		var c change
		var k string
		var p sql.NullString
		if err := rows.Scan(&c.id, &k, &p); err != nil {
			rows.Close()
			return 0, err
		}
		json.Unmarshal([]byte(k), &c.key)
		if p.Valid {
			json.Unmarshal([]byte(p.String), &c.prev)
		}
		list = append(list, c)
	}
	rows.Close()
	if len(list) == 0 {
		return 0, nil
	}
	for _, c := range list {
		w, a := keyWhere(t, c.key)
		if c.prev == nil {
			if _, err := tx.ExecContext(ctx, `DELETE FROM `+t.name+` WHERE `+w, a...); err != nil {
				return 0, err
			}
		} else {
			var cols, ph, upd []string
			var args []any
			for col, v := range c.prev {
				if !reIdent.MatchString(col) {
					continue
				}
				cols = append(cols, "`"+col+"`")
				ph = append(ph, "?")
				upd = append(upd, "`"+col+"`=VALUES(`"+col+"`)")
				args = append(args, v)
			}
			// the row may have been deleted by a replace, or changed: put it back as it was
			if _, err := tx.ExecContext(ctx, `DELETE FROM `+t.name+` WHERE `+w, a...); err != nil {
				return 0, err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO `+t.name+` (`+strings.Join(cols, ",")+`) VALUES (`+strings.Join(ph, ",")+`)
				ON DUPLICATE KEY UPDATE `+strings.Join(upd, ","), args...); err != nil {
				return 0, err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM import_changes WHERE id=?`, c.id); err != nil {
			return 0, err
		}
	}
	return len(list), tx.Commit()
}
