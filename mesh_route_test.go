package main

import (
	"database/sql"
	"strings"
	"testing"
	"time"
)

func TestMeshPrefix(t *testing.T) {
	for _, tt := range []struct{ in, channel, body string }{
		{"mesh:famille Tu es bien arrivé ?", "famille", "Tu es bien arrivé ?"},
		{"  MESH:Famille  Bonjour\nà tous", "famille", "Bonjour\nà tous"},
		{"mesh:pub", "pub", ""},
		{"mesh: texte", "", "texte"},
	} {
		c, b, ok := parseMeshPrefix(tt.in)
		if !ok || c != tt.channel || b != tt.body {
			t.Errorf("%q → %q %q %v", tt.in, c, b, ok)
		}
	}
	for _, in := range []string{"Bonjour mesh:famille x", "#JO2027 trop bien", "meshfamille x", ""} {
		if _, _, ok := parseMeshPrefix(in); ok {
			t.Errorf("%q transféré", in)
		}
	}
}

// meshRouteEnv: jeanne (famille), marie (famille), jean; transfer active
// since one hour; @famille allowed on famille, marie on pub.
func meshRouteEnv(t *testing.T) (*testEnv, *store) {
	t.Helper()
	e := newTestEnv(t)
	st := e.open()
	seedBook(t, st)
	putSetting(st.db, meshEnabledS, "true")
	putSetting(st.db, meshSinceS, ts(e.clock.now().Add(-time.Hour)))
	for _, r := range [][2]string{{"@famille", "famille"}, {"marie", "pub"}} {
		if _, _, err := st.setMeshRight(r[0], r[1], true); err != nil {
			t.Fatal(err)
		}
	}
	return e, st
}

type routed struct {
	name, channel, cause string
	count                int
}

func receive(t *testing.T, e *testEnv, st *store, from, text string, ago time.Duration) (int64, []routed) {
	t.Helper()
	var last int64
	st.db.QueryRow(`SELECT coalesce(max(seq), 0) FROM event`).Scan(&last)
	id, isNew, err := st.insertReceived("tel", text+from, from, e.clock.now().Add(-ago), text)
	if err != nil || !isNew {
		t.Fatal(err, isNew)
	}
	rows, err := st.db.Query(`SELECT name, coalesce(channel, ''), coalesce(cause, ''), coalesce(count, 0), inbox_id
		FROM event WHERE seq > ? AND name LIKE 'mesh_%' ORDER BY seq`, last)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []routed
	for rows.Next() {
		var (
			r     routed
			inbox sql.NullInt64
		)
		rows.Scan(&r.name, &r.channel, &r.cause, &r.count, &inbox)
		if inbox.Int64 != id {
			t.Errorf("%s sans inbox_id", r.name)
		}
		out = append(out, r)
	}
	return id, out
}

func TestMeshRoute(t *testing.T) {
	e, st := meshRouteEnv(t)
	check := func(from, text string, ago time.Duration, want ...routed) []routed {
		t.Helper()
		_, got := receive(t, e, st, from, text, ago)
		if len(got) != len(want) {
			t.Fatalf("%q : %+v", text, got)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%q : %+v, attendu %+v", text, got[i], want[i])
			}
		}
		return got
	}
	check("+687000001", "Bonjour", 0)
	check("+687000001", "#JO2027 trop bien", 0)
	check("+687000001", "mesh:famille Tu es bien arrivé ?", 0, routed{"mesh_enqueued", "famille", "", 1})
	check("+687000003", "mesh:pub Route coupée au col", 0, routed{"mesh_enqueued", "pub", "", 1})
	check("+687000001", "mesh:pub x", 0, routed{"mesh_refused", "pub", "canal non permis à l'expéditeur", 0})
	check("+687000002", "mesh:famille x", 0, routed{"mesh_refused", "famille", "canal non permis à l'expéditeur", 0})
	check("+687000099", "mesh:famille x", 0, routed{"mesh_refused", "famille", "expéditeur inconnu", 0})
	check("Banque", "mesh:famille x", 0, routed{"mesh_refused", "famille", "expéditeur inconnu", 0})
	check("+687000001", "mesh: x", 0, routed{"mesh_refused", "", "canal manquant", 0})
	check("+687000001", "mesh:famille   ", 0, routed{"mesh_refused", "famille", "texte vide", 0})
	check("+687000001", "mesh:famille avant", 2*time.Hour, routed{"mesh_refused", "famille", "transfert inactif", 0})

	list, _ := queryMeshMessages(st.db, `ORDER BY id`)
	if len(list) != 2 || list[0].Text != "Jeanne Fictive : Tu es bien arrivé ?" || list[0].Origin != "sms" ||
		list[0].InboxID == nil || list[1].Text != "marie : Route coupée au col" {
		t.Fatalf("%+v", list)
	}

	// The copy of the node's channels refuses early; an empty copy queues.
	_, err := st.change(func(tx *sql.Tx, _ func(event)) error {
		return replaceMeshChannels(tx, channelsFromNode(newSimNode().channels, 0, st.now()))
	})
	if err != nil {
		t.Fatal(err)
	}
	st.setMeshRight("@famille", "ancien", true)
	check("+687000001", "mesh:ancien x", 0, routed{"mesh_refused", "ancien", "canal inconnu du nœud", 0})

	long := strings.Repeat("Le col est fermé depuis ce matin, la route est coupée. ", 20)
	_, got := receive(t, e, st, "+687000001", "mesh:famille "+long, 0)
	if len(got) != 2 || got[0] != (routed{"mesh_enqueued", "famille", "", 3}) || got[1].name != "mesh_truncated" ||
		got[1].count == 0 || !strings.Contains(got[1].cause, "mesh.max_parts = 3") {
		t.Fatalf("troncature : %+v", got)
	}

	// A known SMS (same fingerprint) is never queued again.
	n, _ := st.meshCounts()
	if _, isNew, _ := st.insertReceived("tel2", "autre", "+687000001", e.clock.now(), "mesh:famille Tu es bien arrivé ?"); isNew {
		t.Fatal("SMS connu pris pour nouveau")
	}
	if m, _ := st.meshCounts(); m.Pending != n.Pending {
		t.Fatal("remis en file")
	}

	// Inactive, or past the deadline.
	putSetting(st.db, meshUntilS, ts(e.clock.now().Add(-time.Minute)))
	check("+687000001", "mesh:famille après", 0, routed{"mesh_refused", "famille", "transfert inactif", 0})
	putSetting(st.db, meshUntilS, "")
	putSetting(st.db, meshEnabledS, "")
	check("+687000001", "mesh:famille éteint", 0, routed{"mesh_refused", "famille", "transfert inactif", 0})

	// No name, number or text in the events (SC-003).
	rows, _ := st.db.Query(`SELECT coalesce(cause, '') FROM event WHERE name LIKE 'mesh_%'`)
	defer rows.Close()
	for rows.Next() {
		var c string
		rows.Scan(&c)
		for _, bad := range []string{"Jeanne", "+687", "col", "arrivé"} {
			if strings.Contains(c, bad) {
				t.Errorf("cause %q contient %q", c, bad)
			}
		}
	}
}
