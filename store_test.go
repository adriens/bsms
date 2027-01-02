package main

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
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

func TestSecureDelete(t *testing.T) {
	st := newTestEnv(t).open()
	var on int
	if err := st.db.QueryRow(`PRAGMA secure_delete`).Scan(&on); err != nil || on != 1 {
		t.Errorf("secure_delete = %d, %v", on, err)
	}
}

func pendingIDs(t *testing.T, st *store) []int64 {
	t.Helper()
	list, err := st.listPending()
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, m := range list {
		ids = append(ids, m.ID)
	}
	return ids
}

// FR-004, FR-012, edge case: the purge removes the announced pending SMS
// only, never the one being sent nor one enqueued after the announce.
func TestPurgeQueue(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	a := enqueue(t, st, "+687000001", urgent) // claimed below
	enqueue(t, st, "+687000002", low)
	enqueue(t, st, "+687000003", low)
	d := enqueue(t, st, "+687000004", high)
	st.cancel(d.ID)
	if _, _, err := st.claimNext("AA:BB:CC:DD:EE:FF"); err != nil {
		t.Fatal(err)
	}
	tg, err := st.purgeTargets(false)
	if err != nil || tg.MaxID != 4 || tg.Pending[low] != 2 || tg.Pending[urgent] != 0 || len(tg.Finished) != 0 ||
		!slices.Equal(tg.Sending, []int64{a.ID}) || tg.count() != 2 {
		t.Fatalf("cible %+v %v", tg, err)
	}
	late := enqueue(t, st, "+687000005", low)
	res, err := st.purgeQueue(tg, false)
	if err != nil || !slices.Equal(res.IDs, []int64{2, 3}) || res.Removed[statePending] != 2 || res.Remaining != 1 ||
		!slices.Equal(res.Sending, []int64{a.ID}) {
		t.Fatalf("vidage %+v %v", res, err)
	}
	if ids := pendingIDs(t, st); !slices.Equal(ids, []int64{a.ID, late.ID}) {
		t.Errorf("restent %v", ids)
	}
	if _, err := st.get(d.ID); err != nil {
		t.Error("SMS annulé effacé sans --all")
	}
	// The SMS being sent finishes normally; a removed one is never claimed.
	if m, err := st.finish(a.ID, stateSent, ""); err != nil || m.State != stateSent {
		t.Errorf("finish %+v %v", m, err)
	}
	if m, ok, _ := st.claimNext("AA:BB:CC:DD:EE:FF"); !ok || m.ID != late.ID {
		t.Errorf("claim %+v %v", m, ok)
	}
	if _, err := st.finish(2, stateSent, ""); err == nil {
		t.Error("SMS retiré recréé par finish")
	}
}

// FR-012: a claim and a purge racing for the same SMS: exactly one wins.
func TestPurgeAgainstClaim(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	enqueue(t, st, "+687000001", low)
	tg, _ := st.purgeTargets(false)
	st.claimNext("AA:BB:CC:DD:EE:FF") // the pass wins
	if res, err := st.purgeQueue(tg, false); err != nil || len(res.IDs) != 0 {
		t.Errorf("SMS réservé retiré : %+v %v", res, err)
	}
	enqueue(t, st, "+687000002", low)
	tg, _ = st.purgeTargets(false)
	st.purgeQueue(tg, false) // the purge wins
	if m, ok, err := st.claimNext("AA:BB:CC:DD:EE:FF"); ok || err != nil {
		t.Errorf("SMS retiré réservé : %+v %v", m, err)
	}
}

// US3, SC-005: --all erases history and DLQ, never contacts, groups,
// settings, the SMS being sent nor other queues.
func TestPurgeAll(t *testing.T) {
	e := newTestEnv(t)
	addressBook(e)
	st := e.open()
	for range 3 {
		enqueue(t, st, "+687000001", low)
	}
	st.claimNext("AA:BB:CC:DD:EE:FF")
	st.finish(1, stateSent, "")
	st.claimNext("AA:BB:CC:DD:EE:FF")
	st.finish(2, stateRejected, "refusé")
	st.claimNext("AA:BB:CC:DD:EE:FF") // #3 sending
	enqueue(t, st, "+687000001", high)
	st.db.Exec(`INSERT INTO queue (name, created_at) VALUES ('other', '2026-01-01T00:00:00Z')`)
	st.db.Exec(`INSERT INTO sms (queue, number, text, encoding, segments, state, enqueued_at, deadline)
		VALUES ('other', '+687000009', 'x', 'gsm7', 1, 'pending', '2026-01-01', '2027-01-01')`)
	count := func(table string) (n int) {
		st.db.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n)
		return
	}
	before := []int{count("contact"), count("contact_group"), count("group_member"), count("setting")}

	tg, err := st.purgeTargets(true)
	if err != nil || tg.Pending[high] != 1 || tg.Finished[stateSent] != 1 || tg.Finished[stateRejected] != 1 || tg.count() != 3 {
		t.Fatalf("cible %+v %v", tg, err)
	}
	res, err := st.purgeQueue(tg, true)
	if err != nil || !slices.Equal(res.IDs, []int64{1, 2, 4}) || res.Removed[stateSent] != 1 || res.Removed[statePending] != 1 {
		t.Fatalf("vidage %+v %v", res, err)
	}
	after := []int{count("contact"), count("contact_group"), count("group_member"), count("setting")}
	if !slices.Equal(before, after) || before[0] == 0 {
		t.Errorf("carnet modifié : %v → %v", before, after)
	}
	if n := count("sms"); n != 2 { // #3 sending, other queue
		t.Errorf("%d SMS restants", n)
	}
}

