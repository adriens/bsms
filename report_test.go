package main

import (
	"database/sql"
	"strings"
	"testing"
	"time"
)

// The reporting views classify the correspondents, tell the origin of an
// SMS sent, compute the latency, and never expose a text, a key or a
// personal field; every view runs.
func TestReportViews(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	e.mustRun(f, nil, "contact", "add", "marie", "+687000012")
	e.mustRun(f, nil, "group", "create", "equipe", "marie")
	e.mustRun(f, nil, "send", "--queue", "--no-poll", "marie", "texte-secret-envoyé")
	st := e.open()
	defer st.Close()
	if _, err := st.db.Exec(`UPDATE sms SET state = 'sent', finished_at = '2026-12-30T22:30:42.500000000Z'`); err != nil {
		t.Fatal(err)
	}
	now := e.clock.now()
	for i, sender := range []string{"+687000012", "BANQUE", "36123", "+687000099"} {
		if _, _, err := st.insertReceived(onePhone[0].Address, sender, sender, now.Add(-time.Duration(i+1)*time.Hour), "texte-secret-reçu"); err != nil {
			t.Fatal(err)
		}
	}

	kinds := map[string]string{}
	rows, err := st.db.Query(`SELECT correspondent_key, kind, coalesce(name, ''), coalesce(groups, '') FROM dim_correspondent`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var key, kind, name, groups string
		if err := rows.Scan(&key, &kind, &name, &groups); err != nil {
			t.Fatal(err)
		}
		kinds[key] = kind
		if key == "+687000012" && (name != "marie" || groups != "equipe") {
			t.Errorf("contact : %q %q", name, groups)
		}
	}
	rows.Close()
	want := map[string]string{"+687000012": "contact", "BANQUE": "alphanumeric", "36123": "short_code", "+687000099": "unknown"}
	for k, v := range want {
		if kinds[k] != v {
			t.Errorf("%s : %q, attendu %q (%v)", k, kinds[k], v, kinds)
		}
	}

	var origin, at string
	var latency float64
	if err := st.db.QueryRow(`SELECT origin, at_utc, latency_s FROM fact_message WHERE direction = 'out'`).Scan(&origin, &at, &latency); err != nil {
		t.Fatal(err)
	}
	if origin != "cli" || at != "2026-12-30 22:30:42" || latency != 42.5 {
		t.Errorf("envoi : %s %s %v", origin, at, latency)
	}
	var in, group int
	if err := st.db.QueryRow(`SELECT count(*) FROM fact_message WHERE direction = 'in' AND state = 'received'`).Scan(&in); err != nil || in != 4 {
		t.Errorf("reçus : %d %v", in, err)
	}
	if err := st.db.QueryRow(`SELECT count(*) FROM bridge_group WHERE group_name = 'equipe'`).Scan(&group); err != nil || group != 1 {
		t.Errorf("groupe : %d %v", group, err)
	}
	views, err := st.db.Query(`SELECT name FROM sqlite_master WHERE type = 'view'`)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for views.Next() {
		var v string
		views.Scan(&v)
		names = append(names, v)
	}
	views.Close()
	if len(names) != 15 {
		t.Errorf("vues : %v", names)
	}
	for _, v := range names {
		if r, err := st.db.Query(`SELECT * FROM ` + v); err != nil {
			t.Fatal(v, err)
		} else {
			cols, _ := r.Columns()
			r.Close()
			for _, c := range cols {
				switch c {
				case "text", "key", "public_key", "device", "email", "birthday", "note", "number", "sender":
					t.Errorf("%s expose %s", v, c)
				}
			}
		}
	}
}

