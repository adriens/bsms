package main

import (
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
	if len(names) != 13 {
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
