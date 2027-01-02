package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func metricValue(t *testing.T, st *store, metric string) int {
	t.Helper()
	var n int
	if err := st.db.QueryRow(`SELECT coalesce(sum(value), 0) FROM metric_total WHERE metric = ?`, metric).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// An SMS typed on the phone is fetched once per recipient; one sent by bsms
// is recognised and not counted twice; an old one triggers nothing (US2).
func TestPhoneSentFetch(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	enableInbox(t, e, f, 0)
	st := e.open()
	e.clock.add(time.Minute)
	now := e.clock.now()
	bsmsID := finishedAt(t, st, stateSent, low, now.Add(-2*time.Minute))
	f.sentFromPhone("+687000001", now.Add(-time.Minute), "texte de test")
	f.sentFromPhone("+687000002;+687000003", now, "Salut\r\nà tous")
	f.sentFromPhone("+687000004", now, "") // no text: nothing to keep
	f.sentFromPhone("+687000005", now.Add(-72*time.Hour), "ancien")

	doc := decode(t, e.mustRun(f, nil, "inbox", "fetch", "--json"))
	if doc["sent"] != 2.0 || doc["matched"] != 1.0 || doc["new"] != 0.0 {
		t.Fatalf("relève %v", doc)
	}
	if out := e.mustRun(f, nil, "inbox", "fetch"); strings.TrimSpace(out) != "aucun nouveau SMS" {
		t.Fatalf("seconde relève %q", out)
	}
	if out := e.mustRun(f, nil, "inbox", "fetch", "--since", "7d"); !strings.Contains(out, "1 envoyé depuis le téléphone") {
		t.Fatalf("--since %q", out)
	}
	if n := countEvents(t, st, "phone_sent"); n != 2 {
		t.Errorf("phone_sent : %d", n)
	}
	if n := countEvents(t, st, "phone_sent_late"); n != 1 {
		t.Errorf("phone_sent_late : %d", n)
	}
	if n := metricValue(t, st, metricPhoneSent); n != 3 { // old ones count too, as for inbox_late
		t.Errorf("%s : %d", metricPhoneSent, n)
	}
	var sent, finished int
	if err := st.db.QueryRow(`SELECT count(*) FILTER (WHERE sent_by = 'phone'), count(*) FILTER (WHERE sent_by = 'bsms')
		FROM fact_message WHERE direction = 'out'`).Scan(&sent, &finished); err != nil || sent != 3 || finished != 1 {
		t.Errorf("fact_message : %d téléphone, %d bsms, %v", sent, finished, err)
	}
	var text string
	if err := st.db.QueryRow(`SELECT text FROM phone_sent WHERE number = '+687000003'`).Scan(&text); err != nil || text != "Salut\nà tous" {
		t.Errorf("texte %q, %v", text, err)
	}
	var matched int64
	if err := st.db.QueryRow(`SELECT sms_id FROM phone_seen WHERE sms_id IS NOT NULL`).Scan(&matched); err != nil || matched != bsmsID {
		t.Errorf("SMS bsms reconnu : %d, %v", matched, err)
	}

	var all struct {
		SMS []map[string]any `json:"sms"`
	}
	if err := json.Unmarshal([]byte(e.mustRun(f, nil, "queue", "history", "--origin", "all", "--json")), &all); err != nil {
		t.Fatal(err)
	}
	origins := map[string]int{}
	for _, m := range all.SMS {
		origins[m["origin"].(string)]++
		if _, ok := m["taken_at"]; !ok {
			t.Errorf("sans taken_at : %v", m)
		}
	}
	if origins[originPhone] != 3 || origins[originBsms] != 1 || all.SMS[0]["origin"] != originPhone {
		t.Errorf("--origin all : %v", all.SMS)
	}
	if out := e.mustRun(f, nil, "queue", "history", "--origin", "phone"); !strings.Contains(out, "ORIGINE") ||
		strings.Count(out, "téléphone") != 3 {
		t.Errorf("--origin phone %q", out)
	}
	if out := e.mustRun(f, nil, "queue", "history"); strings.Contains(out, "ORIGINE") || strings.Contains(out, "Salut") {
		t.Errorf("défaut %q", out)
	}
	if _, _, code := e.run(f, nil, "queue", "history", "--origin", "tel"); code != 2 {
		t.Errorf("--origin invalide : code %d", code)
	}
}

// The import stores the whole history silently, lists the STOP requests
// without applying them and resumes where it stopped (US1).
func TestImportPhone(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	now := e.clock.now()
	f.receive("+687000001", now.Add(-400*24*time.Hour), "très ancien")
	f.receive("+687000002", now.Add(-50*24*time.Hour), "STOP")
	f.receive("+687000003", now.Add(-time.Hour), "récent")
	f.sentFromPhone("+687000001", now.Add(-20*24*time.Hour), "réponse")
	f.sentFromPhone("+687000001", now.Add(-300*24*time.Hour), "hors retention") // retention 30d in tests

	if _, _, code := e.run(f, nil, "import", "phone", "--since", "hier"); code != 2 {
		t.Errorf("--since invalide : code %d", code)
	}
	doc := decode(t, e.mustRun(f, nil, "import", "phone", "--since", "100d", "--json"))
	if doc["received"] != 2.0 || doc["sent"] != 1.0 || len(doc["stops"].([]any)) != 1 {
		t.Fatalf("import 100d %v", doc)
	}
	out, errOut, code := e.run(f, nil, "import", "phone")
	if code != 0 || !strings.Contains(out, "import terminé : 1 reçus, 0 envoyés depuis le téléphone") ||
		!strings.Contains(out, "demandes STOP importées, non appliquées") {
		t.Fatalf("import : code %d, %q, %q", code, out, errOut)
	}
	st := e.open()
	var unread, stopped int
	if err := st.db.QueryRow(`SELECT count(*) FILTER (WHERE read_at IS NULL), count(*) FILTER (WHERE stop_applied_at IS NOT NULL)
		FROM inbox`).Scan(&unread, &stopped); err != nil || unread != 0 || stopped != 0 {
		t.Errorf("reçus importés : %d non lus, %d STOP appliqués, %v", unread, stopped, err)
	}
	for _, name := range []string{"sms_received", "phone_sent", "inbox_late", "phone_sent_late"} {
		if n := countEvents(t, st, name); n != 0 {
			t.Errorf("%s : %d", name, n)
		}
	}
	if n := countEvents(t, st, "history_imported"); n != 2 {
		t.Errorf("history_imported : %d", n)
	}
	if r, p := metricValue(t, st, metricReceived), metricValue(t, st, metricPhoneSent); r != 0 || p != 0 {
		t.Errorf("compteurs %d reçus, %d envoyés", r, p)
	}
	doc = decode(t, e.mustRun(f, nil, "import", "phone", "--json"))
	if doc["received"] != 0.0 || doc["sent"] != 0.0 {
		t.Errorf("relance %v", doc)
	}
	lock, _, err := acquireServeLock(e.db)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := writeServeState(lock, serveState{Port: 8080}); err != nil {
		t.Fatal(err)
	}
	if _, errOut, code := e.run(f, nil, "import", "phone"); code != 1 || !strings.Contains(errOut, "bsms serve tourne") {
		t.Errorf("serve : code %d, %q", code, errOut)
	}
}
