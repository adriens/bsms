package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMeshSend(t *testing.T) {
	e, st, n := meshPassEnv(t)
	run := func(stdin string, args ...string) (string, string, int) {
		var in *strings.Reader
		if stdin != "" {
			in = strings.NewReader(stdin)
		}
		if in == nil {
			return e.run(&fakePhone{}, nil, append([]string{"mesh", "send"}, args...)...)
		}
		return e.run(&fakePhone{}, in, append([]string{"mesh", "send"}, args...)...)
	}
	payloads := func() []string {
		var out []string
		for _, p := range n.packets() {
			out = append(out, string(p.Payload))
		}
		return out
	}

	out, errOut, code := run("", "--channel", "pub", "Hello world from github.com/adriens/bsms")
	if code != 0 || !strings.Contains(out, "✓ en file mesh #1 sur pub (LongFast), 1 message, 40 octets") ||
		!strings.Contains(out, "✓ #1 remis au nœud !0000000a (réception radio non garantie)") {
		t.Fatalf("pub : %d %q %q", code, out, errOut)
	}
	if _, _, code = run("", "--channel", "Famille", "Bien arrivé"); code != 0 {
		t.Fatal(code)
	}
	if p := n.packets(); len(p) != 2 || p[0].Channel != 0 || p[1].Channel != 1 {
		t.Fatalf("%+v", p)
	}

	_, errOut, code = run("", "--channel", "inconnu", "x")
	if code != 2 || !strings.Contains(errOut, "canal inconnu inconnu du nœud ; canaux : pub (LongFast), famille, bsms-prive") {
		t.Fatalf("canal inconnu : %d %q", code, errOut)
	}
	_, errOut, code = run("", "x")
	if code != 2 || !strings.Contains(errOut, "précise --channel") {
		t.Fatalf("sans canal : %d %q", code, errOut)
	}
	if c, _ := st.meshCounts(); c.Pending != 0 {
		t.Fatal("mis en file malgré le refus")
	}

	putSetting(st.db, meshChannelS, "famille")
	long := strings.Repeat("Le col est fermé depuis ce matin, la route est coupée. ", 9)
	out, _, code = run(long+"\n", "-")
	got := payloads()
	if code != 0 || len(got) != 5 || !strings.HasPrefix(got[2], "1/3 Le col") || !strings.HasPrefix(got[4], "3/3 ") ||
		!strings.Contains(out, "✓ #3 3/3 remis") {
		t.Fatalf("texte long sur l'entrée standard : %d %q %q", code, out, got)
	}

	out, _, code = run("", "--json", "--channel", "pub", "json")
	var doc struct {
		ID           int64  `json:"id"`
		Channel      string `json:"channel"`
		ChannelIndex int    `json:"channel_index"`
		Parts        int    `json:"parts"`
		Bytes        int    `json:"bytes"`
		Node         string `json:"node"`
		Result       string `json:"result"`
		Messages     []struct {
			State  string  `json:"state"`
			SentAt *string `json:"sent_at"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || code != 0 || doc.Result != "sent" || doc.Channel != "pub" ||
		doc.Parts != 1 || doc.Bytes != 4 || doc.Node != "!0000000a" || doc.Messages[0].SentAt == nil {
		t.Fatalf("json : %d %s %v", code, out, err)
	}

	before := len(n.packets())
	out, _, code = run("", "--dry-run", "--channel", "famille", long)
	if code != 0 || !strings.Contains(out, "canal famille (#1) · ") || !strings.Contains(out, "3 messages (") ||
		!strings.Contains(out, "  1/3 Le col") || len(n.packets()) != before {
		t.Fatalf("dry-run : %d %q", code, out)
	}

	n.set(func(n *simNode) { n.CutAfterWrite = true })
	_, errOut, code = run("", "--channel", "pub", "coupé")
	if code != 3 || !strings.Contains(errOut, "résultat inconnu") {
		t.Fatalf("coupure : %d %q", code, errOut)
	}
	n.set(func(n *simNode) { n.CutAfterWrite = false })

	n.close()
	_, errOut, code = run("", "--channel", "pub", "test")
	if code != 4 || !strings.Contains(errOut, "nœud injoignable (") || !strings.Contains(errOut, " : connexion refusée) : #") ||
		!strings.Contains(errOut, "reste en file, nouvel essai par bsms serve") {
		t.Fatalf("injoignable : %d %q", code, errOut)
	}

	port := filepath.Join(t.TempDir(), "ttyACM0")
	os.WriteFile(port, nil, 0)
	putSetting(st.db, meshNodeS, port)
	if os.Getuid() != 0 {
		_, errOut, code = run("", "--channel", "pub", "test")
		if code != 4 || !strings.Contains(errOut, "accès refusé au port série "+port+" : ajoute ton compte au groupe dialout") {
			t.Fatalf("port série : %d %q", code, errOut)
		}
	}

	putSetting(st.db, meshNodeS, "")
	_, errOut, code = run("", "--channel", "pub", "test")
	if code != 2 || !strings.Contains(errOut, "mesh.node n'est pas réglé") {
		t.Fatalf("sans nœud : %d %q", code, errOut)
	}
	if _, _, code = run("", "--channel", "pub", "--dry-run", "test"); code != 0 {
		t.Fatal("dry-run sans nœud", code)
	}
	if _, _, code = run("", "--channel", "pub", "  "); code != 2 {
		t.Fatal("texte vide", code)
	}
}

// With bsms serve running on the database, mesh send follows its work.
func TestMeshSendServed(t *testing.T) {
	e, st, n := meshPassEnv(t)
	lock, _, err := acquireServeLock(e.db)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	writeServeState(lock, serveState{Port: 8080})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 100 {
			time.Sleep(20 * time.Millisecond)
			if r, _ := st.meshPass(context.Background()); r.Sent > 0 {
				return
			}
		}
	}()
	out, errOut, code := e.run(&fakePhone{}, nil, "mesh", "send", "--channel", "pub", "par serve")
	<-done
	if code != 0 || !strings.Contains(out, "pris en charge par bsms serve") || !strings.Contains(out, "✓ #1 remis au nœud") ||
		len(n.packets()) != 1 {
		t.Fatalf("%d %q %q", code, out, errOut)
	}
}
