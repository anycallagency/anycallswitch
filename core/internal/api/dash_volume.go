package api

import (
	"net/http"
	"time"
)

// dashVolume is the dashboard's call-volume chart with Any Call's range buttons (1h, 6h, 24h, 7d).
// Every point is a count from cdrs (started_at is UTC; TIMESTAMPDIFF keeps the bucket free of the DB time
// zone); empty buckets are zero, never left out. Same customer scope as
// the dashboard.
func (a *API) dashVolume(w http.ResponseWriter, r *http.Request) {
	ranges := map[string][2]time.Duration{ // span, bucket
		"1h": {time.Hour, 5 * time.Minute}, "6h": {6 * time.Hour, 15 * time.Minute},
		"24h": {24 * time.Hour, time.Hour}, "7d": {7 * 24 * time.Hour, 6 * time.Hour},
	}
	key := r.URL.Query().Get("range")
	rg, okR := ranges[key]
	if !okR {
		key, rg = "24h", ranges["24h"]
	}
	span, bucket := rg[0], rg[1]
	bs := int64(bucket / time.Second)
	end := time.Now().UTC().Truncate(bucket)
	start := end.Add(-span + bucket)
	sw, sa := custScope(r, "customer_id")
	args := append([]any{bs, bs, start.Format("2006-01-02 15:04:05")}, sa...)
	type pt struct {
		T        string `json:"t"`
		Attempts int64  `json:"attempts"`
		Answered int64  `json:"answered"`
		Failed   int64  `json:"failed"`
	}
	got := map[int64]pt{}
	rows, err := a.DB.QueryContext(r.Context(), `SELECT FLOOR(TIMESTAMPDIFF(SECOND,'1970-01-01 00:00:00',started_at)/?)*? b, COUNT(*),
			COALESCE(SUM(disposition='ANSWERED'),0), COALESCE(SUM(disposition NOT IN ('ANSWERED','ON-NET')),0)
		FROM cdrs WHERE started_at >= ?`+sw+` GROUP BY b`, args...)
	if err != nil {
		fail(w, http.StatusInternalServerError, "Could not read the call volume.")
		return
	}
	for rows.Next() {
		var b int64
		var p pt
		if rows.Scan(&b, &p.Attempts, &p.Answered, &p.Failed) == nil {
			got[b] = p
		}
	}
	rows.Close()
	points := make([]pt, 0, int(span/bucket))
	for t := start; !t.After(end); t = t.Add(bucket) {
		p := got[t.Unix()]
		p.T = t.Format("2006-01-02T15:04:05Z")
		points = append(points, p)
	}
	ok(w, map[string]any{"range": key, "bucket_seconds": bs, "points": points})
}
