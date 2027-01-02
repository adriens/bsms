package main

import (
	"fmt"
	"maps"
	"net/http"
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
	allowed := map[string]bool{attrQueue: true, attrState: true, attrPriority: true, attrPhase: true}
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
		sum += b.Sent + b.Failed() + b.Expired
	}
	if got := a.Buckets[23].Start; got.Hour() != 9 || got.Location().String() != "Pacific/Noumea" {
		t.Errorf("dernière tranche %v", got)
	}
	if sum != 15 || a.Buckets[23].Failed() != 2 || a.Buckets[0].Expired != 1 || !a.From.Equal(a.Buckets[0].Start) {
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
		if b.Sent+b.Failed()+b.Expired != 0 {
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
	if len(a.Buckets) != 28 || a.Finished[stateSent] != 1 || a.Delta[stateSent] != -1 {
		t.Fatalf("%d tranches, %v, %v", len(a.Buckets), a.Finished, a.Delta)
	}
	for i, b := range a.Buckets {
		if b.Start.Hour()%6 != 0 || b.Start.Minute() != 0 || b.Start.Location() != loc {
			t.Errorf("tranche %d : %v", i, b.Start)
		}
	}
	if last := a.Buckets[27].Start; last.Day() != 31 || last.Hour() != 6 {
		t.Errorf("dernière tranche %v", last)
	}
	if b, _ := st.activity("abc", now, loc); b.Period.Name != period24h {
		t.Errorf("période inconnue → %q", b.Period.Name)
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
		port: 8080, poll: true, tracker: &statusTracker{}}}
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

// #81: /metrics publishes the measures in the Prometheus text format,
// without a password; the totals survive the purges.
func TestMetricsEndpoint(t *testing.T) {
	at := newAPITest(t)
	st := at.st
	now := st.now()
	finishedAt(t, st, stateSent, urgent, now.Add(-time.Hour))
	finishedAt(t, st, stateSent, urgent, now.Add(-time.Minute))
	finishedAt(t, st, stateRejected, low, now.Add(-time.Minute))
	enqueue(t, st, "+687000001", high)
	if _, err := st.db.Exec(`INSERT INTO inbox (sender, received_at, fetched_at, text, fingerprint)
		VALUES ('+687000002', ?, ?, 'texte reçu', 'f1')`, ts(now), ts(now)); err != nil {
		t.Fatal(err)
	}
	// The purge of the history leaves the totals alone.
	if _, err := st.db.Exec(`DELETE FROM sms WHERE state = 'sent'`); err != nil {
		t.Fatal(err)
	}
	at.api.tracker = &statusTracker{}
	at.api.tracker.set(liveStatus{Phase: phaseRetrying, RetryAt: now.Add(90 * time.Second)})
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	if err := st.setSetting(backupKeepS, "2"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, err := st.backup("", ""); err != nil {
			t.Fatal(err)
		}
	}

	code, _, w := at.do("GET", "/metrics", nil, func(r *http.Request) { r.Header.Del("Authorization") })
	body := w.Body.String()
	if code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain; version=0.0.4") {
		t.Fatalf("%d %v\n%s", code, w.Header(), body)
	}
	for _, want := range []string{
		"# TYPE bsms_sms_finished_total counter\n",
		`bsms_sms_finished_total{bsms_queue="default",bsms_sms_priority="urgent",bsms_sms_state="sent"} 2` + "\n",
		`bsms_sms_finished_total{bsms_queue="default",bsms_sms_priority="low",bsms_sms_state="rejected"} 1` + "\n",
		`bsms_sms_finished_total{bsms_queue="default",bsms_sms_priority="low",bsms_sms_state="expired"} 0` + "\n",
		`bsms_sms_queued{bsms_queue="default",bsms_sms_priority="high",bsms_sms_state="pending"} 1` + "\n",
		`bsms_sms_queued{bsms_queue="default",bsms_sms_priority="low",bsms_sms_state="sending"} 0` + "\n",
		`bsms_sms_dlq{bsms_queue="default",bsms_sms_state="rejected"} 1` + "\n",
		"# TYPE bsms_sender_retry_in_seconds gauge\n",
		`bsms_sender_retry_in_seconds{bsms_queue="default"} 90` + "\n",
		`bsms_sender_state{bsms_queue="default",bsms_sender_phase="unreachable"} 1` + "\n",
		`bsms_sender_state{bsms_queue="default",bsms_sender_phase="active"} 0` + "\n",
		"# TYPE bsms_inbox_received_total counter\nbsms_inbox_received_total 1\n",
		"# TYPE bsms_backup_last_timestamp_seconds gauge\n",
		"bsms_backup_files 2\n",
		"bsms_backup_keep 2\n",
		"# TYPE bsms_backup_size_bytes gauge\n",
		"# TYPE bsms_db_size_bytes gauge\n",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("sans %q :\n%s", want, body)
		}
	}
	for _, m := range []string{"bsms_backup_last_timestamp_seconds", "bsms_backup_size_bytes", "bsms_db_size_bytes"} {
		if strings.Contains(body, m+" 0\n") || !strings.Contains(body, m+" ") {
			t.Errorf("%s nul ou absent :\n%s", m, body)
		}
	}
	// Every line is a comment or "name{labels} value", nothing personal.
	for _, line := range strings.Split(strings.TrimSpace(body), "\n") {
		if !strings.HasPrefix(line, "# ") && !strings.HasPrefix(line, "bsms_") {
			t.Errorf("ligne invalide %q", line)
		}
	}
	if strings.Contains(body, "687000") || strings.Contains(body, "texte") {
		t.Errorf("donnée personnelle :\n%s", body)
	}
	if strings.Contains(strings.ReplaceAll(body, "bsms_phone_sent_total", ""), "bsms_phone_") {
		t.Errorf("téléphone sans relevé publié :\n%s", body)
	}

	// A reading of the network: signal and battery, never the operator.
	battery := 78
	at.api.network = &networkLoop{st: st, reader: &scriptReader{},
		state: &networkState{Service: true, Signal: 4, Operator: "Démo Télécom", Battery: &battery}}
	_, _, w = at.do("GET", "/metrics", nil)
	body = w.Body.String()
	for _, want := range []string{"bsms_phone_signal 4\n", "# TYPE bsms_phone_battery_percent gauge\nbsms_phone_battery_percent 78\n"} {
		if !strings.Contains(body, want) {
			t.Errorf("sans %q :\n%s", want, body)
		}
	}
	if strings.Contains(body, "Démo") {
		t.Errorf("opérateur publié :\n%s", body)
	}
}

