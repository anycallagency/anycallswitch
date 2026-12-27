// Package voicemail takes the messages callers leave in an IVR from Asterisk's files into the database.
//
// Asterisk and the switch are different users, so the files go to a folder both can use (made by
// install.sh and update.sh). The call engine stores a message when its call is over. A file it could not store,
// or that was recorded while the switch was not running, is found by Collect once a minute.
package voicemail

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"regexp"
	"strconv"
	"time"

	"anycall-switch/internal/ivr"
)

// Dir is where Asterisk records (ANYCALL_VOICEMAIL_DIR).
var Dir = "/var/spool/anycall-switch/voicemail"

const (
	shortest = 2                // seconds: anything less is somebody who hung up at the beep
	most     = 1200             // messages one customer can have; the clean-up job aims at fewer
	mostSecs = 10 * 3600        // and their length together: 576 MB in the database and in every backup
	bytesSec = 16000            // 8 kHz mono, 16 bit
	header   = 44               // of a WAV file as Asterisk writes it
	largest  = 20 * 1024 * 1024 // nothing Asterisk records here comes near this
	settled  = 2 * time.Minute  // a file that did not grow for so long belongs to no running recording
	tooOld   = 24 * time.Hour   // a file nobody knows the call of
)

// Message is a recorded message and what is known about its call.
type Message struct {
	File                       string // name in Dir
	CustomerID, IVRID, DIDID   int64
	Number, Caller, Email, UID string
	At                         time.Time
}

var reFile = regexp.MustCompile(`^([A-Za-z0-9.-]{1,60})_([0-9]{1,18})_([a-z0-9]{1,12})\.wav$`)

// Name is the file of a message: the call's unique id, the IVR and its step. "" when it cannot be one.
func Name(uid string, ivrID int64, step string) string {
	if n := fmt.Sprintf("%s_%d_%s.wav", uid, ivrID, step); reFile.MatchString(n) {
		return n
	}
	return ""
}

// Keep stores a message and deletes its file. After an error the file is still there. A message that is
// stored already, one that is too short and one for a full mailbox only lose their file.
func Keep(ctx context.Context, db *sql.DB, m Message) error {
	dir, err := os.OpenRoot(Dir) // a link in the folder cannot lead out of it
	if err != nil {
		return err
	}
	defer dir.Close()
	audio, err := read(dir, m.File)
	if errors.Is(err, fs.ErrNotExist) { // the caller left before the beep
		return nil
	}
	if err != nil {
		return err
	}
	if secs := (len(audio) - header) / bytesSec; secs >= shortest {
		if err := store(ctx, db, m, audio, secs); err != nil {
			return err
		}
	}
	return dir.Remove(m.File)
}

// read gives the recording with a correct header: a file Asterisk did not close still says it is empty.
func read(dir *os.Root, name string) ([]byte, error) {
	f, err := dir.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a file", name)
	}
	b, err := io.ReadAll(io.LimitReader(f, largest))
	if err != nil {
		return nil, err
	}
	if len(b) < header {
		return make([]byte, header), nil // nothing was said
	}
	if string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" || string(b[36:40]) != "data" {
		return nil, fmt.Errorf("%s is not a recording", name)
	}
	b = b[:len(b)-len(b)%2]
	binary.LittleEndian.PutUint32(b[4:], uint32(len(b)-8))
	binary.LittleEndian.PutUint32(b[40:], uint32(len(b)-header))
	return b, nil
}

