package main

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"
)

// meshReplyEnv is a book with replies on: jeanne has the direct right,
// !0000000b is trusted.
func meshReplyEnv(t *testing.T) (*testEnv, *store) {
	t.Helper()
	e, st := meshRouteEnv(t)
	if err := putSetting(st.db, meshRepliesS, "true"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.setMeshRight("jeanne", meshDirect, true); err != nil {
		t.Fatal(err)
	}
	trustNode(t, st, 0x0b, "Poche")
	return e, st
}

// forwarded receives the SMS "mesh: text" from number and marks its direct
// chunks sent; it returns the packet ids of the chunks sent to node.
func forwarded(t *testing.T, e *testEnv, st *store, number, text string, node uint32) []uint32 {
	t.Helper()
	after, err := st.lastMeshID()
	if err != nil {
		t.Fatal(err)
	}
	receive(t, e, st, number, "mesh: "+text, 0)
	if _, err := st.db.Exec(`UPDATE mesh_message SET state = 'sent', sent_at = ?, packet_id = 5000 + id
		WHERE id > ? AND origin = 'sms'`, ts(st.now()), after); err != nil {
		t.Fatal(err)
	}
	var ids []uint32
	rows, err := st.db.Query(`SELECT packet_id FROM mesh_message WHERE id > ? AND dest = ? ORDER BY id`, after, node)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id uint32
		rows.Scan(&id)
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		t.Fatalf("rien transféré à %s", meshNodeID(node))
	}
	return ids
}

// dmFrom is a direct message of !0000000b to bsms, encrypted with its key.
func dmFrom(id, reply uint32, text string) meshPacket {
	return meshPacket{From: 0x0b, To: 0x0a, ID: id, Portnum: meshTextPort, Payload: []byte(text), PKIEncrypted: true,
		PublicKey: simKey(0x0b), ReplyID: reply}
}

type rxRow struct {
	ID          int64
	Node        uint32
	Packet      uint32
	Reply       sql.NullInt64
	Result, Ack string
	Cause       sql.NullString
	Batch, SMS  sql.NullInt64
	PKI         int
}

