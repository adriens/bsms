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

// 027 T020: bsms mesh trust|untrust (contracts/cli.md).
func TestMeshTrustCLI(t *testing.T) {
	e, st, n := meshPassEnv(t)
	n.setNodes(meshNodeInfo{Num: 0x0b, LongName: "Poche", ShortName: "0b", PublicKey: simKey(0x0b)},
		meshNodeInfo{Num: 0x00de0001, LongName: "Vieux"})
	run := func(args ...string) (string, string, int) {
		return e.run(&fakePhone{}, nil, append([]string{"mesh"}, args...)...)
	}
	fp := meshFingerprint(simKey(0x0b))

	out, errOut, code := run("trust", "!0000000b")
	if code != 0 || !strings.Contains(out, "✓ nœud de confiance !0000000b « Poche »") || !strings.Contains(out, fp) ||
		!strings.Contains(out, "compare avec l'appli : Nœuds › Poche › Clé publique") ||
		!strings.Contains(errOut, "⚠ les réponses sont désactivées : bsms mesh on --replies") {
		t.Fatalf("trust : %d %q %q", code, out, errOut)
	}
	if out, _, code = run("trust", "0000000b"); code != 0 || !strings.Contains(out, "déjà de confiance") {
		t.Fatalf("trust deux fois : %d %q", code, out)
	}
	if countEvents(t, st, "mesh_trusted") != 1 {
		t.Fatal("un seul mesh_trusted")
	}
	out, _, code = run("--json", "trust", "11")
	var doc struct {
		Node, Name string
		PublicKey  string `json:"public_key"`
		Changed    bool
	}
	json.Unmarshal([]byte(out), &doc)
	if code != 0 || doc.Node != "!0000000b" || doc.Name != "Poche" || doc.PublicKey != fp || doc.Changed {
		t.Fatalf("--json décimal : %d %q", code, out)
	}

	// The key changed in the NodeDB.
	n.setNodes(meshNodeInfo{Num: 0x0b, LongName: "Poche", PublicKey: simKey(0x0c)})
	out, errOut, code = run("trust", "!0000000b")
	if code != 0 || !strings.Contains(errOut, "⚠ la clé de !0000000b a changé") || !strings.Contains(out, "ancienne  "+fp) ||
		!strings.Contains(out, "nouvelle  "+meshFingerprint(simKey(0x0c))) || !strings.Contains(out, "✓ nouvelle clé retenue") {
		t.Fatalf("clé changée : %d %q %q", code, out, errOut)
	}

	n.setNodes(meshNodeInfo{Num: 0x00de0001, LongName: "Vieux"})
	for _, c := range []struct{ arg, msg string }{
		{"!00000099", "nœud !00000099 inconnu du nœud de bsms ; attends qu'il s'annonce"},
		{"!00de0001", "pas de clé publique (firmware < 2.5)"},
		{"!0000000a", "est le nœud de bsms"},
		{"Poche", "nœud invalide : \"Poche\""},
		{"!0000000g", "nœud invalide"},
		{"4294967295", "nœud invalide"},
	} {
		if _, errOut, code = run("trust", c.arg); code != 2 || !strings.Contains(errOut, c.msg) {
			t.Fatalf("%s : %d %q", c.arg, code, errOut)
		}
	}

	// The lock is held (bsms serve): the copy of the NodeDB is used.
	release, err := acquireMeshLock(context.Background(), st.path)
	if err != nil {
		t.Fatal(err)
	}
	putMeshNodes(t, st, 0x0a, meshNodeInfo{Num: 0x0c, LongName: "Voiture", PublicKey: simKey(0x0c)})
	sessions, _ := n.counts()
	if out, errOut, code = run("trust", "!0000000c"); code != 0 || !strings.Contains(out, "« Voiture »") {
		t.Fatalf("copie : %d %q %q", code, out, errOut)
	}
	if s, _ := n.counts(); s != sessions {
		t.Fatal("session ouverte malgré le verrou")
	}
	release()

	queueDirect(t, st, meshQueued{Origin: "send", Dest: 0x0c}, "en attente")
	if out, _, code = run("untrust", "!0000000c"); code != 0 || !strings.Contains(out, "✓ !0000000c retiré de la confiance") {
		t.Fatalf("untrust : %d %q", code, out)
	}
	if s := meshStates(t, st); s["cancelled"] != 1 {
		t.Fatalf("%v", s)
	}
	if out, _, code = run("untrust", "!0000000c"); code != 0 || !strings.Contains(out, "!0000000c n'était pas de confiance") {
		t.Fatalf("untrust absent : %d %q", code, out)
	}
	out, _, code = run("--json", "untrust", "!0000000b")
	if code != 0 || !strings.Contains(out, `"removed":true`) || countEvents(t, st, "mesh_untrusted") != 2 {
		t.Fatalf("untrust --json : %d %q", code, out)
	}
	if list, _ := st.meshTrusted(); len(list) != 0 {
		t.Fatalf("%+v", list)
	}
}

