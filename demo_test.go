package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fastSimPhone answers at once: the tests need no delay.
func fastSimPhone(t *testing.T) {
	t.Helper()
	old := newDemoPhone
	newDemoPhone = func(seed uint64, now func() time.Time) *simPhone {
		p := newSimPhone(seed, now)
		p.minDelay, p.maxDelay = 0, 0
		return p
	}
	oldSeed := demoSeed
	demoSeed = func() uint64 { return 42 }
	t.Cleanup(func() { newDemoPhone, demoSeed = old, oldSeed })
}

// markDemo turns the test database into a demo database.
func markDemo(t *testing.T, e *testEnv) {
	t.Helper()
	st, err := e.openStore()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.db.Exec(`INSERT INTO setting (name, value) VALUES ('demo', '1')`); err != nil {
		t.Fatal(err)
	}
}

func demoApp(e *testEnv) *app {
	return &app{opts: &options{}, lockDir: e.lockDir, demoDir: filepath.Join(e.lockDir, "demo")}
}

func TestDemoStoreCreated(t *testing.T) {
	e := newTestEnv(t)
	a := demoApp(e)
	rnd := rand.New(rand.NewPCG(1, 2))
	st, fresh, err := a.openDemoStore(true, e.clock.now, seedDemo(true, rnd))
	if err != nil || !fresh || !st.demo {
		t.Fatalf("fresh %v, demo %v, err %v", fresh, st != nil && st.demo, err)
	}
	defer st.Close()
	if user, pass, _, err := st.apiCredentials(); err != nil || user != "demo" || pass != "demo" {
		t.Errorf("identifiants %s / %s, %v", user, pass, err)
	}
	var contacts, optOut, groups int
	st.db.QueryRow(`SELECT count(*), coalesce(sum(sms_opt_out), 0) FROM contact`).Scan(&contacts, &optOut)
	st.db.QueryRow(`SELECT count(*) FROM contact_group`).Scan(&groups)
	if contacts != 30 || optOut != 3 || groups != 4 {
		t.Errorf("%d contacts, %d en refus, %d groupes", contacts, optOut, groups)
	}
	var bad int
	st.db.QueryRow(`SELECT count(*) FROM contact WHERE number NOT LIKE '+687%' OR email NOT LIKE '%@example.nc'
		OR client_id NOT LIKE 'CRM-%'`).Scan(&bad)
	if bad != 0 {
		t.Errorf("%d contacts non fictifs", bad)
	}

	states := map[string]int{}
	rows, err := st.db.Query(`SELECT state, count(*) FROM sms GROUP BY state`)
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for rows.Next() {
		var s string
		var n int
		rows.Scan(&s, &n)
		states[s], total = n, total+n
	}
	rows.Close()
	if total < 7*100 || total > 7*450 || states[statePending] != 0 || states[stateSending] != 0 {
		t.Errorf("historique : %d SMS, %v", total, states)
	}
	for state, want := range map[string]float64{stateSent: 0.85, stateRejected: 0.06, stateUnknown: 0.03,
		stateExpired: 0.04, stateCancelled: 0.02} {
		if got := float64(states[state]) / float64(total); got < want*0.6 || got > want*1.4 {
			t.Errorf("%s : %.3f, attendu ≈ %.2f", state, got, want)
		}
	}
	now := ts(e.clock.now())
	weekAgo := ts(e.clock.now().Add(-7*24*time.Hour - time.Hour))
	st.db.QueryRow(`SELECT count(*) FROM sms WHERE deadline <= enqueued_at OR finished_at > ? OR enqueued_at < ?
		OR finished_at < enqueued_at`, now, weekAgo).Scan(&bad)
	if bad != 0 {
		t.Errorf("%d SMS hors des 7 derniers jours ou mal datés", bad)
	}
	st.db.QueryRow(`SELECT count(*) FROM sms s WHERE state = 'cancelled'
		AND NOT EXISTS (SELECT 1 FROM contact c WHERE c.number = s.number AND c.sms_opt_out)`).Scan(&bad)
	if bad != 0 {
		t.Errorf("%d SMS annulés hors refus des SMS", bad)
	}
	if !storeMissing(a.demoPath()+".new") || !storeMissing(e.db) {
		t.Error("fichier temporaire restant ou vraie base créée")
	}
}

