package main

import (
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"modernc.org/sqlite"
)

const (
	defaultQueue = "default"
	// tsLayout has a fixed width so that the lexical order of the stored
	// instants is their chronological order.
	tsLayout = "2006-01-02T15:04:05.000000000Z"
)

// store is the SMS queue, kept in a SQLite database.
type store struct {
	db        *sql.DB
	now       func() time.Time
	retention time.Duration
	queue     string
	path      string         // database file, next to which serve keeps its lock
	schema    int            // schema version after migration
	upgrade   *upgradeReport // duplicates merged by this opening, if any (026)
	// versionBackup is the copy made because a new version of bsms opened
	// the database (029), logged once the store is open.
	versionBackup *backupResult
	demo          bool   // demo database: no real SMS (011, setting demo)
	source        string // origin of the events recorded (research R5)
	bell          *journalBell
	observe       func(event) // if set, gets each event once committed
	addEvent      *sql.Stmt   // insertion of an event, parsed once (SC-005)
	evFile        *eventsFileState
}

// errNoStore: the database does not exist, and must not be created.
var errNoStore = errors.New("base absente")

// storeMissing reports whether the database at path does not exist yet.
func storeMissing(path string) bool {
	_, err := os.Stat(path)
	return errors.Is(err, fs.ErrNotExist)
}

// migrations are applied in order, once each; never edit a published one.
var migrations = []string{`
CREATE TABLE queue (
	name       TEXT PRIMARY KEY,
	created_at TEXT NOT NULL
);
INSERT INTO queue (name, created_at) VALUES ('default', strftime('%Y-%m-%dT%H:%M:%fZ', 'now'));
CREATE TABLE sms (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	queue       TEXT NOT NULL REFERENCES queue(name),
	number      TEXT NOT NULL,
	text        TEXT NOT NULL,
	encoding    TEXT NOT NULL CHECK (encoding IN ('gsm7', 'ucs2')),
	segments    INTEGER NOT NULL CHECK (segments BETWEEN 1 AND 3),
	priority    INTEGER NOT NULL DEFAULT 0 CHECK (priority BETWEEN 0 AND 2),
	state       TEXT NOT NULL CHECK (state IN ('pending', 'sending', 'sent', 'rejected', 'unknown', 'expired', 'cancelled')),
	enqueued_at TEXT NOT NULL,
	deadline    TEXT NOT NULL CHECK (deadline > enqueued_at),
	attempts    INTEGER NOT NULL DEFAULT 0,
	last_error  TEXT,
	device      TEXT,
	finished_at TEXT,
	replay_of   INTEGER REFERENCES sms(id) ON DELETE SET NULL,
	replayed_as INTEGER REFERENCES sms(id) ON DELETE SET NULL
);
CREATE INDEX sms_order ON sms (queue, state, priority DESC, enqueued_at, id);
CREATE INDEX sms_finished ON sms (state, finished_at);
`, `
CREATE TABLE contact (
	id         INTEGER PRIMARY KEY,
	alias      TEXT NOT NULL,
	key        TEXT NOT NULL UNIQUE,
	name       TEXT,
	number     TEXT NOT NULL,
	note       TEXT,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX contact_number ON contact (number);
CREATE TABLE contact_group (
	id          INTEGER PRIMARY KEY,
	name        TEXT NOT NULL,
	key         TEXT NOT NULL UNIQUE,
	description TEXT,
	created_at  TEXT NOT NULL,
	updated_at  TEXT NOT NULL
);
CREATE TABLE group_member (
	group_id   INTEGER NOT NULL REFERENCES contact_group(id) ON DELETE CASCADE,
	contact_id INTEGER NOT NULL REFERENCES contact(id) ON DELETE CASCADE,
	PRIMARY KEY (group_id, contact_id)
) WITHOUT ROWID;
CREATE INDEX group_member_contact ON group_member (contact_id);
CREATE TABLE setting (
	name  TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE TRIGGER contact_key_free BEFORE INSERT ON contact
	WHEN EXISTS (SELECT 1 FROM contact_group WHERE key = NEW.key)
	BEGIN SELECT RAISE(ABORT, 'alias déjà utilisé par un groupe'); END;
CREATE TRIGGER contact_key_free_update BEFORE UPDATE OF key ON contact
	WHEN EXISTS (SELECT 1 FROM contact_group WHERE key = NEW.key)
	BEGIN SELECT RAISE(ABORT, 'alias déjà utilisé par un groupe'); END;
CREATE TRIGGER group_key_free BEFORE INSERT ON contact_group
	WHEN EXISTS (SELECT 1 FROM contact WHERE key = NEW.key)
	BEGIN SELECT RAISE(ABORT, 'nom déjà utilisé par un contact'); END;
CREATE TRIGGER group_key_free_update BEFORE UPDATE OF key ON contact_group
	WHEN EXISTS (SELECT 1 FROM contact WHERE key = NEW.key)
	BEGIN SELECT RAISE(ABORT, 'nom déjà utilisé par un contact'); END;
ALTER TABLE sms ADD COLUMN alias TEXT;
ALTER TABLE sms ADD COLUMN group_name TEXT;
`, `
CREATE TABLE api_message (
	id         TEXT PRIMARY KEY,
	queue      TEXT NOT NULL REFERENCES queue(name),
	created_at TEXT NOT NULL
);
ALTER TABLE sms ADD COLUMN message_id TEXT REFERENCES api_message(id) ON DELETE SET NULL;
CREATE INDEX sms_message ON sms (message_id);
`, `
ALTER TABLE contact RENAME COLUMN name TO display_name;
ALTER TABLE contact ADD COLUMN first_name TEXT
	CHECK (first_name IS NULL OR (length(first_name) BETWEEN 1 AND 100 AND first_name = trim(first_name)));
ALTER TABLE contact ADD COLUMN last_name TEXT
	CHECK (last_name IS NULL OR (length(last_name) BETWEEN 1 AND 100 AND last_name = trim(last_name)));
ALTER TABLE contact ADD COLUMN client_id TEXT
	CHECK (client_id IS NULL OR (length(client_id) BETWEEN 1 AND 64 AND client_id = trim(client_id)));
ALTER TABLE contact ADD COLUMN email TEXT
	CHECK (email IS NULL OR (length(email) BETWEEN 3 AND 254 AND email GLOB '?*@?*.?*'
		AND email NOT GLOB '*[ ]*' AND instr(substr(email, instr(email, '@') + 1), '@') = 0));
ALTER TABLE contact ADD COLUMN organization TEXT
	CHECK (organization IS NULL OR (length(organization) BETWEEN 1 AND 100 AND organization = trim(organization)));
ALTER TABLE contact ADD COLUMN title TEXT
	CHECK (title IS NULL OR (length(title) BETWEEN 1 AND 100 AND title = trim(title)));
ALTER TABLE contact ADD COLUMN birthday TEXT
	CHECK (birthday IS NULL
		OR (birthday GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]' AND date(birthday) IS birthday)
		OR (birthday GLOB '--[0-9][0-9]-[0-9][0-9]' AND date('2000' || substr(birthday, 2)) IS '2000' || substr(birthday, 2)));
ALTER TABLE contact ADD COLUMN language TEXT
	CHECK (language IS NULL OR language GLOB '[a-z][a-z]' OR language GLOB '[a-z][a-z][a-z]'
		OR language GLOB '[a-z][a-z]-[A-Z][A-Z]' OR language GLOB '[a-z][a-z][a-z]-[A-Z][A-Z]'
		OR language GLOB '[a-z][a-z]-[0-9][0-9][0-9]');
ALTER TABLE contact ADD COLUMN sms_opt_out INTEGER NOT NULL DEFAULT 0 CHECK (sms_opt_out IN (0, 1));
ALTER TABLE contact ADD COLUMN sms_opt_out_at TEXT CHECK ((sms_opt_out_at IS NULL) = (sms_opt_out = 0));
CREATE UNIQUE INDEX contact_client_id ON contact (client_id) WHERE client_id IS NOT NULL;
CREATE INDEX contact_opt_out ON contact (number) WHERE sms_opt_out = 1;
ALTER TABLE sms ADD COLUMN ignore_opt_out INTEGER NOT NULL DEFAULT 0 CHECK (ignore_opt_out IN (0, 1));
`, `
CREATE TABLE inbox (
	id              INTEGER PRIMARY KEY AUTOINCREMENT,
	sender          TEXT NOT NULL,
	number          TEXT,
	received_at     TEXT NOT NULL,
	fetched_at      TEXT NOT NULL,
	text            TEXT NOT NULL,
	fingerprint     TEXT NOT NULL UNIQUE,
	stop_request    INTEGER NOT NULL DEFAULT 0 CHECK (stop_request IN (0, 1)),
	stop_applied_at TEXT,
	read_at         TEXT
);
CREATE INDEX inbox_received ON inbox (received_at DESC, id DESC);
CREATE INDEX inbox_number ON inbox (number);
CREATE INDEX inbox_unread ON inbox (read_at);
CREATE TABLE inbox_seen (
	device      TEXT NOT NULL,
	handle      TEXT NOT NULL,
	received_at TEXT NOT NULL,
	inbox_id    INTEGER,
	PRIMARY KEY (device, handle)
) WITHOUT ROWID;
CREATE INDEX inbox_seen_received ON inbox_seen (received_at);
`, `
CREATE TABLE event (
	seq      INTEGER PRIMARY KEY AUTOINCREMENT,
	at       TEXT NOT NULL,
	source   TEXT NOT NULL CHECK (source IN ('cli', 'serve', 'api', 'console', 'demo', 'backfill')),
	name     TEXT NOT NULL,
	level    TEXT NOT NULL CHECK (level IN ('info', 'warn', 'error')),
	queue    TEXT NOT NULL,
	sms_id   INTEGER,
	inbox_id INTEGER,
	ref      INTEGER,
	priority TEXT CHECK (priority IS NULL OR priority IN ('low', 'high', 'urgent')),
	state    TEXT,
	count    INTEGER,
	events   INTEGER,
	cause    TEXT CHECK (cause IS NULL OR length(cause) <= 200),
	retry_in TEXT
);
CREATE INDEX event_at ON event (at);
CREATE INDEX event_sms ON event (sms_id) WHERE sms_id IS NOT NULL;
CREATE INDEX event_ref ON event (ref) WHERE ref IS NOT NULL;
CREATE INDEX event_inbox ON event (inbox_id) WHERE inbox_id IS NOT NULL;
` + backfillEvents, `
ALTER TABLE event ADD COLUMN network TEXT;
`, `
DROP INDEX IF EXISTS contact_number;
CREATE UNIQUE INDEX contact_number ON contact (number);
CREATE UNIQUE INDEX IF NOT EXISTS contact_email ON contact (lower(email)) WHERE email IS NOT NULL;
`, meshMigration, meshReplyMigration, metricsMigration, reportMigration, aggMigration,
	phoneSentMigration, eventsFileMigration}

