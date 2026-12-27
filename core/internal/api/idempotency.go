package api

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/go-sql-driver/mysql"
)

// A refill sent with the header Idempotency-Key moves money once: the key is stored in the same transaction as
// the money, and a repeat of the request gets the first answer.

const idemHeader = "Idempotency-Key"

func idemKey(r *http.Request) (string, error) {
	k := strings.TrimSpace(r.Header.Get(idemHeader))
	if len(k) > 200 {
		return "", badInput("The Idempotency-Key is too long: 200 characters at most.")
	}
	for i := 0; i < len(k); i++ {
		if k[i] < 0x21 || k[i] > 0x7e {
			return "", badInput("The Idempotency-Key may only hold letters, digits and signs, without spaces.")
		}
	}
	return k, nil
}

// idemPrint identifies a request: the same key with another request is a mistake, not a repeat.
func idemPrint(parts ...any) string {
	b, _ := json.Marshal(parts)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// idemClaim reserves the request's key inside tx, before any money moves. done means the answer was written:
// the first answer again, or a refusal. Two requests at the same moment wait for each other on the key.
func (a *API) idemClaim(w http.ResponseWriter, r *http.Request, tx *sql.Tx, print string) (key string, done bool) {
	key, err := idemKey(r)
	if err != nil {
		a.writeError(w, err)
		return "", true
	}
	if key == "" {
		return "", false
	}
	_, err = tx.ExecContext(r.Context(), `INSERT INTO api_idempotency (idem_key, fingerprint, response, created_by) VALUES (?,?,'',?)`,
		key, print, trimTo(currentUser(r).Username, 64))
	if err == nil {
		return key, false
	}
	var dup *mysql.MySQLError
	if !errors.As(err, &dup) || dup.Number != 1062 {
		serverError(w, err)
		return key, true
	}
	var was, body string
	if err := tx.QueryRowContext(r.Context(), `SELECT fingerprint, response FROM api_idempotency WHERE idem_key=?`, key).Scan(&was, &body); err != nil {
		serverError(w, err)
		return key, true
	}
	if was != print {
		fail(w, http.StatusConflict, "This Idempotency-Key was already used for another request. Use a new key for each refill.")
		return key, true
	}
	w.Header().Set("Idempotency-Replayed", "true")
	ok(w, json.RawMessage(body))
	return key, true
}

// idemStore keeps the answer for repeats. Call it inside tx, right before the commit.
func idemStore(ctx context.Context, tx *sql.Tx, key string, answer any) error {
	if key == "" {
		return nil
	}
	b, err := json.Marshal(answer)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE api_idempotency SET response=? WHERE idem_key=?`, string(b), key); err != nil {
		return fmt.Errorf("store idempotency key: %w", err)
	}
	return nil
}
