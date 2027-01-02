package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// shortMeshDelays makes the session delays fit a test.
func shortMeshDelays(t *testing.T) {
	t.Helper()
	config, ack := meshConfigTimeout, meshAckTimeout
	meshConfigTimeout, meshAckTimeout = 500*time.Millisecond, 300*time.Millisecond
	t.Cleanup(func() { meshConfigTimeout, meshAckTimeout = config, ack })
}

// startSimNode serves a fake node on 127.0.0.1; addr is host:port.
func startSimNode(t *testing.T) (*simNode, string) {
	t.Helper()
	n := newSimNode()
	addr, err := n.listen()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(n.close)
	return n, addr
}

func TestMeshFrames(t *testing.T) {
	var buf bytes.Buffer
	buf.WriteString("INFO | démarrage\r\n\x94\x00")
	writeMeshFrame(&buf, []byte("un"))
	buf.Write([]byte{0x94, 0xC3, 0xFF, 0xFF}) // too long: not a frame
	buf.WriteString("bruit")
	writeMeshFrame(&buf, []byte("deux"))
	r := bufio.NewReader(&buf)
	for _, want := range []string{"un", "deux"} {
		got, err := readMeshFrame(r)
		if err != nil || string(got) != want {
			t.Fatalf("%q %v, attendu %q", got, err, want)
		}
	}
	if _, err := readMeshFrame(r); err == nil {
		t.Fatal("fin non signalée")
	}
	if err := writeMeshFrame(&buf, make([]byte, 513)); err == nil {
		t.Fatal("trame de 513 octets acceptée")
	}
}