// backfillEvents records one outcome event per finished SMS without one, in
// the order they finished (research R9): once in migration 6, and after the
// history of a new demo database is written.
const backfillEvents = `
INSERT INTO event (at, source, name, level, queue, sms_id, priority, state, cause)
SELECT finished_at, 'backfill', state,
	CASE state WHEN 'unknown' THEN 'error' WHEN 'rejected' THEN 'warn' WHEN 'expired' THEN 'warn' ELSE 'info' END,
	queue, id, CASE priority WHEN 0 THEN 'low' WHEN 1 THEN 'high' ELSE 'urgent' END, state,
	CASE WHEN state <> 'sent' THEN bsms_cause(last_error) END
FROM sms WHERE state IN ('sent', 'rejected', 'unknown', 'expired', 'cancelled') AND finished_at IS NOT NULL
	AND NOT EXISTS (SELECT 1 FROM event WHERE event.sms_id = sms.id AND event.name = sms.state)
ORDER BY finished_at, id;
`

// openStore opens (creating it if needed) and migrates the database at path,
// then cleans up the finished SMS and the events older than retention; 0
// means the setting retention (unlimited by default), keepForever no limit.
func openStore(path string, now func() time.Time, retention time.Duration) (*store, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("dossier de la base non inscriptible : %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, fmt.Errorf("dossier de la base : %w", err)
	}
	// SQLite gives its -wal and -shm files the permissions of the database.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("base de la file illisible : %w", err)
	}
	f.Close()

	dsn := "file:" + strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23").Replace(path) +
		"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)" +
		"&_pragma=synchronous(FULL)&_pragma=secure_delete(1)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("base de la file illisible : %w", err)
	}
	db.SetMaxOpenConns(1)
	st := &store{db: db, now: now, retention: retention, queue: defaultQueue, path: path, source: sourceCLI,
		bell: newJournalBell(), evFile: &eventsFileState{}}
	if err := st.migrate(); err != nil {
		db.Close()
		if errors.As(err, new(openError)) {
			return nil, err
		}
		return nil, fmt.Errorf("base de la file illisible : %w", err)
	}
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Chmod(p, 0o600); err != nil && !errors.Is(err, os.ErrNotExist) {
			db.Close()
			return nil, err
		}
	}
	// The table setting may be missing from a schema older than its
	// migration (tests of the migrations): no setting, no demo.
	var demo string
	err = db.QueryRow(`SELECT value FROM setting WHERE name = ?`, demoSetting).Scan(&demo)
	if errors.Is(err, sql.ErrNoRows) || err != nil && strings.Contains(err.Error(), "no such table") {
		err = nil
	}
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("base de la file illisible : %w", err)
	}
	st.demo = demo == "1"
	if st.retention == 0 {
		v, err := getSetting(db, "retention")
		if err == nil {
			st.retention, err = parseRetention("réglage retention", v)
		}
		if err != nil {
			db.Close()
			return nil, err
		}
	}
	if st.schema >= 6 { // older schemas: only the tests of the migrations
		if st.addEvent, err = db.Prepare(insertEventSQL(st.schema)); err != nil {
			db.Close()
			return nil, fmt.Errorf("base de la file illisible : %w", err)
		}
	}
	if r := st.versionBackup; r != nil && st.addEvent != nil {
		if _, err := st.record(event{Event: "backup_done", Cause: filepath.Base(r.File), Count: int(r.Size)}); err != nil {
			db.Close()
			return nil, err
		}
	}
	if err := st.cleanup(); err != nil {
		db.Close()
		return nil, err
	}
	return st, nil
}