func TestDemoStoreRefusesOtherFiles(t *testing.T) {
	e := newTestEnv(t)
	a := demoApp(e)
	// A real database where the demo one should be: never used nor erased.
	real, err := openStore(a.demoPath(), e.clock.now, 0)
	if err != nil {
		t.Fatal(err)
	}
	real.Close()
	if _, _, err := a.openDemoStore(true, e.clock.now, nil); !errors.Is(err, errNotDemo) {
		t.Errorf("ouverture : %v", err)
	}
	if !storeMissing(a.demoPath()+"-wal") || !storeMissing(a.demoPath()+"-shm") {
		t.Error("fichiers -wal ou -shm créés à côté d'une base qui n'est pas de démo")
	}
	if err := a.resetDemo(); !errors.Is(err, errNotDemo) || storeMissing(a.demoPath()) {
		t.Errorf("--reset : %v", err)
	}
	os.WriteFile(a.demoPath(), []byte("pas une base"), 0o600)
	if _, _, err := a.openDemoStore(true, e.clock.now, nil); !errors.Is(err, errNotDemo) {
		t.Errorf("fichier quelconque : %v", err)
	}
}

func TestDemoStoreNewAndReset(t *testing.T) {
	e := newTestEnv(t)
	a := demoApp(e)
	if _, _, err := a.openDemoStore(false, e.clock.now, nil); !errors.Is(err, errNoDemoDB) {
		t.Fatalf("base absente : %v", err)
	}
	// A preparation interrupted earlier leaves a .new file: replaced.
	os.MkdirAll(a.demoDir, 0o700)
	os.WriteFile(a.demoPath()+".new", []byte("reste"), 0o600)
	st, fresh, err := a.openDemoStore(true, e.clock.now, seedDemoBook)
	if err != nil || !fresh {
		t.Fatalf("fresh %v, %v", fresh, err)
	}
	st.Close()
	if st, fresh, err = a.openDemoStore(true, e.clock.now, nil); err != nil || fresh {
		t.Fatalf("réouverture : fresh %v, %v", fresh, err)
	}

	lock, held, err := acquireServeLock(a.demoPath())
	if err != nil || held != nil {
		t.Fatal(err)
	}
	if err := a.resetDemo(); err == nil || !strings.Contains(err.Error(), "une démo tourne") {
		t.Errorf("--reset pendant une démo : %v", err)
	}
	lock.Close()
	st.Close()
	if err := a.resetDemo(); err != nil || !storeMissing(a.demoPath()) {
		t.Errorf("--reset : %v", err)
	}
}

func TestDemoStoreNeverSendsForReal(t *testing.T) {
	e := newTestEnv(t)
	markDemo(t, e)
	for _, args := range [][]string{
		{"send", "+687000001", "x"},
		{"send", "--queue", "+687000001", "x"},
		{"queue", "poll"},
	} {
		f := &fakePhone{devices: onePhone}
		_, errOut, code := e.run(f, nil, args...)
		if code != 1 || !strings.Contains(errOut, errDemoStore.Error()) || f.opened != 0 {
			t.Errorf("%v : code %d, ouvertures %d, %q", args, code, f.opened, errOut)
		}
	}
	f := &fakePhone{devices: onePhone}
	if _, errOut, code := e.run(f, nil, "send", "--queue", "--no-poll", "+687000001", "x"); code != 0 {
		t.Errorf("mise en file seule : code %d, %q", code, errOut)
	}

	// Even a pass built by hand refuses the real phone on a demo database.
	st := e.open()
	if _, err := e.pass(st, f).run(context.Background()); !errors.Is(err, errDemoStore) || f.opened != 0 {
		t.Errorf("passe : %v, ouvertures %d", err, f.opened)
	}
}

