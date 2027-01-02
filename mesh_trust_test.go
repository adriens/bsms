package main

import (
	"bytes"
	"database/sql"
	"strings"
	"testing"
	"time"
)

// putMeshNodes writes the copy of the NodeDB, as a session does; own is the
// node of bsms.
func putMeshNodes(t *testing.T, st *store, own uint32, list ...meshNodeInfo) {
	t.Helper()
	if _, err := st.change(func(tx *sql.Tx, _ func(event)) error {
		return replaceMeshNodes(tx, own, list, st.now())
	}); err != nil {
		t.Fatal(err)
	}
}

// trustNode makes num a trusted node with the key of the fake node.
func trustNode(t *testing.T, st *store, num uint32, name string) {
	t.Helper()
	putMeshNodes(t, st, 0x0a, meshNodeInfo{Num: num, LongName: name, PublicKey: simKey(num)})
	if _, err := st.meshTrust(num, 0x0a); err != nil {
		t.Fatal(err)
	}
}

func TestMeshNodes(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	putMeshNodes(t, st, 0x0a,
		meshNodeInfo{Num: 0x0a, LongName: "bsms", PublicKey: simKey(0x0a)},
		meshNodeInfo{Num: 0x0b, LongName: "Poche", ShortName: "0b", PublicKey: simKey(0x0b)},
		meshNodeInfo{Num: 0x00de0001, LongName: "Vieux"},
		meshNodeInfo{Num: 0x0c, LongName: "Clé courte", PublicKey: []byte{1, 2}})
	list, err := st.meshNodes()
	if err != nil || len(list) != 3 || list[0].Num != 0x0b || list[0].LongName != "Poche" ||
		!bytes.Equal(list[0].PublicKey, simKey(0x0b)) || list[1].Num != 0x0c || list[1].PublicKey != nil ||
		list[2].Num != 0x00de0001 || list[2].PublicKey != nil {
		t.Fatalf("%v %+v", err, list)
	}

	// A new session replaces the copy; a node_info updates one node.
	putMeshNodes(t, st, 0x0a, meshNodeInfo{Num: 0x0b, LongName: "Poche 2", PublicKey: simKey(0x0b)})
	e.clock.add(time.Minute)
	if _, err := st.change(func(tx *sql.Tx, _ func(event)) error {
		if err := upsertMeshNode(tx, 0x0a, meshNodeInfo{Num: 0x0a, LongName: "bsms"}, st.now()); err != nil {
			return err
		}
		return upsertMeshNode(tx, 0x0a, meshNodeInfo{Num: 0x00de0001, LongName: "Nouveau", PublicKey: simKey(1)}, st.now())
	}); err != nil {
		t.Fatal(err)
	}
	list, _ = st.meshNodes()
	if len(list) != 2 || list[0].LongName != "Poche 2" || list[1].LongName != "Nouveau" ||
		!list[1].SeenAt.Equal(e.clock.now()) {
		t.Fatalf("%+v", list)
	}
}

