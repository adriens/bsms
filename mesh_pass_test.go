package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"
)

// meshPassEnv is a database whose mesh.node is a fake node; the spacing
// waits move the test clock.
func meshPassEnv(t *testing.T) (*testEnv, *store, *simNode) {
	t.Helper()
	shortMeshDelays(t)
	e := newTestEnv(t)
	st := e.open()
	n, addr := startSimNode(t)
	if err := putSetting(st.db, meshNodeS, addr); err != nil {
		t.Fatal(err)
	}
	var slept []time.Duration
	sleep := meshSleep
	meshSleep = func(_ context.Context, d time.Duration) error {
		slept = append(slept, d)
		e.clock.add(d)
		return nil
	}
	t.Cleanup(func() { meshSleep = sleep })
	return e, st, n
}

func queueMesh(t *testing.T, st *store, channel string, chunks ...string) int64 {
	t.Helper()
	var batch int64
	_, err := st.change(func(tx *sql.Tx, _ func(event)) error {
		var err error
		batch, err = enqueueMesh(tx, "send", 0, channel, chunks, st.now(), 6*time.Hour)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return batch
}

func meshStates(t *testing.T, st *store) map[string]int {
	t.Helper()
	list, err := queryMeshMessages(st.db, `ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, m := range list {
		out[m.State]++
	}
	return out
}

func countEvents(t *testing.T, st *store, name string) int {
	t.Helper()
	var n int
	if err := st.db.QueryRow(`SELECT count(*) FROM event WHERE name = ?`, name).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestMeshPassSends(t *testing.T) {
	e, st, n := meshPassEnv(t)
	queueMesh(t, st, "pub", "bonjour")
	b := queueMesh(t, st, "famille", "1/2 un", "2/2 deux")
	start := e.clock.now()
	r, err := st.meshPass(context.Background())
	if err != nil || r.Err != nil {
		t.Fatal(err, r.Err)
	}
	if r.Sent != 3 || r.Pending != 0 || r.Node != "!0000000a" {
		t.Fatalf("%+v", r)
	}
	p := n.packets()
	if len(p) != 3 || p[0].Channel != 0 || p[1].Channel != 1 || string(p[2].Payload) != "2/2 deux" {
		t.Fatalf("%+v", p)
	}
	if got := e.clock.now().Sub(start); got != 20*time.Second {
		t.Fatalf("espacement : %v", got)
	}
	if ch, _ := st.meshChannels(); len(ch) != 3 || ch[1].Key != "famille" {
		t.Fatalf("copie : %+v", ch)
	}
	list, _ := st.meshBatch(b)
	if list[0].State != "sent" || list[0].Attempts != 1 || list[0].SentAt == nil || list[0].PacketID == 0 {
		t.Fatalf("%+v", list[0])
	}
	if countEvents(t, st, "mesh_sent") != 3 || countEvents(t, st, "mesh_node_back") != 0 {
		t.Fatal("événements")
	}
	// The next text waits mesh.spacing after the last one.
	queueMesh(t, st, "pub", "encore")
	e.clock.add(4 * time.Second)
	st.meshPass(context.Background())
	if got := e.clock.now().Sub(start); got != 30*time.Second {
		t.Fatalf("espacement après une passe : %v", got)
	}
	waitUntil(t, "2 sessions, 2 disconnect", func() bool { s, d := n.counts(); return s == 2 && d == 2 })
}

func TestMeshPassSweep(t *testing.T) {
	e, st, n := meshPassEnv(t)
	queueMesh(t, st, "pub", "a")
	st.db.Exec(`UPDATE mesh_message SET state = 'sending'`)
	queueMesh(t, st, "pub", "1/2 b", "2/2 b")
	e.clock.add(6 * time.Hour)
	queueMesh(t, st, "pub", "c")
	r, err := st.meshPass(context.Background())
	if err != nil || r.Unknown != 1 || r.Expired != 2 || r.Sent != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	if countEvents(t, st, "mesh_expired") != 1 || countEvents(t, st, "mesh_unknown") != 1 {
		t.Fatal("un événement par texte expiré, un par morceau inconnu")
	}
	if p := n.packets(); len(p) != 1 || string(p[0].Payload) != "c" {
		t.Fatalf("%+v", p)
	}
}

func TestMeshPassRate(t *testing.T) {
	e, st, _ := meshPassEnv(t)
	putSetting(st.db, meshRateS, "2")
	queueMesh(t, st, "pub", "1/3 a", "2/3 b", "3/3 c")
	r, err := st.meshPass(context.Background())
	if err != nil || r.Sent != 2 || r.Pending != 1 || r.ResumeAt.IsZero() {
		t.Fatalf("%+v %v", r, err)
	}
	r, _ = st.meshPass(context.Background())
	if r.Sent != 0 || r.Node != "" || countEvents(t, st, "mesh_rate_limited") != 1 {
		t.Fatalf("un seul mesh_rate_limited par blocage, sans session : %+v", r)
	}
	e.clock.add(time.Hour)
	r, _ = st.meshPass(context.Background())
	if r.Sent != 1 || countEvents(t, st, "mesh_resumed") != 1 {
		t.Fatalf("reprise : %+v", r)
	}
}

func TestMeshPassNode(t *testing.T) {
	_, st, n := meshPassEnv(t)
	queueMesh(t, st, "pub", "a")
	n.close()
	for range 2 {
		r, err := st.meshPass(context.Background())
		var u meshUnreachableError
		if err != nil || !errors.As(r.Err, &u) || r.Pending != 1 {
			t.Fatalf("%+v %v", r, err)
		}
	}
	if countEvents(t, st, "mesh_node_lost") != 1 || meshStates(t, st)["pending"] != 1 {
		t.Fatal("mesh_node_lost au premier échec seulement, morceau en attente")
	}
	_, addr := startSimNode(t)
	putSetting(st.db, meshNodeS, addr)
	if r, _ := st.meshPass(context.Background()); r.Sent != 1 || countEvents(t, st, "mesh_node_back") != 1 {
		t.Fatalf("retour : %+v", r)
	}

	putSetting(st.db, meshNodeS, "")
	queueMesh(t, st, "pub", "b")
	if _, err := st.meshPass(context.Background()); !errors.Is(err, errMeshNoNode) {
		t.Fatal(err)
	}
}

func TestMeshPassOutcomes(t *testing.T) {
	_, st, n := meshPassEnv(t)
	queueMesh(t, st, "ancien", "1/2 a", "2/2 a")
	queueMesh(t, st, "pub", "b")
	n.set(func(n *simNode) { n.Res = 1 })
	r, err := st.meshPass(context.Background())
	if err != nil || r.Refused != 2 || r.Sent != 0 || r.Pending != 1 || countEvents(t, st, "mesh_refused") != 1 {
		t.Fatalf("canal disparu, refus du nœud : %+v %v", r, err)
	}
	n.set(func(n *simNode) { n.Res, n.CutAfterWrite = 0, true })
	queueMesh(t, st, "pub", "c")
	r, _ = st.meshPass(context.Background())
	if r.Unknown != 1 || r.Pending != 1 || r.Err == nil {
		t.Fatalf("coupure : %+v", r)
	}
	list, _ := queryMeshMessages(st.db, `WHERE state = 'unknown'`)
	if len(list) != 1 || list[0].Text != "b" || list[0].Attempts != 2 {
		t.Fatalf("%+v", list)
	}
	n.set(func(n *simNode) { n.CutAfterWrite = false })
	if r, _ = st.meshPass(context.Background()); r.Sent != 1 {
		t.Fatalf("jamais renvoyé, le suivant part : %+v", r)
	}
	if got := meshStates(t, st); got["unknown"] != 1 || got["sent"] != 1 || got["refused"] != 2 {
		t.Fatal(got)
	}
}

func TestMeshPassLock(t *testing.T) {
	e, st, _ := meshPassEnv(t)
	release, err := acquireMeshLock(context.Background(), e.db)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := st.meshPass(ctx); !errors.Is(err, errMeshBusy) {
		t.Fatal(err)
	}
}

func TestMeshPassDemo(t *testing.T) {
	_, st, n := meshPassEnv(t)
	st.demo = true
	putSetting(st.db, meshNodeS, "/dev/inexistant")
	queueMesh(t, st, "famille", "a")
	if r, err := st.meshPass(context.Background()); err != nil || r.Sent != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	if len(n.packets()) != 0 {
		t.Fatal("la démo a parlé au nœud réglé")
	}
}

// lastEvent returns the latest event of that name.
func lastEvent(t *testing.T, st *store, name string) event {
	t.Helper()
	list, err := st.events(eventFilter{Names: []string{name}, Limit: 1})
	if err != nil || len(list) == 0 {
		t.Fatalf("%s absent : %v", name, err)
	}
	return list[0]
}

func queueDirect(t *testing.T, st *store, q meshQueued, chunks ...string) int64 {
	t.Helper()
	q.Channel = meshDirect
	var batch int64
	_, err := st.change(func(tx *sql.Tx, _ func(event)) error {
		var err error
		batch, err = enqueueMeshMsg(tx, q, chunks, st.now(), 6*time.Hour)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return batch
}

// directEnv is a mesh pass whose fake node knows the trusted node !0000000b.
func directEnv(t *testing.T) (*testEnv, *store, *simNode) {
	t.Helper()
	e, st, n := meshPassEnv(t)
	n.setNodes(meshNodeInfo{Num: 0x0b, LongName: "Poche", PublicKey: simKey(0x0b)})
	trustNode(t, st, 0x0b, "Poche")
	return e, st, n
}

func TestMeshPassAcks(t *testing.T) {
	_, st, n := directEnv(t)
	putSetting(st.db, meshRateS, "1")
	queueMesh(t, st, "pub", "a")
	queueDirect(t, st, meshQueued{Origin: "ack", Dest: 0x0b, ReplyTo: 77, Emoji: true}, "⏳")
	queueDirect(t, st, meshQueued{Origin: "ack", Dest: 0x0b, ReplyTo: 78}, "bsms : refusé")
	r, err := st.meshPass(context.Background())
	if err != nil || r.Sent != 3 || r.Pending != 0 {
		t.Fatalf("accusés hors débit : %+v %v", r, err)
	}
	p := n.packets()
	if len(p) != 3 || p[0].To != 0x0b || p[0].ReplyID != 77 || p[0].Emoji == 0 || !p[0].PKIEncrypted ||
		!p[0].WantAck || p[1].ReplyID != 78 || p[1].Emoji != 0 || string(p[2].Payload) != "a" {
		t.Fatalf("accusés d'abord : %+v", p)
	}
	list, _ := queryMeshMessages(st.db, `WHERE state = 'sent' ORDER BY sent_at, id`)
	for i := 1; i < len(list); i++ {
		if d := list[i].SentAt.Sub(list[0].SentAt.Time); d < time.Duration(i)*defaultMeshSpacing {
			t.Fatalf("espacement des accusés : %v", d)
		}
	}
	if e := lastEvent(t, st, "mesh_sent"); e.Node != "" {
		t.Fatalf("morceau de canal : %+v", e)
	}

	queueMesh(t, st, "pub", "b")
	queueDirect(t, st, meshQueued{Origin: "ack", Dest: 0x0b, ReplyTo: 79, Emoji: true}, "✅")
	r, err = st.meshPass(context.Background())
	if err != nil || r.Sent != 1 || r.Pending != 1 || r.ResumeAt.IsZero() {
		t.Fatalf("débit atteint, l'accusé part quand même : %+v %v", r, err)
	}
	if c, _ := st.meshCounts(); c.SentHour != 1 {
		t.Fatalf("les accusés ne comptent pas : %+v", c)
	}
}

func TestMeshPassDirect(t *testing.T) {
	_, st, n := directEnv(t)
	queueDirect(t, st, meshQueued{Origin: "sms", InboxID: 0, Dest: 0x0b}, "1/2 a", "2/2 b")
	r, err := st.meshPass(context.Background())
	if err != nil || r.Sent != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	p := n.packets()
	if len(p) != 2 || p[0].To != 0x0b || p[0].Channel != 0 || !bytes.Equal(p[0].PublicKey, simKey(0x0b)) {
		t.Fatalf("%+v", p)
	}
	if e := lastEvent(t, st, "mesh_sent"); e.Node != "!0000000b" || e.Channel != meshDirect {
		t.Fatalf("%+v", e)
	}

	n.set(func(n *simNode) { n.PKIError = meshPKIFailed })
	queueDirect(t, st, meshQueued{Origin: "sms", Dest: 0x0b}, "c")
	r, err = st.meshPass(context.Background())
	if err != nil || r.Refused != 1 || r.Pending != 0 {
		t.Fatalf("clé refusée : %+v %v", r, err)
	}
	list, _ := queryMeshMessages(st.db, `WHERE state = 'refused'`)
	if len(list) != 1 || list[0].Cause == nil || *list[0].Cause != meshKeyCause || countEvents(t, st, "mesh_refused") != 1 {
		t.Fatalf("%+v", list)
	}
	n.set(func(n *simNode) { n.PKIError = 0 })
	if r, _ = st.meshPass(context.Background()); r.Sent != 0 || len(n.packets()) != 2 {
		t.Fatalf("jamais renvoyé : %+v", r)
	}

	queueDirect(t, st, meshQueued{Origin: "sms", Dest: 0x00de0001}, "d")
	r, err = st.meshPass(context.Background())
	if err != nil || r.Sent != 0 || r.Pending != 0 || meshStates(t, st)["cancelled"] != 1 || len(n.packets()) != 2 {
		t.Fatalf("nœud sans confiance : %+v %v %v", r, err, meshStates(t, st))
	}
	if e := lastEvent(t, st, "mesh_cancelled"); e.Node != "!00de0001" || e.Cause != "nœud retiré de la confiance" {
		t.Fatalf("%+v", e)
	}
}

func TestMeshPurgeDirect(t *testing.T) {
	e, st, _ := directEnv(t)
	putSetting(st.db, meshReplyWindowS, "72h")
	queueMesh(t, st, "pub", "a")
	queueDirect(t, st, meshQueued{Origin: "sms", Dest: 0x0b}, "b")
	queueDirect(t, st, meshQueued{Origin: "ack", Dest: 0x0b, ReplyTo: 7}, "c")
	if r, err := st.meshPass(context.Background()); err != nil || r.Sent != 3 {
		t.Fatalf("%+v %v", r, err)
	}
	var rx int64
	if err := st.db.QueryRow(`INSERT INTO mesh_rx (node, packet_id, pki, received_at, result)
		VALUES (11, 5, 1, ?, 'queued') RETURNING id`, ts(st.now())).Scan(&rx); err != nil {
		t.Fatal(err)
	}
	id := enqueue(t, st, "+687000001", low).ID
	if _, err := st.db.Exec(`UPDATE sms SET mesh_rx_id = ? WHERE id = ?`, rx, id); err != nil {
		t.Fatal(err)
	}
	st.retention = time.Hour
	e.clock.add(2 * time.Hour)
	if err := st.cleanup(); err != nil {
		t.Fatal(err)
	}
	list, _ := queryMeshMessages(st.db, `ORDER BY id`)
	if len(list) != 1 || list[0].Text != "b" {
		t.Fatalf("morceau direct gardé la fenêtre de réponse : %+v", list)
	}
	var n int
	var link sql.NullInt64
	st.db.QueryRow(`SELECT count(*) FROM mesh_rx`).Scan(&n)
	st.db.QueryRow(`SELECT mesh_rx_id FROM sms WHERE id = ?`, id).Scan(&link)
	if n != 0 || link.Valid {
		t.Fatalf("mesh_rx purgé : %d %v", n, link)
	}
	e.clock.add(72 * time.Hour)
	st.cleanup()
	if got := meshStates(t, st); len(got) != 0 {
		t.Fatal(got)
	}
}