// 027 T021: mesh on --replies, mesh on, mesh off and the deadline
// (data-model.md « Transitions de mesh.replies »).
func TestMeshReplies(t *testing.T) {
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

	out, errOut, code := run("on", "--replies")
	if code != 0 || !strings.Contains(out, "✓ transfert mesh actif sans échéance") ||
		!strings.Contains(out, "✓ réponses par SMS actives (10/h, 20/24 h, fenêtre 24 h)") ||
		!strings.Contains(errOut, "aucun nœud de confiance : bsms mesh trust <!id>") ||
		!strings.Contains(errOut, "aucun contact autorisé au direct : bsms mesh allow <contact|groupe> direct") ||
		!strings.Contains(errOut, "bsms serve ne tourne pas : les réponses ne sont reçues que pendant serve") {
		t.Fatalf("on --replies : %d %q %q", code, out, errOut)
	}
	if c := cfg(); !c.Replies || c.RepliesCause != "" || countEvents(t, st, "mesh_replies_on") != 1 {
		t.Fatalf("%+v", c)
	}
	trustNode(t, st, 0x0b, "Poche")
	st.setMeshRight("@famille", meshDirect, true)
	out, errOut, code = run("on", "--replies")
	if code != 0 || !strings.Contains(out, "réponses par SMS déjà actives") || strings.Contains(errOut, "aucun") ||
		countEvents(t, st, "mesh_replies_on") != 1 {
		t.Fatalf("on --replies deux fois : %d %q %q", code, out, errOut)
	}

	// mesh on without --replies turns them off.
	if out, _, code = run("on"); code != 0 || !strings.Contains(out, "réponses par SMS désactivées") {
		t.Fatalf("on : %d %q", code, out)
	}
	if c := cfg(); c.Replies || c.RepliesCause != "manual" || !c.RepliesAt.Equal(e.clock.now()) {
		t.Fatalf("%+v", c)
	}
	if out, _, _ = run("on"); strings.Contains(out, "réponses") {
		t.Fatalf("on, réponses déjà coupées : %q", out)
	}
	out, _, code = run("--json", "on", "--replies")
	if code != 0 || !strings.Contains(out, `"replies":true`) || !cfg().Replies || cfg().RepliesAt != (time.Time{}) {
		t.Fatalf("on --replies --json : %d %q %+v", code, out, cfg())
	}

	// mesh off cuts the replies and cancels the acks waiting.
	queueDirect(t, st, meshQueued{Origin: "ack", Dest: 0x0b, ReplyTo: 7, Emoji: true}, "⏳")
	if out, _, code = run("off"); code != 0 {
		t.Fatalf("off : %d %q", code, out)
	}
	if c := cfg(); c.Replies || c.RepliesCause != "manual" {
		t.Fatalf("%+v", c)
	}
	if s := meshStates(t, st); s["cancelled"] != 1 || s["pending"] != 0 {
		t.Fatalf("%v", s)
	}

	// The deadline stops both.
	run("on", "--replies", "--until", "1h")
	e.clock.add(2 * time.Hour)
	if err := st.meshCheckDeadline(); err != nil {
		t.Fatal(err)
	}
	if c := cfg(); c.Enabled || c.Replies || c.RepliesCause != "deadline" {
		t.Fatalf("échéance : %+v", c)
	}
}