func TestMeshTrust(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	putMeshNodes(t, st, 0x0a,
		meshNodeInfo{Num: 0x0b, LongName: "Poche", PublicKey: simKey(0x0b)},
		meshNodeInfo{Num: 0x00de0001, LongName: "Vieux"})

	for num, want := range map[uint32]string{
		0x0c:       "nœud !0000000c inconnu",
		0x00de0001: "pas de clé publique",
		0x0a:       "nœud de bsms",
	} {
		if _, err := st.meshTrust(num, 0x0a); exitCode(err) != 2 || !strings.Contains(err.Error(), want) {
			t.Errorf("!%08x : %v", num, err)
		}
	}
	if n := countEvents(t, st, "mesh_trusted"); n != 0 {
		t.Fatalf("%d événements", n)
	}

	r, err := st.meshTrust(0x0b, 0x0a)
	if err != nil || !r.Added || r.Replaced || r.Node.Name != "Poche" || !bytes.Equal(r.Node.PublicKey, simKey(0x0b)) {
		t.Fatalf("%v %+v", err, r)
	}
	evs, _ := st.events(eventFilter{Names: []string{"mesh_trusted"}})
	if len(evs) != 1 || evs[0].Node != "!0000000b" || evs[0].Level != "info" {
		t.Fatalf("%+v", evs)
	}
	// Same key: nothing to do.
	if r, err := st.meshTrust(0x0b, 0x0a); err != nil || r.Added || r.Replaced {
		t.Fatalf("%v %+v", err, r)
	}
	if n := countEvents(t, st, "mesh_trusted"); n != 1 {
		t.Fatalf("%d événements", n)
	}

	// The node announces another key: flagged, then replaced by a new trust.
	if _, err := st.change(func(tx *sql.Tx, _ func(event)) error {
		return upsertMeshNode(tx, 0x0a, meshNodeInfo{Num: 0x0b, LongName: "Poche", PublicKey: simKey(0xbb)}, st.now())
	}); err != nil {
		t.Fatal(err)
	}
	list, err := st.meshTrusted()
	if err != nil || len(list) != 1 || !list[0].KeyChanged || list[0].LastSeen == nil {
		t.Fatalf("%v %+v", err, list)
	}
	r, err = st.meshTrust(0x0b, 0x0a)
	if err != nil || r.Added || !r.Replaced || !bytes.Equal(r.OldKey, simKey(0x0b)) ||
		!bytes.Equal(r.Node.PublicKey, simKey(0xbb)) {
		t.Fatalf("%v %+v", err, r)
	}
	if list, _ := st.meshTrusted(); list[0].KeyChanged {
		t.Fatalf("%+v", list)
	}
	// A node gone from the NodeDB is not a changed key.
	putMeshNodes(t, st, 0x0a)
	if list, _ := st.meshTrusted(); len(list) != 1 || list[0].KeyChanged || list[0].LastSeen != nil {
		t.Fatalf("%+v", list)
	}
	// A key removed from the node is a changed key.
	putMeshNodes(t, st, 0x0a, meshNodeInfo{Num: 0x0b, LongName: "Poche"})
	if list, _ := st.meshTrusted(); !list[0].KeyChanged {
		t.Fatalf("%+v", list)
	}
}

func TestMeshUntrust(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	trustNode(t, st, 0x0b, "Poche")
	if removed, err := st.meshUntrust(0x0c); err != nil || removed {
		t.Fatalf("absent : %v %v", removed, err)
	}
	now := e.clock.now()
	if _, err := st.change(func(tx *sql.Tx, _ func(event)) error {
		for _, q := range []meshQueued{
			{Origin: "sms", Channel: meshDirect, Dest: 0x0b},
			{Origin: "ack", Channel: meshDirect, Dest: 0x0b, ReplyTo: 7, Emoji: true},
			{Origin: "sms", Channel: meshDirect, Dest: 0x0c},
			{Origin: "sms", Channel: "pub"},
		} {
			if _, err := enqueueMeshMsg(tx, q, []string{"x"}, now, time.Hour); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	removed, err := st.meshUntrust(0x0b)
	if err != nil || !removed {
		t.Fatalf("%v %v", removed, err)
	}
	list, _ := queryMeshMessages(st.db, `ORDER BY id`)
	var states []string
	for _, m := range list {
		states = append(states, m.State)
	}
	if got := strings.Join(states, " "); got != "cancelled cancelled pending pending" ||
		*list[0].Cause != "nœud retiré de la confiance" {
		t.Errorf("états : %s", got)
	}
	evs, _ := st.events(eventFilter{Names: []string{"mesh_untrusted", "mesh_cancelled"}})
	if len(evs) != 2 || evs[0].Event != "mesh_cancelled" || evs[0].Count != 2 || evs[0].Node != "!0000000b" ||
		evs[1].Event != "mesh_untrusted" || evs[1].Node != "!0000000b" {
		t.Fatalf("%+v", evs)
	}
	if list, _ := st.meshTrusted(); len(list) != 0 {
		t.Fatalf("%+v", list)
	}
	if removed, _ := st.meshUntrust(0x0b); removed {
		t.Error("retiré deux fois")
	}
}

func TestMeshFingerprint(t *testing.T) {
	key := simKey(0x0b)
	fp := meshFingerprint(key)
	if len(fp) != 44 || meshKeyPrefix(key) != fp[:8] || len(meshKeyPrefix(key)) != 8 {
		t.Fatalf("%q %q", fp, meshKeyPrefix(key))
	}
	if meshNodeID(0x00de0001) != "!00de0001" {
		t.Error(meshNodeID(0x00de0001))
	}
}