func TestSimPhoneOutcomes(t *testing.T) {
	clock := &fakeClock{t: time.Date(2026, 12, 30, 22, 30, 0, 0, time.UTC)}
	p := newSimPhone(7, clock.now)
	p.minDelay, p.maxDelay = 0, 0
	s, err := p.Open(context.Background(), simDeviceAddr)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[error]int{}
	const n = 20000
	for range n {
		counts[s.Send(context.Background(), "+687000001", "x")]++
	}
	for err, want := range map[error]float64{nil: 1 - simRefused - simUnknown, errRefused: simRefused, errUnknown: simUnknown} {
		if got := float64(counts[err]) / n; got < want*0.8 || got > want*1.2 {
			t.Errorf("%v : %.3f, attendu ≈ %.2f", err, got, want)
		}
	}
	if _, err := p.Open(context.Background(), "AA:BB:CC:DD:EE:FF"); err == nil {
		t.Error("appareil inconnu accepté")
	}

	// The first outage comes within 2 to 3 minutes and lasts 30 to 60 s.
	clock.t = clock.t.Add(3*time.Minute + time.Second)
	if _, err := p.Open(context.Background(), simDeviceAddr); !errors.Is(err, errSimOutage) {
		t.Errorf("pendant la coupure : %v", err)
	}
	if err := s.Send(context.Background(), "+687000001", "x"); !errors.Is(err, errUnknown) {
		t.Errorf("envoi pendant la coupure : %v", err)
	}
	clock.t = clock.t.Add(time.Minute)
	if _, err := p.Open(context.Background(), simDeviceAddr); err != nil {
		t.Errorf("après la coupure : %v", err)
	}

	p.minDelay, p.maxDelay = time.Hour, 2*time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.Send(ctx, "+687000001", "x"); !errors.Is(err, errUnknown) {
		t.Errorf("envoi interrompu : %v", err)
	}
}

func TestDemoTraffic(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	if err := seedDemoBook(st); err != nil {
		t.Fatal(err)
	}
	g := &demoTraffic{st: st, rnd: rand.New(rand.NewPCG(3, 4))}
	var msgs, refused, sms int
	for range 400 {
		ev := g.next()
		var br badRequest
		switch {
		case ev.Err == nil:
			msgs++
			sms += ev.SMS
		case errors.As(ev.Err, &br) && trafficCause(ev.Err) == "destinataire en refus des SMS":
			refused++
		default:
			t.Fatalf("message fictif : %v", ev.Err)
		}
	}
	if refused == 0 || msgs < 300 || sms <= msgs {
		t.Errorf("%d messages, %d SMS, %d refusés", msgs, sms, refused)
	}
	var short, total int
	st.db.QueryRow(`SELECT count(*), coalesce(sum(deadline = ?), 0) FROM sms`,
		ts(e.clock.now().Add(demoShortTTL))).Scan(&total, &short)
	if total != sms || short == 0 || short > total/4 {
		t.Errorf("%d SMS, %d à 45 s", total, short)
	}
	for _, text := range demoTexts {
		if _, _, _, err := prepareText(text); err != nil {
			t.Errorf("%q : %v", text, err)
		}
	}
}

func TestDemoInbound(t *testing.T) {
	p := newSimPhone(1, time.Now)
	steps := 0
	g := &demoInbound{phone: p, rnd: rand.New(rand.NewPCG(5, 6)),
		sleep: func(ctx context.Context, d time.Duration) error {
			if d < demoInboundMin || d > demoInboundMax {
				t.Errorf("attente de %v", d)
			}
			if steps++; steps > 300 {
				return context.Canceled
			}
			return nil
		}}
	g.run(context.Background())
	if len(p.inbox.msgs) != 300 {
		t.Fatalf("%d SMS reçus", len(p.inbox.msgs))
	}
	kinds := map[string]int{}
	for _, m := range p.inbox.msgs {
		switch n := len(demoContacts); {
		case m.Text == "STOP":
			kinds["stop"]++
		case strings.HasPrefix(m.Text, "mesh:famille "):
			kinds["mesh"]++
		case strings.HasPrefix(m.Text, "mesh: "):
			kinds["direct"]++
		case m.Sender == "INFO":
			kinds["info"]++
		case m.Sender >= demoNumber(1) && m.Sender <= demoNumber(n):
			kinds["carnet"]++
		case m.Sender >= demoNumber(100) && m.Sender <= demoNumber(999):
			kinds["inconnu"]++
		default:
			t.Errorf("expéditeur non fictif : %q", m.Sender)
		}
	}
	for _, k := range []string{"stop", "info", "carnet", "inconnu", "mesh", "direct"} {
		if kinds[k] == 0 {
			t.Errorf("aucun SMS %s : %v", k, kinds)
		}
	}
}