func store(ctx context.Context, db *sql.DB, m Message, audio []byte, secs int) error {
	for {
		var n, used int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(seconds),0) FROM voicemails WHERE customer_id=?`, m.CustomerID).Scan(&n, &used); err != nil {
			return err
		}
		if n < most && used+secs <= mostSecs {
			break
		}
		// the oldest messages somebody has heard make room
		res, err := db.ExecContext(ctx, `DELETE FROM voicemails WHERE customer_id=? AND heard_at IS NOT NULL ORDER BY created_at, id LIMIT 1`, m.CustomerID)
		if err != nil {
			return err
		}
		if gone, _ := res.RowsAffected(); gone > 0 {
			continue
		}
		text := fmt.Sprintf("The voicemail of customer #%d is full (%d messages or %d hours). New messages are lost until some are deleted.", m.CustomerID, most, mostSecs/3600)
		_, err = db.ExecContext(ctx, `INSERT INTO system_events (severity, scope, message) SELECT 'warning', 'voicemail', ? FROM DUAL
			WHERE NOT EXISTS (SELECT 1 FROM system_events WHERE scope='voicemail' AND message=? AND created_at > UTC_TIMESTAMP() - INTERVAL 1 DAY)`, text, text)
		return err
	}
	// from the customers table: no message is left behind for a customer who was deleted during the call
	_, err := db.ExecContext(ctx, `INSERT IGNORE INTO voicemails (customer_id, ivr_id, did_id, number, caller, uniqueid, seconds, audio, email, created_at)
		SELECT id, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM customers WHERE id=?`, id(m.IVRID), id(m.DIDID), m.Number, m.Caller, m.UID, secs, audio, m.Email, m.At.UTC(), m.CustomerID)
	return err
}

func id(n int64) sql.NullInt64 { return sql.NullInt64{Int64: n, Valid: n > 0} }

// Collect stores the messages whose call the engine could not finish. Who a message is for comes from the
// call's record, never from the file's name.
func Collect(ctx context.Context, db *sql.DB, now time.Time) error {
	list, err := os.ReadDir(Dir)
	if errors.Is(err, fs.ErrNotExist) { // a switch that was not updated with update.sh has no voicemail
		return nil
	}
	if err != nil {
		return err
	}
	for _, f := range list {
		info, err := f.Info()
		part := reFile.FindStringSubmatch(f.Name())
		if err != nil || part == nil || !info.Mode().IsRegular() || now.Sub(info.ModTime()) < settled {
			continue
		}
		m := Message{File: f.Name(), UID: part[1]}
		m.IVRID, _ = strconv.ParseInt(part[2], 10, 64)
		found, err := fromRecord(ctx, db, &m, part[3], info.ModTime())
		if err != nil {
			return err
		}
		if found {
			err = Keep(ctx, db, m)
		}
		if !found || err != nil {
			if err != nil {
				log.Printf("voicemail %s: %v", m.File, err)
			}
			if now.Sub(info.ModTime()) > tooOld {
				log.Printf("voicemail %s: given up", m.File)
				os.Remove(Dir + "/" + m.File)
			}
		}
	}
	return ctx.Err()
}

// fromRecord fills in a message from its call's record. false: there is no record (yet).
func fromRecord(ctx context.Context, db *sql.DB, m *Message, step string, at time.Time) (bool, error) {
	var did sql.NullInt64
	// started_at is indexed, uniqueid is not
	err := db.QueryRowContext(ctx, `SELECT d.customer_id, d.did_id, d.dst, d.src, d.ended_at FROM cdrs d JOIN customers c ON c.id=d.customer_id
		WHERE d.started_at BETWEEN ? AND ? AND d.uniqueid=? AND d.direction='in' LIMIT 1`, at.UTC().Add(-tooOld), at.UTC().Add(time.Minute), m.UID).
		Scan(&m.CustomerID, &did, &m.Number, &m.Caller, &m.At)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	m.DIDID = did.Int64
	var raw []byte
	err = db.QueryRowContext(ctx, `SELECT flow FROM ivrs WHERE id=? AND customer_id=?`, m.IVRID, m.CustomerID).Scan(&raw)
	if err == sql.ErrNoRows { // deleted since
		m.IVRID = 0
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if flow, err := ivr.Parse(raw); err == nil {
		if s := flow.Step(step); s != nil && s.Type == ivr.Voicemail {
			m.Email = s.Email
		}
	}
	return true, nil
}