// 027 T024: the lines réponses, confiance, sms mesh, derniers and lien of
// bsms mesh status (contracts/cli.md); the mesh:stop author only there.
func TestMeshStatusReplies(t *testing.T) {
	e, st := meshReplyEnv(t)
	trustNode(t, st, 0x00de0001, "Vieux")
	putMeshNodes(t, st, 0x0a, meshNodeInfo{Num: 0x0b, LongName: "Poche", PublicKey: simKey(0x0b)},
		meshNodeInfo{Num: 0x00de0001, LongName: "Vieux", PublicKey: simKey(0x0c)})
	sent := forwarded(t, e, st, "+687000001", "Tu es bien arrivé ?", 0x0b)
	for i := range 2 {
		if err := st.meshReceive(0x0a, dmFrom(uint32(300+i), sent[0], "Oui")); err != nil {
			t.Fatal(err)
		}
	}
	first := rxRows(t, st)[0].SMS.Int64
	st.db.Exec(`UPDATE sms SET state = 'sent' WHERE id = ?`, first)
	if _, err := st.db.Exec(`INSERT INTO mesh_channel (idx, key, name, role, seen_at)
		VALUES (0, 'pub', 'LongFast', 'primary', ?1), (3, 'direct', 'direct', 'secondary', ?1)`, ts(e.clock.now())); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		t.Helper()
		out, errOut, code := e.run(&fakePhone{}, nil, append([]string{"mesh", "status", "--offline"}, args...)...)
		if code != 0 {
			t.Fatalf("%d %q", code, errOut)
		}
		return out
	}

	out := run()
	prefix := meshKeyPrefix(simKey(0x0b))
	for _, want := range []string{"réponses    actives", "confiance   !0000000b Poche (" + prefix + "…) · !00de0001 Vieux (",
		"clé changée : refaire bsms mesh trust", "sms mesh    2 sur l'heure (10 max) · 2 sur 24 h (20 max) · fenêtre 24 h",
		"derniers    #2 → Jeanne Fictive (+687 00.00.01) en file · #1 → Jeanne Fictive (+687 00.00.01) accepté",
		"lien        à la demande", "⚠ #3 direct (nom réservé)"} {
		if !strings.Contains(out, want) {
			t.Fatalf("%q sans %q", out, want)
		}
	}

	receive(t, e, st, "+687000001", "mesh:stop", 0)
	out = run()
	at := e.clock.now().Local().Format("2006-01-02 15:04")
	if !strings.Contains(out, "réponses    coupées le "+at+" par SMS mesh:stop de Jeanne Fictive (+687 00.00.01)") ||
		!strings.Contains(out, "pour rallumer : bsms mesh on --replies") {
		t.Fatalf("%q", out)
	}
	if out = run("--mask"); strings.Contains(out, "Fictive") || strings.Contains(out, "00.00.01") ||
		!strings.Contains(out, "par SMS mesh:stop de ") {
		t.Fatalf("--mask : %q", out)
	}

	var doc struct {
		Replies struct {
			Enabled           bool
			Cause, By, Window string
			At                *string
			Rate, Daily       int
			LastHour          int `json:"last_hour"`
			LastDay           int `json:"last_day"`
		}
		Trusted []struct {
			Node, Name string
			KeyPrefix  string `json:"key_prefix"`
			KeyChanged bool   `json:"key_changed"`
		}
		Link string
	}
	out = run("--json")
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	r := doc.Replies
	if r.Enabled || r.Cause != "stop" || r.By != "Jeanne Fictive" || r.At == nil || r.Window != "24h" || r.Rate != 10 ||
		r.Daily != 20 || r.LastHour != 2 || r.LastDay != 2 || len(doc.Trusted) != 2 || doc.Trusted[0].KeyPrefix != prefix ||
		doc.Trusted[0].KeyChanged || !doc.Trusted[1].KeyChanged || doc.Link != "on_demand" {
		t.Fatalf("%q", out)
	}
	if out = run("--json", "--mask"); strings.Contains(out, "Fictive") {
		t.Fatalf("--json --mask : %q", out)
	}
}
