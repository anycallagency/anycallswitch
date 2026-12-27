package api

import (
	"context"
	"database/sql"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"anycall-switch/internal/money"
	"anycall-switch/internal/store"
)

// The clients module: resellers (admin screen, reseller portal and two-level call
// billing in internal/agi/hooks_cdr.go) and app users (desktop and mobile app sign-in).

func init() {
	settingKeys["reseller_refill_factor"] = "int"
	settingKeys["reseller_domain_target"] = "str"
	settingKeys["app_session_days"] = "int"
}

// clientsRoutes: resellers, the reseller portal API and app users. Owned by the clients module.
func (a *API) clientsRoutes(mux *http.ServeMux) {
	g := a.guard
	// admin: resellers
	mux.HandleFunc("GET /api/resellers", g("resellers", a.resellerList))
	mux.HandleFunc("POST /api/resellers", g("resellers", a.resellerCreate))
	mux.HandleFunc("GET /api/resellers/{id}", g("resellers", a.resellerGet))
	mux.HandleFunc("PATCH /api/resellers/{id}", g("resellers", a.resellerUpdate))
	mux.HandleFunc("DELETE /api/resellers/{id}", g("resellers", a.resellerDelete))
	mux.HandleFunc("POST /api/resellers/{id}/password", g("resellers", a.resellerPassword))
	mux.HandleFunc("POST /api/resellers/{id}/status", g("resellers", a.resellerStatus))
	mux.HandleFunc("POST /api/resellers/{id}/balance", g("resellers", a.resellerBalance))
	mux.HandleFunc("GET /api/resellers/{id}/ledger", g("resellers", a.resellerLedgerAdmin))
	mux.HandleFunc("GET /api/resellers/{id}/customers", g("resellers", a.resellerCustomersAdmin))
	mux.HandleFunc("POST /api/resellers/{id}/customers", g("resellers", a.resellerAssign))
	mux.HandleFunc("GET /api/resellers/{id}/candidates", g("resellers", a.resellerCandidates))
	mux.HandleFunc("DELETE /api/resellers/{id}/customers/{cid}", g("resellers", a.resellerUnassign))
	mux.HandleFunc("GET /api/reseller-topups", g("resellers", a.resellerTopupsAdmin))
	mux.HandleFunc("POST /api/reseller-topups/{id}/approve", g("resellers", a.resellerTopupDecide(true)))
	mux.HandleFunc("POST /api/reseller-topups/{id}/reject", g("resellers", a.resellerTopupDecide(false)))

	// admin: app users
	mux.HandleFunc("GET /api/app-users", g("customers", a.appUsers))
	mux.HandleFunc("GET /api/app-users/{id}/devices", g("customers", a.appUserDevices))
	mux.HandleFunc("POST /api/app-users/{id}/sign-out", g("customers", a.appUserSignOut))

	// the desktop and mobile apps
	mux.HandleFunc("POST /api/mobile/login", a.mobileLogin)
	mux.HandleFunc("POST /api/mobile/logout", a.mobileGuard(a.mobileLogout))
	mux.HandleFunc("GET /api/mobile/me", a.mobileGuard(a.mobileMe))
	mux.HandleFunc("GET /api/mobile/calls", a.mobileGuard(a.mobileCalls))

	// the reseller portal (/reseller)
	a.resellerPortalRoutes(mux)
}

// ---------------------------------------------------------------- shared helpers

// cliQuerier is a *sql.DB or a *sql.Tx.
type cliQuerier interface {
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
}

// cliRows runs a query and returns each row as a map: integers as numbers, money
// and text as strings, times as times, NULL as null.
func cliRows(ctx context.Context, db cliQuerier, q string, args ...any) ([]map[string]any, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.ColumnTypes()
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := make(map[string]any, len(cols))
		for i, c := range cols {
			v := vals[i]
			if b, ok := v.([]byte); ok {
				v = string(b)
				switch strings.TrimPrefix(c.DatabaseTypeName(), "UNSIGNED ") {
				case "INT", "BIGINT", "TINYINT", "SMALLINT", "MEDIUMINT":
					if n, err := strconv.ParseInt(string(b), 10, 64); err == nil {
						v = n
					}
				}
			}
			m[c.Name()] = v
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// cliRow is cliRows for one row; nil when there is none.
func cliRow(ctx context.Context, db cliQuerier, q string, args ...any) (map[string]any, error) {
	rows, err := cliRows(ctx, db, q, args...)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

var (
	reCliSlugBad = regexp.MustCompile(`[^a-z0-9]+`)
	reCliLogin   = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,100}$`)
	reCliColor   = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
	reCliDomain  = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
)

func cliSlug(s string) string {
	s = strings.Trim(reCliSlugBad.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 50 {
		s = strings.Trim(s[:50], "-")
	}
	if s == "" {
		s = "reseller"
	}
	return s
}

// cliMoney reads a DECIMAL that came back as a string.
func cliMoney(v any) money.Micro {
	switch t := v.(type) {
	case string:
		m, _ := money.Parse(t)
		return m
	case int64:
		return money.Micro(t * 1_000_000)
	}
	return 0
}

// cliPlatform turns the free-text device name an app sends at sign-in into a platform.
// Windows and macOS both count as the desktop app. Anything else is "unknown" and is shown as such.
func cliPlatform(device string) string {
	d := strings.ToLower(strings.TrimSpace(device))
	switch {
	case d == "":
		return "unknown"
	case strings.Contains(d, "ios") || strings.Contains(d, "iphone") || strings.Contains(d, "ipad"):
		return "ios"
	case strings.Contains(d, "android"):
		return "android"
	case strings.Contains(d, "win") || strings.Contains(d, "mac") || strings.Contains(d, "desktop"):
		return "windows"
	}
	return "unknown"
}

// refillFactor is the reseller's refill multiplier: its own, else the default (setting, else 5). -1 means no cap.
func refillFactor(ctx context.Context, db store.Querier, own any) float64 {
	if s, ok := own.(string); ok {
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return f
		}
	}
	var v string
	db.QueryRowContext(ctx, `SELECT v FROM settings WHERE k='reseller_refill_factor'`).Scan(&v)
	if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && f > 0 {
		return f
	}
	return 5
}

// cliRefillRoom says how much more credit a reseller may give its customers. The cap is
// (total ever funded into the wallet x factor); spending on calls never lowers it.
func cliRefillRoom(factor float64, funded, refilled money.Micro) (room, limit money.Micro, unlimited bool) {
	if factor < 0 {
		return 0, 0, true
	}
	limit = money.FromFloat(float64(funded) / 1e6 * factor)
	room = limit - refilled
	if room < 0 {
		room = 0
	}
	return room, limit, false
}
