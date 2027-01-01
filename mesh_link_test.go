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