func (st *store) Close() error { return st.db.Close() }

func (st *store) migrate() error {
	from, release, err := st.lockVersionChange()
	if err != nil {
		return err
	}
	if release != nil {
		defer release()
	}
	backup, err := st.backupBeforeMerge()
	if err != nil {
		return err
	}
	switch {
	case backup != "":
	case release != nil:
		if err := st.backupBeforeVersion(from); err != nil {
			return err
		}
	default:
		if err := st.backupBeforeMigration(); err != nil {
			return err
		}
	}
	tx, err := st.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS schema_version (version INTEGER NOT NULL)`); err != nil {
		return err
	}
	var version int
	switch err := tx.QueryRow(`SELECT version FROM schema_version`).Scan(&version); {
	case errors.Is(err, sql.ErrNoRows):
		if _, err := tx.Exec(`INSERT INTO schema_version (version) VALUES (0)`); err != nil {
			return err
		}
	case err != nil:
		return err
	}
	if version > len(migrations) {
		return fmt.Errorf("schéma %d créé par une version plus récente de bsms", version)
	}
	var report *upgradeReport
	for i := version; i < len(migrations); i++ {
		if i+1 == mergeSchema {
			if report, err = st.mergeDuplicates(tx, backup); err != nil {
				return fmt.Errorf("migration %d : %w ; la base n'a pas été modifiée", i+1, err)
			}
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			return fmt.Errorf("migration %d : %w ; la base n'a pas été modifiée", i+1, err)
		}
	}
	if _, err := tx.Exec(`UPDATE schema_version SET version = ?`, len(migrations)); err != nil {
		return err
	}
	if err := st.recordVersion(tx); err != nil {
		return err
	}
	st.schema = len(migrations)
	if err := tx.Commit(); err != nil {
		return err
	}
	if !report.empty() {
		st.writeUpgradeReport(report)
		st.upgrade = report
	}
	return nil
}

type priority int

const (
	low priority = iota
	high
	urgent
)

var priorityNames = []string{"low", "high", "urgent"}

func (p priority) String() string               { return priorityNames[p] }
func (p priority) MarshalText() ([]byte, error) { return []byte(p.String()), nil }

const (
	statePending   = "pending"
	stateSending   = "sending"
	stateSent      = "sent"
	stateRejected  = "rejected"
	stateUnknown   = "unknown"
	stateExpired   = "expired"
	stateCancelled = "cancelled"
)

var stateLabels = map[string]string{
	statePending:   "en attente",
	stateSending:   "en cours",
	stateSent:      "envoyé",
	stateRejected:  "rejeté",
	stateUnknown:   "résultat inconnu",
	stateExpired:   "expiré",
	stateCancelled: "annulé",
}

// instant is shown in local time, to the second, in JSON.
type instant struct{ time.Time }

func (t instant) MarshalJSON() ([]byte, error) {
	return json.Marshal(t.Local().Format(time.RFC3339))
}

// queuedSMS is one row of the sms table.
type queuedSMS struct {
	ID         int64    `json:"id"`
	Queue      string   `json:"queue"`
	Number     string   `json:"number"`
	Text       string   `json:"text"`
	Encoding   string   `json:"encoding"`
	Segments   int      `json:"segments"`
	Priority   priority `json:"priority"`
	State      string   `json:"state"`
	EnqueuedAt instant  `json:"enqueued_at"`
	Deadline   instant  `json:"deadline"`
	Attempts   int      `json:"attempts"`
	LastError  *string  `json:"last_error"`
	Device     *string  `json:"device"`
	FinishedAt *instant `json:"finished_at"`
	ReplayOf   *int64   `json:"replay_of"`
	ReplayedAs *int64   `json:"replayed_as"`
	// Alias and Group are frozen when the SMS is enqueued, for display only.
	Alias *string `json:"alias"`
	Group *string `json:"group"`
	// IgnoreOptOut is set when the send overrode the recipient's opt-out.
	IgnoreOptOut bool `json:"ignore_opt_out"`
	// MeshRxID and MeshNode: the direct message an SMS was born from (027).
	MeshRxID *int64  `json:"mesh_rx_id,omitempty"`
	MeshNode *string `json:"mesh_node,omitempty"`
}

const smsColumns = `id, queue, number, text, encoding, segments, priority, state, enqueued_at,
	deadline, attempts, last_error, device, finished_at, replay_of, replayed_as, alias, group_name, ignore_opt_out`

func ts(t time.Time) string { return t.UTC().Format(tsLayout) }

func parseTS(s string) (instant, error) {
	t, err := time.Parse(tsLayout, s)
	return instant{t}, err
}

type scanner interface{ Scan(...any) error }

func scanSMS(row scanner) (queuedSMS, error) {
	var (
		m                    queuedSMS
		enq, dl              string
		lastErr, dev, fin    sql.NullString
		alias, group         sql.NullString
		replayOf, replayedAs sql.NullInt64
	)
	err := row.Scan(&m.ID, &m.Queue, &m.Number, &m.Text, &m.Encoding, &m.Segments, &m.Priority,
		&m.State, &enq, &dl, &m.Attempts, &lastErr, &dev, &fin, &replayOf, &replayedAs, &alias, &group, &m.IgnoreOptOut)
	if err != nil {
		return m, err
	}
	if m.EnqueuedAt, err = parseTS(enq); err != nil {
		return m, err
	}
	if m.Deadline, err = parseTS(dl); err != nil {
		return m, err
	}
	if fin.Valid {
		t, err := parseTS(fin.String)
		if err != nil {
			return m, err
		}
		m.FinishedAt = &t
	}
	if lastErr.Valid {
		m.LastError = &lastErr.String
	}
	if dev.Valid {
		m.Device = &dev.String
	}
	if replayOf.Valid {
		m.ReplayOf = &replayOf.Int64
	}
	if replayedAs.Valid {
		m.ReplayedAs = &replayedAs.Int64
	}
	if alias.Valid {
		m.Alias = &alias.String
	}
	if group.Valid {
		m.Group = &group.String
	}
	return m, nil
}

func (st *store) query(query string, args ...any) ([]queuedSMS, error) {
	list, err := queryOn(st.db, query, args...)
	if err != nil || st.schema < meshReplySchema || len(list) == 0 {
		return list, err
	}
	return list, st.meshOrigins(list)
}

// queryOn runs a query returning SMS rows on q, a transaction or the database.
func queryOn(q querier, query string, args ...any) ([]queuedSMS, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []queuedSMS{}
	for rows.Next() {
		m, err := scanSMS(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	return list, rows.Err()
}

// get returns one SMS of the queue.
func (st *store) get(id int64) (queuedSMS, error) {
	m, err := scanSMS(st.db.QueryRow(`SELECT `+smsColumns+` FROM sms WHERE id = ? AND queue = ?`, id, st.queue))
	if errors.Is(err, sql.ErrNoRows) {
		return m, fmt.Errorf("#%d introuvable", id)
	}
	return m, err
}

// enqueue records a validated SMS as pending.
func (st *store) enqueue(number, text, encoding string, segments int, p priority, deadline time.Time) (queuedSMS, error) {
	list, err := st.enqueueAll([]recipient{{Number: number}}, "", text, encoding, segments, p, deadline)
	if err != nil {
		return queuedSMS{}, err
	}
	return list[0], nil
}

// enqueueAll records one pending SMS per recipient, in one transaction, with
// the alias and group frozen for display.
func (st *store) enqueueAll(recipients []recipient, group, text, encoding string, segments int, p priority,
	deadline time.Time) ([]queuedSMS, error) {
	rows := make([]queuedRecipient, len(recipients))
	for i, r := range recipients {
		rows[i] = queuedRecipient{r, group}
	}
	var ids []int64
	_, err := st.change(func(tx *sql.Tx, rec func(event)) error {
		var err error
		ids, err = st.insertSMS(tx, rec, "", rows, text, encoding, segments, p, deadline)
		return err
	})
	if err != nil {
		return nil, err
	}
	return st.getAll(ids)
}

// queuedRecipient is a recipient with the group it comes from, if any.
type queuedRecipient struct {
	recipient
	Group string
}

// insertSMS inserts one pending SMS per recipient, linked to messageID if
// set, and records enqueued for each (FR-005a).
func (st *store) insertSMS(tx *sql.Tx, rec func(event), messageID string, rows []queuedRecipient, text, encoding string, segments int,
	p priority, deadline time.Time) ([]int64, error) {
	var ids []int64
	for _, r := range rows {
		res, err := tx.Exec(`INSERT INTO sms (queue, number, text, encoding, segments, priority, state, enqueued_at,
			deadline, alias, group_name, message_id, ignore_opt_out) VALUES (?, ?, ?, ?, ?, ?, 'pending', ?, ?, ?, ?, ?, ?)`,
			st.queue, r.Number, text, encoding, segments, p, ts(st.now()), ts(deadline), nullable(r.Alias),
			nullable(r.Group), nullable(messageID), r.IgnoreOptOut)
		if err != nil {
			return nil, err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
		rec(event{Event: "enqueued", ID: id, Priority: p.String(), State: statePending})
	}
	return ids, nil
}

func (st *store) getAll(ids []int64) ([]queuedSMS, error) {
	list := make([]queuedSMS, 0, len(ids))
	for _, id := range ids {
		m, err := st.get(id)
		if err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	return list, nil
}

// inTx runs fn in a transaction, committed if fn succeeds.
func (st *store) inTx(fn func(*sql.Tx) error) error {
	tx, err := st.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// nullable stores an empty string as NULL.
func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// expireDue moves the pending SMS whose deadline has passed to expired.
func (st *store) expireDue() ([]queuedSMS, error) {
	now := ts(st.now())
	return st.settle("expired", `UPDATE sms SET state = 'expired', finished_at = ?
		WHERE queue = ? AND state = 'pending' AND deadline <= ? RETURNING `+smsColumns, now, st.queue, now)
}

// settle runs an UPDATE … RETURNING of SMS and records the event name for
// each of them, in the same transaction.
func (st *store) settle(name, query string, args ...any) ([]queuedSMS, error) {
	return st.settleWith(name, true, query, args...)
}

// settleWith is settle; withCause false leaves out the last error, older
// than a manual action.
func (st *store) settleWith(name string, withCause bool, query string, args ...any) ([]queuedSMS, error) {
	var list []queuedSMS
	_, err := st.change(func(tx *sql.Tx, rec func(event)) error {
		var err error
		if list, err = queryOn(tx, query, args...); err != nil {
			return err
		}
		for _, m := range list {
			e := smsEvent(name, m)
			if !withCause {
				e.Cause = ""
			}
			rec(e)
		}
		return nil
	})
	return list, err
}

// recoverOrphans moves the SMS left in sending by a dead process to unknown.
// It must be called with the transfer lock held.
func (st *store) recoverOrphans() ([]queuedSMS, error) {
	return st.settle("unknown", `UPDATE sms SET state = 'unknown', finished_at = ?, last_error = 'interrompu pendant le transfert'
		WHERE queue = ? AND state = 'sending' RETURNING `+smsColumns, ts(st.now()), st.queue)
}

// optedOut matches the SMS whose number refuses SMS, without override (FR-009c).
const optedOut = `ignore_opt_out = 0 AND number IN (SELECT number FROM contact WHERE sms_opt_out = 1)`

// causeOptOut is the cause of an SMS cancelled because its recipient refuses SMS.
const causeOptOut = "refus des SMS du destinataire"

const sendOrder = `queue = ? AND state = 'pending' AND deadline > ? AND NOT (` + optedOut + `)
	ORDER BY priority DESC, enqueued_at, id`

// cancelOptedOut cancels the pending SMS whose recipient refuses SMS, unless
// the send overrode it; called just before reserving the next SMS.
func (st *store) cancelOptedOut() ([]queuedSMS, error) {
	return st.settle("cancelled", `UPDATE sms SET state = 'cancelled', finished_at = ?, last_error = ?
		WHERE queue = ? AND state = 'pending' AND `+optedOut+` RETURNING `+smsColumns, ts(st.now()), causeOptOut, st.queue)
}

// head returns the next SMS to send, without reserving it.
func (st *store) head() (queuedSMS, bool, error) {
	m, err := scanSMS(st.db.QueryRow(`SELECT `+smsColumns+` FROM sms WHERE `+sendOrder+` LIMIT 1`, st.queue, ts(st.now())))
	if errors.Is(err, sql.ErrNoRows) {
		return m, false, nil
	}
	return m, err == nil, err
}

// claimNext reserves the next SMS to send (state sending) for device.
func (st *store) claimNext(device string) (queuedSMS, bool, error) {
	m, err := scanSMS(st.db.QueryRow(`UPDATE sms SET state = 'sending', device = ?, attempts = attempts + 1
		WHERE id = (SELECT id FROM sms WHERE `+sendOrder+` LIMIT 1) RETURNING `+smsColumns,
		device, st.queue, ts(st.now())))
	if errors.Is(err, sql.ErrNoRows) {
		return m, false, nil
	}
	return m, err == nil, err
}

// recordConnectFailure counts a failed connection against one pending SMS
// and records connect_failed, with the delay before the next try (empty
// for a single pass), in the same transaction.
func (st *store) recordConnectFailure(id int64, cause, retryIn string) error {
	_, err := st.change(func(tx *sql.Tx, rec func(event)) error {
		e := event{Event: "connect_failed", ID: id, Cause: cause, RetryIn: retryIn}
		m, err := scanSMS(tx.QueryRow(`UPDATE sms SET attempts = attempts + 1, last_error = ?
			WHERE id = ? AND state = 'pending' RETURNING `+smsColumns, cause, id))
		switch {
		case err == nil:
			e.Priority, e.State = m.Priority.String(), m.State
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		rec(e)
		return nil
	})
	return err
}

// finish moves a reserved SMS to a final state.
func (st *store) finish(id int64, state, cause string) (queuedSMS, error) {
	var lastErr any
	if cause != "" {
		lastErr = cause
	}
	var m queuedSMS
	settled := false
	_, err := st.change(func(tx *sql.Tx, rec func(event)) error {
		var err error
		m, err = scanSMS(tx.QueryRow(`UPDATE sms SET state = ?, finished_at = ?, last_error = coalesce(?, last_error)
			WHERE id = ? AND state = 'sending' RETURNING `+smsColumns, state, ts(st.now()), lastErr, id))
		if errors.Is(err, sql.ErrNoRows) {
			settled = true
			return nil
		}
		if err == nil {
			rec(smsEvent(state, m))
		}
		return err
	})
	if settled {
		return st.get(id) // already settled elsewhere: never overwrite it
	}
	return m, err
}

// countActive counts the SMS pending (sendable or not) or being sent.
func (st *store) countActive() (pending, sending int, err error) {
	err = st.db.QueryRow(`SELECT count(*) FILTER (WHERE state = 'pending'), count(*) FILTER (WHERE state = 'sending')
		FROM sms WHERE queue = ?`, st.queue).Scan(&pending, &sending)
	return
}

// maxID changes whenever an SMS is enqueued.
func (st *store) maxID() (int64, error) {
	var id int64
	err := st.db.QueryRow(`SELECT coalesce(max(id), 0) FROM sms`).Scan(&id)
	return id, err
}

// cleanup deletes the finished SMS and the events older than the retention
// period, then the API messages left without any SMS, and records
// history_pruned when it erased something (research R8). The finished mesh
// chunks and the SMS sent from the phone go with the same retention. The events go by
// prefix, so that their seq stay continuous even if the clock went back. The
// received SMS keep their own retention.
func (st *store) cleanup() error {
	if st.retention < 0 {
		return nil
	}
	cutoff := ts(st.now().Add(-st.retention))
	_, err := st.change(func(tx *sql.Tx, rec func(event)) error {
		res, err := tx.Exec(`DELETE FROM sms WHERE state NOT IN ('pending', 'sending') AND finished_at < ?`, cutoff)
		if err != nil {
			return err
		}
		sms, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if err := st.pruneMessages(tx); err != nil {
			return err
		}
		if st.schema >= meshSchema {
			// The direct chunks of the SMS stay the reply window: a reply
			// names them (FR-014).
			query, args := `DELETE FROM mesh_message WHERE state NOT IN ('pending', 'sending')
				AND coalesce(sent_at, created_at) < ?`, []any{cutoff}
			if st.schema >= meshReplySchema {
				query += ` AND NOT (origin = 'sms' AND dest IS NOT NULL AND state = 'sent' AND sent_at >= ?)`
				args = append(args, ts(st.now().Add(-max(st.retention, st.meshReplyWindow(tx)))))
			}
			if _, err := tx.Exec(query, args...); err != nil {
				return err
			}
		}
		if st.schema >= meshReplySchema {
			if _, err := tx.Exec(`DELETE FROM mesh_rx WHERE received_at < ?`, cutoff); err != nil {
				return err
			}
		}
		if st.schema >= phoneSentSchema {
			// The SMS sent from the phone go with the same retention; the
			// relève never lists them again before the cutoff (fetchSent).
			for _, q := range []string{`DELETE FROM phone_sent WHERE sent_at < ?`, `DELETE FROM phone_seen WHERE sent_at < ?`} {
				if _, err := tx.Exec(q, cutoff); err != nil {
					return err
				}
			}
		}
		if st.schema < 6 { // no journal yet, only seen by the migration tests
			return nil
		}
		if res, err = tx.Exec(`DELETE FROM event WHERE seq <= (SELECT max(seq) FROM event WHERE at < ?)`, cutoff); err != nil {
			return err
		}
		events, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if sms > 0 || events > 0 {
			rec(event{Event: "history_pruned", Count: int(sms), Events: int(events)})
		}
		return nil
	})
	if err != nil {
		return err
	}
	_, err = st.pruneInbox()
	return err
}

// pruneMessages deletes the API messages left without any SMS.
func (st *store) pruneMessages(q interface {
	Exec(string, ...any) (sql.Result, error)
}) error {
	if st.schema < 3 { // older schema, only seen by the migration tests
		return nil
	}
	_, err := q.Exec(`DELETE FROM api_message WHERE NOT EXISTS (SELECT 1 FROM sms WHERE sms.message_id = api_message.id)`)
	return err
}

// listPending returns the SMS being sent, then the pending ones in send order.
func (st *store) listPending() ([]queuedSMS, error) {
	return st.query(`SELECT `+smsColumns+` FROM sms WHERE queue = ? AND state IN ('pending', 'sending')
		ORDER BY state = 'sending' DESC, priority DESC, enqueued_at, id`, st.queue)
}

var (
	finalStates = []string{stateSent, stateRejected, stateUnknown, stateExpired, stateCancelled}
	dlqStates   = []string{stateRejected, stateUnknown, stateExpired}
)

func (st *store) finished(states []string, state string, limit int) ([]queuedSMS, error) {
	if state != "" {
		states = []string{state}
	}
	args := []any{st.queue}
	for _, s := range states {
		args = append(args, s)
	}
	args = append(args, limit)
	return st.query(`SELECT `+smsColumns+` FROM sms WHERE queue = ? AND state IN (?`+
		strings.Repeat(", ?", len(states)-1)+`) ORDER BY finished_at DESC, id DESC LIMIT ?`, args...)
}

// history returns the finished SMS, most recent first.
func (st *store) history(state string, limit int) ([]queuedSMS, error) {
	return st.finished(finalStates, state, limit)
}

// dlq returns the SMS that were not accepted by the phone, most recent first.
func (st *store) dlq(state string, limit int) ([]queuedSMS, error) {
	return st.finished(dlqStates, state, limit)
}

// Views of bsms console.
const (
	viewQueue   = "file"
	viewHistory = "history"
	viewDLQ     = "dlq"
)

// queueView returns the rows of a bsms console view and the number of matching
// SMS. The queue view lists the active SMS in send order, without limit; the
// history and the DLQ list the most recent first, at most limit. A non-empty
// filter keeps the SMS whose number, alias or group contains it, ignoring case.
func (st *store) queueView(kind, filter string, limit int) ([]queuedSMS, int, error) {
	var states []string
	order := ` ORDER BY finished_at DESC, id DESC LIMIT ?`
	switch kind {
	case viewQueue:
		states, order = []string{statePending, stateSending}, ` ORDER BY state = 'sending' DESC, priority DESC, enqueued_at, id`
	case viewHistory:
		states = finalStates
	case viewDLQ:
		states = dlqStates
	default:
		return nil, 0, fmt.Errorf("vue inconnue : %q", kind)
	}
	where := ` FROM sms WHERE queue = ? AND state IN (?` + strings.Repeat(", ?", len(states)-1) + `)`
	args := []any{st.queue}
	for _, s := range states {
		args = append(args, s)
	}
	if filter != "" {
		key := aliasKey(filter)
		where += ` AND (instr(bsms_fold(number), ?) > 0 OR instr(bsms_fold(alias), ?) > 0
			OR instr(bsms_fold(group_name), ?) > 0)`
		args = append(args, key, key, key)
	}
	var total int
	if err := st.db.QueryRow(`SELECT count(*)`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if kind != viewQueue {
		args = append(args, limit)
	}
	rows, err := st.query(`SELECT `+smsColumns+where+order, args...)
	return rows, total, err
}

// stateCounts counts the SMS of the queue by state.
func (st *store) stateCounts() (map[string]int, error) {
	counts := map[string]int{}
	rows, err := st.db.Query(`SELECT state, count(*) FROM sms WHERE queue = ? GROUP BY state`, st.queue)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		var n int
		if err := rows.Scan(&s, &n); err != nil {
			return nil, err
		}
		counts[s] = n
	}
	return counts, rows.Err()
}

// messageIDOf returns the API message an SMS comes from, nil for the CLI.
func (st *store) messageIDOf(id int64) (*string, error) {
	var mid sql.NullString
	err := st.db.QueryRow(`SELECT message_id FROM sms WHERE id = ? AND queue = ?`, id, st.queue).Scan(&mid)
	if err != nil || !mid.Valid {
		return nil, err
	}
	return &mid.String, nil
}

// dataVersion changes whenever another connection commits to the database.
// The store has a single connection, so its own writes leave it unchanged.
func (st *store) dataVersion() (int64, error) {
	var v int64
	err := st.db.QueryRow(`PRAGMA data_version`).Scan(&v)
	return v, err
}

// dlqTotals counts the SMS of the dead letter queue by state.
func (st *store) dlqTotals() (map[string]int, error) {
	totals := map[string]int{stateRejected: 0, stateUnknown: 0, stateExpired: 0}
	rows, err := st.db.Query(`SELECT state, count(*) FROM sms WHERE queue = ?
		AND state IN ('rejected', 'unknown', 'expired') GROUP BY state`, st.queue)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		var n int
		if err := rows.Scan(&s, &n); err != nil {
			return nil, err
		}
		totals[s] = n
	}
	return totals, rows.Err()
}

// updatePending applies set to a pending SMS and records the event name,
// or explains why it cannot.
func (st *store) updatePending(id int64, name, set string, args ...any) (queuedSMS, error) {
	var m queuedSMS
	_, err := st.change(func(tx *sql.Tx, rec func(event)) error {
		var err error
		m, err = scanSMS(tx.QueryRow(`UPDATE sms SET `+set+` WHERE id = ? AND queue = ? AND state = 'pending' RETURNING `+smsColumns,
			append(args, id, st.queue)...))
		if err == nil {
			e := smsEvent(name, m)
			e.Cause = "" // a manual action: an older connection failure is not its cause
			rec(e)
		}
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		if m, err = st.get(id); err == nil {
			err = fmt.Errorf("#%d n'est pas en attente (état : %s)", id, stateLabels[m.State])
		}
	}
	return m, err
}

// cancel moves a pending SMS to cancelled.
func (st *store) cancel(id int64) (queuedSMS, error) {
	return st.updatePending(id, "cancelled", `state = 'cancelled', finished_at = ?`, ts(st.now()))
}

// setPriority changes the priority of a pending SMS.
func (st *store) setPriority(id int64, p priority) (queuedSMS, error) {
	return st.updatePending(id, "priority_changed", `priority = ?`, p)
}

// replay enqueues again an SMS of the dead letter queue, with a new deadline,
// and links the two.
func (st *store) replay(id int64, p *priority, deadline time.Time) (queuedSMS, error) {
	var orig queuedSMS
	var newID int64
	_, err := st.change(func(tx *sql.Tx, rec func(event)) error {
		var err error
		orig, err = scanSMS(tx.QueryRow(`SELECT `+smsColumns+` FROM sms WHERE id = ? AND queue = ?`, id, st.queue))
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("#%d introuvable", id)
		}
		if err != nil {
			return err
		}
		switch orig.State {
		case stateRejected, stateUnknown, stateExpired:
		default:
			return fmt.Errorf("#%d n'est pas dans la DLQ (état : %s)", id, stateLabels[orig.State])
		}
		prio := orig.Priority
		if p != nil {
			prio = *p
		}
		res, err := tx.Exec(`INSERT INTO sms (queue, number, text, encoding, segments, priority, state, enqueued_at, deadline,
			replay_of, alias, group_name) VALUES (?, ?, ?, ?, ?, ?, 'pending', ?, ?, ?, ?, ?)`,
			st.queue, orig.Number, orig.Text, orig.Encoding, orig.Segments, prio, ts(st.now()), ts(deadline), id,
			orig.Alias, orig.Group)
		if err != nil {
			return err
		}
		if newID, err = res.LastInsertId(); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE sms SET replayed_as = ? WHERE id = ?`, newID, id); err != nil {
			return err
		}
		rec(event{Event: "replayed", ID: id, Ref: newID, Priority: prio.String(), State: orig.State})
		rec(event{Event: "enqueued", ID: newID, Priority: prio.String(), State: statePending})
		return nil
	})
	if err != nil {
		return orig, err
	}
	return st.get(newID)
}

