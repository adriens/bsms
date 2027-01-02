package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// eventsFileS is the JSON Lines copy of the journal; empty: none
// (data-model.md, Réglage events.file).
const eventsFileS = "events.file"

// eventsFileMigration (migration 15, 033) keeps the position reached in the
// file: the last seq written for path, and the failure in progress.
const eventsFileMigration = `
CREATE TABLE events_file (
	id        INTEGER PRIMARY KEY CHECK (id = 1),
	path      TEXT NOT NULL,
	seq       INTEGER NOT NULL,
	error     TEXT,
	failed_at TEXT
);
`

// eventsFileSchema is the schema that has the table events_file.
const eventsFileSchema = 15

// eventsFileBatch bounds the events written in one transaction (research R4).
const eventsFileBatch = 500

// eventsFileEvery is the catch-up period of serve (research R8).
var eventsFileEvery = 30 * time.Second

// eventsFileState is shared by the copies of a store (with, observing).
type eventsFileState struct {
	mu   sync.Mutex // one flush at a time in the process; held: no reentry
	warn io.Writer  // stderr of the CLI, warned at the first failure
}

// expandEventsFile develops ~ and refuses a relative path; "" stays "".
func expandEventsFile(s string) (string, error) {
	p, err := expandInboxFile(s)
	var u usageError
	if errors.As(err, &u) {
		return "", usagef("fichier du journal invalide : %q (un chemin absolu, ex. ~/.local/share/bsms/events.jsonl)", s)
	}
	return p, err
}

// expandEventsFileOrInbox expands the path of the setting name.
func expandEventsFileOrInbox(name, value string) (string, error) {
	if name == eventsFileS {
		return expandEventsFile(value)
	}
	return expandInboxFile(value)
}

