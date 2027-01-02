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
	check("+687000001", "mesh: x", 0, routed{"mesh_refused", "direct", "expéditeur sans droit au direct", 0})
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

// meshDirectQueued returns "node text" for each direct chunk queued after
// the chunk id after.
func meshDirectQueued(t *testing.T, st *store, after int64) []string {
	t.Helper()
	list, err := queryMeshMessages(st.db, `WHERE id > ? AND channel = 'direct' ORDER BY id`, after)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range list {
		if m.Dest == nil || m.Origin != "sms" || m.InboxID == nil {
			t.Fatalf("%+v", m)
		}
		out = append(out, meshNodeID(*m.Dest)+" "+m.Text)
	}
	return out
}

// 027: mesh: and mesh:direct go to each trusted node (research.md R12).
func TestMeshRouteDirect(t *testing.T) {
	e, st := meshRouteEnv(t)
	check := func(from, text string, want ...routed) []string {
		t.Helper()
		last, _ := st.lastMeshID()
		_, got := receive(t, e, st, from, text, 0)
		if len(got) != len(want) {
			t.Fatalf("%q : %+v", text, got)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%q : %+v, attendu %+v", text, got[i], want[i])
			}
		}
		return meshDirectQueued(t, st, last)
	}
	refused := func(cause string) routed { return routed{"mesh_refused", meshDirect, cause, 0} }
	queued := func(count int) routed { return routed{"mesh_enqueued", meshDirect, "", count} }

	check("+687000001", "mesh: Tu es là ?", refused("expéditeur sans droit au direct"))
	st.setMeshRight("jeanne", "direct", true)
	check("+687000001", "mesh: Tu es là ??", refused("aucun nœud de confiance"))
	trustNode(t, st, 0x0b, "Poche")
	trustNode(t, st, 0x00de0001, "Vieux")

	// Replies off (the default): the forward does not depend on them.
	if v, _ := getSetting(st.db, meshRepliesS); v == "true" {
		t.Fatal(v)
	}
	got := check("+687000001", "mesh: Tu es bien arrivé ?", queued(1), queued(1))
	if len(got) != 2 || got[0] != "!0000000b Jeanne Fictive : Tu es bien arrivé ?" ||
		got[1] != "!00de0001 Jeanne Fictive : Tu es bien arrivé ?" {
		t.Fatalf("%q", got)
	}
	var nodes []string
	rows, _ := st.db.Query(`SELECT coalesce(node, '') FROM event WHERE name = 'mesh_enqueued' ORDER BY seq`)
	for rows.Next() {
		var n string
		rows.Scan(&n)
		nodes = append(nodes, n)
	}
	rows.Close()
	if strings.Join(nodes, " ") != "!0000000b !00de0001" {
		t.Fatalf("node des événements : %q", nodes)
	}
	if got := check("+687000001", "MESH:Direct  Salut", queued(1), queued(1)); len(got) != 2 ||
		got[0] != "!0000000b Jeanne Fictive : Salut" {
		t.Fatalf("%q", got)
	}
	long := strings.Repeat("Le col est fermé depuis ce matin, la route est coupée. ", 8)
	if got := check("+687000001", "mesh: "+long, queued(3), queued(3)); len(got) != 6 ||
		!strings.HasPrefix(got[0], "!0000000b 1/3 Jeanne Fictive : ") || !strings.HasPrefix(got[5], "!00de0001 3/3 ") {
		t.Fatalf("%q", got)
	}
	check("+687000001", "mesh:   ", refused("texte vide"))
	check("+687000099", "mesh: x", refused("expéditeur inconnu"))

	// A right inherited from a group.
	check("+687000003", "mesh:direct y", refused("expéditeur sans droit au direct"))
	st.setMeshRight("@famille", "direct", true)
	if got := check("+687000003", "mesh:direct x", queued(1), queued(1)); len(got) != 2 ||
		got[1] != "!00de0001 marie : x" {
		t.Fatalf("%q", got)
	}

	// The channels of 025 are unchanged.
	check("+687000001", "mesh:famille x", routed{"mesh_enqueued", "famille", "", 1})

	putSetting(st.db, meshEnabledS, "")
	check("+687000001", "mesh: z", refused("transfert désactivé"))
}

