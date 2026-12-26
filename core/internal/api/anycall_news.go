package api

import (
	"database/sql"
	"net/http"
	"strconv"
)

// News Any Call pushes to this switch (licence check-in reply, anycall.storeNews), shown to every
// staff member in the panel's floating "Any Call updates" window.

func (a *API) newsList(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT id, title, body, level, link_url, link_label,
		DATE_FORMAT(published_at, '%Y-%m-%dT%H:%i:%sZ'), read_at IS NOT NULL
		FROM anycall_news ORDER BY published_at DESC, id DESC LIMIT 50`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	unread := 0
	for rows.Next() {
		var id int64
		var title, body, level, link, label, pub string
		var read bool
		if err := rows.Scan(&id, &title, &body, &level, &link, &label, &pub, &read); err != nil {
			serverError(w, err)
			return
		}
		if !read {
			unread++
		}
		out = append(out, map[string]any{"id": id, "title": title, "body": body, "level": level,
			"link_url": link, "link_label": label, "published_at": pub, "read": read})
	}
	ok(w, map[string]any{"items": out, "unread": unread})
}

// newsRead marks one item (or all, id "all") as read. The read is reported to Any Call at the next check-in.
func (a *API) newsRead(w http.ResponseWriter, r *http.Request) {
	who := ""
	if u := currentUser(r); u != nil {
		who = u.Username
	}
	var res sql.Result
	var err error
	if id := r.PathValue("id"); id == "all" {
		res, err = a.DB.ExecContext(r.Context(), `UPDATE anycall_news SET read_at=UTC_TIMESTAMP(), read_by=? WHERE read_at IS NULL`, trimTo(who, 80))
	} else {
		n, perr := strconv.ParseInt(id, 10, 64)
		if perr != nil || n <= 0 {
			fail(w, http.StatusBadRequest, "No such update.")
			return
		}
		res, err = a.DB.ExecContext(r.Context(), `UPDATE anycall_news SET read_at=UTC_TIMESTAMP(), read_by=? WHERE id=? AND read_at IS NULL`, trimTo(who, 80), n)
	}
	if err != nil {
		serverError(w, err)
		return
	}
	n, _ := res.RowsAffected()
	ok(w, map[string]any{"marked": n})
}
