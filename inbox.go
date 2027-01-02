package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Settings of the reception (data-model.md, Réglages).
const (
	inboxEnabled    = "inbox.enabled"
	inboxIntervalS  = "inbox.interval"
	inboxRetention  = "inbox.retention"
	inboxLiveWindow = "inbox.live_window"
	inboxSince      = "inbox.since" // internal: when the reception was enabled

	defaultInboxInterval = time.Minute
	minInboxInterval     = 10 * time.Second
	maxInboxInterval     = time.Hour
)

// parseInboxInterval reads inbox.interval: 10s to 1h, 60s by default.
func parseInboxInterval(s string) (time.Duration, error) {
	if s == "" {
		return defaultInboxInterval, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d < minInboxInterval || d > maxInboxInterval {
		return 0, usagef("intervalle de relève invalide : %q (une durée de 10s à 1h, ex. 60s, 5m)", s)
	}
	return d, nil
}

// parseInboxRetention reads inbox.retention: the format of retention, 0 (no
// limit) by default.
func parseInboxRetention(s string) (time.Duration, error) {
	if s == "" || s == "0" {
		return 0, nil
	}
	d, err := parseRetention("conservation des SMS reçus", s)
	if err != nil {
		return 0, usagef("conservation des SMS reçus invalide : %q (ex. 30d, 72h ; 0 = illimitée)", s)
	}
	return d, nil
}

const (
	defaultLiveWindow = 24 * time.Hour
	minLiveWindow     = time.Hour
	maxLiveWindow     = 365 * 24 * time.Hour
)

// parseInboxLiveWindow reads inbox.live_window: a new SMS received longer ago
// than it is stored silently (031). 24h by default, 0 for always live.
func parseInboxLiveWindow(s string) (time.Duration, error) {
	if s == "" {
		return defaultLiveWindow, nil
	}
	if s == "0" {
		return 0, nil
	}
	d, err := parseDays(s)
	if err != nil || d < minLiveWindow || d > maxLiveWindow {
		return 0, usagef("fenêtre de déclenchement invalide : %q (de 1h à 365d, ex. 24h, 3d ; 0 = toujours)", s)
	}
	return d, nil
}

// setInboxEnabled stores inbox.enabled; enabling it from false or absent
// sets inbox.since to now, the start of the reception (research R5).
func (st *store) setInboxEnabled(value string) error {
	on, _ := strconv.ParseBool(value)
	return st.inTx(func(tx *sql.Tx) error {
		was, err := getSetting(tx, inboxEnabled)
		if err != nil {
			return err
		}
		if on && !isTrue(was) {
			if _, err := tx.Exec(`INSERT INTO setting (name, value) VALUES (?, ?)
				ON CONFLICT (name) DO UPDATE SET value = excluded.value`,
				inboxSince, st.now().UTC().Format(time.RFC3339)); err != nil {
				return err
			}
		}
		_, err = tx.Exec(`INSERT INTO setting (name, value) VALUES (?, ?)
			ON CONFLICT (name) DO UPDATE SET value = excluded.value`, inboxEnabled, strconv.FormatBool(on))
		return err
	})
}

func isTrue(s string) bool {
	b, _ := strconv.ParseBool(s)
	return b
}

// inboxConfig is the reception setting, read at each use.
type inboxConfig struct {
	Enabled   bool
	Interval  time.Duration
	Retention time.Duration // 0: no limit
	// LiveWindow: a new SMS older than it triggers nothing; 0: always live.
	LiveWindow time.Duration
	Since      time.Time // start of the reception, zero if never enabled
}

func (st *store) inboxConfig() (inboxConfig, error) {
	var c inboxConfig
	if st.schema < 5 {
		return c, nil
	}
	values := map[string]string{}
	for _, name := range []string{inboxEnabled, inboxIntervalS, inboxRetention, inboxLiveWindow, inboxSince} {
		v, err := getSetting(st.db, name)
		if err != nil {
			return c, err
		}
		values[name] = v
	}
	c.Enabled = isTrue(values[inboxEnabled])
	var err error
	if c.Interval, err = parseInboxInterval(values[inboxIntervalS]); err != nil {
		return c, err
	}
	if c.Retention, err = parseInboxRetention(values[inboxRetention]); err != nil {
		return c, err
	}
	if c.LiveWindow, err = parseInboxLiveWindow(values[inboxLiveWindow]); err != nil {
		return c, err
	}
	if v := values[inboxSince]; v != "" {
		if c.Since, err = time.Parse(time.RFC3339, v); err != nil {
			return c, fmt.Errorf("réglage %s illisible : %q", inboxSince, v)
		}
	}
	return c, nil
}

// stopWords are the unsubscribe requests, normalized (research R8).
var stopWords = map[string]bool{"stop": true, "stop sms": true, "arret": true, "desabonner": true, "unsubscribe": true}

var accents = strings.NewReplacer("é", "e", "è", "e", "ê", "e", "ë", "e", "à", "a", "â", "a", "ä", "a",
	"î", "i", "ï", "i", "ô", "o", "ö", "o", "ù", "u", "û", "u", "ü", "u", "ç", "c")

// isStopRequest tells whether a received text is an unsubscribe request:
// lowercase, without accents, punctuation nor extra spaces, it is exactly
// one of the stop words (research R8).
func isStopRequest(text string) bool {
	s := accents.Replace(strings.ToLower(text))
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	return stopWords[strings.Join(strings.Fields(b.String()), " ")]
}

// receivedSMS is one row of the inbox table (data-model.md, inbox).
type receivedSMS struct {
	ID            int64
	Sender        string
	Number        *string
	ReceivedAt    instant
	FetchedAt     instant
	Text          string
	StopRequest   bool
	StopAppliedAt *instant
	ReadAt        *instant
}

const inboxColumns = `id, sender, number, received_at, fetched_at, text, stop_request, stop_applied_at, read_at`

func scanReceived(row scanner) (receivedSMS, error) {
	var (
		r              receivedSMS
		number         sql.NullString
		rec, fetched   string
		applied, readA sql.NullString
	)
	if err := row.Scan(&r.ID, &r.Sender, &number, &rec, &fetched, &r.Text, &r.StopRequest, &applied, &readA); err != nil {
		return r, err
	}
	if number.Valid {
		r.Number = &number.String
	}
	var err error
	if r.ReceivedAt, err = parseTS(rec); err != nil {
		return r, err
	}
	if r.FetchedAt, err = parseTS(fetched); err != nil {
		return r, err
	}
	for _, p := range []struct {
		s   sql.NullString
		dst **instant
	}{{applied, &r.StopAppliedAt}, {readA, &r.ReadAt}} {
		if p.s.Valid {
			t, err := parseTS(p.s.String)
			if err != nil {
				return r, err
			}
			*p.dst = &t
		}
	}
	return r, nil
}

// fingerprint identifies a received SMS whatever its MAP handle (research R4).
func inboxFingerprint(sender string, at time.Time, text string) string {
	sum := sha256.Sum256([]byte(sender + "|" + ts(at) + "|" + text))
	return hex.EncodeToString(sum[:])
}

// senderNumber is the normalized number of a sender, or nil for a name such
// as INFO (research R7).
func senderNumber(sender, country string) *string {
	if !isNumberLike(sender) {
		return nil
	}
	n, _, err := normalizeContactNumber(sender, country)
	if err != nil {
		return nil
	}
	return &n
}

// inboxSeen tells whether a handle of a phone was already processed.
func (st *store) inboxSeen(device, handle string) (bool, error) {
	var one int
	err := st.db.QueryRow(`SELECT 1 FROM inbox_seen WHERE device = ? AND handle = ?`, device, handle).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// markInboxSeen records a handle skipped without SMS (MMS, empty body).
func (st *store) markInboxSeen(device, handle string, at time.Time) error {
	_, err := st.db.Exec(`INSERT INTO inbox_seen (device, handle, received_at) VALUES (?, ?, ?)
		ON CONFLICT DO NOTHING`, device, handle, ts(at))
	return err
}

// insertReceived records a received SMS and its handle, in one transaction.
// isNew is false when the SMS was already known under another handle
// (renumbering, other phone): only the handle is added (research R4).
func (st *store) insertReceived(device, handle, sender string, at time.Time, text string) (id int64, isNew bool, err error) {
	return st.saveReceived(device, handle, sender, at, text, false)
}

// saveReceived is insertReceived; a late SMS (older than inbox.live_window)
// is stored without sms_received nor mesh forwarding, only the mesh STOP
// protection (031).
func (st *store) saveReceived(device, handle, sender string, at time.Time, text string, late bool) (id int64, isNew bool, err error) {
	return st.storeReceived(device, handle, sender, at, text, late, false)
}

// storeReceived is saveReceived; an imported SMS (bsms import phone, 032)
// is stored read, marked imported, without any event nor mesh route: a STOP
// is marked, never applied (research R4).
func (st *store) storeReceived(device, handle, sender string, at time.Time, text string, late, imported bool) (id int64, isNew bool, err error) {
	_, err = st.change(func(tx *sql.Tx, rec func(event)) error {
		country, err := getSetting(tx, "country")
		if err != nil {
			return err
		}
		fp := inboxFingerprint(sender, at, text)
		err = tx.QueryRow(`SELECT id FROM inbox WHERE fingerprint = ?`, fp).Scan(&id)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			isNew = true
			var number any
			if n := senderNumber(sender, country); n != nil {
				number = *n
			}
			if imported {
				now := ts(st.now())
				if err := tx.QueryRow(`INSERT INTO inbox (sender, number, received_at, fetched_at, text, fingerprint,
					stop_request, read_at, imported) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1) RETURNING id`,
					sender, number, ts(at), now, text, fp, isStopRequest(text), now).Scan(&id); err != nil {
					return err
				}
				break
			}
			if err := tx.QueryRow(`INSERT INTO inbox (sender, number, received_at, fetched_at, text, fingerprint, stop_request)
				VALUES (?, ?, ?, ?, ?, ?, ?) RETURNING id`, sender, number, ts(at), ts(st.now()), text, fp,
				isStopRequest(text)).Scan(&id); err != nil {
				return err
			}
			if !late {
				rec(event{Event: "sms_received", ID: id})
			}
			if err := meshRoute(tx, rec, id, number, at, st.now(), text, late); err != nil {
				return err
			}
		case err != nil:
			return err
		}
		_, err = tx.Exec(`INSERT INTO inbox_seen (device, handle, received_at, inbox_id) VALUES (?, ?, ?, ?)
			ON CONFLICT DO NOTHING`, device, handle, ts(at), id)
		return err
	})
	return id, isNew, err
}

// errReceivedNotFound: no received SMS of this id.
var errReceivedNotFound = errors.New("SMS reçu introuvable")

func (st *store) getReceived(id int64) (receivedSMS, error) {
	r, err := scanReceived(st.db.QueryRow(`SELECT `+inboxColumns+` FROM inbox WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return r, errReceivedNotFound
	}
	return r, err
}

// inboxFilter selects received SMS; zero values select everything.
type inboxFilter struct {
	Numbers, Senders []string // from: normalized numbers, or raw senders
	HasFrom          bool     // from given: an empty list selects nothing
	Since, Until     time.Time
	Unread, Stop     bool
	Limit, Offset    int   // Limit 0: no limit
	AfterID          int64 // only the SMS saved after this one (inbox fetch --watch)
	// Live keeps the SMS announced by sms_received: not the late ones (031).
	Live bool
}

func (f inboxFilter) where() (string, []any) {
	var conds []string
	var args []any
	if f.HasFrom {
		var or []string
		for _, n := range f.Numbers {
			or, args = append(or, `number = ?`), append(args, n)
		}
		for _, s := range f.Senders {
			or, args = append(or, `sender = ? COLLATE NOCASE`), append(args, s)
		}
		if len(or) == 0 {
			or = []string{"0"}
		}
		conds = append(conds, "("+strings.Join(or, " OR ")+")")
	}
	if !f.Since.IsZero() {
		conds, args = append(conds, `received_at >= ?`), append(args, ts(f.Since))
	}
	if !f.Until.IsZero() {
		conds, args = append(conds, `received_at < ?`), append(args, ts(f.Until))
	}
	if f.Unread {
		conds = append(conds, `read_at IS NULL`)
	}
	if f.Stop {
		conds = append(conds, `stop_request = 1`)
	}
	if f.AfterID > 0 {
		conds, args = append(conds, `id > ?`), append(args, f.AfterID)
	}
	if f.Live {
		conds, args = append(conds, `id IN (SELECT inbox_id FROM event WHERE name = 'sms_received' AND inbox_id > ?)`),
			append(args, f.AfterID)
	}
	if len(conds) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// listReceived returns the received SMS of the filter, the most recent
// first, with the number and the unread number of all those matching.
func (st *store) listReceived(f inboxFilter) (list []receivedSMS, total, unread int, err error) {
	where, args := f.where()
	if err = st.db.QueryRow(`SELECT count(*), count(*) FILTER (WHERE read_at IS NULL) FROM inbox`+where,
		args...).Scan(&total, &unread); err != nil {
		return
	}
	limit := f.Limit
	if limit <= 0 {
		limit = -1
	}
	rows, err := st.db.Query(`SELECT `+inboxColumns+` FROM inbox`+where+
		` ORDER BY received_at DESC, id DESC LIMIT ? OFFSET ?`, append(args, limit, f.Offset)...)
	if err != nil {
		return
	}
	defer rows.Close()
	list = []receivedSMS{}
	for rows.Next() {
		r, err := scanReceived(rows)
		if err != nil {
			return nil, 0, 0, err
		}
		list = append(list, r)
	}
	return list, total, unread, rows.Err()
}

// markReceivedRead marks a received SMS read; never the reverse (R10).
func (st *store) markReceivedRead(id int64) error {
	_, err := st.db.Exec(`UPDATE inbox SET read_at = ? WHERE id = ? AND read_at IS NULL`, ts(st.now()), id)
	return err
}

// unreadReceived is the number of unread received SMS.
func (st *store) unreadReceived() (int, error) {
	if st.schema < 5 {
		return 0, nil
	}
	var n int
	err := st.db.QueryRow(`SELECT count(*) FROM inbox WHERE read_at IS NULL`).Scan(&n)
	return n, err
}

// countReceived is the number of SMS received in [from, to).
func (st *store) countReceived(from, to time.Time) (int, error) {
	var n int
	err := st.db.QueryRow(`SELECT count(*) FROM inbox WHERE received_at >= ? AND received_at < ?`,
		ts(from), ts(to)).Scan(&n)
	return n, err
}

// sender is a sender as shown, matched with the address book at display
// time (data-model.md, « Expéditeur affiché »).
type sender struct {
	Raw     string
	Number  *string
	Contact *contact // the contact of the number: there is one at most (026)
}

func resolveSender(q querier, r receivedSMS) (sender, error) {
	s := sender{Raw: r.Sender, Number: r.Number}
	if r.Number == nil {
		return s, nil
	}
	c, err := scanContact(q.QueryRow(`SELECT `+contactColumns+` FROM contact WHERE number = ?`, *r.Number))
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return s, err
	default:
		s.Contact = &c
	}
	return s, nil
}

// label shows the sender: "alias — Name", the number or the raw name.
func (s sender) label(d display) string {
	switch {
	case s.Contact != nil:
		r := contactRecipient(*s.Contact)
		if r.Name == nil {
			return r.Alias
		}
		return r.Alias + " — " + d.label(*r.Name, r.Alias)
	case s.Number != nil:
		return d.number(*s.Number)
	}
	return d.scrub(s.Raw)
}

// fromFilter turns --from values (alias, group, number or sender name) into
// a filter.
func (st *store) fromFilter(values []string) (numbers, senders []string, err error) {
	country, err := getSetting(st.db, "country")
	if err != nil {
		return nil, nil, err
	}
	for _, v := range values {
		if isNumberLike(v) {
			n, _, err := normalizeContactNumber(v, country)
			if err != nil {
				return nil, nil, err
			}
			numbers = append(numbers, n)
			continue
		}
		list, _, _, err := st.resolve(v, true)
		var nf notFoundError
		switch {
		case errors.As(err, &nf):
			// A sender name such as INFO, if one was received.
			var one int
			if st.db.QueryRow(`SELECT 1 FROM inbox WHERE sender = ? COLLATE NOCASE LIMIT 1`, v).Scan(&one) != nil {
				return nil, nil, err
			}
			senders = append(senders, v)
		case err != nil:
			return nil, nil, err
		}
		for _, r := range list {
			numbers = append(numbers, r.Number)
		}
	}
	return numbers, senders, nil
}

// stopOutcome is the result of applying an unsubscribe request.
type stopOutcome struct {
	Contact contact
	Already bool // the contact already refused SMS: nothing changed
}

// applyStop applies the unsubscribe request of a received SMS: its only
// contact refuses SMS from the date of the SMS (data-model.md, Transitions).
func (st *store) applyStop(id int64) (stopOutcome, error) {
	var out stopOutcome
	_, err := st.change(func(tx *sql.Tx, rec func(event)) error {
		r, err := scanReceived(tx.QueryRow(`SELECT `+inboxColumns+` FROM inbox WHERE id = ?`, id))
		if errors.Is(err, sql.ErrNoRows) {
			return errReceivedNotFound
		}
		if err != nil {
			return err
		}
		if !r.StopRequest {
			return fmt.Errorf("le SMS #%d n'est pas une demande de désinscription", id)
		}
		s, err := resolveSender(tx, r)
		if err != nil {
			return err
		}
		if s.Contact == nil {
			return fmt.Errorf("expéditeur inconnu du carnet : %s ; rien à appliquer", r.Sender)
		}
		out.Contact = *s.Contact
		now := ts(st.now())
		if s.Contact.SMSOptOut {
			out.Already = true
		} else {
			at := r.ReceivedAt
			if _, err := tx.Exec(`UPDATE contact SET sms_opt_out = 1, sms_opt_out_at = ?, updated_at = ? WHERE id = ?`,
				ts(at.Time), now, s.Contact.ID); err != nil {
				return err
			}
			out.Contact.SMSOptOut, out.Contact.SMSOptOutAt = true, &at
			rec(event{Event: "opt_out_applied", ID: id})
		}
		_, err = tx.Exec(`UPDATE inbox SET stop_applied_at = ? WHERE id = ? AND stop_applied_at IS NULL`, now, id)
		return err
	})
	return out, err
}

// protectedStop keeps an unsubscribe request not applied yet whose number
// is that of a contact who still accepts SMS (research R9; one contact at
// most per number since 026).
const protectedStop = `(stop_request = 1 AND stop_applied_at IS NULL
	AND EXISTS (SELECT 1 FROM contact WHERE contact.number = inbox.number AND sms_opt_out = 0))`

// pruneInbox deletes the received SMS and the handles older than
// inbox.retention (research R5, R9).
func (st *store) pruneInbox() (int, error) {
	if st.schema < 5 {
		return 0, nil
	}
	c, err := st.inboxConfig()
	if err != nil || c.Retention == 0 {
		return 0, err
	}
	cutoff := ts(st.now().Add(-c.Retention))
	var n int64
	_, err = st.change(func(tx *sql.Tx, rec func(event)) error {
		res, err := tx.Exec(`DELETE FROM inbox WHERE received_at < ? AND NOT `+protectedStop, cutoff)
		if err != nil {
			return err
		}
		if n, err = res.RowsAffected(); err != nil {
			return err
		}
		if n > 0 {
			rec(event{Event: "inbox_pruned", Count: int(n)})
		}
		if _, err := tx.Exec(`DELETE FROM inbox_seen WHERE received_at < ?`, cutoff); err != nil {
			return err
		}
		return detachSeen(tx)
	})
	return int(n), err
}

// detachSeen keeps the handles of the erased SMS, so that they are not
// fetched again, without their link.
func detachSeen(q querier) error {
	_, err := q.Exec(`UPDATE inbox_seen SET inbox_id = NULL
		WHERE inbox_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM inbox WHERE inbox.id = inbox_seen.inbox_id)`)
	return err
}

// countReceivedBefore is the number of received SMS before t (all if zero).
func (st *store) countReceivedBefore(t time.Time) (int, error) {
	var n int
	if t.IsZero() {
		err := st.db.QueryRow(`SELECT count(*) FROM inbox`).Scan(&n)
		return n, err
	}
	err := st.db.QueryRow(`SELECT count(*) FROM inbox WHERE received_at < ?`, ts(t)).Scan(&n)
	return n, err
}

// purgeReceived erases the received SMS before t (all if zero), never the
// handles (research R5).
func (st *store) purgeReceived(t time.Time) (int, error) {
	var n int64
	_, err := st.change(func(tx *sql.Tx, rec func(event)) error {
		var res sql.Result
		var err error
		if t.IsZero() {
			res, err = tx.Exec(`DELETE FROM inbox`)
		} else {
			res, err = tx.Exec(`DELETE FROM inbox WHERE received_at < ?`, ts(t))
		}
		if err != nil {
			return err
		}
		if n, err = res.RowsAffected(); err != nil {
			return err
		}
		if n > 0 {
			rec(event{Event: "inbox_purged", Count: int(n)})
		}
		return detachSeen(tx)
	})
	return int(n), err
}

// lastReceivedID is the id of the last received SMS saved, 0 if none.
func (st *store) lastReceivedID() (int64, error) {
	var id int64
	err := st.db.QueryRow(`SELECT coalesce(max(id), 0) FROM inbox`).Scan(&id)
	return id, err
}