// 027 T023: mesh:stop cuts the replies, from a contact with the direct
// right only; it is never forwarded nor confirmed (research.md R8, R12).
func TestMeshStop(t *testing.T) {
	e, st := meshRouteEnv(t)
	trustNode(t, st, 0x0b, "Poche")
	check := func(from, text string, want ...routed) {
		t.Helper()
		last, _ := st.lastMeshID()
		_, got := receive(t, e, st, from, text, 0)
		if len(got) != len(want) {
			t.Fatalf("%q : %+v", text, got)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%q : %+v, attendu %+v", text, got[i], want[i])
			}
		}
		if q := meshDirectQueued(t, st, last); len(q) != 0 {
			t.Fatalf("%q transféré : %q", text, q)
		}
	}
	on := func() {
		t.Helper()
		if err := putSetting(st.db, meshRepliesS, "true"); err != nil {
			t.Fatal(err)
		}
	}
	cfg := func() meshConfig {
		c, err := loadMeshConfig(st.db)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	on()
	check("+687000099", "mesh:stop", routed{"mesh_stop_refused", "", "expéditeur inconnu", 0})
	check("+687000001", "mesh:stop", routed{"mesh_stop_refused", "", "expéditeur sans droit au direct", 0})
	check("+687000001", "mesh:stop merci", routed{"mesh_refused", "stop", "nom réservé", 0})
	if !cfg().Replies {
		t.Fatal("coupé sans droit")
	}
	if ev := lastEvent(t, st, "mesh_stop_refused"); ev.Level != "warn" {
		t.Fatalf("%+v", ev)
	}

	// A right inherited from @famille is enough; case and spaces ignored.
	st.setMeshRight("@famille", meshDirect, true)
	id, _ := receive(t, e, st, "+687000003", "  MESH:Stop  ", 0)
	c := cfg()
	ev := lastEvent(t, st, "mesh_replies_off")
	marie, _ := st.getContact("marie")
	if c.Replies || c.RepliesCause != "stop" || c.RepliesBy != marie.ID || !c.RepliesAt.Equal(e.clock.now()) ||
		ev.ID != id || ev.Level != "error" || ev.Cause != "mesh:stop" {
		t.Fatalf("%+v %+v", c, ev)
	}
	var leak int
	st.db.QueryRow(`SELECT count(*) FROM event WHERE cause LIKE '%marie%' OR cause LIKE '%687%'`).Scan(&leak)
	if leak != 0 {
		t.Fatal("contact dans le journal")
	}
	var replies int
	st.db.QueryRow(`SELECT count(*) FROM sms`).Scan(&replies)
	if replies != 0 {
		t.Fatal("confirmé par SMS")
	}
	// Already off: nothing more to cut.
	check("+687000001", "mesh:stop\n")
	if countEvents(t, st, "mesh_replies_off") != 1 {
		t.Fatal("coupé deux fois")
	}
	// Off by the transfer itself: still cut, even when mesh off.
	on()
	putSetting(st.db, meshEnabledS, "")
	check("+687000001", "mesh:STOP", routed{"mesh_replies_off", "", "mesh:stop", 0})
	if c := cfg(); c.Replies || c.RepliesCause != "stop" {
		t.Fatalf("%+v", c)
	}
}

// 027 T023: stop is a reserved name; direct is the direct right.
func TestMeshReservedNames(t *testing.T) {
	e, st := meshRouteEnv(t)
	_, errOut, code := e.run(&fakePhone{}, nil, "mesh", "allow", "jeanne", "Stop")
	if code != 2 || !strings.Contains(errOut, "nom réservé") {
		t.Fatalf("%d %q", code, errOut)
	}
	if ok, _ := meshAllowed(st.db, 1, "stop"); ok {
		t.Fatal("droit stop")
	}
	if c := (meshChannel{Index: 3, Key: "direct", Name: "direct"}); !c.reserved() {
		t.Fatal("direct non réservé")
	}
	if c := (meshChannel{Index: 4, Key: "stop", Name: "STOP"}); !c.reserved() {
		t.Fatal("stop non réservé")
	}
	if c := (meshChannel{Index: 2, Key: "famille"}); c.reserved() {
		t.Fatal("famille réservé")
	}
}