// The migration takes over the SMS already finished and received.
func TestMigrationMetricTotals(t *testing.T) {
	e := newTestEnv(t)
	all := migrations
	t.Cleanup(func() { migrations = all })
	migrations = all[:len(all)-1]
	st := e.open()
	now := e.clock.now()
	finishedAt(t, st, stateExpired, high, now.Add(-time.Hour))
	if _, err := st.db.Exec(`INSERT INTO inbox (sender, received_at, fetched_at, text, fingerprint)
		VALUES ('+687000002', ?, ?, 'texte reçu', 'f1')`, ts(now), ts(now)); err != nil {
		t.Fatal(err)
	}
	st.Close()
	migrations = all
	st = e.open()
	points, err := st.totals()
	if err != nil {
		t.Fatal(err)
	}
	if n := sumPoints(points, metricFinished, map[string]string{attrState: stateExpired, attrPriority: "high"}); n != 1 {
		t.Errorf("expirés : %d", n)
	}
	if n := sumPoints(points, metricReceived, nil); n != 1 {
		t.Errorf("reçus : %d", n)
	}
	// A new end is counted once, whatever the process.
	finishedAt(t, st, stateSent, low, now)
	points, _ = st.totals()
	if n := sumPoints(points, metricFinished, nil); n != 2 {
		t.Errorf("total : %d", n)
	}
}

