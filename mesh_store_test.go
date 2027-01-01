package main

import (
	"errors"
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
	if st.schema != meshSchema {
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