// checkpoint copies the WAL into the database and empties it, so that the
// deleted SMS no longer linger in the -wal file. It is best effort: another
// connection may prevent it.
func (st *store) checkpoint() {
	st.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
}

// purgeTarget is what a purge would remove, announced before confirmation.
type purgeTarget struct {
	MaxID    int64
	Pending  map[priority]int
	Finished map[string]int // by final state, with all only
	Sending  []int64        // left in place
}

func (t purgeTarget) count() int {
	n := 0
	for _, c := range t.Pending {
		n += c
	}
	for _, c := range t.Finished {
		n += c
	}
	return n
}

// purgeStates are the states removed by a purge; never sending.
func purgeStates(all bool) []string {
	if all {
		return append([]string{statePending}, finalStates...)
	}
	return []string{statePending}
}

func inStates(states []string) (string, []any) {
	args := make([]any, len(states))
	for i, s := range states {
		args[i] = s
	}
	return "(?" + strings.Repeat(", ?", len(states)-1) + ")", args
}

// purgeTargets counts the SMS a purge would remove now.
func (st *store) purgeTargets(all bool) (purgeTarget, error) {
	t := purgeTarget{Pending: map[priority]int{}, Finished: map[string]int{}}
	err := st.inTx(func(tx *sql.Tx) error {
		if err := tx.QueryRow(`SELECT coalesce(max(id), 0) FROM sms WHERE queue = ?`, st.queue).Scan(&t.MaxID); err != nil {
			return err
		}
		in, args := inStates(append(purgeStates(all), stateSending))
		rows, err := tx.Query(`SELECT id, state, priority FROM sms WHERE queue = ? AND state IN `+in+` ORDER BY id`,
			append([]any{st.queue}, args...)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				id    int64
				state string
				p     priority
			)
			if err := rows.Scan(&id, &state, &p); err != nil {
				return err
			}
			switch state {
			case stateSending:
				t.Sending = append(t.Sending, id)
			case statePending:
				t.Pending[p]++
			default:
				t.Finished[state]++
			}
		}
		return rows.Err()
	})
	return t, err
}