// setFileSetting stores inbox.file or events.file, refusing the same file
// for both, and starts the journal file at the current event (research R7).
func (st *store) setFileSetting(name, value string) error {
	other := eventsFileS
	if name == eventsFileS {
		other = inboxFileS
	}
	tx, err := st.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if value != "" {
		o, err := getSetting(tx, other)
		if err != nil {
			return err
		}
		if o == value {
			return usagef("events.file et inbox.file doivent être deux fichiers différents")
		}
	}
	if _, err := tx.Exec(`INSERT INTO setting (name, value) VALUES (?, ?)
		ON CONFLICT (name) DO UPDATE SET value = excluded.value`, name, value); err != nil {
		return err
	}
	if name == eventsFileS {
		if err := resetEventsFile(tx, value); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// resetEventsFile places the cursor of path at the last event, or removes
// it when path is empty.
func resetEventsFile(tx *sql.Tx, path string) error {
	if path == "" {
		_, err := tx.Exec(`DELETE FROM events_file`)
		return err
	}
	_, err := tx.Exec(`INSERT OR REPLACE INTO events_file (id, path, seq)
		VALUES (1, ?, (SELECT coalesce(max(seq), 0) FROM event))`, path)
	return err
}

// eventsFileStatus is the state shown by about and /health.
type eventsFileStatus struct {
	Path  string // empty: inactive
	Error string // failure in progress, without the home folder
}

func (st *store) eventsFileStatus(q querier) (eventsFileStatus, error) {
	var s eventsFileStatus
	if st.schema < eventsFileSchema {
		return s, nil
	}
	path, err := getSetting(q, eventsFileS)
	if err != nil || path == "" {
		return s, err
	}
	s.Path = path
	var e sql.NullString
	err = q.QueryRow(`SELECT error FROM events_file WHERE id = 1`).Scan(&e)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	s.Error = e.String
	return s, err
}

// flushEventsFile appends to events.file the events not written yet, by
// batches; a failure never reaches the caller (FR-007). The events it
// records itself are written by the same loop, or by the next flush.
func (st *store) flushEventsFile() {
	if st.evFile == nil || st.schema < eventsFileSchema {
		return
	}
	if path, err := getSetting(st.db, eventsFileS); err != nil || path == "" {
		return
	}
	if !st.evFile.mu.TryLock() {
		return
	}
	defer st.evFile.mu.Unlock()
	for range 1000 {
		more, missed, err := st.flushEventsBatch()
		if err != nil {
			st.eventsFileFailed(err)
			return
		}
		if missed > 0 {
			st.record(event{Event: "events_file_missed", Count: int(missed)})
		}
		if !more && missed == 0 {
			return
		}
	}
}

// flushEventsBatch writes one batch under the write lock of the database,
// so that one process at a time appends, in the seq order (research R2).
func (st *store) flushEventsBatch() (more bool, missed int64, err error) {
	tx, err := st.db.Begin()
	if err != nil {
		return false, 0, err
	}
	defer tx.Rollback()
	path, err := getSetting(tx, eventsFileS)
	if err != nil || path == "" {
		return false, 0, err
	}
	var (
		rowPath string
		cur     int64
	)
	switch err := tx.QueryRow(`SELECT path, seq FROM events_file WHERE id = 1`).Scan(&rowPath, &cur); {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return false, 0, err
	}
	if rowPath != path { // set by another way: start now (research R7)
		if err := resetEventsFile(tx, path); err != nil {
			return false, 0, err
		}
		return false, 0, tx.Commit()
	}
	var minSeq int64
	if err := tx.QueryRow(`SELECT coalesce(min(seq), 0) FROM event`).Scan(&minSeq); err != nil {
		return false, 0, err
	}
	if minSeq > cur+1 { // pruned before written (research R6)
		missed, cur = minSeq-1-cur, minSeq-1
	}
	last, partial, err := fileTail(path)
	if err != nil {
		return false, 0, err
	}
	if last > cur { // written, but stopped before the cursor (research R3)
		cur = last
	}
	list, err := st.queryEvents(tx, `SELECT `+eventColumns+` FROM event WHERE seq > ? ORDER BY seq LIMIT ?`,
		cur, eventsFileBatch)
	if err != nil {
		return false, 0, err
	}
	var buf bytes.Buffer
	if partial && len(list) > 0 {
		buf.WriteByte('\n')
	}
	for _, e := range list {
		if err := printJSONLine(&buf, e); err != nil {
			return false, 0, err
		}
	}
	if len(list) > 0 {
		if err := appendFile(path, buf.Bytes()); err != nil {
			return false, 0, err
		}
		cur = list[len(list)-1].Seq
	}
	if _, err := tx.Exec(`UPDATE events_file SET seq = ?, error = NULL, failed_at = NULL WHERE id = 1`, cur); err != nil {
		return false, 0, err
	}
	return len(list) == eventsFileBatch, missed, tx.Commit()
}

// eventsFileFailed keeps the failure, and at the first one of a series
// records events_file_failed and warns on stderr (research R5).
func (st *store) eventsFileFailed(cause error) {
	var pe *fs.PathError
	if errors.As(cause, &pe) { // the path is shown by about, not by /health
		cause = fmt.Errorf("%s : %w", pe.Op, pe.Err)
	}
	msg := homeless(cause.Error())
	res, err := st.db.Exec(`UPDATE events_file SET error = ?, failed_at = ? WHERE id = 1 AND error IS NULL`,
		msg, st.now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return
	}
	st.record(event{Event: "events_file_failed", Cause: msg})
	if st.evFile.warn != nil {
		fmt.Fprintln(st.evFile.warn, "bsms: fichier du journal :", msg)
	}
}

// fileTail is the seq of the last complete line of the file at path (0 if
// none), and whether the file ends with an incomplete line.
func fileTail(path string) (int64, bool, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return 0, false, err
	}
	size := min(info.Size(), 64<<10)
	buf := make([]byte, size)
	if _, err := f.ReadAt(buf, info.Size()-size); err != nil && !errors.Is(err, io.EOF) {
		return 0, false, err
	}
	partial := buf[len(buf)-1] != '\n'
	lines := strings.Split(strings.TrimRight(string(buf), "\n"), "\n")
	if partial {
		lines = lines[:len(lines)-1]
	}
	for i := len(lines) - 1; i >= 0; i-- {
		var l struct {
			Seq int64 `json:"seq"`
		}
		if json.Unmarshal([]byte(lines[i]), &l) == nil && l.Seq > 0 {
			return l.Seq, partial, nil
		}
	}
	return 0, partial, nil
}

// appendFile adds data at the end of the file at path in one write; the
// file is opened each time, so that logrotate is followed.
func appendFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
