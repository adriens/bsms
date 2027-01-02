package main

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Direct messages received from the trusted nodes (027, research.md R2, R5
// to R7, R9).

// meshReplyDeadline is the deadline of an SMS born from the mesh, as bsms
// send.
const meshReplyDeadline = 24 * time.Hour

func init() {
	meshOnText = func(st *store, own uint32, p meshPacket) error { return st.meshReceive(own, p) }
}

// meshRejectCause is why a direct message is not authenticated (research.md
// R2), "" when it is.
func meshRejectCause(q querier, p meshPacket) (string, error) {
	if !p.PKIEncrypted || len(p.PublicKey) != 32 {
		return "non chiffré", nil
	}
	key, ok, err := meshTrustedKey(q, p.From)
	switch {
	case err != nil:
		return "", err
	case !ok:
		return "nœud non autorisé", nil
	case !bytes.Equal(key, p.PublicKey):
		return "clé changée, refaire bsms mesh trust", nil
	}
	return "", nil
}

// meshReceive handles a text packet heard by meshLink: an authenticated
// reply of a trusted node to a forwarded SMS becomes an SMS to its contact,
// with ⏳; anything else from a trusted node is refused with a text ack.
// It runs on the reader: the acks are only queued.
func (st *store) meshReceive(own uint32, p meshPacket) error {
	if p.Portnum != meshTextPort || p.To != own || p.From == own || st.schema < meshReplySchema {
		return nil
	}
	node := meshNodeID(p.From)
	_, err := st.change(func(tx *sql.Tx, rec func(event)) error {
		cause, err := meshRejectCause(tx, p)
		if err != nil || cause != "" {
			if cause != "" {
				rec(event{Event: "mesh_rx_rejected", Node: node, Cause: cause})
			}
			return err
		}
		var dup int64
		err = tx.QueryRow(`SELECT id FROM mesh_rx WHERE node = ? AND packet_id = ?`, p.From, p.ID).Scan(&dup)
		if err == nil {
			rec(event{Event: "mesh_rx_duplicate", Node: node, Ref: dup})
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		return st.meshAccept(tx, rec, p)
	})
	return err
}

// meshReplyTarget is the forwarded SMS a reply designates, and its contact.
type meshReplyTarget struct {
	Batch   int64
	InboxID int64
	Contact *contact
}

// meshAccept checks the reply and queues its SMS, or refuses it.
func (st *store) meshAccept(tx *sql.Tx, rec func(event), p meshPacket) error {
	now := st.now()
	node := meshNodeID(p.From)
	cfg, err := loadMeshConfig(tx)
	if err != nil {
		return err
	}
	var reply any
	if p.ReplyID != 0 {
		reply = p.ReplyID
	}
	var target meshReplyTarget
	refuseLevel := func(cause, level string) error {
		var batch any
		if target.Batch != 0 {
			batch = target.Batch
		}
		var id int64
		if err := tx.QueryRow(`INSERT INTO mesh_rx (node, packet_id, pki, reply_id, received_at, result, cause, batch)
			VALUES (?, ?, 1, ?, ?, 'refused', ?, ?) RETURNING id`, p.From, p.ID, reply, ts(now), cause, batch).Scan(&id); err != nil {
			return err
		}
		rec(event{Event: "mesh_rx_refused", Level: level, Node: node, Ref: id, Cause: cause})
		q := meshQueued{Origin: "ack", Channel: meshDirect, Dest: p.From, ReplyTo: p.ID}
		if _, err := enqueueMeshMsg(tx, q, []string{meshAckText(cause)}, now, cfg.TTL); err != nil {
			return err
		}
		rec(event{Event: "mesh_ack_sent", Node: node, Ref: id, State: "text"})
		return nil
	}
	refuse := func(cause string) error { return refuseLevel(cause, "") }
	if !cfg.Replies {
		return refuse(meshRepliesOffText(cfg.RepliesCause))
	}
	if target, err = meshReplyTo(tx, p.From, p.ReplyID, now.Add(-cfg.ReplyWindow)); err != nil {
		return err
	}
	switch {
	case target.Batch == 0:
		return refuse("réponds à un SMS transféré, dans les " + meshWindowText(cfg.ReplyWindow))
	case target.Contact == nil:
		return refuse("contact introuvable")
	}
	allowed, err := meshAllowed(tx, target.Contact.ID, meshDirect)
	if err != nil {
		return err
	}
	if !allowed {
		return refuse("contact sans droit au direct")
	}
	if target.Contact.SMSOptOut {
		return refuse("contact désinscrit (STOP)")
	}
	if strings.TrimSpace(string(p.Payload)) == "" {
		return refuse("texte vide")
	}
	text, err := normalizeText(string(p.Payload))
	if err != nil {
		return refuse("texte illisible")
	}
	encoding, segments := smsSegments(text)
	if segments > maxSegments {
		return refuse("texte trop long pour un SMS")
	}
	lastHour, lastDay, err := meshReplyCounts(tx, now)
	if err != nil {
		return err
	}
	if lastDay >= cfg.ReplyDaily {
		if err := refuse(meshRepliesOffText("daily")); err != nil {
			return err
		}
		if err := setMeshReplies(tx, false, "daily", 0, now); err != nil {
			return err
		}
		rec(event{Event: "mesh_replies_off", Cause: "plafond du jour"})
		return nil
	}
	if lastHour >= cfg.ReplyRate {
		// A warning at the start of a blocking, then info until a reply
		// gets through (research.md R8).
		const hourly = "plafond horaire atteint"
		level := ""
		var last sql.NullString
		err := tx.QueryRow(`SELECT cause FROM mesh_rx WHERE result = 'queued' OR cause = ? ORDER BY id DESC LIMIT 1`, hourly).Scan(&last)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if last.String == hourly {
			level = "info"
		}
		return refuseLevel(hourly, level)
	}

	var rxID int64
	if err := tx.QueryRow(`INSERT INTO mesh_rx (node, packet_id, pki, reply_id, received_at, result, batch, ack)
		VALUES (?, ?, 1, ?, ?, 'queued', ?, 'waiting') RETURNING id`, p.From, p.ID, reply, ts(now), target.Batch).Scan(&rxID); err != nil {
		return err
	}
	c := target.Contact
	ids, err := st.insertSMS(tx, rec, "", []queuedRecipient{{recipient: recipient{Alias: c.Alias, Number: c.Number}}}, text, encoding, segments, low, now.Add(meshReplyDeadline))
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE sms SET mesh_rx_id = ? WHERE id = ?`, rxID, ids[0]); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE mesh_rx SET sms_id = ? WHERE id = ?`, ids[0], rxID); err != nil {
		return err
	}
	rec(event{Event: "mesh_rx_queued", Node: node, Ref: rxID, SMSID: ids[0], ID: target.InboxID})
	q := meshQueued{Origin: "ack", Channel: meshDirect, Dest: p.From, ReplyTo: p.ID, Emoji: true}
	if _, err := enqueueMeshMsg(tx, q, []string{"⏳"}, now, cfg.TTL); err != nil {
		return err
	}
	rec(event{Event: "mesh_ack_sent", Node: node, Ref: rxID, State: "queued"})
	return nil
}

// meshReplyTo finds the forwarded SMS designated by reply (research.md R5):
// a chunk sent to node since since; its contact is the one with the number
// of the SMS today.
func meshReplyTo(tx *sql.Tx, node, reply uint32, since time.Time) (meshReplyTarget, error) {
	var t meshReplyTarget
	if reply == 0 {
		return t, nil
	}
	var inbox sql.NullInt64
	err := tx.QueryRow(`SELECT m.batch, m.inbox_id FROM mesh_message m
		WHERE m.dest = ? AND m.packet_id = ? AND m.origin = 'sms' AND m.state = 'sent' AND m.sent_at > ?
		ORDER BY m.id DESC LIMIT 1`, node, reply, ts(since)).Scan(&t.Batch, &inbox)
	if errors.Is(err, sql.ErrNoRows) {
		return t, nil
	}
	if err != nil || !inbox.Valid {
		return t, err
	}
	t.InboxID = inbox.Int64
	var number sql.NullString
	if err := tx.QueryRow(`SELECT number FROM inbox WHERE id = ?`, inbox.Int64).Scan(&number); err != nil &&
		!errors.Is(err, sql.ErrNoRows) {
		return t, err
	}
	if number.Valid {
		t.Contact, err = meshSender(tx, number.String)
	}
	return t, err
}

// meshWindowText is mesh.reply_window in a refusal: "24 h".
func meshWindowText(d time.Duration) string {
	if d%time.Hour == 0 {
		return fmt.Sprintf("%d h", d/time.Hour)
	}
	return fmt.Sprintf("%d min", d/time.Minute)
}

// meshAckText is a text ack, bounded to one mesh message.
func meshAckText(cause string) string {
	s := "bsms : " + cause
	for len(s) > meshMaxPayload {
		r := []rune(s)
		s = string(r[:len(r)-2]) + "…"
	}
	return s
}

// meshReplyCounts are the SMS born from the mesh over the last hour and
// the last 24 h, for the caps (data-model.md « Plafonds »).
func meshReplyCounts(q querier, now time.Time) (lastHour, lastDay int, err error) {
	err = q.QueryRow(`SELECT count(*) FILTER (WHERE enqueued_at > ?), count(*) FROM sms
		WHERE mesh_rx_id IS NOT NULL AND enqueued_at > ?`, ts(now.Add(-time.Hour)), ts(now.Add(-24*time.Hour))).
		Scan(&lastHour, &lastDay)
	return
}

// meshReplies is the state of the replies shown by bsms mesh status
// and the API; By is the author of a mesh:stop, nil when none or deleted.
type meshReplies struct {
	Enabled           bool
	Cause             string
	By                *contact
	At                time.Time
	Window            time.Duration
	Rate, Daily       int
	LastHour, LastDay int
}

func (st *store) meshRepliesInfo(cfg meshConfig) (meshReplies, error) {
	r := meshReplies{Enabled: cfg.Replies, Cause: cfg.RepliesCause, At: cfg.RepliesAt, Window: cfg.ReplyWindow,
		Rate: cfg.ReplyRate, Daily: cfg.ReplyDaily}
	if st.schema < meshReplySchema {
		return r, nil
	}
	var err error
	if r.LastHour, r.LastDay, err = meshReplyCounts(st.db, st.now()); err != nil {
		return r, err
	}
	if r.Cause == "stop" && cfg.RepliesBy != 0 {
		c, err := scanContact(st.db.QueryRow(`SELECT `+contactColumns+` FROM contact WHERE id = ?`, cfg.RepliesBy))
		switch {
		case err == nil:
			r.By = &c
		case !errors.Is(err, sql.ErrNoRows):
			return r, err
		}
	}
	return r, nil
}

// json is the replies object of bsms mesh status --json and GET /mesh,
// without the contact.
func (r meshReplies) json() map[string]any {
	doc := map[string]any{"enabled": r.Enabled, "cause": nil, "at": nil,
		"window": strings.ReplaceAll(meshWindowText(r.Window), " ", ""), "rate": r.Rate, "daily": r.Daily,
		"last_hour": r.LastHour, "last_day": r.LastDay}
	if !r.Enabled && r.Cause != "" {
		doc["cause"] = r.Cause
	}
	if !r.At.IsZero() {
		doc["at"] = instant{r.At}
	}
	return doc
}

// meshSMSStates are the states of the SMS born from the mesh in bsms mesh
// status.
var meshSMSStates = map[string]string{
	"pending": "en file", "sending": "en envoi", "sent": "accepté", "rejected": "refusé",
	"unknown": "résultat inconnu", "expired": "expiré", "cancelled": "annulé",
}

// meshSMS is an SMS born from the mesh; Contact is nil for a number no
// longer in the book.
type meshSMS struct {
	ID            int64
	State, Number string
	Contact       *contact
}

// meshLatestSMS are the last SMS born from the mesh, newest first.
func (st *store) meshLatestSMS(limit int) ([]meshSMS, error) {
	if st.schema < meshReplySchema {
		return nil, nil
	}
	rows, err := st.db.Query(`SELECT id, state, number, coalesce(alias, '') FROM sms WHERE mesh_rx_id IS NOT NULL
		ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	var (
		list    []meshSMS
		aliases []string
	)
	for rows.Next() {
		var (
			m     meshSMS
			alias string
		)
		if err := rows.Scan(&m.ID, &m.State, &m.Number, &alias); err != nil {
			rows.Close()
			return nil, err
		}
		list, aliases = append(list, m), append(aliases, alias)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, alias := range aliases {
		if alias == "" {
			continue
		}
		c, err := findContact(st.db, alias)
		if err == nil {
			list[i].Contact = &c
		}
	}
	return list, nil
}

// meshOrigins sets the mesh origin of the SMS born from a direct message.
func (st *store) meshOrigins(list []queuedSMS) error {
	ids := make([]any, len(list))
	for i, m := range list {
		ids[i] = m.ID
	}
	rows, err := st.db.Query(`SELECT s.id, r.id, r.node FROM sms s JOIN mesh_rx r ON r.id = s.mesh_rx_id
		WHERE s.id IN (?`+strings.Repeat(", ?", len(ids)-1)+`)`, ids...)
	if err != nil {
		return err
	}
	defer rows.Close()
	at := make(map[int64]int, len(list))
	for i, m := range list {
		at[m.ID] = i
	}
	for rows.Next() {
		var (
			id, rx int64
			node   uint32
		)
		if err := rows.Scan(&id, &rx, &node); err != nil {
			return err
		}
		n := meshNodeID(node)
		list[at[id]].MeshRxID, list[at[id]].MeshNode = &rx, &n
	}
	return rows.Err()
}

// meshRepliesOffText is the refusal of a reply while the replies are off,
// after their cause.
func meshRepliesOffText(cause string) string {
	switch cause {
	case "daily":
		return "réponses coupées (plafond du jour)"
	case "stop":
		return "réponses coupées (mesh:stop)"
	}
	return "réponses désactivées"
}

// meshFailCauses are the ❌ causes of the SMS born from the mesh.
var meshFailCauses = map[string]string{
	"rejected":  "refusé par le téléphone",
	"unknown":   "résultat inconnu, vérifier avant de renvoyer",
	"expired":   "échéance dépassée",
	"cancelled": "annulé",
	"deleted":   "SMS supprimé",
}

// meshAckFinal queues ✅ or ❌ for the SMS born from the mesh that have
// their result (research.md R9), or that were deleted, once: mesh_rx.ack
// goes to done.
func (st *store) meshAckFinal() error {
	if st.schema < meshReplySchema {
		return nil
	}
	_, err := st.change(func(tx *sql.Tx, rec func(event)) error {
		cfg, err := loadMeshConfig(tx)
		if err != nil {
			return err
		}
		// A deleted SMS (sms_id set to NULL) is a failure too: its ack must
		// not wait forever.
		rows, err := tx.Query(`SELECT r.id, r.node, r.packet_id, coalesce(s.state, 'deleted'), coalesce(s.alias, '') FROM mesh_rx r
			LEFT JOIN sms s ON s.id = r.sms_id
			WHERE r.ack = 'waiting' AND (s.id IS NULL OR s.state IN ('sent', 'rejected', 'unknown', 'expired', 'cancelled'))
			ORDER BY r.id`)
		if err != nil {
			return err
		}
		type done struct {
			id           int64
			node, packet uint32
			state, alias string
		}
		var list []done
		for rows.Next() {
			var d done
			if err := rows.Scan(&d.id, &d.node, &d.packet, &d.state, &d.alias); err != nil {
				rows.Close()
				return err
			}
			list = append(list, d)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		now := st.now()
		for _, d := range list {
			res, err := tx.Exec(`UPDATE mesh_rx SET ack = 'done' WHERE id = ? AND ack = 'waiting'`, d.id)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				continue
			}
			q := meshQueued{Origin: "ack", Channel: meshDirect, Dest: d.node, ReplyTo: d.packet, Emoji: true}
			state := "accepted"
			if d.state == "sent" {
				_, err = enqueueMeshMsg(tx, q, []string{"✅"}, now, cfg.TTL)
			} else {
				state = "failed"
				if _, err = enqueueMeshMsg(tx, q, []string{"❌"}, now, cfg.TTL); err == nil {
					label := d.alias
					if label == "" {
						label = "ce contact"
					}
					q.Emoji = false
					text := meshAckText(fmt.Sprintf("SMS à %s non envoyé (%s)", label, meshFailCauses[d.state]))
					_, err = enqueueMeshMsg(tx, q, []string{text}, now, cfg.TTL)
				}
			}
			if err != nil {
				return err
			}
			rec(event{Event: "mesh_ack_sent", Node: meshNodeID(d.node), Ref: d.id, State: state})
		}
		return nil
	})
	return err
}
