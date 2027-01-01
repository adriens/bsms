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
// mesh_refused with a cause that never holds a name, number or text.
func meshRoute(tx *sql.Tx, rec func(event), inboxID int64, number any, at, now time.Time, text string) error {
	channel, body, ok := parseMeshPrefix(text)
	if !ok {
		return nil
	}
	refuse := func(cause string) error {
		rec(event{Event: "mesh_refused", ID: inboxID, Channel: channel, Cause: cause})
		return nil
	}
	cfg, err := loadMeshConfig(tx)
	if err != nil {
		return err
	}
	switch {
	case !cfg.active(now) || !cfg.active(at) || at.Before(cfg.Since):
		return refuse("transfert inactif")
	case channel == "":
		return refuse("canal manquant")
	case body == "":
		return refuse("texte vide")
	}
	if number == nil {
		return refuse("expéditeur inconnu")
	}
	c, err := scanContact(tx.QueryRow(`SELECT `+contactColumns+` FROM contact WHERE number = ?`, number))
	if errors.Is(err, sql.ErrNoRows) {
		return refuse("expéditeur inconnu")
	}
	if err != nil {
		return err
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
