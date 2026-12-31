package main

import (
	"strings"
	"testing"
	"time"
)

// finishedAt enqueues an SMS and marks it finished in state at t.
func finishedAt(t *testing.T, st *store, state string, p priority, at time.Time) int64 {
	t.Helper()
	m, err := st.enqueue("+687000001", "texte de test", "gsm7", 1, p, st.now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`UPDATE sms SET state = ?, finished_at = ?, enqueued_at = ?, deadline = ? WHERE id = ?`,
		state, ts(at), ts(at.Add(-time.Minute)), ts(at.Add(time.Hour)), m.ID); err != nil {
		t.Fatal(err)
	}
	return m.ID
}

func noumea(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Pacific/Noumea")
	if err != nil {
		t.Skip("fuseau Pacific/Noumea absent :", err)
	}
	return loc
}

func TestMetricsTable(t *testing.T) {
	allowed := map[string]bool{attrQueue: true, attrState: true, attrPriority: true}
	seen := map[string]bool{}
	for _, m := range metrics {
		if !strings.HasPrefix(m.Name, "bsms.") || seen[m.Name] {
			t.Errorf("nom invalide ou en double : %q", m.Name)
		}
		seen[m.Name] = true
		if m.Kind != "counter" && m.Kind != "gauge" {
			t.Errorf("%s : type %q", m.Name, m.Kind)
		}
		for _, a := range m.Attributes {
			if !allowed[a] {
				t.Errorf("%s : attribut non permis %q", m.Name, a)
			}
		}
	}
}

func TestActivity24h(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	now := e.clock.now()
	for i := range 12 {
		finishedAt(t, st, stateSent, high, now.Add(-time.Duration(i+1)*time.Hour))
	}
	for i := range 8 {
		finishedAt(t, st, stateSent, low, now.Add(-25*time.Hour-time.Duration(i)*time.Hour))
	}
	finishedAt(t, st, stateRejected, urgent, now.Add(-time.Minute))
	finishedAt(t, st, stateCancelled, low, now.Add(-time.Minute))
	// 22:30 UTC is 09:30 in Nouméa: the period starts with the first bar,
	// at 10:00 the day before, 23 h 30 ago; now is in it.
	finishedAt(t, st, stateExpired, low, now.Add(-23*time.Hour-30*time.Minute))
	finishedAt(t, st, stateExpired, low, now.Add(-23*time.Hour-31*time.Minute))
	finishedAt(t, st, stateUnknown, low, now)
	st.enqueue("+687000002", "en attente", "gsm7", 1, low, now.Add(time.Hour))

	a, err := st.activity("24h", now, noumea(t))
	if err != nil {
		t.Fatal(err)
	}
	if a.Finished[stateSent] != 12 || a.Delta[stateSent] != 4 {
		t.Errorf("sent = %d, delta = %d ; attendu 12 et 4", a.Finished[stateSent], a.Delta[stateSent])
	}
	if a.Finished[stateRejected] != 1 || a.Finished[stateExpired] != 1 || a.Finished[stateUnknown] != 1 || a.Previous[stateExpired] != 1 {
		t.Errorf("terminés = %v", a.Finished)
	}
	counts, _ := st.stateCounts()
	dlq, _ := st.dlqTotals()
	if a.Pending != counts[statePending] || a.Sending != counts[stateSending] || a.DLQ != dlq[stateRejected]+dlq[stateUnknown]+dlq[stateExpired] {
		t.Errorf("file %d/%d, DLQ %d ; base %v %v", a.Pending, a.Sending, a.DLQ, counts, dlq)
	}
	if len(a.Buckets) != 24 {
		t.Fatalf("%d tranches", len(a.Buckets))
	}
	sum := 0
	for i, b := range a.Buckets {
		if b.Start.Minute() != 0 || (i > 0 && b.Start.Sub(a.Buckets[i-1].Start) != time.Hour) {
			t.Errorf("tranche %d : %v", i, b.Start)
		}
		sum += b.Sent + b.Failed + b.Expired
	}
	if got := a.Buckets[23].Start; got.Hour() != 9 || got.Location().String() != "Pacific/Noumea" {
		t.Errorf("dernière tranche %v", got)
	}
	if sum != 15 || a.Buckets[23].Failed != 2 || a.Buckets[0].Expired != 1 || !a.From.Equal(a.Buckets[0].Start) {
		t.Errorf("histogramme : total %d, dernière tranche %+v", sum, a.Buckets[23])
	}
}

func TestActivityRetention(t *testing.T) {
	e := newTestEnv(t)
	st, err := openStore(e.db, e.clock.now, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a, err := st.activity("24h", e.clock.now(), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if a.Previous != nil || a.Delta != nil {
		t.Errorf("écart attendu absent : %v %v", a.Previous, a.Delta)
	}
	for _, b := range a.Buckets {
		if b.Sent+b.Failed+b.Expired != 0 {
			t.Errorf("tranche non vide sur base vide : %+v", b)
		}
	}
}

func TestActivity7d(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	now := e.clock.now()
	loc := noumea(t)
	finishedAt(t, st, stateSent, low, now.Add(-3*24*time.Hour))
	finishedAt(t, st, stateSent, low, now.Add(-10*24*time.Hour))
	finishedAt(t, st, stateSent, low, now.Add(-11*24*time.Hour))
	a, err := st.activity("7d", now, loc)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Buckets) != 7 || a.Finished[stateSent] != 1 || a.Delta[stateSent] != -1 {
		t.Fatalf("%d tranches, %v, %v", len(a.Buckets), a.Finished, a.Delta)
	}
	for i, b := range a.Buckets {
		if b.Start.Hour() != 0 || b.Start.Location() != loc {
			t.Errorf("tranche %d : %v", i, b.Start)
		}
	}
	if a.Buckets[6].Start.Day() != 31 {
		t.Errorf("dernier jour %v", a.Buckets[6].Start)
	}
	if b, _ := st.activity("abc", now, loc); b.Period != period24h {
		t.Errorf("période inconnue → %q", b.Period)
	}
}

func TestActivityPerformance(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	e := newTestEnv(t)
	st := e.open()
	now := e.clock.now()
	tx, err := st.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for i := range 10000 {
		t0 := now.Add(-time.Duration(i) * time.Minute)
		at, deadline := ts(t0), ts(t0.Add(time.Hour))
		if _, err := tx.Exec(`INSERT INTO sms (queue, number, text, encoding, segments, priority, state, enqueued_at,
			deadline, attempts, finished_at) VALUES (?, '+687000001', 'x', 'gsm7', 1, ?, ?, ?, ?, 1, ?)`,
			st.queue, i%3, countedStates[i%4], at, deadline, at); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	at := &apiTest{t: t, e: e, st: st, api: &apiServer{st: st, user: "bsms", password: "motdepasse-de-test",
		port: 8080, poll: true, events: &eventRing{}, tracker: &statusTracker{}}}
	start := time.Now()
	for _, p := range []string{"24h", "7d"} {
		if code, _, _ := at.do("GET", "/dashboard?period="+p, nil); code != 200 {
			t.Fatalf("%s : %d", p, code)
		}
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("deux tableaux de bord en %v, attendu < 1 s chacun", d)
	}
}