// startDemo runs bsms demo args on a free port; it returns the port and a
// function stopping the demo and giving its output.
func startDemo(t *testing.T, e *testEnv, f *fakePhone, args ...string) (int, func() (string, string, int)) {
	t.Helper()
	ready := make(chan int, 1)
	old := serveReady
	serveReady = func(port int) { ready <- port }
	t.Cleanup(func() { serveReady = old })
	ctx, cancel := context.WithCancel(context.Background())
	run := *e
	run.ctx = ctx
	type result struct {
		out, errOut string
		code        int
	}
	done := make(chan result, 1)
	go func() {
		out, errOut, code := run.run(f, nil, append([]string{"demo", "--port", "0"}, args...)...)
		done <- result{out, errOut, code}
	}()
	var res result
	stopped := false
	stop := func() (string, string, int) {
		if !stopped {
			stopped = true
			cancel()
			select {
			case res = <-done:
			case <-time.After(10 * time.Second):
				t.Fatal("la démo ne s'arrête pas")
			}
		}
		return res.out, res.errOut, res.code
	}
	t.Cleanup(func() { stop() })
	select {
	case port := <-ready:
		return port, stop
	case r := <-done:
		t.Fatalf("démo : code %d, %s%s", r.code, r.out, r.errOut)
	case <-time.After(30 * time.Second):
		t.Fatal("la démo ne démarre pas")
	}
	return 0, nil
}

func demoRequest(t *testing.T, method, url, body string) (int, string) {
	t.Helper()
	r, _ := http.NewRequest(method, url, strings.NewReader(body))
	r.SetBasicAuth("demo", "demo")
	r.Header.Set("Accept", "text/html")
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(data)
}