// purgeResult is the outcome of a purge.
type purgeResult struct {
	Queue     string         `json:"queue"`
	All       bool           `json:"all"`
	Removed   map[string]int `json:"removed"`
	IDs       []int64        `json:"ids"`
	Sending   []int64        `json:"sending"`
	Remaining int            `json:"remaining"`
}

func (r purgeResult) count() int {
	n := 0
	for _, c := range r.Removed {
		n += c
	}
	return n
}

// purgeQueue deletes the SMS announced by t: those of the purged states up to
// t.MaxID, except the ones that were being sent. A single DELETE makes it
// atomic against claimNext: an SMS is either removed or sent, never both.
func (st *store) purgeQueue(t purgeTarget, all bool) (purgeResult, error) {
	res := purgeResult{Queue: st.queue, All: all, Removed: map[string]int{}, IDs: []int64{}, Sending: t.Sending}
	if res.Sending == nil {
		res.Sending = []int64{}
	}
	in, args := inStates(purgeStates(all))
	query := `DELETE FROM sms WHERE queue = ? AND id <= ? AND state IN ` + in
	args = append([]any{st.queue, t.MaxID}, args...)
	if len(t.Sending) > 0 {
		query += ` AND id NOT IN (?` + strings.Repeat(", ?", len(t.Sending)-1) + `)`
		for _, id := range t.Sending {
			args = append(args, id)
		}
	}
	_, err := st.change(func(tx *sql.Tx, rec func(event)) error {
		rows, err := tx.Query(query+` RETURNING id, state`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				id    int64
				state string
			)
			if err := rows.Scan(&id, &state); err != nil {
				return err
			}
			res.IDs = append(res.IDs, id)
			res.Removed[state]++
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		if len(res.IDs) > 0 {
			rec(event{Event: "queue_purged", Count: len(res.IDs)})
		}
		return st.pruneMessages(tx)
	})
	if err != nil {
		return res, err
	}
	slices.Sort(res.IDs)
	if res.Remaining, _, err = st.countActive(); err != nil {
		return res, err
	}
	st.checkpoint()
	return res, nil
}