func dialSim(t *testing.T, addr string) *meshSession {
	t.Helper()
	a, _ := parseMeshNode(addr)
	rw, err := dialMesh(context.Background(), a, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	s, err := startMeshSession(context.Background(), rw)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestMeshSession(t *testing.T) {
	shortMeshDelays(t)
	n, addr := startSimNode(t)
	n.set(func(n *simNode) { n.Noise = true })
	s := dialSim(t, addr)
	if s.nodeName() != "!0000000a" || len(s.Channels) != 8 || s.Preset != 0 {
		t.Fatalf("%s %d canaux, préréglage %d", s.nodeName(), len(s.Channels), s.Preset)
	}
	for _, c := range s.Channels {
		if c.psk != nil {
			t.Fatal("clé de canal lue")
		}
	}
	got := channelsFromNode(s.Channels, s.Preset, time.Now())
	if len(got) != 3 || got[0].Key != "pub" || got[0].Name != "LongFast" || got[2].Key != "bsms-prive" {
		t.Fatalf("%+v", got)
	}

	out, _, err := s.send(context.Background(), 1, 42, "Paul : bonjour")
	if out != meshAccepted || err != nil {
		t.Fatalf("%v %v", out, err)
	}
	p := n.packets()
	if len(p) != 1 || p[0].ID != 42 || p[0].Channel != 1 || p[0].To != meshBroadcast || string(p[0].Payload) != "Paul : bonjour" ||
		p[0].Portnum != meshTextPort {
		t.Fatalf("%+v", p)
	}

	n.set(func(n *simNode) { n.Res = 3 })
	if out, res, err := s.send(context.Background(), 1, 43, "x"); out != meshDeclined || res != 3 || err != nil {
		t.Fatalf("res ≠ 0 : %v %d %v", out, res, err)
	}
	n.set(func(n *simNode) { n.Res, n.Silent = 0, true })
	if out, _, err := s.send(context.Background(), 1, 44, "x"); out != meshLost || !errors.Is(err, errMeshTimeout) {
		t.Fatalf("sans réponse : %v %v", out, err)
	}
	n.set(func(n *simNode) { n.Silent, n.CutAfterWrite = false, true })
	if out, _, err := s.send(context.Background(), 1, 45, "x"); out != meshLost || err == nil {
		t.Fatalf("coupure : %v %v", out, err)
	}
	s.close()

	n.set(func(n *simNode) { n.CutAfterWrite = false })
	s = dialSim(t, addr)
	s.close()
	deadline := time.Now().Add(time.Second)
	for {
		if _, d := n.counts(); d == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("disconnect non envoyé")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestMeshSessionFailures(t *testing.T) {
	shortMeshDelays(t)
	n, addr := startSimNode(t)
	n.close()
	a, _ := parseMeshNode(addr)
	_, err := dialMesh(context.Background(), a, time.Second)
	if err == nil || meshCause(err) != "connexion refusée" {
		t.Fatalf("%v → %q", err, meshCause(err))
	}
	msg := meshUnreachableError{addr, err}.Error()
	if !strings.Contains(msg, "nœud injoignable ("+addr+" : connexion refusée)") {
		t.Fatal(msg)
	}

	// A node that never completes its configuration.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		if c, err := l.Accept(); err == nil {
			io.Copy(io.Discard, c)
		}
	}()
	client, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := startMeshSession(context.Background(), client); !errors.Is(err, errMeshTimeout) {
		t.Fatalf("configuration : %v", err)
	}

	// meshtasticd cuts the previous client when a new one comes.
	n2, addr2 := startSimNode(t)
	first := dialSim(t, addr2)
	second := dialSim(t, addr2)
	if out, _, _ := first.send(context.Background(), 0, 1, "x"); out != meshLost {
		t.Fatalf("premier client : %v", out)
	}
	if out, _, _ := second.send(context.Background(), 0, 2, "x"); out != meshAccepted {
		t.Fatalf("second client : %v", out)
	}
	first.close()
	second.close()
	if s, _ := n2.counts(); s != 2 {
		t.Fatalf("%d sessions", s)
	}
}

func TestMeshSerialErrors(t *testing.T) {
	dir := t.TempDir()
	_, err := openMeshSerial(filepath.Join(dir, "ttyACM9"))
	if err == nil || !strings.Contains(err.Error(), "appareil absent") || !errors.Is(err, syscall.ENOENT) {
		t.Fatalf("absent : %v", err)
	}
	locked := filepath.Join(dir, "ttyACM0")
	if err := os.WriteFile(locked, nil, 0); err != nil {
		t.Fatal(err)
	}
	if os.Getuid() != 0 {
		_, err = openMeshSerial(locked)
		if err == nil || !strings.Contains(err.Error(), "groupe dialout (ou uucp)") {
			t.Fatalf("sans droit : %v", err)
		}
	}
	plain := filepath.Join(dir, "fichier")
	os.WriteFile(plain, nil, 0o600)
	if _, err = openMeshSerial(plain); err == nil || !strings.Contains(err.Error(), "n'est pas un port série") {
		t.Fatalf("fichier : %v", err)
	}
}

// waitUntil polls cond for up to 2 s.
func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("attente : %s", what)
}

// 027: the permanent session (research.md R3, R4).
func TestMeshSessionDirect(t *testing.T) {
	shortMeshDelays(t)
	n, addr := startSimNode(t)
	n.setNodes(meshNodeInfo{Num: 0x0b, LongName: "Poche", ShortName: "0b", PublicKey: simKey(0x0b)},
		meshNodeInfo{Num: 0x00de0001, LongName: "Vieux"})
	s := dialSim(t, addr)
	if len(s.Nodes) != 3 || s.Nodes[0].Num != 0x0a || s.Nodes[1].Num != 0x0b || s.Nodes[1].LongName != "Poche" ||
		!bytes.Equal(s.Nodes[1].PublicKey, simKey(0x0b)) || s.Nodes[2].PublicKey != nil {
		t.Fatalf("NodeDB : %+v", s.Nodes)
	}
	// A packet received before the hooks waits for them.
	if !n.inject(n.dm(0x0b, 100, "avant", 0)) {
		t.Fatal("pas de client")
	}
	var (
		mu    sync.Mutex
		got   []meshPacket
		nodes []meshNodeInfo
	)
	s.listen(func(p meshPacket) {
		mu.Lock()
		got = append(got, p)
		mu.Unlock()
	}, func(i meshNodeInfo) {
		mu.Lock()
		nodes = append(nodes, i)
		mu.Unlock()
	})
	n.inject(n.dm(0x0b, 101, "après", 77))
	n.announce(meshNodeInfo{Num: 0x0c, LongName: "Nouveau", PublicKey: simKey(0x0c)})
	waitUntil(t, "paquets et nœud", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(got) == 2 && len(nodes) == 1
	})
	mu.Lock()
	if string(got[0].Payload) != "avant" || got[1].ID != 101 || got[1].ReplyID != 77 || got[1].From != 0x0b ||
		!got[1].PKIEncrypted || !bytes.Equal(got[1].PublicKey, simKey(0x0b)) || nodes[0].Num != 0x0c {
		t.Errorf("%+v %+v", got, nodes)
	}
	mu.Unlock()

	// A direct message, then a reaction, with the key kept by bsms.
	ctx := context.Background()
	if out, res, err := s.sendDirect(ctx, 0x0b, simKey(0x0b), 7, "Maman : coucou", 0, false); out != meshAccepted ||
		res != 0 || err != nil {
		t.Fatalf("direct : %v %d %v", out, res, err)
	}
	if out, _, err := s.sendDirect(ctx, 0x0b, simKey(0x0b), 8, "⏳", 101, true); out != meshAccepted || err != nil {
		t.Fatalf("réaction : %v %v", out, err)
	}
	ps := n.packets()
	if len(ps) != 2 {
		t.Fatalf("%+v", ps)
	}
	dm, re := ps[0], ps[1]
	if dm.To != 0x0b || dm.Channel != 0 || !dm.WantAck || !dm.PKIEncrypted || !bytes.Equal(dm.PublicKey, simKey(0x0b)) ||
		string(dm.Payload) != "Maman : coucou" || dm.ReplyID != 0 || dm.Emoji != 0 {
		t.Errorf("direct : %+v", dm)
	}
	if re.ReplyID != 101 || re.Emoji != 1 || string(re.Payload) != "⏳" || re.To != 0x0b {
		t.Errorf("réaction : %+v", re)
	}
	// A channel message still works on the same session, with packets around.
	n.inject(meshPacket{From: 0x0b, To: meshBroadcast, ID: 102, Portnum: meshTextPort, Payload: []byte("canal")})
	if out, _, err := s.send(ctx, 1, 9, "famille"); out != meshAccepted || err != nil {
		t.Fatalf("canal : %v %v", out, err)
	}

	// Refusals of the key: never sent again.
	for name, tc := range map[string]struct {
		dest    uint32
		key     []byte
		routing bool
	}{
		"clé différente":    {0x0b, simKey(0xbb), false},
		"nœud sans clé":     {0x00de0001, simKey(0x00de0001), false},
		"nœud inconnu":      {0x0d, simKey(0x0d), false},
		"erreur de routage": {0x0b, simKey(0xbb), true},
		"routage, sans clé": {0x0d, simKey(0x0d), true},
	} {
		n.set(func(n *simNode) { n.PKIViaRouting = tc.routing })
		out, res, err := s.sendDirect(ctx, tc.dest, tc.key, 20, "x", 0, false)
		if out != meshKeyRefused || err != nil || res == 0 {
			t.Errorf("%s : %v %d %v", name, out, res, err)
		}
	}
	n.set(func(n *simNode) { n.PKIViaRouting = false })
	if len(n.packets()) != 3 {
		t.Errorf("paquets émis malgré le refus : %d", len(n.packets()))
	}
	// Another refusal of the node (queue full) is tried again, as in 025.
	n.set(func(n *simNode) { n.Res = 3 })
	if out, res, _ := s.sendDirect(ctx, 0x0b, simKey(0x0b), 21, "x", 0, false); out != meshDeclined || res != 3 {
		t.Errorf("file pleine : %v %d", out, res)
	}
	n.set(func(n *simNode) { n.Res = 0 })

	// Heartbeat after a while without traffic only.
	every := meshHeartbeatEvery
	meshHeartbeatEvery = 50 * time.Millisecond
	t.Cleanup(func() { meshHeartbeatEvery = every })
	if err := s.keepAlive(); err != nil || n.heartbeatCount() != 0 {
		t.Fatalf("heartbeat trop tôt : %v %d", err, n.heartbeatCount())
	}
	time.Sleep(60 * time.Millisecond)
	if err := s.keepAlive(); err != nil {
		t.Fatal(err)
	}
	s.keepAlive()
	waitUntil(t, "heartbeat", func() bool { return n.heartbeatCount() == 1 })
	if sessions, _ := n.counts(); sessions != 1 {
		t.Errorf("le heartbeat a relu la config : %d sessions", sessions)
	}

	s.close()
	waitUntil(t, "disconnect", func() bool { _, d := n.counts(); return d == 1 })
}

// A second client cuts the first, like meshtasticd; the session sees it.
func TestMeshSessionKicked(t *testing.T) {
	shortMeshDelays(t)
	n, addr := startSimNode(t)
	s := dialSim(t, addr)
	s.listen(func(meshPacket) {}, func(meshNodeInfo) {})
	s2 := dialSim(t, addr)
	defer s2.close()
	select {
	case <-s.lost():
	case <-time.After(2 * time.Second):
		t.Fatal("coupure non vue")
	}
	if out, _, _ := s.send(context.Background(), 0, 1, "x"); out != meshLost {
		t.Errorf("%v", out)
	}
	s.abort()
	n.set(func(n *simNode) { n.KickOnConnect = false })
	s3 := dialSim(t, addr)
	defer s3.close()
	if out, _, err := s2.send(context.Background(), 0, 2, "x"); out != meshAccepted || err != nil {
		t.Errorf("sans KickOnConnect : %v %v", out, err)
	}
}
