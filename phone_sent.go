package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// phoneSentMigration (migration 14, 032) keeps the SMS sent from the phone
// itself, read in its sent folder: phone_sent holds them, never in a queue
// nor counted as sent by bsms; phone_seen records each handle and recipient
// of the sent folder already processed, stored (phone_sent_id), matched with
// an SMS of bsms (sms_id, at most once) or skipped (both NULL). The received
// SMS gain imported (bsms import phone), which the reception counter ignores.
// The reporting views are recreated with the phone branch, who sent an SMS
// (sent_by), when bsms took it in (taken_utc) and whether it was imported.
const phoneSentMigration = `
CREATE TABLE phone_sent (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	device      TEXT NOT NULL,
	number      TEXT NOT NULL,
	text        TEXT NOT NULL CHECK (text <> ''),
	encoding    TEXT NOT NULL CHECK (encoding IN ('gsm7', 'ucs2')),
	segments    INTEGER NOT NULL CHECK (segments >= 1),
	sent_at     TEXT NOT NULL,
	taken_at    TEXT NOT NULL,
	imported    INTEGER NOT NULL DEFAULT 0 CHECK (imported IN (0, 1)),
	fingerprint TEXT NOT NULL UNIQUE
);
CREATE INDEX phone_sent_at ON phone_sent (sent_at DESC, id DESC);
CREATE INDEX phone_sent_number ON phone_sent (number, sent_at);
CREATE INDEX phone_sent_minute ON phone_sent (strftime('%Y-%m-%dT%H:%M:00Z', sent_at));
CREATE TABLE phone_seen (
	device        TEXT NOT NULL,
	handle        TEXT NOT NULL,
	number        TEXT NOT NULL,
	sent_at       TEXT NOT NULL,
	phone_sent_id INTEGER,
	sms_id        INTEGER,
	PRIMARY KEY (device, handle, number)
) WITHOUT ROWID;
CREATE UNIQUE INDEX phone_seen_sms ON phone_seen (sms_id) WHERE sms_id IS NOT NULL;
CREATE INDEX phone_seen_sent ON phone_seen (sent_at);

ALTER TABLE inbox ADD COLUMN imported INTEGER NOT NULL DEFAULT 0 CHECK (imported IN (0, 1));

DROP TRIGGER inbox_received_total;
CREATE TRIGGER inbox_received_total AFTER INSERT ON inbox WHEN NEW.imported = 0
BEGIN
	INSERT OR IGNORE INTO metric_total (metric) VALUES ('bsms.inbox.received');
	UPDATE metric_total SET value = value + 1 WHERE metric = 'bsms.inbox.received' AND queue = '';
END;
INSERT INTO metric_total (metric, value) VALUES ('bsms.phone.sent', 0);
CREATE TRIGGER phone_sent_total AFTER INSERT ON phone_sent WHEN NEW.imported = 0
BEGIN
	UPDATE metric_total SET value = value + 1 WHERE metric = 'bsms.phone.sent' AND queue = '';
END;

DROP VIEW dim_correspondent;
CREATE VIEW dim_correspondent AS
WITH n AS (
	SELECT coalesce(number, sender) AS num FROM inbox
	UNION SELECT number FROM sms
	UNION SELECT number FROM phone_sent
)
SELECT n.num AS correspondent_key,
	CASE WHEN c.id IS NOT NULL THEN 'contact'
		WHEN n.num GLOB '*[^0-9+]*' THEN 'alphanumeric'
		WHEN length(replace(n.num, '+', '')) <= 6 THEN 'short_code'
		ELSE 'unknown' END AS kind,
	CASE WHEN c.id IS NOT NULL THEN coalesce(nullif(c.display_name, ''), c.alias)
		WHEN n.num GLOB '*[^0-9+]*' THEN n.num END AS name,
	c.id AS contact_id, c.alias, nullif(c.organization, '') AS organization, nullif(c.language, '') AS language,
	coalesce(c.sms_opt_out, 0) AS opt_out,
	(SELECT group_concat(name, ', ') FROM (SELECT g.name FROM group_member m JOIN contact_group g ON g.id = m.group_id
		WHERE m.contact_id = c.id ORDER BY g.name)) AS groups
FROM n LEFT JOIN contact c ON c.number = n.num;

DROP VIEW fact_message;
CREATE VIEW fact_message AS
SELECT 'in-' || id AS message_key, 'in' AS direction, datetime(received_at) AS at_utc,
	coalesce(number, sender) AS correspondent_key, 'received' AS state, NULL AS priority, NULL AS encoding,
	NULL AS segments, NULL AS attempts, NULL AS latency_s,
	round((julianday(fetched_at) - julianday(received_at)) * 86400, 3) AS fetch_delay_s,
	length(text) AS chars, stop_request, stop_applied_at IS NOT NULL AS stop_applied,
	read_at IS NOT NULL AS is_read, 'phone' AS origin, NULL AS queue, NULL AS group_name,
	NULL AS cause, NULL AS ignore_opt_out, NULL AS replayed, NULL AS enqueued_utc, NULL AS finished_utc,
	NULL AS sent_by, datetime(fetched_at) AS taken_utc, imported
FROM inbox
UNION ALL
SELECT 'out-' || id, 'out', datetime(coalesce(finished_at, enqueued_at)), number, state,
	CASE priority WHEN 0 THEN 'low' WHEN 1 THEN 'high' ELSE 'urgent' END, encoding, segments, attempts,
	round((julianday(finished_at) - julianday(enqueued_at)) * 86400, 3), NULL, length(text), 0, 0, NULL,
	CASE WHEN replay_of IS NOT NULL THEN 'replay' WHEN mesh_rx_id IS NOT NULL THEN 'mesh'
		WHEN message_id IS NOT NULL THEN 'api' ELSE 'cli' END,
	queue, group_name, nullif(last_error, ''), ignore_opt_out, replayed_as IS NOT NULL,
	datetime(enqueued_at), datetime(finished_at), 'bsms', datetime(enqueued_at), 0
FROM sms
UNION ALL
SELECT 'ph-' || id, 'out', datetime(sent_at), number, 'sent', NULL, encoding, segments, NULL, NULL,
	round((julianday(taken_at) - julianday(sent_at)) * 86400, 3), length(text), 0, 0, NULL, 'phone',
	NULL, NULL, NULL, NULL, NULL, NULL, datetime(sent_at), 'phone', datetime(taken_at), imported
FROM phone_sent;

DROP VIEW agg_message_minute;
CREATE VIEW agg_message_minute AS
SELECT strftime('%Y-%m-%dT%H:%M:00Z', coalesce(finished_at, enqueued_at)) AS minute_utc, 'out' AS direction, state,
	queue, CASE priority WHEN 0 THEN 'low' WHEN 1 THEN 'high' ELSE 'urgent' END AS priority,
	CASE WHEN replay_of IS NOT NULL THEN 'replay' WHEN mesh_rx_id IS NOT NULL THEN 'mesh'
		WHEN message_id IS NOT NULL THEN 'api' ELSE 'cli' END AS origin,
	count(*) AS messages, sum(segments) AS segments,
	sum(round((julianday(finished_at) - julianday(enqueued_at)) * 86400, 3)) AS latency_s_sum
FROM sms GROUP BY 1, 3, 4, 5, 6
UNION ALL
SELECT strftime('%Y-%m-%dT%H:%M:00Z', received_at), 'in', 'received', NULL, NULL, 'phone', count(*), NULL, NULL
FROM inbox GROUP BY 1
UNION ALL
SELECT strftime('%Y-%m-%dT%H:%M:00Z', sent_at), 'out', 'sent', NULL, NULL, 'phone', count(*), sum(segments), NULL
FROM phone_sent GROUP BY 1;
`