// deletedSMS is one SMS erased by deleteSMS, with its state at that moment.
type deletedSMS struct {
	ID    int64  `json:"id"`
	State string `json:"state"`
}

type deleteFailure struct {
	ID    int64  `json:"id"`
	Error string `json:"error"`
}

// deleteReport is the outcome of deleteSMS.
type deleteReport struct {
	Queue   string          `json:"queue"`
	Deleted []deletedSMS    `json:"deleted"`
	Failed  []deleteFailure `json:"failed,omitempty"`
}

// deleteSMS erases the given SMS of the queue, whatever their state except
// sending. Each unknown or sending SMS is a failure; the others are erased.
func (st *store) deleteSMS(ids []int64) (deleteReport, error) {
	rep := deleteReport{Queue: st.queue, Deleted: []deletedSMS{}}
	_, err := st.change(func(tx *sql.Tx, rec func(event)) error {
		for _, id := range ids {
			var state string
			var p priority
			err := tx.QueryRow(`DELETE FROM sms WHERE id = ? AND queue = ? AND state <> 'sending' RETURNING state, priority`,
				id, st.queue).Scan(&state, &p)
			if err == nil {
				rep.Deleted = append(rep.Deleted, deletedSMS{id, state})
				rec(event{Event: "deleted", ID: id, Priority: p.String(), State: state})
				continue
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			msg := fmt.Sprintf("#%d en cours d'envoi : attends la fin de l'envoi", id)
			if err := tx.QueryRow(`SELECT state FROM sms WHERE id = ? AND queue = ?`, id, st.queue).Scan(&state); errors.Is(err, sql.ErrNoRows) {
				msg = fmt.Sprintf("#%d introuvable", id)
			} else if err != nil {
				return err
			}
			rep.Failed = append(rep.Failed, deleteFailure{id, msg})
		}
		return st.pruneMessages(tx)
	})
	if err == nil && len(rep.Deleted) > 0 {
		st.checkpoint()
	}
	return rep, err
}

var errMessageExists = errors.New("identifiant de message déjà utilisé")

// apiMessageRow is a message received by the API with its SMS, in the order
// of its recipients.
type apiMessageRow struct {
	ID        string
	CreatedAt instant
	SMS       []queuedSMS
}

// enqueueMessage records an API message and one pending SMS per recipient in
// one transaction; errMessageExists if id is taken.
func (st *store) enqueueMessage(id string, rows []queuedRecipient, text, encoding string, segments int, p priority,
	deadline time.Time) (apiMessageRow, error) {
	_, err := st.change(func(tx *sql.Tx, rec func(event)) error {
		var n int
		if err := tx.QueryRow(`SELECT count(*) FROM api_message WHERE id = ?`, id).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return errMessageExists
		}
		if _, err := tx.Exec(`INSERT INTO api_message (id, queue, created_at) VALUES (?, ?, ?)`,
			id, st.queue, ts(st.now())); err != nil {
			return err
		}
		_, err := st.insertSMS(tx, rec, id, rows, text, encoding, segments, p, deadline)
		return err
	})
	if err != nil {
		return apiMessageRow{}, err
	}
	return st.getMessage(id)
}