// Migration 13: fact_message tells when an SMS entered and left the queue,
// and the minute aggregates agree with it, a cancelled or dead-lettered SMS
// leaving the queue like a sent one.
func TestAggregateViews(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	defer st.Close()
	for _, q := range []string{
		`INSERT INTO sms (number, text, encoding, deadline, state, priority, queue, segments, enqueued_at, finished_at) VALUES
			('+687000001', 'a', 'gsm7', '2027-12-31T00:00:00.000000000Z', 'sent', 1, 'default', 1, '2026-12-30T10:00:10.000000000Z', '2026-12-30T10:01:20.000000000Z'),
			('+687000001', 'b', 'gsm7', '2027-12-31T00:00:00.000000000Z', 'sent', 1, 'default', 2, '2026-12-30T10:00:50.000000000Z', '2026-12-30T10:01:40.000000000Z'),
			('+687000002', 'c', 'gsm7', '2027-12-31T00:00:00.000000000Z', 'rejected', 2, 'default', 1, '2026-12-30T10:01:05.000000000Z', '2026-12-30T10:02:05.000000000Z'),
			('+687000002', 'd', 'gsm7', '2027-12-31T00:00:00.000000000Z', 'cancelled', 1, 'default', 1, '2026-12-30T10:01:30.000000000Z', '2026-12-30T10:02:10.000000000Z'),
			('+687000003', 'e', 'gsm7', '2027-12-31T00:00:00.000000000Z', 'pending', 0, 'default', 1, '2026-12-30T10:02:30.000000000Z', NULL)`,
	} {
		if _, err := st.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := st.insertReceived(onePhone[0].Address, "+687000009", "+687000009", time.Date(2026, 12, 30, 10, 1, 15, 0, time.UTC), "x"); err != nil {
		t.Fatal(err)
	}

	var enq, fin sql.NullString
	if err := st.db.QueryRow(`SELECT enqueued_utc, finished_utc FROM fact_message WHERE direction = 'out' AND state = 'pending'`).Scan(&enq, &fin); err != nil {
		t.Fatal(err)
	}
	if enq.String != "2026-12-30 10:02:30" || fin.Valid {
		t.Errorf("en file : %v %v", enq, fin)
	}
	if err := st.db.QueryRow(`SELECT enqueued_utc, finished_utc FROM fact_message WHERE direction = 'in'`).Scan(&enq, &fin); err != nil || enq.Valid || fin.Valid {
		t.Errorf("reçu : %v %v %v", enq, fin, err)
	}

	// Each minute, direction and state adds up to fact_message.
	var diff int
	if err := st.db.QueryRow(`SELECT count(*) FROM (
		SELECT strftime('%Y-%m-%dT%H:%M:00Z', at_utc) AS minute_utc, direction, state, count(*) AS messages,
			sum(segments) AS segments, sum(latency_s) AS latency
		FROM fact_message GROUP BY 1, 2, 3
		EXCEPT
		SELECT minute_utc, direction, state, sum(messages), sum(segments), sum(latency_s_sum)
		FROM agg_message_minute GROUP BY 1, 2, 3)`).Scan(&diff); err != nil || diff != 0 {
		t.Errorf("agg_message_minute ≠ fact_message : %d %v", diff, err)
	}
	var sent, received, segs int
	if err := st.db.QueryRow(`SELECT sum(messages), sum(segments) FROM agg_message_minute
		WHERE minute_utc = '2026-12-30T10:01:00Z' AND state = 'sent'`).Scan(&sent, &segs); err != nil || sent != 2 || segs != 3 {
		t.Errorf("envoyés à 10:01 : %d %d %v", sent, segs, err)
	}
	if err := st.db.QueryRow(`SELECT sum(messages) FROM agg_message_minute
		WHERE minute_utc = '2026-12-30T10:01:00Z' AND direction = 'in'`).Scan(&received); err != nil || received != 1 {
		t.Errorf("reçus à 10:01 : %d %v", received, err)
	}

	// Depth of the queue at the end of each minute: 2, 2, 1.
	for minute, want := range map[string]int{"2026-12-30T10:01:00Z": 2, "2026-12-30T10:02:00Z": 2, "2026-12-30T10:03:00Z": 1} {
		var depth int
		if err := st.db.QueryRow(`SELECT coalesce(sum(enqueued - finished), 0) FROM agg_queue_minute
			WHERE queue = 'default' AND minute_utc < ?`, minute).Scan(&depth); err != nil || depth != want {
			t.Errorf("file avant %s : %d, attendu %d (%v)", minute, depth, want, err)
		}
	}
}

// The dashboard reads a period of the aggregates through the indexes,
// never by scanning the sms or inbox table.
func TestAggregateViewsUseIndexes(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	defer st.Close()
	for _, q := range []string{
		`SELECT minute_utc, direction, state, sum(messages) FROM agg_message_minute WHERE minute_utc >= ? AND minute_utc < ? GROUP BY 1, 2, 3`,
		`SELECT coalesce(sum(enqueued - finished), 0) FROM agg_queue_minute WHERE queue = ? AND minute_utc < ?`,
		`SELECT minute_utc, sum(enqueued), sum(finished) FROM agg_queue_minute WHERE queue = ? AND minute_utc >= ? AND minute_utc < ? GROUP BY 1`,
		`SELECT at_utc, direction, state, count(*) FROM fact_message WHERE at_utc >= ? GROUP BY 1, 2, 3`,
	} {
		rows, err := st.db.Query(`EXPLAIN QUERY PLAN `+q, "default", "2026-12-30T10:00:00Z", "2026-12-30T11:00:00Z")
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rows.Next() {
			var id, parent, notused int
			var detail string
			rows.Scan(&id, &parent, &notused, &detail)
			plan = append(plan, detail)
		}
		rows.Close()
		for _, d := range plan {
			if strings.HasPrefix(d, "SCAN sms") || strings.HasPrefix(d, "SCAN inbox") {
				t.Errorf("%s\n%s", q, strings.Join(plan, "\n"))
				break
			}
		}
	}
}
