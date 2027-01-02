package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// eventKind describes one event name of the journal (data-model.md,
// catalogue eventKinds): label, level and symbol shown everywhere.
type eventKind struct {
	Label  string
	Level  string // info, warn or error
	Symbol string
}

// eventNames lists the catalogue in a stable order, for the help and the API.
var eventNames = []string{
	"started", "stopped", "enqueued", "sent", "rejected", "unknown", "expired", "cancelled",
	"priority_changed", "replayed", "deleted", "queue_purged", "history_pruned", "connect_failed",
	"phone_back", "sms_received", "inbox_fetched", "inbox_failed", "inbox_unread_restored",
	"inbox_pruned", "inbox_purged", "inbox_file_failed", "events_file_failed", "events_file_missed", "inbox_late", "phone_sent", "phone_sent_late",
	"history_imported", "opt_out_applied", "network_state", "network_lost", "network_back",
	"network_changed", "battery_low", "signal_low", "network_unavailable", "contacts_merged",
	"mesh_enabled", "mesh_disabled", "mesh_enqueued", "mesh_sent", "mesh_unknown", "mesh_truncated",
	"mesh_rate_limited", "mesh_resumed", "mesh_refused", "mesh_node_lost", "mesh_node_back", "mesh_expired",
	"mesh_cancelled", "mesh_rights_changed",
	"mesh_rx_queued", "mesh_rx_refused", "mesh_rx_rejected", "mesh_rx_duplicate", "mesh_ack_sent",
	"mesh_replies_on", "mesh_replies_off", "mesh_stop_refused", "mesh_trusted", "mesh_untrusted",
	"backup_done", "restore_done", "backup_failed",
}

var eventKinds = map[string]eventKind{
	"started":               {"démarré", "info", "▸"},
	"stopped":               {"arrêté", "info", "■"},
	"enqueued":              {"mis en file", "info", "+"},
	"sent":                  {"envoyé", "info", "✓"},
	"rejected":              {"rejeté", "warn", "✗"},
	"unknown":               {"résultat inconnu", "error", "?"},
	"expired":               {"expiré", "warn", "⧗"},
	"cancelled":             {"annulé", "info", "✗"},
	"priority_changed":      {"priorité changée", "info", "⇅"},
	"replayed":              {"rejoué", "info", "↺"},
	"deleted":               {"SMS effacé", "info", "⌦"},
	"queue_purged":          {"file vidée", "warn", "⌫"},
	"history_pruned":        {"historique nettoyé", "info", "⌫"},
	"connect_failed":        {"connexion impossible", "warn", "▲"},
	"phone_back":            {"téléphone de retour", "info", "↻"},
	"sms_received":          {"SMS reçu", "info", "✆"},
	"inbox_fetched":         {"relève", "info", "⇣"},
	"inbox_failed":          {"relève impossible", "warn", "▲"},
	"inbox_unread_restored": {"remis en non lu", "info", "●"},
	"inbox_pruned":          {"SMS reçus effacés", "info", "⌫"},
	"inbox_purged":          {"SMS reçus purgés", "warn", "⌫"},
	"inbox_file_failed":     {"fichier inaccessible", "warn", "▲"},
	"events_file_failed":    {"journal non écrit", "warn", "▲"},
	"events_file_missed":    {"journal incomplet", "warn", "▲"},
	"inbox_late":            {"SMS anciens rangés", "info", "⇣"},
	"phone_sent":            {"envoyé du téléphone", "info", "→"},
	"phone_sent_late":       {"envoyés anciens", "info", "⇣"},
	"history_imported":      {"historique importé", "info", "⇣"},
	"opt_out_applied":       {"désinscription", "warn", "⊘"},
	"network_state":         {"état du réseau", "info", "◉"},
	"network_lost":          {"réseau perdu", "warn", "⊗"},
	"network_back":          {"réseau retrouvé", "info", "↻"},
	"network_changed":       {"réseau changé", "info", "⇄"},
	"battery_low":           {"batterie faible", "warn", "▁"},
	"signal_low":            {"signal faible", "warn", "▁"},
	"network_unavailable":   {"réseau illisible", "warn", "▲"},
	"contacts_merged":       {"contacts fusionnés", "warn", "⇉"},
	"mesh_enabled":          {"mesh activé", "info", "⌁"},
	"mesh_disabled":         {"mesh désactivé", "info", "⌁"},
	"mesh_enqueued":         {"mesh en file", "info", "⌁"},
	"mesh_sent":             {"mesh remis au nœud", "info", "⌁"},
	"mesh_unknown":          {"mesh inconnu", "error", "⌁"},
	"mesh_truncated":        {"mesh tronqué", "warn", "⌁"},
	"mesh_rate_limited":     {"mesh débit atteint", "warn", "⌁"},
	"mesh_resumed":          {"mesh reprise", "info", "⌁"},
	"mesh_refused":          {"mesh refusé", "warn", "⌁"},
	"mesh_node_lost":        {"mesh nœud perdu", "warn", "⌁"},
	"mesh_node_back":        {"mesh nœud de retour", "info", "⌁"},
	"mesh_expired":          {"mesh expiré", "warn", "⌁"},
	"mesh_cancelled":        {"mesh annulé", "info", "⌁"},
	"mesh_rights_changed":   {"mesh droits changés", "info", "⌁"},
	"mesh_rx_queued":        {"mesh réponse en file", "info", "⌁"},
	"mesh_rx_refused":       {"mesh réponse refusée", "warn", "⌁"},
	"mesh_rx_rejected":      {"mesh message rejeté", "warn", "⌁"},
	"mesh_rx_duplicate":     {"mesh réponse doublon", "info", "⌁"},
	"mesh_ack_sent":         {"mesh accusé", "info", "⌁"},
	"mesh_replies_on":       {"mesh réponses : oui", "info", "⌁"},
	"mesh_replies_off":      {"mesh réponses : non", "error", "⌁"},
	"mesh_stop_refused":     {"mesh:stop refusé", "warn", "⌁"},
	"mesh_trusted":          {"mesh nœud approuvé", "info", "⌁"},
	"mesh_untrusted":        {"mesh nœud retiré", "info", "⌁"},
	"backup_done":           {"base sauvegardée", "info", "⎘"},
	"restore_done":          {"base restaurée", "warn", "⟲"},
	"backup_failed":         {"sauvegarde en échec", "error", "⎘"},
}