// phoneSentSchema is the schema that has phone_sent and inbox.imported.
const phoneSentSchema = 14

// matchWindow bounds the gap between an SMS of bsms and the same SMS found
// in the phone's sent folder (research R3).
const matchWindow = 10 * time.Minute

// Outcomes of saveSent.
const (
	sentKnown   = iota // already processed, or already stored under another handle
	sentNew            // stored in phone_sent
	sentMatched        // an SMS of bsms, found again
)

// recipients splits the recipient field of a sent-folder listing (R8).
func recipients(to string) []string {
	var out []string
	for _, r := range strings.FieldsFunc(to, func(r rune) bool { return r == ';' || r == ',' }) {
		if r = strings.TrimSpace(r); r != "" {
			out = append(out, r)
		}
	}
	return out
}

// phoneSeen tells whether a handle of the sent folder was already processed.
func (st *store) phoneSeen(device, handle string) (bool, error) {
	var one int
	err := st.db.QueryRow(`SELECT 1 FROM phone_seen WHERE device = ? AND handle = ? LIMIT 1`, device, handle).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// markPhoneSeen records a handle of the sent folder skipped (MMS, no text).
func (st *store) markPhoneSeen(device, handle string, at time.Time) error {
	_, err := st.db.Exec(`INSERT INTO phone_seen (device, handle, number, sent_at) VALUES (?, ?, '', ?)
		ON CONFLICT DO NOTHING`, device, handle, ts(at))
	return err
}

// saveSent stores one recipient of a message of the phone's sent folder, in
// one transaction (research R3): an SMS of bsms sent or unknown to the same
// number with the same text within matchWindow, not matched yet, is matched
// (the closest); otherwise the SMS goes to phone_sent, with a phone_sent
// event unless late or imported. The handle is recorded in every case.
func (st *store) saveSent(device, handle, to string, at time.Time, text string, late, imported bool) (outcome int, err error) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	_, err = st.change(func(tx *sql.Tx, rec func(event)) error {
		country, err := getSetting(tx, "country")
		if err != nil {
			return err
		}
		number := to
		if n := senderNumber(to, country); n != nil {
			number = *n
		}
		var one int
		switch err := tx.QueryRow(`SELECT 1 FROM phone_seen WHERE device = ? AND handle = ? AND number = ?`,
			device, handle, number).Scan(&one); {
		case err == nil:
			outcome = sentKnown
			return nil
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		var smsID, sentID any
		var id int64
		err = tx.QueryRow(`SELECT id FROM sms WHERE number = ? AND replace(text, char(13) || char(10), char(10)) = ?
			AND state IN ('sent', 'unknown') AND finished_at BETWEEN ? AND ?
			AND id NOT IN (SELECT sms_id FROM phone_seen WHERE sms_id IS NOT NULL)
			ORDER BY abs(julianday(finished_at) - julianday(?)), id LIMIT 1`,
			number, text, ts(at.Add(-matchWindow)), ts(at.Add(matchWindow)), ts(at)).Scan(&id)
		switch {
		case err == nil:
			smsID, outcome = id, sentMatched
		case !errors.Is(err, sql.ErrNoRows):
			return err
		default:
			sum := sha256.Sum256([]byte(number + "|" + ts(at) + "|" + text))
			fp := hex.EncodeToString(sum[:])
			err := tx.QueryRow(`SELECT id FROM phone_sent WHERE fingerprint = ?`, fp).Scan(&id)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				encoding, segments := smsSegments(text)
				if err := tx.QueryRow(`INSERT INTO phone_sent (device, number, text, encoding, segments, sent_at,
					taken_at, imported, fingerprint) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
					device, number, text, encoding, segments, ts(at), ts(st.now()), imported, fp).Scan(&id); err != nil {
					return err
				}
				outcome = sentNew
				if !late && !imported {
					rec(event{Event: "phone_sent"})
				}
			case err != nil:
				return err
			default:
				outcome = sentKnown
			}
			sentID = id
		}
		_, err = tx.Exec(`INSERT INTO phone_seen (device, handle, number, sent_at, phone_sent_id, sms_id)
			VALUES (?, ?, ?, ?, ?, ?)`, device, handle, number, ts(at), sentID, smsID)
		return err
	})
	return outcome, err
}

// phoneSentSMS is an SMS sent from the phone, as listed by queue history.
type phoneSentSMS struct {
	ID         int64   `json:"id"`
	Origin     string  `json:"origin"`
	Number     string  `json:"number"`
	Text       string  `json:"text"`
	Encoding   string  `json:"encoding"`
	Segments   int     `json:"segments"`
	State      string  `json:"state"`
	FinishedAt instant `json:"finished_at"`
	TakenAt    instant `json:"taken_at"`
	Imported   bool    `json:"imported"`
}

// phoneHistory returns the SMS sent from the phone, most recent first.
func (st *store) phoneHistory(limit int) ([]phoneSentSMS, error) {
	rows, err := st.db.Query(`SELECT id, number, text, encoding, segments, sent_at, taken_at, imported
		FROM phone_sent ORDER BY sent_at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []phoneSentSMS
	for rows.Next() {
		m := phoneSentSMS{Origin: originPhone, State: stateSent}
		var sent, taken string
		if err := rows.Scan(&m.ID, &m.Number, &m.Text, &m.Encoding, &m.Segments, &sent, &taken, &m.Imported); err != nil {
			return nil, err
		}
		if m.FinishedAt, err = parseTS(sent); err != nil {
			return nil, err
		}
		if m.TakenAt, err = parseTS(taken); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// Origins of a sent SMS (FR-008).
const (
	originBsms  = "bsms"
	originPhone = "phone"
)

// historyEntry is one line of queue history --origin phone|all: an SMS of the
// queue or one sent from the phone, with its origin (contracts/cli.md).
type historyEntry struct {
	bsms  *queuedSMS
	phone *phoneSentSMS
}

func (h historyEntry) at() instant {
	if h.phone != nil {
		return h.phone.FinishedAt
	}
	if h.bsms.FinishedAt != nil {
		return *h.bsms.FinishedAt
	}
	return h.bsms.EnqueuedAt
}

func (h historyEntry) MarshalJSON() ([]byte, error) {
	if h.phone != nil {
		return json.Marshal(h.phone)
	}
	return json.Marshal(struct {
		queuedSMS
		Origin  string   `json:"origin"`
		TakenAt *instant `json:"taken_at"`
	}{*h.bsms, originBsms, h.bsms.FinishedAt})
}

// mixedHistory prints queue history --origin phone|all, most recent first.
func (a *app) mixedHistory(st *store, origin, state string, limit int) error {
	var list []historyEntry
	if origin == "all" {
		sms, err := st.history(state, limit)
		if err != nil {
			return err
		}
		for i := range sms {
			list = append(list, historyEntry{bsms: &sms[i]})
		}
	}
	if state == "" || state == stateSent {
		if st.schema < phoneSentSchema {
			return errors.New("base trop ancienne pour les SMS du téléphone : lancez une commande qui l'ouvre en écriture (bsms queue list)")
		}
		sms, err := st.phoneHistory(limit)
		if err != nil {
			return err
		}
		for i := range sms {
			list = append(list, historyEntry{phone: &sms[i]})
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].at().After(list[j].at().Time) })
	list = list[:min(len(list), limit)]
	if a.opts.json {
		if list == nil {
			list = []historyEntry{}
		}
		return printJSON(a.stdout, map[string]any{"queue": st.queue, "origin": origin, "sms": list})
	}
	if len(list) == 0 {
		printHuman(a.stdout, "historique vide")
		return nil
	}
	r := newRenderer(a.stdout, st.now(), a.show())
	rows := make([][]string, 0, len(list))
	for _, h := range list {
		if h.phone != nil {
			p := h.phone
			rows = append(rows, []string{"téléphone", fmt.Sprintf("#%d", p.ID), r.st.success.Render(stateLabels[stateSent]),
				"—", r.when(p.FinishedAt), r.d.number(p.Number), preview(p.Text)})
			continue
		}
		rows = append(rows, append([]string{"bsms"}, r.historyRow(*h.bsms)...))
	}
	writeTable(a.stdout, append([]string{"ORIGINE"}, historyHeaders...), rows)
	return nil
}
