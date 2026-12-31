package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()
}

func TestOpenStore(t *testing.T) {
	e := newTestEnv(t)
	e.db = filepath.Join(t.TempDir(), "sub", "bsms.db")
	st := e.open()
	if _, err := st.enqueue("+687000001", "a", "gsm7", 1, low, e.clock.now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if m := mode(t, filepath.Dir(e.db)); m != 0o700 {
		t.Errorf("dossier %o", m)
	}
	for _, p := range []string{e.db, e.db + "-wal", e.db + "-shm"} {
		if m := mode(t, p); m != 0o600 {
			t.Errorf("%s : %o", filepath.Base(p), m)
		}
	}
	st2 := e.open() // second migration: no-op
	var version, queues int
	st2.db.QueryRow(`SELECT version FROM schema_version`).Scan(&version)
	st2.db.QueryRow(`SELECT count(*) FROM queue WHERE name = 'default'`).Scan(&queues)
	if version != len(migrations) || queues != 1 {
		t.Errorf("version %d, files default %d", version, queues)
	}
	if _, err := openStore(filepath.Join(e.db, "x.db"), e.clock.now, time.Hour); err == nil {
		t.Error("base sous un fichier : pas d'erreur")
	}
}

func enqueue(t *testing.T, st *store, number string, p priority) queuedSMS {
	t.Helper()
	m, err := st.enqueue(number, "texte", "gsm7", 1, p, st.now().Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestStoreLifecycle(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	a := enqueue(t, st, "+687000001", low)
	b := enqueue(t, st, "+687000002", low)
	if a.State != statePending || a.Queue != "default" || !a.Deadline.Equal(e.clock.now().Add(24*time.Hour)) {
		t.Fatalf("%+v", a)
	}
	m, ok, err := st.claimNext("AA:BB:CC:DD:EE:FF")
	if err != nil || !ok || m.ID != a.ID || m.State != stateSending || m.Attempts != 1 {
		t.Fatalf("claimNext : %+v %v %v", m, ok, err)
	}
	m, err = st.finish(m.ID, stateSent, "")
	if err != nil || m.FinishedAt == nil || *m.Device != "AA:BB:CC:DD:EE:FF" {
		t.Fatalf("finish : %+v %v", m, err)
	}
	if _, _, err := st.claimNext("AA:BB:CC:DD:EE:FF"); err != nil {
		t.Fatal(err)
	}
	orphans, err := st.recoverOrphans()
	if err != nil || len(orphans) != 1 || orphans[0].ID != b.ID || orphans[0].State != stateUnknown ||
		*orphans[0].LastError != "interrompu pendant le transfert" {
		t.Fatalf("recoverOrphans : %+v %v", orphans, err)
	}
}

// SC-001: an enqueued SMS survives a process that dies without closing the
// database.
func TestStoreDurability(t *testing.T) {
	e := newTestEnv(t)
	st, err := e.openStore()
	if err != nil {
		t.Fatal(err)
	}
	for range 100 {
		enqueue(t, st, "+687000001", low)
	}
	// Abandon st without Close nor WAL checkpoint.
	st2 := e.open()
	list, err := st2.listPending()
	if err != nil || len(list) != 100 {
		t.Fatalf("%d SMS, %v", len(list), err)
	}
}

func TestStoreReplayAndPurge(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	a := enqueue(t, st, "+687000001", high)
	if _, err := st.replay(a.ID, nil, e.clock.now().Add(time.Hour)); err == nil {
		t.Error("rejeu d'un SMS en attente")
	}
	st.claimNext("AA:BB:CC:DD:EE:FF")
	st.finish(a.ID, stateUnknown, "interrompu pendant le transfert")
	e.clock.add(time.Minute)
	r, err := st.replay(a.ID, nil, e.clock.now().Add(time.Hour))
	if err != nil || r.State != statePending || r.Priority != high || *r.ReplayOf != a.ID ||
		r.Number != a.Number || !r.Deadline.Equal(e.clock.now().Add(time.Hour)) {
		t.Fatalf("rejeu : %+v %v", r, err)
	}
	if a, _ = st.get(a.ID); *a.ReplayedAs != r.ID || a.State != stateUnknown {
		t.Errorf("origine : %+v", a)
	}
	u := urgent
	if r2, err := st.replay(a.ID, &u, e.clock.now().Add(time.Hour)); err != nil || r2.Priority != urgent {
		t.Errorf("second rejeu : %+v %v", r2, err)
	}

	// The original is purged, its replays stay pending with a NULL link.
	e.clock.add(31 * 24 * time.Hour)
	st2 := e.open()
	if _, err := st2.get(a.ID); err == nil {
		t.Error("SMS final non purgé")
	}
	if r, err = st2.get(r.ID); err != nil || r.ReplayOf != nil {
		t.Errorf("rejeu après purge : %+v %v", r, err)
	}
	var n sql.NullInt64
	st2.db.QueryRow(`SELECT count(*) FROM sms`).Scan(&n)
	if n.Int64 != 2 {
		t.Errorf("%d SMS restants", n.Int64)
	}
}

func TestMigrationFromV020(t *testing.T) {
	e := newTestEnv(t)
	all := migrations
	migrations = all[:1]
	st := e.open()
	for _, state := range []string{"pending", "sent"} {
		if _, err := st.db.Exec(`INSERT INTO sms (queue, number, text, encoding, segments, priority, state,
			enqueued_at, deadline) VALUES ('default', '+687000001', 'a', 'gsm7', 1, 1, ?, ?, ?)`,
			state, ts(e.clock.now()), ts(e.clock.now().Add(time.Hour))); err != nil {
			t.Fatal(err)
		}
	}
	st.Close()
	migrations = all
	st = e.open()
	st = e.open() // idempotent
	var version int
	st.db.QueryRow(`SELECT version FROM schema_version`).Scan(&version)
	if version != len(migrations) {
		t.Errorf("version %d", version)
	}
	for id := int64(1); id <= 2; id++ {
		m, err := st.get(id)
		if err != nil || m.Number != "+687000001" || m.Alias != nil || m.Group != nil {
			t.Errorf("SMS %d : %+v %v", id, m, err)
		}
	}
}

func TestAddressBookSchema(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	now := ts(e.clock.now())
	exec := func(q string, args ...any) error { _, err := st.db.Exec(q, args...); return err }
	addContact := func(alias string) error {
		return exec(`INSERT INTO contact (alias, key, number, created_at, updated_at) VALUES (?, ?, '+687000001', ?, ?)`,
			alias, aliasKey(alias), now, now)
	}
	addGroup := func(name string) error {
		return exec(`INSERT INTO contact_group (name, key, created_at, updated_at) VALUES (?, ?, ?, ?)`,
			name, aliasKey(name), now, now)
	}
	if err := addContact("michele"); err != nil {
		t.Fatal(err)
	}
	if addContact("Michele") == nil {
		t.Error("UNIQUE(key) non appliqué")
	}
	if addGroup("Michele") == nil {
		t.Error("groupe avec la clé d'un contact accepté")
	}
	if err := addGroup("famille"); err != nil {
		t.Fatal(err)
	}
	if addContact("Famille") == nil {
		t.Error("contact avec la clé d'un groupe accepté")
	}
	if exec(`UPDATE contact SET key = 'famille' WHERE key = 'michele'`) == nil {
		t.Error("UPDATE contact vers la clé d'un groupe accepté")
	}
	if exec(`UPDATE contact_group SET key = 'michele' WHERE key = 'famille'`) == nil {
		t.Error("UPDATE groupe vers la clé d'un contact accepté")
	}
	if err := exec(`INSERT INTO group_member VALUES (1, 1)`); err != nil {
		t.Fatal(err)
	}
	if err := exec(`DELETE FROM contact WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	var n int
	st.db.QueryRow(`SELECT count(*) FROM group_member`).Scan(&n)
	if n != 0 {
		t.Errorf("%d appartenance(s) restante(s)", n)
	}
}