// FR-005, FR-007, FR-010: delete by id, whatever the final state; sending,
// unknown and other queues fail; replays survive their original.
func TestDeleteSMS(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	a := enqueue(t, st, "+687000001", low)
	st.claimNext("AA:BB:CC:DD:EE:FF")
	st.finish(a.ID, stateRejected, "refusé")
	r, _ := st.replay(a.ID, nil, e.clock.now().Add(time.Hour))
	b := enqueue(t, st, "+687000002", low)
	st.claimNext("AA:BB:CC:DD:EE:FF") // r: same priority and time as b, lower id
	sending, _ := st.get(r.ID)
	if sending.State != stateSending {
		t.Fatalf("%+v", sending)
	}
	rep, err := st.deleteSMS([]int64{a.ID, b.ID, r.ID, 99})
	want := []deletedSMS{{a.ID, stateRejected}, {b.ID, statePending}}
	if err != nil || !slices.Equal(rep.Deleted, want) || len(rep.Failed) != 2 ||
		rep.Failed[0].Error != "#2 en cours d'envoi : attends la fin de l'envoi" || rep.Failed[1].Error != "#99 introuvable" {
		t.Fatalf("%+v %v", rep, err)
	}
	if r, err = st.get(r.ID); err != nil || r.ReplayOf != nil {
		t.Errorf("rejeu %+v %v", r, err)
	}
	if _, err := st.cancel(99); err == nil || err.Error() != rep.Failed[1].Error {
		t.Errorf("message différent de cancel : %v", err)
	}
}