func TestDemoCommand(t *testing.T) {
	fastSimPhone(t)
	e := newTestEnv(t)
	t.Setenv("BSMS_DEVICE", "AA:BB:CC:DD:EE:FF")
	// The real database exists and must stay the same, byte for byte (SC-005).
	real, err := e.openStore()
	if err != nil {
		t.Fatal(err)
	}
	enqueue(t, real, "+687000099", low)
	real.Close()
	before, _ := os.ReadFile(e.db)
	f := &fakePhone{devices: onePhone}
	// A fictitious SMS waits in the simulated inbox: the demo fetches it
	// as serve would (FR-020).
	sim := newDemoPhone
	newDemoPhone = func(seed uint64, now func() time.Time) *simPhone {
		p := sim(seed, now)
		p.receive(demoNumber(1), "Bien reçu, merci !")
		return p
	}
	port, stop := startDemo(t, e, f, "--no-history", "--no-traffic")
	base := fmt.Sprintf("http://127.0.0.1:%d", port)

	var code int
	var body string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if code, body = demoRequest(t, "GET", base+"/inbox", ""); strings.Contains(body, "Bien reçu") {
			break
		}
	}
	if code != 200 || !strings.Contains(body, `"simulation":true`) || !strings.Contains(body, "Bien reçu") {
		t.Errorf("/inbox : %d %s", code, body)
	}

	code, body = demoRequest(t, "GET", base+"/health", "")
	if code != 200 || !strings.Contains(body, `"simulation":true`) || !strings.Contains(body, "envoi simulé") {
		t.Errorf("/health : %d %s", code, body)
	}
	for _, page := range []string{"/", "/dashboard", "/inconnue"} {
		_, body := demoRequest(t, "GET", base+page, "")
		if !strings.Contains(body, "<title>[démo] ") || !strings.Contains(body, "SIMULATION — aucun SMS") {
			t.Errorf("%s sans bandeau SIMULATION", page)
		}
	}
	code, body = demoRequest(t, "POST", base+"/messages", `{"textMessage":{"text":"Bonjour"},"phoneNumbers":["demo-01"]}`)
	if code != http.StatusAccepted {
		t.Fatalf("POST /messages : %d %s", code, body)
	}
	var msg struct{ ID string }
	json.Unmarshal([]byte(body), &msg)
	deadline := time.Now().Add(10 * time.Second)
	for {
		_, body = demoRequest(t, "GET", base+"/messages/"+msg.ID, "")
		if !strings.Contains(body, `"Pending"`) || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if strings.Contains(body, `"Pending"`) {
		t.Errorf("SMS jamais traité : %s", body)
	}

	_, errOut, code := stop()
	if strings.Contains(errOut, "+687") || strings.Contains(errOut, "Bonjour") {
		t.Errorf("numéro ou texte dans le journal : %q", errOut)
	}
	if code != 0 || !strings.HasPrefix(errOut, "SIMULATION : aucun SMS ne sera envoyé\n") ||
		!strings.Contains(errOut, "démo · identifiants : demo / demo") {
		t.Errorf("code %d, %q", code, errOut)
	}
	for _, line := range strings.Split(strings.TrimSpace(errOut), "\n")[1:] {
		if !strings.HasPrefix(line, demoLogPrefix) {
			t.Errorf("ligne sans préfixe : %q", line)
		}
	}
	after, _ := os.ReadFile(e.db)
	if f.opened != 0 || string(before) != string(after) {
		t.Errorf("vrai téléphone ouvert %d fois, ou vraie base modifiée", f.opened)
	}

	// The commands that only read work on the demo database.
	t.Setenv("BSMS_DB", "")
	demo := *e
	demo.db = filepath.Join(e.lockDir, "demo", "bsms.db")
	out, errOut, code := demo.run(f, nil, "queue", "history", "--json")
	if code != 0 || !strings.Contains(out, `"alias":"demo-01"`) || strings.Contains(out, "+687000099") {
		t.Errorf("historique de la démo : code %d, %s%s", code, out, errOut)
	}
}

func TestDemoCommandOptions(t *testing.T) {
	fastSimPhone(t)
	e := newTestEnv(t)
	demo := *e
	demo.db = filepath.Join(e.lockDir, "demo", "bsms.db")
	_, stop := startDemo(t, e, &fakePhone{}, "--no-history", "--no-traffic")
	stop()
	count := func(table string) int {
		st, err := demo.openStore()
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		var n int
		st.db.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n)
		return n
	}
	if n := count("sms"); n != 0 {
		t.Errorf("--no-history : %d SMS", n)
	}
	demo.mustRun(&fakePhone{}, nil, "contact", "add", "ajout", "+687000099")
	if n := count("contact"); n != 31 {
		t.Fatalf("%d contacts", n)
	}
	_, stop = startDemo(t, e, &fakePhone{}, "--reset", "--no-history", "--no-traffic")
	stop()
	if n := count("contact"); n != 30 {
		t.Errorf("--reset : %d contacts", n)
	}

	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	port := busy.Addr().(*net.TCPAddr).Port
	_, errOut, code := e.run(&fakePhone{}, nil, "demo", "--port", fmt.Sprint(port))
	if code != 1 || !strings.Contains(errOut, "choisissez un autre port avec --port") {
		t.Errorf("port occupé : code %d, %q", code, errOut)
	}
}

func TestDemoCommandJSON(t *testing.T) {
	fastSimPhone(t)
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	port, stop := startDemo(t, e, f, "--json", "--no-history", "--pace", "charge")
	demoRequest(t, "GET", fmt.Sprintf("http://127.0.0.1:%d/health", port), "")
	time.Sleep(3 * time.Second)
	out, _, code := stop()
	lines := 0
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		lines++
		m := decode(t, sc.Text())
		if m["simulation"] != true {
			t.Errorf("ligne sans simulation : %s", sc.Text())
		}
	}
	if code != 0 || lines < 2 {
		t.Errorf("code %d, %d lignes", code, lines)
	}
}

