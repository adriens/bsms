package main

import (
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMeshMigration(t *testing.T) {
	e := newTestEnv(t)
	all := migrations
	migrations = all[:meshSchema-1]
	st, err := e.openStore()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`INSERT INTO contact (alias, key, number, created_at, updated_at)
		VALUES ('paul', 'paul', '+687000002', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	st.Close()
	migrations = all

	st = e.open()
	if st.schema != len(migrations) {
		t.Fatalf("schéma %d", st.schema)
	}
	if _, _, err := st.setMeshRight("paul", "famille", true); err != nil {
		t.Fatal(err)
	}
	evs, err := st.events(eventFilter{Names: []string{"mesh_rights_changed"}})
	if err != nil || len(evs) != 1 || evs[0].Channel != "famille" || evs[0].State != "allow" {
		t.Fatalf("%v %+v", err, evs)
	}
}

func TestMeshStoreConstraints(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	seedBook(t, st)
	exec := func(q string, args ...any) error {
		_, err := st.db.Exec(q, args...)
		return err
	}
	now := ts(e.clock.now())
	for name, q := range map[string]string{
		"état inconnu": `INSERT INTO mesh_message (batch, part, parts, origin, channel, text, state, created_at, deadline)
			VALUES (1, 1, 1, 'send', 'pub', 'x', 'lost', ?1, ?1)`,
		"origine inconnue": `INSERT INTO mesh_message (batch, part, parts, origin, channel, text, state, created_at, deadline)
			VALUES (1, 1, 1, 'api', 'pub', 'x', 'pending', ?1, ?1)`,
		"neuf morceaux": `INSERT INTO mesh_message (batch, part, parts, origin, channel, text, state, created_at, deadline)
			VALUES (1, 1, 9, 'send', 'pub', 'x', 'pending', ?1, ?1)`,
		"droit sans cible": `INSERT INTO mesh_right (channel, created_at) VALUES ('famille', ?1)`,
		"droit à deux cibles": `INSERT INTO mesh_right (contact_id, group_id, channel, created_at)
			VALUES ((SELECT id FROM contact WHERE key = 'jean'), (SELECT id FROM contact_group WHERE key = 'famille'), 'famille', ?1)`,
		"rôle inconnu": `INSERT INTO mesh_channel (idx, name, key, role, seen_at) VALUES (1, 'x', 'x', 'admin', ?1)`,
	} {
		if exec(q, now) == nil {
			t.Errorf("%s accepté", name)
		}
	}
	if _, changed, err := st.setMeshRight("jean", "Famille", true); err != nil || !changed {
		t.Fatal(err)
	}
	if _, changed, err := st.setMeshRight("jean", "famille", true); err != nil || changed {
		t.Fatalf("doublon : %v %v", changed, err)
	}
	if exec(`INSERT INTO mesh_right (contact_id, channel, created_at)
		VALUES ((SELECT id FROM contact WHERE key = 'jean'), 'famille', ?)`, now) == nil {
		t.Fatal("doublon accepté par la base")
	}
	if _, _, err := st.setMeshRight("@famille", "famille", true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.setMeshRight("+687000002", "famille", true); err == nil {
		t.Fatal("droit sur un numéro")
	}
	var nf notFoundError
	if _, _, err := st.setMeshRight("inconnu", "famille", true); !errors.As(err, &nf) {
		t.Fatalf("cible inconnue : %v", err)
	}

	// Rights: own and inherited.
	rights, err := st.meshRights()
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, r := range rights {
		lines = append(lines, r.Target+" "+r.Channel+" "+r.Via)
	}
	got := strings.Join(lines, "|")
	if got != "@famille famille |jean famille |jeanne famille famille|marie famille famille" {
		t.Fatalf("droits : %q", got)
	}
	var jeanne int64
	st.db.QueryRow(`SELECT id FROM contact WHERE key = 'jeanne'`).Scan(&jeanne)
	if ok, err := meshAllowed(st.db, jeanne, "famille"); err != nil || !ok {
		t.Fatalf("droit hérité : %v %v", ok, err)
	}
	if ok, _ := meshAllowed(st.db, jeanne, "pub"); ok {
		t.Fatal("droit sur pub")
	}

	// Cascade: removing the contact and the group removes their rights.
	if _, err := st.removeContact("jean"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.removeGroup("famille"); err != nil {
		t.Fatal(err)
	}
	if n, _ := st.meshRightsCount(); n != 0 {
		t.Fatalf("%d droits après suppression", n)
	}
}

func TestMeshStoreQueue(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	id, _, err := st.insertReceived("", "h1", "+687000002", e.clock.now(), "mesh:famille coucou")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := st.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	batch, err := enqueueMesh(tx, "sms", id, "famille", []string{"1/2 a", "2/2 b"}, e.clock.now(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	list, err := st.meshBatch(batch)
	if err != nil || len(list) != 2 {
		t.Fatalf("%v %d", err, len(list))
	}
	if list[0].ID != batch || list[1].Batch != batch || list[1].Part != 2 || list[0].Parts != 2 ||
		list[0].State != "pending" || list[0].InboxID == nil || *list[0].InboxID != id ||
		!list[0].Deadline.Equal(e.clock.now().Add(time.Hour)) {
		t.Fatalf("%+v", list)
	}
	if c, err := st.meshCounts(); err != nil || c.Pending != 2 {
		t.Fatalf("%v %+v", err, c)
	}
	// Purging the inbox keeps the chunks, without their origin.
	if _, err := st.db.Exec(`DELETE FROM inbox`); err != nil {
		t.Fatal(err)
	}
	list, _ = st.meshBatch(batch)
	if len(list) != 2 || list[0].InboxID != nil {
		t.Fatalf("%+v", list)
	}
}

func TestMeshChannelsFromNode(t *testing.T) {
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	got := channelsFromNode([]meshChannelInfo{
		{Index: 0, Role: meshRolePrimary},
		{Index: 1, Name: "Famille", Role: meshRoleSecondary},
		{Index: 2, Name: "vide", Role: meshRoleDisabled},
		{Index: 3, Name: "PUB", Role: meshRoleSecondary},
		{Index: 4, Name: "famille", Role: meshRoleSecondary},
	}, 0, now)
	if len(got) != 2 || got[0].Key != "pub" || got[0].Name != "LongFast" || got[0].display() != "pub (LongFast)" ||
		got[1].Key != "famille" || got[1].Index != 1 || got[1].Role != "secondary" {
		t.Fatalf("%+v", got)
	}
}

func TestMeshSettingsParse(t *testing.T) {
	for in, want := range map[string]string{
		"/dev/ttyACM0":        "/dev/ttyACM0",
		"192.0.2.10":          "192.0.2.10:4403",
		"meshtastic.local:99": "meshtastic.local:99",
		"[2001:db8::1]:4403":  "[2001:db8::1]:4403",
		"2001:db8::1":         "[2001:db8::1]:4403",
	} {
		a, err := parseMeshNode(in)
		if err != nil || a.String() != want {
			t.Errorf("%s : %v %q", in, err, a)
		}
	}
	for _, bad := range []string{"", "hôte:abc", "h:0", "a b", ":4403"} {
		if _, err := parseMeshNode(bad); err == nil {
			t.Errorf("%q accepté", bad)
		}
	}
}

// The finished mesh chunks go with the retention of the history; the
// pending ones stay.
func TestMeshCleanup(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	old := queueMesh(t, st, "pub", "ancien")
	queueMesh(t, st, "pub", "en attente")
	recent := queueMesh(t, st, "pub", "récent")
	st.db.Exec(`UPDATE mesh_message SET state = 'sent', sent_at = ? WHERE id = ?`, ts(st.now()), old)
	st.db.Exec(`UPDATE mesh_message SET state = 'expired' WHERE id = ?`, recent)
	e.clock.add(st.retention + time.Hour)
	st.db.Exec(`UPDATE mesh_message SET created_at = ? WHERE id = ?`, ts(e.clock.now()), recent)
	if err := st.cleanup(); err != nil {
		t.Fatal(err)
	}
	if s := meshStates(t, st); s["sent"] != 0 || s["pending"] != 1 || s["expired"] != 1 {
		t.Fatalf("%v", s)
	}
}

// 027: migration 10 keeps the 025 chunks, without a node.
func TestMeshReplyMigration(t *testing.T) {
	e := newTestEnv(t)
	all := migrations
	t.Cleanup(func() { migrations = all })
	migrations = all[:meshReplySchema-1]
	st, err := e.openStore()
	if err != nil {
		t.Fatal(err)
	}
	if st.schema != meshSchema {
		t.Fatalf("schéma %d", st.schema)
	}
	now := e.clock.now()
	// A 025 right on a node channel named "direct" must not become the
	// right of the direct messages: migration 10 drops it.
	seedBook(t, st)
	for _, r := range [][2]string{{"jeanne", "direct"}, {"@famille", "direct"}, {"@famille", "famille"}} {
		if _, _, err := st.setMeshRight(r[0], r[1], true); err != nil {
			t.Fatal(err)
		}
	}
	for part, channel := range []string{"pub", "pub", "direct"} {
		if _, err := st.db.Exec(`INSERT INTO mesh_message (batch, part, parts, origin, channel, text, state,
			created_at, deadline) VALUES (1, ?, 3, 'send', ?, 'x', 'pending', ?, ?)`,
			part+1, channel, ts(now), ts(now.Add(time.Hour))); err != nil {
			t.Fatal(err)
		}
	}
	st.Close()
	migrations = all

	st = e.open()
	if st.schema != meshReplySchema {
		t.Fatalf("schéma %d", st.schema)
	}
	list, err := queryMeshMessages(st.db, `ORDER BY id`)
	if err != nil || len(list) != 3 || list[0].Channel != "pub" || list[0].State != "pending" ||
		list[0].Dest != nil || list[0].ReplyTo != nil || list[0].Emoji || list[1].Part != 2 ||
		list[2].Channel != "#direct" || list[2].Dest != nil {
		t.Fatalf("%v %+v", err, list)
	}
	if rights, err := st.meshRights(); err != nil || len(rights) != 3 ||
		slices.ContainsFunc(rights, func(r meshRight) bool { return r.Channel != "famille" }) {
		t.Fatalf("droits : %v %+v", err, rights)
	}
	var idx int
	if err := st.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'index'
		AND name IN ('mesh_message_state', 'mesh_message_sent', 'mesh_message_reply', 'mesh_message_ack', 'sms_mesh')`).
		Scan(&idx); err != nil || idx != 5 {
		t.Fatalf("index : %d %v", idx, err)
	}
	// The new chunk of a direct message.
	if _, err := st.change(func(tx *sql.Tx, _ func(event)) error {
		_, err := enqueueMeshMsg(tx, meshQueued{Origin: "sms", Channel: meshDirect, Dest: 0x0b}, []string{"x"}, now,
			time.Hour)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if list, _ := queryMeshMessages(st.db, `WHERE channel = 'direct'`); len(list) != 1 || list[0].Dest == nil ||
		*list[0].Dest != 0x0b {
		t.Fatalf("%+v", list)
	}
}

func TestMeshReplyConstraints(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	exec := func(q string, args ...any) error {
		_, err := st.db.Exec(q, args...)
		return err
	}
	now := ts(e.clock.now())
	key := strings.Repeat("k", 32)
	for name, q := range map[string]string{
		"direct sans dest": `INSERT INTO mesh_message (batch, part, parts, origin, channel, text, state, created_at, deadline)
			VALUES (1, 1, 1, 'sms', 'direct', 'x', 'pending', ?1, ?1)`,
		"dest sur un canal": `INSERT INTO mesh_message (batch, part, parts, origin, channel, dest, text, state, created_at, deadline)
			VALUES (1, 1, 1, 'sms', 'pub', 11, 'x', 'pending', ?1, ?1)`,
		"accusé sans reply_to": `INSERT INTO mesh_message (batch, part, parts, origin, channel, dest, text, state, created_at, deadline)
			VALUES (1, 1, 1, 'ack', 'direct', 11, 'x', 'pending', ?1, ?1)`,
		"emoji hors 0/1": `INSERT INTO mesh_message (batch, part, parts, origin, channel, dest, reply_to, emoji, text, state, created_at, deadline)
			VALUES (1, 1, 1, 'ack', 'direct', 11, 5, 2, 'x', 'pending', ?1, ?1)`,
		"clé de 31 octets":   `INSERT INTO mesh_trust (num, name, public_key, created_at) VALUES (11, 'x', randomblob(31), ?1)`,
		"confiance sans clé": `INSERT INTO mesh_trust (num, name, public_key, created_at) VALUES (11, 'x', NULL, ?1)`,
		"nœud à clé de 31 octets": `INSERT INTO mesh_node (num, long_name, short_name, public_key, seen_at)
			VALUES (11, 'x', 'x', randomblob(31), ?1)`,
		"résultat inconnu": `INSERT INTO mesh_rx (node, packet_id, pki, received_at, result) VALUES (11, 1, 1, ?1, 'lost')`,
		"accusé inconnu":   `INSERT INTO mesh_rx (node, packet_id, pki, received_at, result, ack) VALUES (11, 1, 1, ?1, 'queued', 'sent')`,
	} {
		if exec(q, now) == nil {
			t.Errorf("%s accepté", name)
		}
	}
	for name, q := range map[string]string{
		"accusé": `INSERT INTO mesh_message (batch, part, parts, origin, channel, dest, reply_to, emoji, text, state, created_at, deadline)
			VALUES (1, 1, 1, 'ack', 'direct', 11, 5, 1, '⏳', 'pending', ?1, ?1)`,
		"nœud sans clé": `INSERT INTO mesh_node (num, long_name, short_name, public_key, seen_at) VALUES (11, '', '', NULL, ?1)`,
		"confiance":     `INSERT INTO mesh_trust (num, name, public_key, created_at) VALUES (11, 'Poche', ?2, ?1)`,
	} {
		if err := exec(q, now, []byte(key)); err != nil {
			t.Errorf("%s refusé : %v", name, err)
		}
	}

	sms, err := st.enqueue("+687000001", "x", "gsm7", 1, low, e.clock.now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var rx int64
	if err := st.db.QueryRow(`INSERT INTO mesh_rx (node, packet_id, pki, received_at, result, sms_id)
		VALUES (11, 1, 1, ?, 'queued', ?) RETURNING id`, now, sms.ID).Scan(&rx); err != nil {
		t.Fatal(err)
	}
	if exec(`INSERT INTO mesh_rx (node, packet_id, pki, received_at, result) VALUES (11, 1, 1, ?, 'refused')`, now) == nil {
		t.Error("doublon (node, packet_id) accepté")
	}
	if err := exec(`UPDATE sms SET mesh_rx_id = ? WHERE id = ?`, rx, sms.ID); err != nil {
		t.Fatal(err)
	}
	if err := exec(`DELETE FROM sms WHERE id = ?`, sms.ID); err != nil {
		t.Fatal(err)
	}
	var smsID sql.NullInt64
	if err := st.db.QueryRow(`SELECT sms_id FROM mesh_rx WHERE id = ?`, rx).Scan(&smsID); err != nil || smsID.Valid {
		t.Fatalf("sms_id : %v %v", smsID, err)
	}
	if err := exec(`INSERT INTO event (at, source, name, level, queue, node) VALUES (?, 'cli', 'mesh_trusted', 'info', 'default', '!0000000b')`,
		now); err != nil {
		t.Fatal(err)
	}
}
