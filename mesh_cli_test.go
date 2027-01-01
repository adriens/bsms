package main

import (
	"context"
	"database/sql"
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

func TestMeshOnOff(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	seedBook(t, st)
	run := func(args ...string) (string, string, int) {
		return e.run(&fakePhone{}, nil, append([]string{"mesh"}, args...)...)
	}
	cfg := func() meshConfig {
		c, err := loadMeshConfig(st.db)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}

	out, errOut, code := run("on")
	if code != 0 || !strings.Contains(out, "✓ transfert mesh actif sans échéance") ||
		!strings.Contains(errOut, "aucun droit configuré") || !strings.Contains(errOut, "mesh.node n'est pas réglé") {
		t.Fatalf("on : %d %q %q", code, out, errOut)
	}
	since := cfg().Since
	if c := cfg(); !c.Enabled || !since.Equal(e.clock.now()) || !c.Until.IsZero() {
		t.Fatalf("%+v", c)
	}
	e.clock.add(time.Minute)
	if out, _, code = run("on"); code != 0 || !strings.Contains(out, "déjà actif") || !cfg().Since.Equal(since) {
		t.Fatalf("on deux fois : %d %q", code, out)
	}
	if countEvents(t, st, "mesh_enabled") != 1 {
		t.Fatal("un seul mesh_enabled")
	}

	if out, _, code = run("on", "--until", "3d"); code != 0 || !cfg().Until.Equal(e.clock.now().Add(72*time.Hour)) ||
		!cfg().Since.Equal(since) {
		t.Fatalf("--until 3d : %d %q %+v", code, out, cfg())
	}
	if _, _, code = run("on", "--until", "2020-01-01"); code != 2 {
		t.Fatal("échéance passée :", code)
	}
	if _, _, code = run("on", "--until", "bientôt"); code != 2 {
		t.Fatal("échéance invalide :", code)
	}
	day := e.clock.now().Add(48 * time.Hour).Local().Format(time.DateOnly)
	if _, _, code = run("on", "--until", day); code != 0 || cfg().Until.Local().Format(time.DateOnly) <= day {
		t.Fatalf("--until date : %d %v", code, cfg().Until)
	}

	// Past the deadline: turned off alone, the SMS queued are cancelled,
	// not those of mesh send.
	st.setMeshRight("@famille", "famille", true)
	sms := st.with("serve")
	if _, _, err := sms.insertReceived("tel", "1", "+687000001", e.clock.now(), "mesh:famille à transférer"); err != nil {
		t.Fatal(err)
	}
	queueMesh(t, st, "pub", "de send")
	e.clock.add(4 * 24 * time.Hour)
	if err := st.meshCheckDeadline(); err != nil {
		t.Fatal(err)
	}
	if c := cfg(); c.Enabled || !c.Until.IsZero() {
		t.Fatalf("après l'échéance : %+v", c)
	}
	if s := meshStates(t, st); s["cancelled"] != 1 || s["pending"] != 1 {
		t.Fatalf("%v", s)
	}
	var cause string
	st.db.QueryRow(`SELECT cause FROM event WHERE name = 'mesh_disabled'`).Scan(&cause)
	if cause != "échéance" {
		t.Fatal(cause)
	}

	if out, _, code = run("off"); code != 0 || !strings.Contains(out, "déjà inactif") || countEvents(t, st, "mesh_disabled") != 1 {
		t.Fatalf("off inactif : %d %q", code, out)
	}
	run("on")
	sms.insertReceived("tel", "2", "+687000001", e.clock.now(), "mesh:famille encore")
	out, _, code = run("--json", "off")
	var doc struct {
		Enabled, Changed bool
		Cancelled        int
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || code != 0 || doc.Enabled || !doc.Changed || doc.Cancelled != 1 {
		t.Fatalf("off : %d %q", code, out)
	}
	if s := meshStates(t, st); s["cancelled"] != 2 || s["pending"] != 1 {
		t.Fatalf("%v", s)
	}
	if _, errOut, code = e.run(&fakePhone{}, nil, "config", "set", "mesh.enabled", "true"); code != 2 ||
		!strings.Contains(errOut, "bsms mesh on/off") {
		t.Fatalf("config set mesh.enabled : %d %q", code, errOut)
	}
}

func TestMeshRights(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	seedBook(t, st)
	replaceChannels(t, st, "famille")
	run := func(args ...string) (string, string, int) {
		return e.run(&fakePhone{}, nil, append([]string{"mesh"}, args...)...)
	}

	out, errOut, code := run("allow", "famille", "famille")
	if code != 0 || !strings.Contains(out, "✓ @famille peut transférer vers famille") || errOut != "" {
		t.Fatalf("allow groupe : %d %q %q", code, out, errOut)
	}
	out, errOut, code = run("allow", "jeanne", "bsms-prive", "PUB")
	if code != 0 || !strings.Contains(out, "✓ jeanne peut transférer vers bsms-prive") ||
		!strings.Contains(out, "vers pub") || !strings.Contains(errOut, "canal bsms-prive absent du nœud") {
		t.Fatalf("allow contact : %d %q %q", code, out, errOut)
	}
	if out, _, code = run("allow", "jeanne", "pub"); code != 0 || !strings.Contains(out, "a déjà le droit sur pub") {
		t.Fatalf("déjà présent : %d %q", code, out)
	}
	if out, _, code = run("deny", "jeanne", "pub"); code != 0 || !strings.Contains(out, "ne peut plus transférer vers pub") {
		t.Fatalf("deny : %d %q", code, out)
	}
	if out, _, code = run("deny", "jeanne", "pub"); code != 0 || !strings.Contains(out, "n'avait pas de droit sur pub") {
		t.Fatalf("deny absent : %d %q", code, out)
	}
	for _, args := range [][]string{{"allow", "personne", "famille"}, {"allow", "+687000001", "famille"},
		{"allow", "jeanne", "a b"}, {"allow", "jeanne"}} {
		if _, _, code = run(args...); code != 2 {
			t.Fatalf("%v : %d", args, code)
		}
	}
	if n := countEvents(t, st, "mesh_rights_changed"); n != 4 {
		t.Fatal("événements :", n)
	}
	var leak int
	st.db.QueryRow(`SELECT count(*) FROM event WHERE name = 'mesh_rights_changed' AND
		(coalesce(cause, '') LIKE '%jeanne%' OR coalesce(ref, '') LIKE '%jeanne%')`).Scan(&leak)
	if leak != 0 {
		t.Fatal("alias dans le journal")
	}

	out, _, _ = run("rights")
	for _, want := range []string{"@famille   famille", "jeanne     bsms-prive (absent du nœud) · famille (via @famille)",
		"marie      famille (via @famille)"} {
		if !strings.Contains(out, want) {
			t.Fatalf("rights : %q sans %q", out, want)
		}
	}
	// A member leaving the group, a contact deleted: their rights go.
	if _, _, code = e.run(&fakePhone{}, nil, "group", "remove", "famille", "marie"); code != 0 {
		t.Fatal("group remove", code)
	}
	if _, _, code = e.run(&fakePhone{}, nil, "contact", "rm", "jeanne"); code != 0 {
		t.Fatal("contact rm", code)
	}
	if out, _, _ = run("rights"); strings.Contains(out, "marie") || strings.Contains(out, "jeanne") {
		t.Fatalf("rights après retrait : %q", out)
	}
	out, _, _ = run("--json", "rights")
	var list []meshRight
	if err := json.Unmarshal([]byte(out), &list); err != nil || len(list) != 1 || list[0].Target != "@famille" {
		t.Fatalf("%q", out)
	}
}

// 027: direct is a reserved channel, never absent from the node.
func TestMeshRightsDirect(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	seedBook(t, st)
	replaceChannels(t, st, "famille")
	out, errOut, code := e.run(&fakePhone{}, nil, "mesh", "allow", "jeanne", "DIRECT", "famille")
	if code != 0 || !strings.Contains(out, "✓ jeanne peut transférer en direct (mesh:) et recevoir les réponses") ||
		errOut != "" {
		t.Fatalf("%d %q %q", code, out, errOut)
	}
	if out, _, _ = e.run(&fakePhone{}, nil, "mesh", "rights"); !strings.Contains(out, "jeanne   direct · famille\n") {
		t.Fatalf("rights : %q", out)
	}
	if ok, err := meshAllowed(st.db, 1, meshDirect); err != nil || !ok {
		t.Fatal(ok, err)
	}
	out, _, code = e.run(&fakePhone{}, nil, "mesh", "deny", "jeanne", "direct")
	if code != 0 || !strings.Contains(out, "✓ jeanne ne peut plus transférer en direct") {
		t.Fatalf("%d %q", code, out)
	}
}

// replaceChannels sets the copy of the node's channels: pub and the others.
func replaceChannels(t *testing.T, st *store, names ...string) {
	t.Helper()
	list := []meshChannel{{Index: 0, Name: "LongFast", Key: meshPublic, Role: "primary", SeenAt: instant{st.now()}}}
	for i, n := range names {
		list = append(list, meshChannel{Index: i + 1, Name: n, Key: n, Role: "secondary", SeenAt: instant{st.now()}})
	}
	if _, err := st.change(func(tx *sql.Tx, _ func(event)) error { return replaceMeshChannels(tx, list) }); err != nil {
		t.Fatal(err)
	}
}

func TestMeshStatus(t *testing.T) {
	e, st, n := meshPassEnv(t)
	seedBook(t, st)
	st.setMeshRight("@famille", "famille", true)
	run := func(args ...string) (string, string, int) {
		return e.run(&fakePhone{}, nil, append([]string{"mesh", "status"}, args...)...)
	}

	out, errOut, code := run()
	for _, want := range []string{"transfert   inactif", "nœud        tcp 127.0.0.1:", "!0000000a · joignable",
		"canaux      #0 pub (LongFast) · #1 famille · #2 bsms-prive", "droits      @famille   famille",
		"jeanne     famille (via @famille)", "file        0 en attente · 0 inconnu · 0 expiré sur 24 h · débit 0/20"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("status : %d %q sans %q (%q)", code, out, want, errOut)
		}
	}
	if strings.Contains(out, "non locale") {
		t.Fatal("boucle locale signalée")
	}
	sessions, _ := n.counts()

	out, _, code = run("--offline")
	if code != 0 || !strings.Contains(out, "#1 famille") || strings.Contains(out, "joignable") || func() bool { s, _ := n.counts(); return s != sessions }() {
		t.Fatalf("--offline : %d %q", code, out)
	}

	n.set(func(n *simNode) { n.Unreachable = true })
	out, _, code = run("--json")
	var doc struct {
		Enabled bool
		Node    struct {
			Link      string
			Local     bool
			Reachable *bool
			Error     *string
		}
		Channels []meshChannel
		Queue    meshCounts
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || code != 0 || doc.Node.Reachable == nil || *doc.Node.Reachable ||
		doc.Node.Error == nil || !doc.Node.Local || len(doc.Channels) != 3 {
		t.Fatalf("injoignable : %d %q", code, out)
	}

	putSetting(st.db, meshNodeS, "192.0.2.10:4403")
	if out, _, _ = run("--offline"); !strings.Contains(out, "non locale") {
		t.Fatalf("adresse non locale : %q", out)
	}
	putSetting(st.db, meshNodeS, "")
	if _, _, code = run(); code != 2 {
		t.Fatal("sans nœud :", code)
	}
	if out, _, code = run("--offline"); code != 0 || !strings.Contains(out, "non réglé") {
		t.Fatalf("sans nœud --offline : %d %q", code, out)
	}
}