func TestDemoCommandErrors(t *testing.T) {
	e := newTestEnv(t)
	for _, c := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"demo", "--pace", "vite"}, 2, "--pace invalide"},
		{[]string{"demo", "--port", "70000"}, 2, "--port invalide"},
		{[]string{"demo", "--console", "--json"}, 2, "incompatibles"},
		{[]string{"console", "--demo"}, 2, "terminal"},
	} {
		out, errOut, code := e.run(&fakePhone{}, nil, c.args...)
		if code != c.code || !strings.Contains(out+errOut, c.want) {
			t.Errorf("%v : code %d, %q", c.args, code, out+errOut)
		}
	}
	old := tuiTerminal
	tuiTerminal = func(io.Reader, io.Writer) bool { return true }
	t.Cleanup(func() { tuiTerminal = old })
	for _, args := range [][]string{{"console", "--demo"}, {"contact", "console", "--demo"}} {
		_, errOut, code := e.run(&fakePhone{}, nil, args...)
		if code != 1 || !strings.Contains(errOut, errNoDemoDB.Error()) {
			t.Errorf("%v : code %d, %q", args, code, errOut)
		}
	}

	// A demo already running on the database.
	fastSimPhone(t)
	startDemo(t, e, &fakePhone{}, "--no-history", "--no-traffic")
	_, errOut, code := e.run(&fakePhone{}, nil, "demo", "--port", "0", "--reset")
	if code != 1 || !strings.Contains(errOut, "une démo tourne") {
		t.Errorf("--reset pendant une démo : code %d, %q", code, errOut)
	}
	_, errOut, code = e.run(&fakePhone{}, nil, "demo", "--port", "0")
	if code != 1 || !strings.Contains(errOut, "une démo tourne déjà") {
		t.Errorf("seconde démo : code %d, %q", code, errOut)
	}
}

func TestConsoleOnDemoStoreIsSimulated(t *testing.T) {
	e := newTestEnv(t)
	markDemo(t, e)
	st := e.open()
	f := &fakePhone{devices: onePhone}
	a := demoApp(e)
	a.phone = f
	m, err := newTUIModel(a, st, context.Background(), newStyles(false), viewQueue)
	if err != nil {
		t.Fatal(err)
	}
	m.width, m.height = 120, 30
	if !strings.Contains(strings.Join(m.headerLines(), "\n"), "SIMULATION") {
		t.Error("en-tête sans SIMULATION")
	}
	a.simulate(filepath.Dir(st.path))
	if _, sim := a.phone.(*simPhone); !sim || a.opts.device != simDeviceAddr || a.lockDir != filepath.Dir(st.path) {
		t.Errorf("console sur une base de démo : téléphone %T, appareil %q", a.phone, a.opts.device)
	}
}

// A demo database talks to the simulated node only: mesh.node is ignored,
// nothing is opened, neither network nor serial port (FR-015).
func TestDemoMeshNeverOpensNode(t *testing.T) {
	e := newTestEnv(t)
	markDemo(t, e)
	n, addr := startSimNode(t)
	st := e.open()
	putSetting(st.db, meshNodeS, addr)
	out, errOut, code := e.run(&fakePhone{}, nil, "mesh", "send", "--channel", "famille", "démo")
	if code != 0 || !strings.Contains(out, "remis au nœud !0000000a") {
		t.Fatalf("%d %q %q", code, out, errOut)
	}
	if s, _ := n.counts(); s != 0 || len(n.packets()) != 0 {
		t.Fatal("la démo a ouvert le nœud réglé")
	}
}