// The five periods, their intervals aligned on the local wall clock, even
// at +10:30 or across a change of daylight saving time, and a previous
// period as long as the current one.
func TestPeriods(t *testing.T) {
	want := map[string]struct {
		step  time.Duration
		count int
		label string
	}{
		"5m": {time.Second, 300, "5 min"}, "15m": {time.Minute, 15, "15 min"}, "1h": {time.Minute, 60, "1 h"}, "6h": {10 * time.Minute, 36, "6 h"},
		"24h": {time.Hour, 24, "24 h"}, "7d": {6 * time.Hour, 28, "7 j"},
	}
	for name, w := range want {
		if p := parsePeriod(name); p.Name != name || p.Step != w.step || p.Count != w.count || p.Label != w.label {
			t.Errorf("%s : %+v", name, p)
		}
	}
	if p := parsePeriod("xyz"); p.Name != "24h" {
		t.Errorf("inconnue → %s", p.Name)
	}

	zone := func(name string) *time.Location {
		loc, err := time.LoadLocation(name)
		if err != nil {
			t.Skip(err)
		}
		return loc
	}
	adelaide := zone("Australia/Adelaide") // +10:30 in December
	now := time.Date(2026, 12, 30, 22, 37, 20, 0, time.UTC).In(adelaide)
	for _, c := range []struct {
		period, first, last string
	}{
		{"5m", "09:02:21", "09:07:20"},
		{"15m", "08:53", "09:07"},
		{"1h", "08:08", "09:07"},
		{"6h", "03:10", "09:00"},
		{"24h", "2026-12-30 10:00", "09:00"},
		{"7d", "2026-12-24 12:00", "06:00"},
	} {
		p := parsePeriod(c.period)
		starts := p.starts(now)
		first, last := starts[0], starts[len(starts)-1]
		layout, lastLayout := "15:04", "15:04"
		switch len(c.first) {
		case 8:
			layout, lastLayout = "15:04:05", "15:04:05"
		case 16:
			layout = "2006-01-02 15:04"
		}
		if len(starts) != p.Count || first.Format(layout) != c.first || last.Format(lastLayout) != c.last ||
			last.After(now) || now.Sub(last) >= p.Step {
			t.Errorf("%s : %d intervalles, %v → %v", c.period, len(starts), first, last)
		}
		g := p.grain()
		if from := starts[0]; !previous(from, now, g).Equal(from.Add(-now.Truncate(g).Add(g).Sub(from))) {
			t.Errorf("%s : période précédente", c.period)
		}
	}

	// Paris springs forward on 2026-03-29 at 2 h: the 6 h intervals stay at
	// 0, 6, 12 and 18 h, the hours stay whole.
	paris := zone("Europe/Paris")
	now = time.Date(2026, 3, 29, 13, 10, 0, 0, paris)
	for _, name := range []string{"7d", "24h"} {
		starts := parsePeriod(name).starts(now)
		for i, s := range starts {
			if s.Minute() != 0 || (name == "7d" && s.Hour()%6 != 0) || (i > 0 && !s.After(starts[i-1])) {
				t.Errorf("%s : intervalle %d à %v", name, i, s)
			}
		}
	}
	from := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	if got := previous(from, time.Date(2026, 12, 30, 12, 30, 40, 0, time.UTC), time.Minute); !got.Equal(time.Date(2026, 12, 30, 7, 29, 0, 0, time.UTC)) {
		t.Errorf("précédente : %v", got)
	}
}

