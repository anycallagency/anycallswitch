package anycall

// Parts of the Any Call link the admin can leave out.
// Settings anycall_use_sms / anycall_use_numbers / anycall_use_esim: "0" = off, anything else = on (the
// default). An off part is not synced, and what it had put on sale is taken off sale at once.

import (
	"context"
	"database/sql"
)

// Part names, as the API and settings use them.
var PartNames = []string{"sms", "numbers", "esim"}

// Uses reports whether the admin uses this part of the Any Call link.
func Uses(set map[string]string, part string) bool { return set["anycall_use_"+part] != "0" }

const offNote = "Switched off by you: not loaded from Any Call. Switch it on to load it again."

// StopPart takes one part's Any Call stock off sale and marks it off. History stays; numbers customers
// already hold keep working.
func StopPart(ctx context.Context, db *sql.DB, part string) {
	switch part {
	case "sms":
		db.ExecContext(ctx, `UPDATE sms_providers SET status='disabled' WHERE source=?`, Source)
		db.ExecContext(ctx, `DELETE FROM sms_prices WHERE source=?`, Source)
	case "esim":
		db.ExecContext(ctx, `UPDATE esim_providers SET status='disabled' WHERE source=?`, Source)
		db.ExecContext(ctx, `UPDATE esim_packages SET status='disabled' WHERE source=?`, Source)
	case "numbers":
		db.ExecContext(ctx, `UPDATE dids d JOIN number_providers p ON p.id=d.provider_id SET d.listed=0
			WHERE p.source=? AND d.anycall_id IS NOT NULL AND d.anycall_owned=0 AND d.customer_id IS NULL AND d.status='available'`, Source)
	default:
		return
	}
	UpdateState(ctx, db, func(s *State) {
		p := Part{Status: "off", Note: offNote}
		switch part {
		case "sms":
			s.SMS = p
		case "esim":
			s.ESIM = p
		case "numbers":
			s.Numbers = p
		}
	})
}
