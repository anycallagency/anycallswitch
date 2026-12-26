package anycall

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// NewsItem is one message Any Call pushes to every switch admin panel (floating window).
// It arrives in the licence check-in reply.
type NewsItem struct {
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	Body        string `json:"body"`
	Level       string `json:"level"`
	LinkURL     string `json:"link_url"`
	LinkLabel   string `json:"link_label"`
	PublishedAt string `json:"published_at"`
}

// newsRead lists the items this switch's admins have opened, so Any Call can count readers.
func newsRead(ctx context.Context, db *sql.DB) []int64 {
	rows, err := db.QueryContext(ctx, `SELECT id FROM anycall_news WHERE read_at IS NOT NULL ORDER BY id DESC LIMIT 200`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			out = append(out, id)
		}
	}
	return out
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// storeNews keeps exactly the items Any Call sent: new ones are added, changed ones updated (read state
// kept), and withdrawn or expired ones removed. A nil list (old Any Call reply) changes nothing.
func storeNews(ctx context.Context, db *sql.DB, items []NewsItem, sent bool) {
	if !sent {
		return
	}
	keep := []any{}
	marks := []string{}
	for _, n := range items {
		if n.ID <= 0 || strings.TrimSpace(n.Title) == "" {
			continue
		}
		lvl := n.Level
		switch lvl {
		case "info", "update", "warning", "critical":
		default:
			lvl = "info"
		}
		link := clip(n.LinkURL, 255)
		if !strings.HasPrefix(strings.ToLower(link), "https://") {
			link = "" // only https links are shown
		}
		pub := time.Now().UTC()
		if t, err := time.Parse(time.RFC3339, n.PublishedAt); err == nil {
			pub = t.UTC()
		}
		db.ExecContext(ctx, `INSERT INTO anycall_news (id, title, body, level, link_url, link_label, published_at)
			VALUES (?,?,?,?,?,?,?)
			ON DUPLICATE KEY UPDATE title=VALUES(title), body=VALUES(body), level=VALUES(level),
				link_url=VALUES(link_url), link_label=VALUES(link_label), published_at=VALUES(published_at)`,
			n.ID, clip(n.Title, 120), clip(n.Body, 4000), lvl, link, clip(n.LinkLabel, 60), pub.Format("2006-01-02 15:04:05"))
		keep = append(keep, n.ID)
		marks = append(marks, "?")
	}
	if len(keep) == 0 {
		db.ExecContext(ctx, `DELETE FROM anycall_news`)
		return
	}
	db.ExecContext(ctx, `DELETE FROM anycall_news WHERE id NOT IN (`+strings.Join(marks, ",")+`)`, keep...)
}