// The live period counts each second from fact_message: its series equals a
// GROUP BY at_utc, SMS finished and received alike (research R13).
func TestActivity5m(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	now := e.clock.now().Add(20 * time.Second)
	for _, d := range []time.Duration{0, 0, 1, 3, 299, 301} {
		finishedAt(t, st, stateSent, low, now.Add(-d*time.Second))
	}
	finishedAt(t, st, stateRejected, high, now.Add(-10*time.Second))
	a, err := st.activity("5m", now, noumea(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Buckets) != 300 || a.Buckets[299].Start.Sub(a.Buckets[298].Start) != time.Second {
		t.Fatalf("%d secondes", len(a.Buckets))
	}
	rows, err := st.db.Query(`SELECT at_utc, count(*) FROM fact_message
		WHERE direction = 'out' AND state = 'sent' AND at_utc >= ? GROUP BY 1`,
		a.From.UTC().Format("2006-01-02 15:04:05"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[int64]int{}
	for rows.Next() {
		var at string
		var n int
		rows.Scan(&at, &n)
		ts, _ := time.Parse("2006-01-02 15:04:05", at)
		want[ts.Unix()] = n
	}
	rows.Close()
	got := map[int64]int{}
	for _, b := range a.Buckets {
		if b.Sent > 0 {
			got[b.Start.Unix()] = b.Sent
		}
	}
	if !maps.Equal(got, want) || a.Finished[stateSent] != 5 || a.Previous[stateSent] != 1 ||
		a.Buckets[299].Sent != 2 || a.Buckets[289].Failed() != 1 {
		t.Errorf("série %v, SQL %v, envoyés %d (précédente %d)", got, want, a.Finished[stateSent], a.Previous[stateSent])
	}
}

// TestQueueDepth follows the depth of the queue at the end of each interval,
// by minute (agg_queue_minute) and by second (fact_message) (research R5).
func TestQueueDepth(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	now := e.clock.now().Add(20 * time.Second) // 22:30:20Z
	at := func(hm string) time.Time {
		t, _ := time.Parse("15:04:05", hm)
		return time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
	}
	sms := func(state, in, out string) {
		t.Helper()
		m, err := st.enqueue("+687000001", "texte de test", "gsm7", 1, low, now.Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		var fin any
		if out != "" {
			fin = ts(at(out))
		}
		if _, err := st.db.Exec(`UPDATE sms SET state = ?, enqueued_at = ?, finished_at = ? WHERE id = ?`,
			state, ts(at(in)), fin, m.ID); err != nil {
			t.Fatal(err)
		}
	}
	sms(statePending, "20:30:00", "")
	sms(stateRejected, "19:30:00", "21:40:00")
	sms(stateSent, "22:00:20", "22:20:20")
	sms(stateCancelled, "22:10:20", "22:28:20")
	sms(stateSent, "22:25:05", "22:25:10")
	sms(stateSending, "22:29:40", "")

	for _, c := range []struct {
		period string
		want   map[int]int
	}{
		{"1h", map[int]int{0: 2, 8: 2, 9: 1, 29: 2, 39: 3, 49: 2, 57: 1, 58: 2, 59: 2}},
		{"5m", map[int]int{0: 2, 178: 2, 179: 1, 258: 1, 259: 2, 299: 2}},
	} {
		a, err := st.activity(c.period, now, noumea(t))
		if err != nil {
			t.Fatal(err)
		}
		for i, n := range c.want {
			if got := a.Buckets[i].Queued; got != n {
				t.Errorf("%s, intervalle %d (%s) : %d en file, attendu %d", c.period, i,
					a.Buckets[i].Start.UTC().Format("15:04:05"), got, n)
			}
		}
		if last := a.Buckets[len(a.Buckets)-1].Queued; last != a.Pending+a.Sending {
			t.Errorf("%s : dernière valeur %d, file actuelle %d", c.period, last, a.Pending+a.Sending)
		}
	}
}

// TestDashboardConsistency: for the six periods, the panels, the JSON and a
// query on fact_message count the same SMS; the queue and the DLQ are those
// of /metrics (SC-005). An SMS just finished is in the last interval, and
// the feed lists each event at the second (FR-024).
func TestDashboardConsistency(t *testing.T) {
	at := newWebTest(t)
	st := at.st
	now := st.now()
	for i, ago := range []time.Duration{0, 30 * time.Second, 3 * time.Minute, 20 * time.Minute, 2 * time.Hour,
		10 * time.Hour, 3 * 24 * time.Hour, 8 * 24 * time.Hour} {
		finishedAt(t, st, []string{stateSent, stateRejected, stateUnknown, stateExpired}[i%4], low, now.Add(-ago))
	}
	finishedAt(t, st, stateSent, urgent, now)
	enqueue(t, st, "+687000001", high)
	_, _, m := at.do("GET", "/metrics", nil)
	metrics := m.Body.String()
	for _, p := range periods {
		d, a, err := at.api.dashboardData(p.Name, "", now)
		if err != nil {
			t.Fatal(err)
		}
		_, doc, _ := at.do("GET", "/dashboard?period="+p.Name, nil, func(r *http.Request) { r.Header.Set("Accept", "application/json") })
		for _, s := range countedStates {
			var n int
			if err := st.db.QueryRow(`SELECT count(*) FROM fact_message WHERE direction = 'out' AND state = ?
				AND at_utc >= ? AND at_utc <= ?`, s, a.From.UTC().Format(time.DateTime), now.UTC().Format(time.DateTime)).Scan(&n); err != nil {
				t.Fatal(err)
			}
			id := map[string]string{stateSent: "sent", stateRejected: "rejected", stateUnknown: "unknown", stateExpired: "expired"}[s]
			if panel := findPanel(t, d, id); panel.Value != fmt.Sprint(n) || doc["finished"].(map[string]any)[s] != float64(n) {
				t.Errorf("%s %s : panneau %s, JSON %v, SQL %d", p.Name, s, panel.Value, doc["finished"].(map[string]any)[s], n)
			}
		}
		if last := a.Buckets[len(a.Buckets)-1]; p.Step >= time.Minute && last.Sent < 2 {
			t.Errorf("%s : SMS de la seconde en cours absents du dernier intervalle (%d)", p.Name, last.Sent)
		}
		if q := findPanel(t, d, "queue"); q.Value != "1" || !strings.Contains(metrics, `bsms_sms_queued{bsms_queue="default",bsms_sms_priority="high",bsms_sms_state="pending"} 1`) {
			t.Errorf("%s : file %s", p.Name, q.Value)
		}
		if q := findPanel(t, d, "dlq"); q.Value != "6" {
			t.Errorf("%s : DLQ %s", p.Name, q.Value)
		}
	}
	a, _ := st.activity("5m", now, time.UTC)
	if a.Buckets[299].Sent != 2 || a.Buckets[269].Rejected != 1 {
		t.Errorf("5 min à la seconde : %+v %+v", a.Buckets[299], a.Buckets[269])
	}

	st.record(event{Event: "connect_failed"})
	at.e.clock.add(time.Second)
	st.record(event{Event: "phone_back"})
	d := mustDashboard(t, at)
	if len(d.Feed) < 2 || d.Feed[0].Time != "22:30:01" || d.Feed[1].Time != "22:30:00" {
		t.Errorf("journal à la seconde : %+v", d.Feed)
	}
}

// TestDashboardLoad: with 100 000 SMS over 30 days, the page and the
// fragment answer in less than one second for each period (SC-004).
func TestDashboardLoad(t *testing.T) {
	if testing.Short() {
		t.Skip("test de charge")
	}
	at := newWebTest(t)
	now := at.st.now()
	// One SMS every 26 s back from now, in rotating final states; the last
	// ones are still pending.
	if _, err := at.st.db.Exec(`WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i + 1 FROM n WHERE i < 99999)
		INSERT INTO sms (queue, number, text, encoding, segments, priority, state, enqueued_at, deadline, attempts, finished_at)
		SELECT 'default', '+687000001', 'texte de test', 'gsm7', 1, i % 3,
			CASE WHEN i < 5 THEN 'pending' ELSE CASE i % 4 WHEN 0 THEN 'sent' WHEN 1 THEN 'rejected' WHEN 2 THEN 'unknown' ELSE 'expired' END END,
			strftime('%Y-%m-%dT%H:%M:%S.000000000Z', ?, '-' || (i * 26 + 3) || ' seconds'),
			strftime('%Y-%m-%dT%H:%M:%S.000000000Z', ?, '+1 day'), 1,
			CASE WHEN i < 5 THEN NULL ELSE strftime('%Y-%m-%dT%H:%M:%S.000000000Z', ?, '-' || (i * 26) || ' seconds') END
		FROM n`, ts(now), ts(now), ts(now)); err != nil {
		t.Fatal(err)
	}
	d, a, err := at.api.dashboardData("7d", "", now)
	if err != nil {
		t.Fatal(err)
	}
	var sent int
	if err := at.st.db.QueryRow(`SELECT count(*) FROM sms WHERE state = 'sent' AND finished_at >= ?`, ts(a.From)).Scan(&sent); err != nil {
		t.Fatal(err)
	}
	if v := findPanel(t, d, "sent").Value; sent < 5000 || v != fmt.Sprint(sent) {
		t.Fatalf("données de charge : panneau %s, SQL %d", v, sent)
	}
	for _, p := range periods {
		for _, path := range []string{"/dashboard?period=" + p.Name, "/dashboard/live?period=" + p.Name} {
			start := time.Now()
			if code, _, _ := at.do("GET", path, nil, htmlAccept); code != 200 {
				t.Fatalf("%s → %d", path, code)
			}
			d := time.Since(start)
			t.Logf("%s : %s", path, d)
			if d > time.Second {
				t.Errorf("%s : %s", path, d)
			}
		}
	}
}