// Migration 3 keeps the SMS of v0.6.0, unlinked from any API message.
func TestMigrationFromV060(t *testing.T) {
	e := newTestEnv(t)
	all := migrations
	t.Cleanup(func() { migrations = all })
	migrations = all[:2]
	st := e.open()
	if _, err := st.db.Exec(`INSERT INTO sms (queue, number, text, encoding, segments, state, enqueued_at, deadline)
		VALUES ('default', '+687000001', 'a', 'gsm7', 1, 'pending', ?, ?)`,
		ts(e.clock.now()), ts(e.clock.now().Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	st.Close()
	migrations = all
	st = e.open()
	var linked int
	if err := st.db.QueryRow(`SELECT count(*) FROM sms WHERE message_id IS NOT NULL`).Scan(&linked); err != nil || linked != 0 {
		t.Fatalf("%d %v", linked, err)
	}
	if m, err := st.get(1); err != nil || m.State != statePending {
		t.Errorf("%+v %v", m, err)
	}
	if list, err := st.listMessages(); err != nil || len(list) != 0 {
		t.Errorf("%v %v", list, err)
	}
}

// API messages: one transaction, unique id, cancel, removed with their SMS.
func TestAPIMessageStore(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	rows := []queuedRecipient{{recipient{Number: "+687000001"}, ""}, {recipient{Alias: "michele", Number: "+687000002"}, "famille"}}
	msg, err := st.enqueueMessage("demo", rows, "x", "gsm7", 1, high, e.clock.now().Add(time.Hour))
	if err != nil || msg.ID != "demo" || len(msg.SMS) != 2 || *msg.SMS[1].Group != "famille" || msg.SMS[0].Group != nil {
		t.Fatalf("%+v %v", msg, err)
	}
	if _, err := st.enqueueMessage("demo", rows, "x", "gsm7", 1, high, e.clock.now().Add(time.Hour)); !errors.Is(err, errMessageExists) {
		t.Fatalf("doublon : %v", err)
	}
	if n, _, _ := st.countActive(); n != 2 {
		t.Errorf("doublon mis en file : %d", n)
	}
	if _, err := st.getMessage("autre"); !errors.Is(err, errMessageNotFound) {
		t.Errorf("%v", err)
	}
	e.clock.add(time.Second)
	if _, err := st.enqueueMessage("second", rows[:1], "y", "gsm7", 1, low, e.clock.now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if list, _ := st.listMessages(); len(list) != 2 || list[0].ID != "second" || len(list[1].SMS) != 2 {
		t.Errorf("%+v", list)
	}
	msg, err = st.cancelMessage("demo")
	if err != nil || msg.SMS[0].State != stateCancelled || msg.SMS[1].State != stateCancelled {
		t.Errorf("%+v %v", msg, err)
	}
	if _, err := st.deleteSMS([]int64{1, 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.getMessage("demo"); !errors.Is(err, errMessageNotFound) {
		t.Errorf("message orphelin : %v", err)
	}
	if _, err := st.enqueueMessage("demo", rows[:1], "z", "gsm7", 1, low, e.clock.now().Add(time.Hour)); err != nil {
		t.Errorf("identifiant libéré : %v", err)
	}
}

func TestQueueView(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	rows := []queuedRecipient{{recipient{Alias: "Maman", Number: "+687000001"}, "Famille"},
		{recipient{Alias: "papa", Number: "+687000002"}, "Famille"}}
	if _, err := st.enqueueMessage("api", rows, "x", "gsm7", 1, low, e.clock.now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	e.clock.add(time.Second)
	cli := enqueue(t, st, "+687000003", urgent)
	e.clock.add(time.Second)
	sending, _, _ := st.claimNext("AA:BB:CC:DD:EE:FF") // the urgent one
	e.clock.add(time.Second)
	for i := range 3 {
		m := enqueue(t, st, "+68700001"+string(rune('0'+i)), low)
		e.clock.add(time.Second)
		if _, err := st.db.Exec(`UPDATE sms SET state = ?, finished_at = ? WHERE id = ?`,
			[]string{stateSent, stateRejected, stateUnknown}[i], ts(e.clock.now()), m.ID); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(list []queuedSMS) (out []int64) {
		for _, m := range list {
			out = append(out, m.ID)
		}
		return out
	}

	list, total, err := st.queueView(viewQueue, "", 0)
	if err != nil || total != 3 || list[0].ID != sending.ID || list[0].ID != cli.ID {
		t.Fatalf("file : %v %d %v", ids(list), total, err)
	}
	if list, total, _ = st.queueView(viewQueue, "fAMI", 0); total != 2 || len(list) != 2 {
		t.Errorf("filtre groupe : %v %d", ids(list), total)
	}
	if list, total, _ = st.queueView(viewQueue, "MAMAN", 0); total != 1 || *list[0].Alias != "Maman" {
		t.Errorf("filtre alias : %v %d", ids(list), total)
	}
	if _, total, _ = st.queueView(viewQueue, "%", 0); total != 0 {
		t.Errorf("joker non échappé : %d", total)
	}
	if list, total, _ = st.queueView(viewHistory, "", 2); total != 3 || len(list) != 2 || list[0].State != stateUnknown {
		t.Errorf("historique limité : %v %d", ids(list), total)
	}
	if list, total, _ = st.queueView(viewDLQ, "+6870000", 10); total != 2 || len(list) != 2 {
		t.Errorf("DLQ filtrée : %v %d", ids(list), total)
	}
	if _, _, err := st.queueView("bogus", "", 1); err == nil {
		t.Error("vue inconnue acceptée")
	}

	counts, err := st.stateCounts()
	if err != nil || counts[statePending] != 2 || counts[stateSending] != 1 || counts[stateSent] != 1 || counts[stateUnknown] != 1 {
		t.Errorf("compteurs : %v %v", counts, err)
	}
	if mid, err := st.messageIDOf(list[0].ID); err != nil || mid != nil {
		t.Errorf("SMS de la CLI : %v %v", mid, err)
	}
	api, _, _ := st.queueView(viewQueue, "papa", 0)
	if mid, err := st.messageIDOf(api[0].ID); err != nil || mid == nil || *mid != "api" {
		t.Errorf("SMS de l'API : %v %v", mid, err)
	}

	élodie := []recipient{{Alias: "Élodie", Number: "+687000020"}}
	if _, err := st.enqueueAll(élodie, "Équipe", "x", "gsm7", 1, low, e.clock.now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"élo", "ÉLODIE", "équipe", "Équ"} {
		if _, total, _ = st.queueView(viewQueue, f, 0); total != 1 {
			t.Errorf("filtre accentué %q : %d", f, total)
		}
	}
}

func TestDataVersion(t *testing.T) {
	e := newTestEnv(t)
	st, other := e.open(), e.open()
	v1, err := st.dataVersion()
	if err != nil {
		t.Fatal(err)
	}
	enqueue(t, st, "+687000001", low)
	if v, _ := st.dataVersion(); v != v1 {
		t.Error("data_version changé par une écriture de la même connexion")
	}
	if _, _, err := other.queueView(viewQueue, "", 0); err != nil {
		t.Fatal(err)
	}
	if v, _ := st.dataVersion(); v != v1 {
		t.Error("data_version changé par une lecture")
	}
	enqueue(t, other, "+687000002", low)
	if v, _ := st.dataVersion(); v == v1 {
		t.Error("data_version inchangé après le commit d'une autre connexion")
	}
}

func TestRetentionSetting(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	if err := st.setSetting("retention", "2d"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"0d", "-3d", "toujours"} {
		if err := st.setSetting("retention", bad); exitCode(err) != 2 {
			t.Errorf("%q accepté : %v", bad, err)
		}
	}
	sent := func() int64 {
		m := enqueue(t, st, "+687000001", low)
		st.claimNext("AA:BB:CC:DD:EE:FF")
		st.finish(m.ID, stateSent, "")
		return m.ID
	}
	// kept reopens the database, as a new command does: override is
	// BSMS_RETENTION, 0 when it is not set.
	kept := func(id int64, override time.Duration) bool {
		t.Helper()
		st, err := openStore(e.db, e.clock.now, override)
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		_, err = st.get(id)
		return err == nil
	}
	a := sent()
	e.clock.add(36 * time.Hour)
	if !kept(a, 0) {
		t.Error("purgé avant les 2 jours du réglage")
	}
	if kept(a, 24*time.Hour) {
		t.Error("BSMS_RETENTION=1d n'a pas pris le dessus")
	}
	b := sent()
	e.clock.add(49 * time.Hour)
	if kept(b, 0) {
		t.Error("conservé au-delà des 2 jours du réglage")
	}
	// BSMS_RETENTION=0 keeps everything despite the setting.
	c := sent()
	e.clock.add(72 * time.Hour)
	if !kept(c, keepForever) {
		t.Error("BSMS_RETENTION=0 : purgé")
	}
	// Without the setting, as with 0, nothing is ever erased.
	for _, set := range []func() error{
		func() error { return st.unsetSetting("retention") },
		func() error { return st.setSetting("retention", "0") },
	} {
		if err := set(); err != nil {
			t.Fatal(err)
		}
		d := sent()
		e.clock.add(10 * 365 * 24 * time.Hour)
		if !kept(d, 0) || !kept(c, 0) {
			t.Error("purgé sans limite de conservation")
		}
	}
}

// Migration 4: name becomes display_name, the new fields start empty, and
// the CHECK constraints and the unique client id hold even in direct SQL.
func TestMigrationContactFields(t *testing.T) {
	e := newTestEnv(t)
	all := migrations
	t.Cleanup(func() { migrations = all })
	migrations = all[:3]
	st := e.open()
	now := ts(e.clock.now())
	if _, err := st.db.Exec(`INSERT INTO contact (alias, key, name, number, note, created_at, updated_at)
		VALUES ('michele', 'michele', 'Michèle', '+687000001', 'voisine', ?, ?)`, now, now); err != nil {
		t.Fatal(err)
	}
	st.Close()
	migrations = all
	st = e.open()
	c, err := st.getContact("michele")
	if err != nil || deref(c.DisplayName) != "Michèle" || deref(c.Note) != "voisine" || c.SMSOptOut ||
		c.ClientID != nil || c.label() != "Michèle" {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := st.db.Exec(`UPDATE contact SET client_id = 'CRM-0001'`); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO contact (alias, key, number, client_id, created_at, updated_at) VALUES ('paul', 'paul', '+687000002', 'CRM-0001', '` + now + `', '` + now + `')`,
		`UPDATE contact SET email = 'pas-un-mail'`,
		`UPDATE contact SET birthday = '1990-02-30'`,
		`UPDATE contact SET birthday = '--02-30'`,
		`UPDATE contact SET language = 'FR'`,
		`UPDATE contact SET first_name = ' Michèle'`,
		`UPDATE contact SET sms_opt_out = 1`,
		`UPDATE contact SET sms_opt_out_at = '` + now + `'`,
		`INSERT INTO sms (queue, number, text, encoding, segments, state, enqueued_at, deadline, ignore_opt_out)
			VALUES ('default', '+687000001', 'a', 'gsm7', 1, 'pending', '` + now + `', '2099-01-01T00:00:00Z', 2)`,
	} {
		if _, err := st.db.Exec(q); err == nil {
			t.Errorf("accepté : %s", q)
		}
	}
	if _, err := st.db.Exec(`UPDATE contact SET birthday = '--02-29', sms_opt_out = 1, sms_opt_out_at = ?`, now); err != nil {
		t.Errorf("29 février sans année : %v", err)
	}
}