// The demo forwards the mesh: SMS of the team to famille, not the others.
func TestDemoMeshTraffic(t *testing.T) {
	e := newTestEnv(t)
	st, _, err := demoApp(e).openDemoStore(true, e.clock.now, seedDemo(false, rand.New(rand.NewPCG(1, 2))))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	e.clock.add(time.Minute)
	st.insertReceived("demo", "1", demoNumber(1), e.clock.now(), "mesh:famille Bien reçu, merci !")
	st.insertReceived("demo", "2", demoNumber(10), e.clock.now(), "mesh:famille Bien reçu, merci !")
	st.insertReceived("demo", "3", demoNumber(3), e.clock.now(), "Bien reçu, merci !")
	if countEvents(t, st, "mesh_enqueued") != 1 || countEvents(t, st, "mesh_refused") != 1 {
		t.Fatal("un transfert, un refus")
	}
	r, err := st.meshPass(context.Background())
	if err != nil || r.Sent != 1 || r.Node != "!0000000a" {
		t.Fatalf("%+v %v", r, err)
	}
}

// The demo's trusted node answers one direct message in two, after 5 to
// 20 s, never a reaction nor a message to another node (research.md R14).
func TestDemoMeshReplier(t *testing.T) {
	r := demoMeshReplier()
	answered := 0
	for i := range 10 {
		text, after, ok := r(meshPacket{To: demoMeshNode, ID: uint32(i + 1), Portnum: meshTextPort})
		if ok != (i%2 == 0) {
			t.Fatalf("message %d : réponse %v", i, ok)
		}
		if ok {
			answered++
			if text == "" || after < demoMeshReplyMin || after > demoMeshReplyMax {
				t.Fatalf("%q après %v", text, after)
			}
		}
	}
	for _, p := range []meshPacket{{To: demoMeshNode, Emoji: 1}, {To: 0x0b}, {To: demoMeshNode, Emoji: 1}} {
		if _, _, ok := r(p); ok {
			t.Fatalf("réponse à %+v", p)
		}
	}
	if answered != 5 {
		t.Fatalf("%d réponses", answered)
	}
}

// In the demo, a mesh: SMS of the team goes to « Poche (démo) », whose
// answer becomes an SMS of the queue; neither the node set nor a real
// phone is ever opened (FR-017).
func TestDemoMeshReplies(t *testing.T) {
	min, max, every, retry := demoMeshReplyMin, demoMeshReplyMax, meshLoopEvery, meshRetry
	demoMeshReplyMin, demoMeshReplyMax, meshLoopEvery, meshRetry = 10*time.Millisecond, 20*time.Millisecond, 20*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { demoMeshReplyMin, demoMeshReplyMax, meshLoopEvery, meshRetry = min, max, every, retry })
	e := newTestEnv(t)
	st, _, err := demoApp(e).openDemoStore(true, e.clock.now, seedDemo(false, rand.New(rand.NewPCG(1, 2))))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	n, addr := startSimNode(t)
	putSetting(st.db, meshNodeS, addr)
	trusted, err := st.meshTrusted()
	if err != nil || len(trusted) != 1 || trusted[0].Num != demoMeshNode || trusted[0].Name != "Poche (démo)" {
		t.Fatalf("%+v %v", trusted, err)
	}
	if !st.meshLinkWanted() {
		t.Fatal("la démo ne garde pas le lien")
	}
	e.clock.add(time.Minute)
	for i, text := range []string{"mesh: Bien reçu, merci !", "mesh: Oui, à demain."} {
		st.insertReceived("demo", fmt.Sprint(i), demoNumber(1), e.clock.now(), text)
	}
	if countEvents(t, st, "mesh_enqueued") != 2 {
		t.Fatal("deux transferts directs")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { st.meshLink(ctx, func(string) {}); close(done) }()
	defer func() { cancel(); <-done }()
	waitFor(t, "réponse de Poche (démo) en file", func() bool { return countEvents(t, st, "mesh_rx_queued") == 1 })
	var sms int
	if err := st.db.QueryRow(`SELECT count(*) FROM sms WHERE mesh_rx_id IS NOT NULL AND number = ?`, demoNumber(1)).Scan(&sms); err != nil || sms != 1 {
		t.Fatalf("%d SMS nés du mesh : %v", sms, err)
	}
	if s, _ := n.counts(); s != 0 || len(n.packets()) != 0 {
		t.Fatal("la démo a ouvert le nœud réglé")
	}
}