// eventLabel is the French label of an event, its name if unknown.
func eventLabel(name string) string {
	if k, ok := eventKinds[name]; ok {
		return k.Label
	}
	return name
}

// eventTitle is the label capitalised, at the head of a line or a cell
// (journal, live lines, dashboard, TUI).
func eventTitle(name string) string {
	l := eventLabel(name)
	r, n := utf8.DecodeRuneInString(l)
	return string(unicode.ToUpper(r)) + l[n:]
}

func eventSymbol(name string) string { return eventKinds[name].Symbol }

// eventLevelName is info, warn or error.
func eventLevelName(name string) string {
	if k, ok := eventKinds[name]; ok {
		return k.Level
	}
	return "info"
}

var levelRanks = map[string]int{"info": 0, "warn": 1, "error": 2}

// eventLevel is the slog level of an event.
func eventLevel(name string) slog.Level {
	switch eventLevelName(name) {
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	}
	return slog.LevelInfo
}

// Origins of the events (data-model.md Événement.Source).
const (
	sourceCLI      = "cli"
	sourceServe    = "serve"
	sourceAPI      = "api"
	sourceConsole  = "console"
	sourceDemo     = "demo"
	sourceBackfill = "backfill"
)

var eventSources = []string{sourceCLI, sourceServe, sourceAPI, sourceConsole, sourceDemo, sourceBackfill}

// sourceLabel is the origin as shown: « reprise » for the backfill.
func sourceLabel(s string) string {
	if s == sourceBackfill {
		return "reprise"
	}
	return s
}

// inboxEventNames hold the id of a received SMS (inbox_id), not of a sent one.
func holdsInboxID(name string) bool {
	return name == "sms_received" || name == "opt_out_applied" || strings.HasPrefix(name, "mesh_")
}

