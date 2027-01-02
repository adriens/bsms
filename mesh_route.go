package main

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"time"
)

// meshPrefix is the prefix of a received SMS to forward (data-model.md).
var meshPrefix = regexp.MustCompile(`(?is)^\s*mesh:(\S*)\s*(.*)$`)

// meshStopText cuts the replies (research.md R8): nothing else on the line.
var meshStopText = regexp.MustCompile(`(?i)^\s*mesh:stop\s*$`)

// parseMeshPrefix returns the channel key and the text of a mesh: SMS; ok
// is false for any other SMS.
func parseMeshPrefix(text string) (channel, body string, ok bool) {
	m := meshPrefix.FindStringSubmatch(text)
	if m == nil {
		return "", "", false
	}
	return meshKey(m[1]), m[2], true
}

// meshRoute decides, in the transaction that saves a new received SMS,
// whether it goes to the mesh queue (research.md R8): mesh_enqueued, or
// mesh_refused with a cause that never holds a name, number or text. A late
// SMS (031) only goes through the STOP protection.
func meshRoute(tx *sql.Tx, rec func(event), inboxID int64, number any, at, now time.Time, text string, late bool) error {
	channel, body, ok := parseMeshPrefix(text)
	if !ok {
		return nil
	}
	refuse := func(cause string) error {
		rec(event{Event: "mesh_refused", ID: inboxID, Channel: channel, Cause: cause})
		return nil
	}
	if meshStopText.MatchString(text) {
		return meshRouteStop(tx, rec, inboxID, number, now)
	}
	if late {
		return nil
	}
	if channel == meshStop {
		return refuse("nom réservé")
	}
	cfg, err := loadMeshConfig(tx)
	if err != nil {
		return err
	}
	if channel == "" || channel == meshDirect {
		return meshRouteDirect(tx, rec, inboxID, number, at, now, body, cfg)
	}
	switch {
	case !cfg.active(now) || !cfg.active(at) || at.Before(cfg.Since):
		return refuse("transfert inactif")
	case body == "":
		return refuse("texte vide")
	}
	c, err := meshSender(tx, number)
	if err != nil {
		return err
	}
	if c == nil {
		return refuse("expéditeur inconnu")
	}
	allowed, err := meshAllowed(tx, c.ID, channel)
	if err != nil {
		return err
	}
	if !allowed {
		return refuse("canal non permis à l'expéditeur")
	}
	var known, copied int
	if err := tx.QueryRow(`SELECT count(*) FILTER (WHERE key = ?), count(*) FROM mesh_channel`, channel).
		Scan(&known, &copied); err != nil {
		return err
	}
	if copied > 0 && known == 0 {
		return refuse("canal inconnu du nœud")
	}
	chunks, truncated := meshChunks(c.label(), body, cfg.MaxParts)
	batch, err := enqueueMesh(tx, "sms", inboxID, channel, chunks, now, cfg.TTL)
	if err != nil {
		return err
	}
	rec(event{Event: "mesh_enqueued", ID: inboxID, Ref: batch, Channel: channel, Count: len(chunks)})
	if truncated > 0 {
		rec(event{Event: "mesh_truncated", ID: inboxID, Ref: batch, Channel: channel, Count: truncated,
			Cause: fmt.Sprintf("%d car. coupés (mesh.max_parts = %d)", truncated, cfg.MaxParts)})
	}
	return nil
}

// meshRouteStop cuts the replies when the sender has the direct right; it
// is never forwarded nor confirmed. The event holds the SMS, not the
// contact: only bsms mesh status shows who (principle II).
func meshRouteStop(tx *sql.Tx, rec func(event), inboxID int64, number any, now time.Time) error {
	c, err := meshSender(tx, number)
	if err != nil {
		return err
	}
	if c == nil {
		rec(event{Event: "mesh_stop_refused", ID: inboxID, Cause: "expéditeur inconnu"})
		return nil
	}
	allowed, err := meshAllowed(tx, c.ID, meshDirect)
	if err != nil {
		return err
	}
	if !allowed {
		rec(event{Event: "mesh_stop_refused", ID: inboxID, Cause: "expéditeur sans droit au direct"})
		return nil
	}
	if on, err := getSetting(tx, meshRepliesS); err != nil || on != "true" {
		return err
	}
	if err := setMeshReplies(tx, false, "stop", c.ID, now); err != nil {
		return err
	}
	rec(event{Event: "mesh_replies_off", ID: inboxID, Cause: "mesh:stop"})
	return nil
}

// meshSender is the contact whose number sent the SMS, nil when none.
func meshSender(tx *sql.Tx, number any) (*contact, error) {
	if number == nil {
		return nil, nil
	}
	c, err := scanContact(tx.QueryRow(`SELECT `+contactColumns+` FROM contact WHERE number = ?`, number))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// meshRouteDirect forwards mesh: and mesh:direct to each trusted node
// (research.md R12), whether the replies are on or not.
func meshRouteDirect(tx *sql.Tx, rec func(event), inboxID int64, number any, at, now time.Time, body string,
	cfg meshConfig) error {
	refuse := func(cause string) error {
		rec(event{Event: "mesh_refused", ID: inboxID, Channel: meshDirect, Cause: cause})
		return nil
	}
	switch {
	case !cfg.active(now) || !cfg.active(at) || at.Before(cfg.Since):
		return refuse("transfert désactivé")
	case body == "":
		return refuse("texte vide")
	}
	c, err := meshSender(tx, number)
	if err != nil {
		return err
	}
	if c == nil {
		return refuse("expéditeur inconnu")
	}
	allowed, err := meshAllowed(tx, c.ID, meshDirect)
	if err != nil {
		return err
	}
	if !allowed {
		return refuse("expéditeur sans droit au direct")
	}
	nodes, err := queryMeshTrusted(tx, "")
	if err != nil {
		return err
	}
	if len(nodes) == 0 {
		return refuse("aucun nœud de confiance")
	}
	chunks, truncated := meshChunks(c.label(), body, cfg.MaxParts)
	for _, n := range nodes {
		q := meshQueued{Origin: "sms", InboxID: inboxID, Channel: meshDirect, Dest: n.Num}
		batch, err := enqueueMeshMsg(tx, q, chunks, now, cfg.TTL)
		if err != nil {
			return err
		}
		node := meshNodeID(n.Num)
		rec(event{Event: "mesh_enqueued", ID: inboxID, Ref: batch, Channel: meshDirect, Node: node, Count: len(chunks)})
		if truncated > 0 {
			rec(event{Event: "mesh_truncated", ID: inboxID, Ref: batch, Channel: meshDirect, Node: node, Count: truncated,
				Cause: fmt.Sprintf("%d car. coupés (mesh.max_parts = %d)", truncated, cfg.MaxParts)})
		}
	}
	return nil
}