var errMessageNotFound = errors.New("message introuvable")

// getMessage returns an API message of the queue and its SMS.
func (st *store) getMessage(id string) (apiMessageRow, error) {
	list, err := st.messages(`AND m.id = ?`, id)
	if err != nil {
		return apiMessageRow{}, err
	}
	if len(list) == 0 {
		return apiMessageRow{}, errMessageNotFound
	}
	return list[0], nil
}

// listMessages returns the API messages of the queue, most recent first.
func (st *store) listMessages() ([]apiMessageRow, error) {
	return st.messages("")
}

func (st *store) messages(where string, args ...any) ([]apiMessageRow, error) {
	rows, err := st.db.Query(`SELECT m.id, m.created_at, `+prefixed("s.", smsColumns)+`
		FROM api_message m JOIN sms s ON s.message_id = m.id WHERE m.queue = ? `+where+`
		ORDER BY m.created_at DESC, m.rowid DESC, s.id`, append([]any{st.queue}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []apiMessageRow{}
	for rows.Next() {
		var id, created string
		m, err := scanSMS(prefixScanner{rows, []any{&id, &created}})
		if err != nil {
			return nil, err
		}
		if n := len(list); n == 0 || list[n-1].ID != id {
			at, err := parseTS(created)
			if err != nil {
				return nil, err
			}
			list = append(list, apiMessageRow{ID: id, CreatedAt: at})
		}
		list[len(list)-1].SMS = append(list[len(list)-1].SMS, m)
	}
	return list, rows.Err()
}

// prefixScanner scans leading columns into head before the SMS columns.
type prefixScanner struct {
	row  scanner
	head []any
}

func (p prefixScanner) Scan(dest ...any) error { return p.row.Scan(append(p.head, dest...)...) }

func prefixed(prefix, columns string) string {
	parts := strings.Split(columns, ",")
	for i, c := range parts {
		parts[i] = prefix + strings.TrimSpace(c)
	}
	return strings.Join(parts, ", ")
}

// cancelMessage cancels the pending SMS of an API message.
func (st *store) cancelMessage(id string) (apiMessageRow, error) {
	if _, err := st.getMessage(id); err != nil {
		return apiMessageRow{}, err
	}
	if _, err := st.settleWith("cancelled", false, `UPDATE sms SET state = 'cancelled', finished_at = ? WHERE message_id = ? AND queue = ?
		AND state = 'pending' RETURNING `+smsColumns, ts(st.now()), id, st.queue); err != nil {
		return apiMessageRow{}, err
	}
	return st.getMessage(id)
}

// bsms_fold is aliasKey in SQL: SQLite's lower() only folds ASCII, so an
// alias like « Élodie » would never match « élo ».
func init() {
	sqlite.MustRegisterDeterministicScalarFunction("bsms_fold", 1,
		func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
			s, _ := args[0].(string)
			return aliasKey(s), nil
		})
	// bsms_cause is cleanCause in SQL, for the backfill: NULL stays NULL.
	sqlite.MustRegisterDeterministicScalarFunction("bsms_cause", 1,
		func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
			s, ok := args[0].(string)
			if !ok || s == "" {
				return nil, nil
			}
			return cleanCause(s), nil
		})
}