// expandEventNames replaces a name ending with * by the names of the
// catalogue it starts; bad is the first name matching nothing.
func expandEventNames(names []string) (out []string, bad string) {
	for _, n := range names {
		if prefix, ok := strings.CutSuffix(n, "*"); ok {
			found := false
			for _, name := range eventNames {
				if strings.HasPrefix(name, prefix) {
					found = true
					if !slices.Contains(out, name) {
						out = append(out, name)
					}
				}
			}
			if !found {
				return nil, n
			}
			continue
		}
		if _, ok := eventKinds[n]; !ok {
			return nil, n
		}
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out, ""
}

// maxCause bounds the stored cause (data-model.md Événement.Cause).
const maxCause = 200

// journalBell wakes the readers of this process after each commit that
// recorded events; it is shared by the copies of a store (research R4).
type journalBell struct {
	mu   sync.Mutex
	subs map[chan struct{}]struct{}
}

func newJournalBell() *journalBell { return &journalBell{subs: map[chan struct{}]struct{}{}} }

// subscribe returns a channel of capacity 1 rung after each commit, and
// the function that stops it.
func (b *journalBell) subscribe() (<-chan struct{}, func()) {
	c := make(chan struct{}, 1)
	b.mu.Lock()
	b.subs[c] = struct{}{}
	b.mu.Unlock()
	return c, func() {
		b.mu.Lock()
		delete(b.subs, c)
		b.mu.Unlock()
	}
}

func (b *journalBell) ring() {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for c := range b.subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

// with returns a copy of the store whose events have the origin src; it
// shares the connection and the bell.
func (st *store) with(src string) *store {
	c := *st
	c.source = src
	return &c
}

// observing returns a copy of the store that passes each event it records,
// once committed, to fn: the live display of send and queue poll.
func (st *store) observing(fn func(event)) *store {
	c := *st
	c.observe = fn
	return &c
}

// smsEvent is the event name about the SMS m, with its priority and state;
// the cause is its last error, except for sent.
func smsEvent(name string, m queuedSMS) event {
	e := event{Event: name, ID: m.ID, Priority: m.Priority.String(), State: m.State}
	if m.LastError != nil && name != "sent" {
		e.Cause = *m.LastError
	}
	return e
}

// change runs fn in one transaction; the events recorded with rec are
// inserted in the same transaction (FR-002), and returned with their seq
// once committed, after the bell rang (research R2).
func (st *store) change(fn func(tx *sql.Tx, rec func(event)) error) ([]event, error) {
	tx, err := st.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var (
		evs    []event
		recErr error
	)
	rec := func(e event) {
		if recErr != nil {
			return
		}
		e, recErr = st.insertEvent(tx, e)
		if recErr == nil {
			evs = append(evs, e)
		}
	}
	if err := fn(tx, rec); err != nil {
		return nil, err
	}
	if recErr != nil {
		return nil, recErr
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	st.committed(evs)
	return evs, nil
}

// record records a standalone event in its own transaction (research R3).
func (st *store) record(e event) (event, error) {
	evs, err := st.change(func(_ *sql.Tx, rec func(event)) error {
		rec(e)
		return nil
	})
	if err != nil || len(evs) == 0 {
		return e, err
	}
	return evs[0], nil
}

// committed announces the events of a commit: bell, then observer.
func (st *store) committed(evs []event) {
	if len(evs) == 0 {
		return
	}
	st.bell.ring()
	if st.observe != nil {
		for _, e := range evs {
			st.observe(e)
		}
	}
	st.flushEventsFile()
}

// insertEvent completes e (time, origin, queue, level, cleaned cause) and
// inserts it; older schemas, only seen by the migration tests, have no
// journal.
func (st *store) insertEvent(tx *sql.Tx, e event) (event, error) {
	if _, ok := eventKinds[e.Event]; !ok {
		return e, fmt.Errorf("événement inconnu : %q", e.Event)
	}
	if e.Time.IsZero() {
		e.Time = instant{st.now()}
	}
	if e.Source == "" {
		e.Source = st.source
	}
	if e.Source == "" {
		e.Source = sourceCLI
	}
	if e.Queue == "" {
		e.Queue = st.queue
	}
	// A level may be lowered by the caller, as for a repeated refusal.
	if level := eventLevelName(e.Event); e.Level == "" || levelRanks[e.Level] >= levelRanks[level] {
		e.Level = level
	} else if _, ok := levelRanks[e.Level]; !ok {
		e.Level = level
	}
	e.Cause = cleanCause(e.Cause)
	if st.schema < 6 {
		return e, nil
	}
	var smsID, inboxID any
	if e.ID != 0 {
		if holdsInboxID(e.Event) {
			inboxID = e.ID
		} else {
			smsID = e.ID
		}
	}
	if e.SMSID != 0 && holdsInboxID(e.Event) {
		smsID = e.SMSID
	}
	args := []any{ts(e.Time.Time), e.Source, e.Event, e.Level, e.Queue, smsID, inboxID, nullInt(e.Ref),
		nullable(e.Priority), nullable(e.State), nullInt(int64(e.Count)), nullInt(int64(e.Events)), nullable(e.Cause),
		nullable(e.RetryIn)}
	if st.schema >= 7 {
		args = append(args, networkJSON(e.Network))
	}
	if st.schema >= meshSchema {
		args = append(args, nullable(e.Channel))
	}
	if st.schema >= meshReplySchema {
		args = append(args, nullable(e.Node))
	}
	err := tx.Stmt(st.addEvent).QueryRow(args...).Scan(&e.Seq)
	return e, err
}

// insertEventSQL inserts an event; the schema 6, only seen by the tests of
// the migrations, has no network column.
func insertEventSQL(schema int) string {
	if schema < 7 {
		return `INSERT INTO event (at, source, name, level, queue, sms_id, inbox_id, ref, priority,
	state, count, events, cause, retry_in) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING seq`
	}
	if schema < meshSchema {
		return `INSERT INTO event (at, source, name, level, queue, sms_id, inbox_id, ref, priority,
	state, count, events, cause, retry_in, network) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING seq`
	}
	if schema < meshReplySchema {
		return `INSERT INTO event (at, source, name, level, queue, sms_id, inbox_id, ref, priority,
	state, count, events, cause, retry_in, network, channel)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING seq`
	}
	return `INSERT INTO event (at, source, name, level, queue, sms_id, inbox_id, ref, priority,
	state, count, events, cause, retry_in, network, channel, node)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING seq`
}

// networkJSON is the stored network state, NULL without one.
func networkJSON(s *networkState) any {
	if s == nil {
		return nil
	}
	b, err := json.Marshal(s)
	if err != nil {
		return nil
	}
	return string(b)
}

// cleanCause removes any number or Bluetooth address and bounds the length
// (research R13).
func cleanCause(s string) string {
	s = scrubNumbers(s)
	if r := []rune(s); len(r) > maxCause {
		s = string(r[:maxCause-1]) + "…"
	}
	return s
}

func nullInt(n int64) any {
	if n == 0 {
		return nil
	}
	return n
}

const eventColumns = `seq, at, source, name, level, queue, sms_id, inbox_id, ref, priority, state, count, events,
	cause, retry_in, network, channel, node`

func scanEvent(row scanner) (event, error) {
	var (
		e                   event
		at                  string
		smsID, inboxID, ref sql.NullInt64
		prio, state         sql.NullString
		count, evs          sql.NullInt64
		cause, retryIn      sql.NullString
		network, channel    sql.NullString
		node                sql.NullString
	)
	err := row.Scan(&e.Seq, &at, &e.Source, &e.Event, &e.Level, &e.Queue, &smsID, &inboxID, &ref, &prio, &state,
		&count, &evs, &cause, &retryIn, &network, &channel, &node)
	if err != nil {
		return e, err
	}
	if e.Time, err = parseTS(at); err != nil {
		return e, err
	}
	e.ID = smsID.Int64
	if inboxID.Valid {
		e.ID, e.SMSID = inboxID.Int64, smsID.Int64
	}
	if !inboxID.Valid && holdsInboxID(e.Event) {
		e.ID, e.SMSID = 0, smsID.Int64
	}
	e.Node = node.String
	e.Ref, e.Priority, e.State = ref.Int64, prio.String, state.String
	e.Count, e.Events = int(count.Int64), int(evs.Int64)
	e.Cause, e.RetryIn, e.Channel = cause.String, retryIn.String, channel.String
	if network.Valid {
		var n networkState
		if json.Unmarshal([]byte(network.String), &n) == nil {
			e.Network = &n
		}
	}
	return e, nil
}

// eventFilter selects events; zero values select everything.
type eventFilter struct {
	Since, Until time.Time
	SMS          int64 // the sent SMS concerned or linked (ref)
	Received     int64 // the received SMS concerned
	Level        string
	Names        []string
	Sources      []string
	UpTo         int64 // last seq read, 0: all
	Limit        int
}

func (f eventFilter) where() (string, []any) {
	conds := []string{"1"}
	var args []any
	if !f.Since.IsZero() {
		conds, args = append(conds, `at >= ?`), append(args, ts(f.Since))
	}
	if !f.Until.IsZero() {
		conds, args = append(conds, `at < ?`), append(args, ts(f.Until))
	}
	if f.SMS != 0 {
		conds, args = append(conds, `(sms_id = ? OR ref = ?)`), append(args, f.SMS, f.SMS)
	}
	if f.Received != 0 {
		conds, args = append(conds, `inbox_id = ?`), append(args, f.Received)
	}
	if f.Level != "" && f.Level != "info" {
		levels := []string{"error"}
		if f.Level == "warn" {
			levels = []string{"warn", "error"}
		}
		in, a := inStates(levels)
		conds, args = append(conds, `level IN `+in), append(args, a...)
	}
	if len(f.Names) > 0 {
		in, a := inStates(f.Names)
		conds, args = append(conds, `name IN `+in), append(args, a...)
	}
	if len(f.Sources) > 0 {
		in, a := inStates(f.Sources)
		conds, args = append(conds, `source IN `+in), append(args, a...)
	}
	if f.UpTo > 0 {
		conds, args = append(conds, `seq <= ?`), append(args, f.UpTo)
	}
	return strings.Join(conds, " AND "), args
}

func (st *store) queryEvents(q querier, query string, args ...any) ([]event, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []event{}
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, e)
	}
	return list, rows.Err()
}

// events returns the matching events, newest first, at most f.Limit (0: all).
func (st *store) events(f eventFilter) ([]event, error) {
	where, args := f.where()
	limit := f.Limit
	if limit <= 0 {
		limit = -1
	}
	return st.queryEvents(st.db, `SELECT `+eventColumns+` FROM event WHERE `+where+` ORDER BY seq DESC LIMIT ?`,
		append(args, limit)...)
}

// countEvents counts the matching events, without f.Limit.
func (st *store) countEvents(f eventFilter) (int, error) {
	where, args := f.where()
	var n int
	err := st.db.QueryRow(`SELECT count(*) FROM event WHERE `+where, args...).Scan(&n)
	return n, err
}

// eventPage is a page of the journal read after a cursor (research R7).
type eventPage struct {
	Events  []event `json:"events"`
	LastSeq int64   `json:"last_seq"`
	More    bool    `json:"more"`
	Missed  bool    `json:"missed"`
	// Simulation marks the pages of the demo (API).
	Simulation bool `json:"simulation,omitempty"`
}

// eventsAfter reads the events seq > after in ascending order, at most
// limit examined; LastSeq advances over the filtered events. after < 0 reads
// the limit most recent ones. It takes no lock: the seq order is the commit
// order, so the range (after, LastSeq] is complete when read (research R7).
func (st *store) eventsAfter(after int64, limit int, f eventFilter) (eventPage, error) {
	p := eventPage{Events: []event{}}
	var minSeq int64
	if err := st.db.QueryRow(`SELECT coalesce(min(seq), 0) FROM event`).Scan(&minSeq); err != nil {
		return p, err
	}
	if after < 0 {
		if err := st.db.QueryRow(`SELECT coalesce(min(seq), 1) - 1 FROM (SELECT seq FROM event ORDER BY seq DESC LIMIT ?)`,
			limit).Scan(&after); err != nil {
			return p, err
		}
	} else if minSeq > 0 && after < minSeq-1 {
		p.Missed = true
	}
	var last int64
	if err := st.db.QueryRow(`SELECT coalesce(max(seq), ?) FROM (SELECT seq FROM event WHERE seq > ? ORDER BY seq LIMIT ?)`,
		after, after, limit).Scan(&last); err != nil {
		return p, err
	}
	where, args := f.where()
	list, err := st.queryEvents(st.db, `SELECT `+eventColumns+` FROM event WHERE seq > ? AND seq <= ? AND `+where+
		` ORDER BY seq`, append([]any{after, last}, args...)...)
	if err != nil {
		return p, err
	}
	maxSeq, err := st.lastSeq()
	p.Events, p.LastSeq, p.More = list, last, last < maxSeq
	return p, err
}

// lastSeq is the seq of the last event recorded, 0 if none.
func (st *store) lastSeq() (int64, error) {
	var seq int64
	err := st.db.QueryRow(`SELECT coalesce(max(seq), 0) FROM event`).Scan(&seq)
	return seq, err
}