func rxRows(t *testing.T, st *store) []rxRow {
	t.Helper()
	rows, err := st.db.Query(`SELECT id, node, packet_id, reply_id, result, ack, cause, batch, sms_id, pki FROM mesh_rx ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []rxRow
	for rows.Next() {
		var r rxRow
		if err := rows.Scan(&r.ID, &r.Node, &r.Packet, &r.Reply, &r.Result, &r.Ack, &r.Cause, &r.Batch, &r.SMS, &r.PKI); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

// acksQueued lists the acks queued: "reply_to emoji|text".
func acksQueued(t *testing.T, st *store) []string {
	t.Helper()
	list, err := queryMeshMessages(st.db, `WHERE origin = 'ack' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range list {
		if m.Dest == nil || m.ReplyTo == nil || m.Channel != meshDirect {
			t.Fatalf("%+v", m)
		}
		kind := "texte"
		if m.Emoji {
			kind = "emoji"
		}
		out = append(out, fmt.Sprintf("%s %d %s %s", meshNodeID(*m.Dest), *m.ReplyTo, kind, m.Text))
	}
	return out
}

func smsTotal(t *testing.T, st *store) int {
	t.Helper()
	var n int
	if err := st.db.QueryRow(`SELECT count(*) FROM sms`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// 027 T014: only an authenticated direct message of a trusted node counts
// (research.md R2).
func TestMeshReceiveAuth(t *testing.T) {
	e, st := meshReplyEnv(t)
	sent := forwarded(t, e, st, "+687000001", "Tu es bien arrivé ?", 0x0b)
	putMeshNodes(t, st, 0x0a, meshNodeInfo{Num: 0x00de0001, LongName: "Vieux", PublicKey: simKey(0x00de0001)})
	rx := func(p meshPacket) {
		t.Helper()
		if err := st.meshReceive(0x0a, p); err != nil {
			t.Fatal(err)
		}
	}
	quiet := func(what string) {
		t.Helper()
		var n int
		st.db.QueryRow(`SELECT count(*) FROM event WHERE name LIKE 'mesh_rx%' OR name = 'mesh_ack_sent'`).Scan(&n)
		if n != 0 || len(rxRows(t, st)) != 0 || len(acksQueued(t, st)) != 0 || smsTotal(t, st) != 0 {
			t.Fatalf("%s : %d événements, %d lignes, %v", what, n, len(rxRows(t, st)), acksQueued(t, st))
		}
	}

	// Ignored without an event: a channel, another node, an echo.
	p := dmFrom(1, sent[0], "oui")
	p.To = 0xffffffff
	rx(p)
	p = dmFrom(2, sent[0], "oui")
	p.To = 0x0c
	rx(p)
	p = dmFrom(3, sent[0], "oui")
	p.From = 0x0a
	rx(p)
	p = dmFrom(4, sent[0], "oui")
	p.Portnum = 3
	rx(p)
	quiet("ignoré")

	for i, c := range []struct {
		mod   func(*meshPacket)
		cause string
	}{
		{func(p *meshPacket) { p.PKIEncrypted = false }, "non chiffré"},
		{func(p *meshPacket) { p.PublicKey = nil }, "non chiffré"},
		{func(p *meshPacket) { p.PublicKey = simKey(0x0b)[:31] }, "non chiffré"},
		{func(p *meshPacket) { p.From, p.PublicKey = 0x00de0001, simKey(0x00de0001) }, "nœud non autorisé"},
		{func(p *meshPacket) { p.PublicKey = simKey(0x0c) }, "clé changée, refaire bsms mesh trust"},
	} {
		before := countEvents(t, st, "mesh_rx_rejected")
		p := dmFrom(uint32(10+i), sent[0], "oui")
		c.mod(&p)
		rx(p)
		if countEvents(t, st, "mesh_rx_rejected") != before+1 {
			t.Fatalf("%d : pas de rejet", i)
		}
		ev := lastEvent(t, st, "mesh_rx_rejected")
		if ev.Cause != c.cause || ev.Node != meshNodeID(p.From) || ev.Level != "warn" {
			t.Fatalf("%d : %+v", i, ev)
		}
		if len(rxRows(t, st)) != 0 || len(acksQueued(t, st)) != 0 || smsTotal(t, st) != 0 {
			t.Fatalf("%d : écrit", i)
		}
	}
}

// 027 T015: the reply designates its SMS, the contact is checked today
// (research.md R5).
func TestMeshReceiveRecognition(t *testing.T) {
	e, st := meshReplyEnv(t)
	trustNode(t, st, 0x0c, "Voiture")
	one := forwarded(t, e, st, "+687000001", "Tu es bien arrivé ?", 0x0b)
	three := forwarded(t, e, st, "+687000001", strings.Repeat("Une longue histoire. ", 20), 0x0b)
	if len(one) != 1 || len(three) < 2 {
		t.Fatalf("%v %v", one, three)
	}
	other := forwarded(t, e, st, "+687000001", "Et toi ?", 0x0c)
	var id uint32 = 100
	accept := func(reply uint32, text string) {
		t.Helper()
		id++
		if err := st.meshReceive(0x0a, dmFrom(id, reply, text)); err != nil {
			t.Fatal(err)
		}
		var number, got string
		if err := st.db.QueryRow(`SELECT s.number, s.text FROM sms s JOIN mesh_rx r ON r.sms_id = s.id
			WHERE r.packet_id = ? AND r.node = 11`, id).Scan(&number, &got); err != nil {
			t.Fatalf("%d : %v", id, err)
		}
		if number != "+687000001" || got != text {
			t.Fatalf("%q %q", number, got)
		}
	}
	accept(one[0], "Oui, bien arrivé")
	accept(three[1], "Oui pour la 2e partie")
	accept(one[0], "mesh: tel quel")

	refuse := func(reply uint32, text, cause string) {
		t.Helper()
		id++
		sms := smsTotal(t, st)
		if err := st.meshReceive(0x0a, dmFrom(id, reply, text)); err != nil {
			t.Fatal(err)
		}
		if smsTotal(t, st) != sms {
			t.Fatalf("%s : SMS mis en file", cause)
		}
		rows := rxRows(t, st)
		r := rows[len(rows)-1]
		if r.Packet != id || r.Node != 0x0b || r.Result != "refused" || r.Cause.String != cause || r.SMS.Valid ||
			r.PKI != 1 || r.Ack != "none" || (reply != 0) != r.Reply.Valid {
			t.Fatalf("%s : %+v", cause, r)
		}
		ev := lastEvent(t, st, "mesh_rx_refused")
		if ev.Cause != cause || ev.Node != "!0000000b" || ev.Ref != r.ID || ev.Level != "warn" {
			t.Fatalf("%s : %+v", cause, ev)
		}
		acks := acksQueued(t, st)
		if want := fmt.Sprintf("!0000000b %d texte bsms : %s", id, cause); acks[len(acks)-1] != want {
			t.Fatalf("%q, attendu %q", acks[len(acks)-1], want)
		}
		ack := lastEvent(t, st, "mesh_ack_sent")
		if ack.Node != "!0000000b" || ack.Ref != r.ID || ack.State != "text" {
			t.Fatalf("%+v", ack)
		}
	}
	notReply := "réponds à un SMS transféré, dans les 24 h"
	refuse(0, "Coucou", notReply)
	refuse(999999, "Coucou", notReply)
	refuse(other[0], "Coucou", notReply)
	refuse(one[0], "", "texte vide")
	refuse(one[0], "  \n ", "texte vide")
	refuse(one[0], strings.Repeat("ŵ", 300), "texte trop long pour un SMS")

	// Too old for mesh.reply_window.
	if _, err := st.db.Exec(`UPDATE mesh_message SET sent_at = ? WHERE packet_id = ?`,
		ts(st.now().Add(-25*time.Hour)), three[0]); err != nil {
		t.Fatal(err)
	}
	refuse(three[0], "Trop tard", notReply)
	putSetting(st.db, meshReplyWindowS, "48h")
	refuse(999999, "Coucou", "réponds à un SMS transféré, dans les 48 h")
	accept(three[0], "Dans la fenêtre de 48 h")
	putSetting(st.db, meshReplyWindowS, "")

	// The right, the opt-out, the contact are those of today.
	st.setMeshRight("jeanne", meshDirect, false)
	refuse(one[0], "Sans droit", "contact sans droit au direct")
	st.setMeshRight("@famille", meshDirect, true)
	accept(one[0], "Droit du groupe")
	st.setMeshRight("@famille", meshDirect, false)

	st.setMeshRight("jean", meshDirect, true)
	fromJean := forwarded(t, e, st, "+687000002", "Tu viens ?", 0x0b)
	refuse(fromJean[0], "Oui", "contact désinscrit (STOP)")

	st.setMeshRight("marie", meshDirect, true)
	fromMarie := forwarded(t, e, st, "+687000003", "On mange ?", 0x0b)
	if _, err := st.removeContact("marie"); err != nil {
		t.Fatal(err)
	}
	refuse(fromMarie[0], "Oui", "contact introuvable")

	st.setMeshRight("jeanne", meshDirect, true)
	again := forwarded(t, e, st, "+687000001", "Tu dors ?", 0x0b)
	if _, err := st.db.Exec(`UPDATE contact SET number = '+687000009' WHERE alias = 'jeanne'`); err != nil {
		t.Fatal(err)
	}
	refuse(again[0], "Non", "contact introuvable")
	if _, err := st.db.Exec(`UPDATE contact SET number = '+687000001' WHERE alias = 'jeanne'`); err != nil {
		t.Fatal(err)
	}

	putSetting(st.db, meshRepliesS, "")
	refuse(one[0], "Coupé", "réponses désactivées")

	// No text, name or number in the journal.
	var leak int
	st.db.QueryRow(`SELECT count(*) FROM event WHERE name LIKE 'mesh_%' AND (cause LIKE '%Oui%' OR cause LIKE '%jeanne%'
		OR cause LIKE '%Jeanne%' OR cause LIKE '%687%')`).Scan(&leak)
	if leak != 0 {
		t.Fatalf("%d événements avec une donnée personnelle", leak)
	}
}

// 027 T016: the SMS is queued like bsms send, with ⏳ in the same
// transaction; a packet heard twice is one SMS (research.md R6, R7).
func TestMeshReceiveQueue(t *testing.T) {
	e, st := meshReplyEnv(t)
	sent := forwarded(t, e, st, "+687000001", "Tu es bien arrivé ?", 0x0b)
	var inbox int64
	st.db.QueryRow(`SELECT max(id) FROM inbox`).Scan(&inbox)
	if err := st.meshReceive(0x0a, dmFrom(77, sent[0], "Oui, merci !")); err != nil {
		t.Fatal(err)
	}
	rows := rxRows(t, st)
	var batch int64
	st.db.QueryRow(`SELECT batch FROM mesh_message WHERE packet_id = ?`, sent[0]).Scan(&batch)
	if len(rows) != 1 || rows[0].Result != "queued" || rows[0].Ack != "waiting" || rows[0].Batch.Int64 != batch ||
		!rows[0].SMS.Valid || rows[0].Cause.Valid || rows[0].Reply.Int64 != int64(sent[0]) || rows[0].PKI != 1 {
		t.Fatalf("%+v", rows)
	}
	r := rows[0]
	m, err := st.get(r.SMS.Int64)
	if err != nil {
		t.Fatal(err)
	}
	var rxID sql.NullInt64
	st.db.QueryRow(`SELECT mesh_rx_id FROM sms WHERE id = ?`, m.ID).Scan(&rxID)
	if m.Queue != "default" || m.Number != "+687000001" || m.Text != "Oui, merci !" || m.State != statePending ||
		m.Segments != 1 || m.Priority != low || !m.Deadline.Time.Equal(st.now().Add(24*time.Hour)) ||
		rxID.Int64 != r.ID {
		t.Fatalf("%+v %v", m, rxID)
	}
	if acks := acksQueued(t, st); len(acks) != 1 || acks[0] != "!0000000b 77 emoji ⏳" {
		t.Fatalf("%v", acks)
	}
	ev := lastEvent(t, st, "mesh_rx_queued")
	if ev.Node != "!0000000b" || ev.Ref != r.ID || ev.SMSID != m.ID || ev.ID != inbox {
		t.Fatalf("%+v", ev)
	}
	if ev := lastEvent(t, st, "enqueued"); ev.ID != m.ID {
		t.Fatalf("%+v", ev)
	}
	if ev := lastEvent(t, st, "mesh_ack_sent"); ev.Node != "!0000000b" || ev.Ref != r.ID || ev.State != "queued" {
		t.Fatalf("%+v", ev)
	}

	// The same packet again, then after reopening the base.
	dup := func() {
		t.Helper()
		before := countEvents(t, st, "mesh_rx_duplicate")
		if err := st.meshReceive(0x0a, dmFrom(77, sent[0], "Oui, merci !")); err != nil {
			t.Fatal(err)
		}
		ev := lastEvent(t, st, "mesh_rx_duplicate")
		if countEvents(t, st, "mesh_rx_duplicate") != before+1 || ev.Node != "!0000000b" || ev.Ref != r.ID {
			t.Fatalf("%+v", ev)
		}
		if smsTotal(t, st) != 1 || len(acksQueued(t, st)) != 1 || len(rxRows(t, st)) != 1 {
			t.Fatal("doublon traité")
		}
	}
	dup()
	st.Close()
	st = e.open()
	dup()
}

// 027 T018: ✅ or ❌ once the SMS born from the mesh has its result
// (research.md R9).
func TestMeshAckFinal(t *testing.T) {
	e, st := meshReplyEnv(t)
	sent := forwarded(t, e, st, "+687000001", "Tu es bien arrivé ?", 0x0b)
	final := func() {
		t.Helper()
		if err := st.meshAckFinal(); err != nil {
			t.Fatal(err)
		}
	}
	for i, c := range []struct {
		state, ack, event, text string
	}{
		{"sent", "✅", "accepted", ""},
		{"rejected", "❌", "failed", "refusé par le téléphone"},
		{"unknown", "❌", "failed", "résultat inconnu, vérifier avant de renvoyer"},
		{"expired", "❌", "failed", "échéance dépassée"},
		{"cancelled", "❌", "failed", "annulé"},
	} {
		id := uint32(200 + i)
		if err := st.meshReceive(0x0a, dmFrom(id, sent[0], "Réponse "+c.state)); err != nil {
			t.Fatal(err)
		}
		rows := rxRows(t, st)
		r := rows[len(rows)-1]
		acks := len(acksQueued(t, st))
		for _, s := range []string{"pending", "sending"} {
			st.db.Exec(`UPDATE sms SET state = ? WHERE id = ?`, s, r.SMS.Int64)
			final()
			if len(acksQueued(t, st)) != acks {
				t.Fatalf("%s : accusé pour %s", c.state, s)
			}
		}
		st.db.Exec(`UPDATE sms SET state = ? WHERE id = ?`, c.state, r.SMS.Int64)
		final()
		final()
		got := acksQueued(t, st)[acks:]
		want := []string{fmt.Sprintf("!0000000b %d emoji %s", id, c.ack)}
		if c.text != "" {
			want = append(want, fmt.Sprintf("!0000000b %d texte bsms : SMS à jeanne non envoyé (%s)", id, c.text))
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Fatalf("%s : %q", c.state, got)
		}
		rows = rxRows(t, st)
		if rows[len(rows)-1].Ack != "done" {
			t.Fatalf("%s : %+v", c.state, rows[len(rows)-1])
		}
		ev := lastEvent(t, st, "mesh_ack_sent")
		if ev.State != c.event || ev.Ref != r.ID || ev.Node != "!0000000b" || ev.Cause != "" {
			t.Fatalf("%s : %+v", c.state, ev)
		}
	}

	// A deleted SMS does not leave its ack waiting forever.
	if err := st.meshReceive(0x0a, dmFrom(300, sent[0], "Réponse supprimée")); err != nil {
		t.Fatal(err)
	}
	rows := rxRows(t, st)
	r := rows[len(rows)-1]
	acks := len(acksQueued(t, st))
	if _, err := st.db.Exec(`DELETE FROM sms WHERE id = ?`, r.SMS.Int64); err != nil {
		t.Fatal(err)
	}
	final()
	final()
	got := acksQueued(t, st)[acks:]
	want := "!0000000b 300 emoji ❌\n!0000000b 300 texte bsms : SMS à ce contact non envoyé (SMS supprimé)"
	if strings.Join(got, "\n") != want {
		t.Fatalf("supprimé : %q", got)
	}
	if rows = rxRows(t, st); rows[len(rows)-1].Ack != "done" || lastEvent(t, st, "mesh_ack_sent").State != "failed" {
		t.Fatalf("supprimé : %+v", rows[len(rows)-1])
	}
}

// 027 T022: 10 SMS born from the mesh per hour, 20 per 24 h; beyond the
// daily cap the replies are cut (research.md R8, SC-005).
func TestMeshReplyCaps(t *testing.T) {
	e, st := meshReplyEnv(t)
	sent := forwarded(t, e, st, "+687000001", "Tu es bien arrivé ?", 0x0b)
	id := uint32(100)
	reply := func() rxRow {
		t.Helper()
		id++
		if err := st.meshReceive(0x0a, dmFrom(id, sent[0], "Oui")); err != nil {
			t.Fatal(err)
		}
		rows := rxRows(t, st)
		return rows[len(rows)-1]
	}
	refused := func(cause, level string) {
		t.Helper()
		n := smsTotal(t, st)
		r := reply()
		ev := lastEvent(t, st, "mesh_rx_refused")
		acks := acksQueued(t, st)
		if r.Result != "refused" || r.Cause.String != cause || smsTotal(t, st) != n || ev.Ref != r.ID ||
			ev.Cause != cause || ev.Level != level || acks[len(acks)-1] != fmt.Sprintf("!0000000b %d texte bsms : %s", id, cause) {
			t.Fatalf("%q : %+v %+v %q", cause, r, ev, acks[len(acks)-1])
		}
	}
	accepted := func(n int) {
		t.Helper()
		for range n {
			if r := reply(); r.Result != "queued" {
				t.Fatalf("%+v", r)
			}
		}
	}
	accepted(10)
	refused("plafond horaire atteint", "warn")
	refused("plafond horaire atteint", "info")
	refused("plafond horaire atteint", "info")
	e.clock.add(61 * time.Minute)
	accepted(10)
	if countEvents(t, st, "mesh_replies_off") != 0 {
		t.Fatal("coupé trop tôt")
	}
	refused("réponses coupées (plafond du jour)", "warn")
	cfg, _ := loadMeshConfig(st.db)
	ev := lastEvent(t, st, "mesh_replies_off")
	if cfg.Replies || cfg.RepliesCause != "daily" || !cfg.RepliesAt.Equal(e.clock.now()) || cfg.RepliesBy != 0 ||
		ev.Level != "error" || ev.Cause != "plafond du jour" || smsTotal(t, st) != 20 {
		t.Fatalf("%+v %+v", cfg, ev)
	}
	refused("réponses coupées (plafond du jour)", "warn")
	if countEvents(t, st, "mesh_replies_off") != 1 {
		t.Fatal("coupé deux fois")
	}

	// Only bsms mesh on --replies turns them on again.
	if _, _, code := e.run(&fakePhone{}, nil, "mesh", "on", "--replies"); code != 0 {
		t.Fatal(code)
	}
	if cfg, _ = loadMeshConfig(st.db); !cfg.Replies || cfg.RepliesCause != "" {
		t.Fatalf("%+v", cfg)
	}
}
