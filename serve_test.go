package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// startServe runs bsms serve args on a free port until the test ends; it
// returns the port and a function stopping serve and giving its output.
func startServe(t *testing.T, e *testEnv, f *fakePhone, args ...string) (int, func() (string, string, int)) {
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
		out, errOut, code := run.run(f, nil, append([]string{"serve", "--port", "0"}, args...)...)
		done <- result{out, errOut, code}
	}()
	var stop func() (string, string, int)
	var once bool
	var res result
	stop = func() (string, string, int) {
		if !once {
			once = true
			cancel()
			select {
			case res = <-done:
			case <-time.After(10 * time.Second):
				t.Fatal("serve ne s'arrête pas")
			}
		}
		return res.out, res.errOut, res.code
	}
	t.Cleanup(func() { stop() })
	select {
	case port := <-ready:
		return port, stop
	case r := <-done:
		t.Fatalf("serve : code %d, %s%s", r.code, r.out, r.errOut)
	case <-time.After(10 * time.Second):
		t.Fatal("serve ne démarre pas")
	}
	return 0, nil
}

func password(t *testing.T, e *testEnv) string {
	t.Helper()
	_, pass, _, err := e.open().apiCredentials()
	if err != nil {
		t.Fatal(err)
	}
	return pass
}

func request(t *testing.T, method, url, pass, body string) (int, map[string]any) {
	t.Helper()
	r, _ := http.NewRequest(method, url, strings.NewReader(body))
	r.SetBasicAuth("bsms", pass)
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var doc map[string]any
	json.NewDecoder(resp.Body).Decode(&doc)
	return resp.StatusCode, doc
}

func (f *fakePhone) sentCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sent)
}

// waitFor polls cond for up to 5 s.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !cond(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("délai dépassé : %s", what)
		}
	}
}

func TestServeSendsAPIMessage(t *testing.T) {
	e := newTestEnv(t)
	addressBook(e)
	e.mustRun(&fakePhone{}, nil, "contact", "edit", "michele", "--first-name", "Michèle", "--last-name", "Fictive",
		"--client-id", "CRM-0001", "--email", "michele@example.nc", "--organization", "Example SARL")
	f := &fakePhone{devices: onePhone}
	port, stop := startServe(t, e, f)
	pass := password(t, e)
	if len(pass) != 20 {
		t.Fatalf("mot de passe %q", pass)
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	code, doc := request(t, "POST", base+"/messages", pass,
		`{"textMessage":{"text":"Bonjour"},"phoneNumbers":["michele"]}`)
	if code != 202 || doc["state"] != "Pending" {
		t.Fatalf("%d %v", code, doc)
	}
	// Woken at once: sent well before the 500 ms polling interval would matter.
	waitFor(t, "envoi", func() bool { return f.sentCount() == 1 })
	waitFor(t, "état Processed", func() bool {
		_, doc := request(t, "GET", base+"/messages/"+doc["id"].(string), pass, "")
		return doc["state"] == "Processed"
	})
	if code, _ := request(t, "GET", fmt.Sprintf("http://[::1]:%d/health", port), "", ""); code != 200 {
		t.Errorf("[::1] : %d", code)
	}

	// A second serve on the same database refuses to start.
	_, errOut, c := e.run(&fakePhone{}, nil, "serve", "--port", "0")
	if c != 1 || !strings.Contains(errOut, fmt.Sprintf("bsms serve tourne déjà pour cette base (port %d)", port)) {
		t.Errorf("second serve : %d %s", c, errOut)
	}
	if s, ok := readServeState(e.db); !ok || s != (serveState{port, true}) {
		t.Errorf("état %v %v", s, ok)
	}

	out, errOut, c := stop()
	if c != 0 || out != "" {
		t.Fatalf("arrêt : %d %s%s", c, out, errOut)
	}
	for _, want := range []string{
		fmt.Sprintf(`level=INFO msg="API bsms" url="http://127.0.0.1:%d http://[::1]:%d" docs=http://127.0.0.1:%d/docs/ user=bsms password="bsms config get api.password"`, port, port, port),
		`level=INFO msg="traitement de la file : actif" queue=default`,
		"level=INFO msg=requête method=POST route=/messages status=202",
		"level=INFO msg=envoyé event=sent", "level=INFO msg=arrêté event=stopped",
	} {
		if !strings.Contains(errOut, want) {
			t.Errorf("journal sans %q :\n%s", want, errOut)
		}
	}
	// SC-005: neither number, alias, name, text, password nor message id;
	// nor the contact fields of 012 (research.md R10).
	for _, secret := range []string{"+687000001", "michele", "Michèle", "Bonjour", pass, doc["id"].(string),
		"CRM-", "@example", "Fictive", "Example SARL"} {
		if strings.Contains(errOut, secret) {
			t.Errorf("le journal contient %q", secret)
		}
	}
	if _, ok := readServeState(e.db); ok {
		t.Error("verrou de serve encore pris")
	}
}

// Without --no-poll, serve sends what bsms send --queue --no-poll enqueued,
// within its 500 ms polling interval.
func TestServePollsDatabase(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	startServe(t, e, f, "--json")
	e.mustRun(f, nil, "send", "--queue", "--no-poll", "+687000002", "par la CLI")
	waitFor(t, "envoi", func() bool { return f.sentCount() == 1 })
}

func TestServeNoPoll(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	port, stop := startServe(t, e, f, "--no-poll", "--json")
	pass := password(t, e)
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	if code, _ := request(t, "POST", base+"/messages", pass, `{"textMessage":{"text":"x"},"phoneNumbers":["+687000001"]}`); code != 202 {
		t.Fatal(code)
	}
	if _, doc := request(t, "GET", base+"/health", "", ""); doc["status"] != "warn" {
		t.Errorf("santé %v", doc)
	}
	if s, ok := readServeState(e.db); !ok || s.Poll {
		t.Errorf("état %v %v", s, ok)
	}
	time.Sleep(700 * time.Millisecond)
	out, errOut, code := stop()
	if f.sentCount() != 0 || code != 0 || !strings.Contains(errOut, "traitement de la file : désactivé") {
		t.Errorf("%d envois, code %d, %s", f.sentCount(), code, errOut)
	}
	// --json: one JSON object per line on stdout, with the request.
	var events []string
	for line := range strings.Lines(out) {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("ligne %q : %v", line, err)
		}
		events = append(events, fmt.Sprint(m["event"], " ", m["route"]))
	}
	// The API's enqueue comes from the journal, between or after the requests.
	slices.Sort(events)
	if strings.Join(events, ",") != "enqueued <nil>,request /health,request /messages" {
		t.Errorf("JSON Lines %v", events)
	}
}

func TestServeErrors(t *testing.T) {
	e := newTestEnv(t)
	for _, port := range []string{"-1", "65536"} {
		if _, errOut, code := e.run(&fakePhone{}, nil, "serve", "--port", port); code != 2 {
			t.Errorf("--port %s : %d %s", port, code, errOut)
		}
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"serve", "--console", "--json"}, "incompatibles"},
		{[]string{"serve", "--console", "--verbose"}, "--verbose"},
		{[]string{"serve", "--console"}, "terminal"},
	} {
		if out, errOut, code := e.run(&fakePhone{}, nil, c.args...); code != 2 || !strings.Contains(out+errOut, c.want) {
			t.Errorf("%v : %d %s", c.args, code, out+errOut)
		}
	}
	port, _ := startServe(t, e, &fakePhone{devices: onePhone}, "--no-poll")
	other := newTestEnv(t)
	_, errOut, code := other.run(&fakePhone{}, nil, "serve", "--port", fmt.Sprint(port))
	if code != 1 || !strings.Contains(errOut, fmt.Sprintf("port %d occupé : choisis-en un autre avec --port", port)) {
		t.Errorf("port occupé : %d %s", code, errOut)
	}
}

// With serve sending the queue, send --queue only follows its SMS: its own
// phone (without any device) is never used (research R6).
func TestSendFollowsServe(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	startServe(t, e, f)
	cli := &fakePhone{}
	out, errOut, code := e.run(cli, nil, "send", "--queue", "+687000001", "Bonjour")
	if code != 0 || !strings.Contains(out, "pris en charge par bsms serve") ||
		!strings.Contains(out, "file default : 1 envoyé, 0 rejeté, 0 inconnu, 0 expiré, 0 en attente") {
		t.Errorf("code %d\n%s%s", code, out, errOut)
	}
	out, _, code = e.run(cli, nil, "send", "--queue", "--json", "+687000002", "Bonjour")
	doc := decode(t, out)
	if code != 0 || doc["via"] != "serve" || doc["poll"].(map[string]any)["sent"] != float64(1) {
		t.Errorf("JSON : %d %v", code, doc)
	}
	if f.sentCount() != 2 || cli.sentCount() != 0 {
		t.Errorf("envois serve %d, CLI %d", f.sentCount(), cli.sentCount())
	}
}

// If serve cannot send within --timeout, the SMS stays queued: code 4.
func TestSendFollowsServeTimeout(t *testing.T) {
	e := newTestEnv(t)
	startServe(t, e, &fakePhone{devices: onePhone, openErr: errors.New("hôte injoignable")})
	out, errOut, code := e.run(&fakePhone{}, nil, "send", "--queue", "--timeout", "1s", "+687000001", "x")
	if code != 4 || !strings.Contains(errOut, servedHint) {
		t.Errorf("code %d\n%s%s", code, out, errOut)
	}
}

// With serve --no-poll, send --queue runs its own pass as in v0.6.0.
func TestSendWithServeNoPoll(t *testing.T) {
	e := newTestEnv(t)
	startServe(t, e, &fakePhone{devices: onePhone}, "--no-poll")
	cli := &fakePhone{devices: onePhone}
	out, errOut, code := e.run(cli, nil, "send", "--queue", "+687000001", "x")
	if code != 0 || strings.Contains(out, "bsms serve") || cli.sentCount() != 1 {
		t.Errorf("code %d\n%s%s", code, out, errOut)
	}
}

// A new serve forgets the state left by the previous one as soon as it holds
// the lock: until it writes its own, send --queue sees no serve.
func TestServeLockStaleState(t *testing.T) {
	e := newTestEnv(t)
	e.open()
	if err := os.WriteFile(serveLockPath(e.db), []byte(`{"port":1234,"poll":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	f, held, err := acquireServeLock(e.db)
	if err != nil || held != nil {
		t.Fatal(err, held)
	}
	defer f.Close()
	if s, ok := readServeState(e.db); ok {
		t.Errorf("état périmé lu : %v", s)
	}
	writeServeState(f, serveState{8080, false})
	if s, ok := readServeState(e.db); !ok || s != (serveState{8080, false}) {
		t.Errorf("état %v %v", s, ok)
	}
}

// enableInbox enables the reception, then puts n SMS in the phone.
func enableInbox(t *testing.T, e *testEnv, f *fakePhone, n int) {
	t.Helper()
	if err := e.open().setInboxEnabled("true"); err != nil {
		t.Fatal(err)
	}
	for i := range n {
		e.clock.add(time.Minute)
		f.receive("+687000001", e.clock.now(), fmt.Sprint("Bonjour ", i))
	}
}

func (e *testEnv) receivedCount(t *testing.T) int {
	t.Helper()
	list, _, _, err := e.open().listReceived(inboxFilter{})
	if err != nil {
		t.Fatal(err)
	}
	return len(list)
}

func (f *fakePhone) listedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.listed
}

// US1: serve fetches the received SMS, again after inbox.interval, and
// reports the last fetch in /health.
func TestServeFetchesInbox(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	enableInbox(t, e, f, 1)
	port, stop := startServe(t, e, f, "--json")
	waitFor(t, "relève", func() bool { return e.receivedCount(t) == 1 })
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	waitFor(t, "santé", func() bool {
		_, doc := request(t, "GET", base+"/health", "", "")
		in, _ := doc["inbox"].(map[string]any)
		return in["enabled"] == true && in["last_fetch"] != nil && in["last_error"] == nil
	})
	// Not due yet: no new fetch until the interval elapsed.
	listed := f.listedCount()
	f.receive("+687000001", e.clock.now(), "Bonjour 1")
	time.Sleep(700 * time.Millisecond)
	if f.listedCount() != listed || e.receivedCount(t) != 1 {
		t.Errorf("relève avant l'intervalle : %d → %d", listed, f.listedCount())
	}
	e.clock.add(time.Hour)
	waitFor(t, "seconde relève", func() bool { return e.receivedCount(t) == 2 })
	out, errOut, code := stop()
	if code != 0 || strings.Count(out, `"sms_received"`) != 2 || strings.Contains(out, "Bonjour") {
		t.Errorf("code %d\n%s%s", code, out, errOut)
	}
}

// Reception disabled: serve never lists the phone's messages.
func TestServeInboxDisabled(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	port, _ := startServe(t, e, f)
	time.Sleep(700 * time.Millisecond)
	if f.listedCount() != 0 {
		t.Errorf("%d listages", f.listedCount())
	}
	_, doc := request(t, "GET", fmt.Sprintf("http://127.0.0.1:%d/health", port), "", "")
	if in, _ := doc["inbox"].(map[string]any); in["enabled"] != false || in["last_fetch"] != nil {
		t.Errorf("santé %v", doc["inbox"])
	}
}

// #168: started with SMS waiting (a PC switched on now and then), serve
// fetches after the first SMS sent, not once the whole queue is empty.
func TestServeFetchesAtStart(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	enableInbox(t, e, f, 2)
	st := e.open()
	for range 3 {
		enqueue(t, st, "+687000002", low)
	}
	var listedAtSend []int
	f.onSend = func(context.Context, string, string) error {
		listedAtSend = append(listedAtSend, f.listedCount())
		return nil
	}
	startServe(t, e, f)
	waitFor(t, "relève et envois", func() bool { return e.receivedCount(t) == 2 && f.sentCount() == 3 })
	f.mu.Lock()
	defer f.mu.Unlock()
	if fmt.Sprint(listedAtSend) != "[0 1 1]" {
		t.Errorf("listages au moment des envois %v", listedAtSend)
	}
}

// #168: a queue that never empties does not starve the reception: once
// inbox.interval elapsed, the fetch goes between two SMS, then the sending
// resumes; the SMS already fetched are not fetched again.
func TestServeFetchesDespiteBusyQueue(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	enableInbox(t, e, f, 1)
	st := e.open()
	enqueue(t, st, "+687000002", low)
	refill := e.open()
	var mu sync.Mutex
	sent := 0
	f.onSend = func(context.Context, string, string) error {
		mu.Lock()
		defer mu.Unlock()
		if sent++; sent < 2000 {
			enqueue(t, refill, "+687000002", low)
		}
		return nil
	}
	var pendingAtGet []int
	f.onMessage = func() {
		pending, _, _ := st.countActive()
		pendingAtGet = append(pendingAtGet, pending)
	}
	startServe(t, e, f)
	waitFor(t, "relève au démarrage", func() bool { return e.receivedCount(t) == 1 })
	for i := 2; i <= 3; i++ {
		f.receive("+687000003", e.clock.now(), fmt.Sprint("Rattrapage ", i))
		before := f.sentCount()
		e.clock.add(time.Hour)
		waitFor(t, "relève malgré la file", func() bool { return e.receivedCount(t) == i })
		waitFor(t, "reprise des envois", func() bool { return f.sentCount() > before+1 })
	}
	f.mu.Lock()
	gets := len(f.gets)
	f.mu.Unlock()
	if gets != 3 || slices.Contains(pendingAtGet, 0) {
		t.Errorf("%d téléchargements, file au moment des relèves %v", gets, pendingAtGet)
	}
}

// serve --no-poll sends nothing but still fetches.
func TestServeNoPollFetches(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	enableInbox(t, e, f, 1)
	startServe(t, e, f, "--no-poll")
	waitFor(t, "relève", func() bool { return e.receivedCount(t) == 1 })
}

// TestServeFollowsJournal checks US2: an event written by another store
// appears once in the log of serve within 2 s; older ones are not rewritten.
func TestServeFollowsJournal(t *testing.T) {
	e := newTestEnv(t)
	other := e.open()
	other.bell = newJournalBell() // another process: no shared bell
	before := enqueue(t, other, "+687000001", low)
	m := enqueue(t, other, "+687000002", low)
	countCancelled := func(out string) (n int, source string) {
		for line := range strings.Lines(out) {
			var doc map[string]any
			if json.Unmarshal([]byte(line), &doc) == nil && doc["event"] == "cancelled" {
				n++
				source, _ = doc["source"].(string)
			}
		}
		return n, source
	}

	_, stop := startServe(t, e, &fakePhone{}, "--no-poll", "--json")
	if _, err := other.cancel(m.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond)
	out, errOut, code := stop()
	if n, src := countCancelled(out); code != 0 || n != 1 || src != sourceCLI {
		t.Errorf("annulation %d fois (%s), code %d : %s%s", n, src, code, out, errOut)
	}
	if strings.Contains(out, fmt.Sprintf(`"id":%d`, before.ID)) {
		t.Errorf("événement antérieur réécrit : %s", out)
	}

	_, stop = startServe(t, e, &fakePhone{}, "--no-poll", "--json")
	time.Sleep(200 * time.Millisecond)
	if out, _, _ := stop(); strings.Contains(out, `"cancelled"`) {
		t.Errorf("réécrit après redémarrage : %s", out)
	}
}

// serve cleans up the history on its own, with its origin (T033).
func TestServeCleanup(t *testing.T) {
	old := cleanupEvery
	cleanupEvery = 50 * time.Millisecond
	t.Cleanup(func() { cleanupEvery = old })
	e := newTestEnv(t)
	st := e.open()
	m := enqueue(t, st, "+687000001", low)
	_, stop := startServe(t, e, &fakePhone{}, "--no-poll", "--json")
	defer stop()
	if _, err := st.db.Exec(`UPDATE sms SET state = 'sent', finished_at = ? WHERE id = ?`,
		ts(e.clock.now().Add(-60*24*time.Hour)), m.ID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		evs, err := st.events(eventFilter{Names: []string{"history_pruned"}})
		if err != nil {
			t.Fatal(err)
		}
		if len(evs) == 1 && evs[0].Source == sourceServe && evs[0].Count == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("pas de nettoyage par serve : %+v", evs)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := st.get(m.ID); err == nil {
		t.Error("SMS pas effacé")
	}
}

// serve forwards the mesh: SMS received → packet on the fake node; node
// cut then back → sent; a restart loses nothing (SC-004).
func TestServeMesh(t *testing.T) {
	_, st, n := meshPassEnv(t)
	e := newTestEnv(t)
	e.db = st.path
	e.clock = &fakeClock{t: st.now()}
	every, retry := meshLoopEvery, meshRetry
	meshLoopEvery, meshRetry = 20*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { meshLoopEvery, meshRetry = every, retry })
	seedBook(t, st)
	putSetting(st.db, meshEnabledS, "true")
	putSetting(st.db, meshSinceS, ts(st.now().Add(-time.Hour)))
	st.setMeshRight("@famille", "famille", true)

	waitFor := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !ok() {
			if time.Now().After(deadline) {
				t.Fatal(what)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	_, stop := startServe(t, e, &fakePhone{}, "--no-poll")
	st.insertReceived("tel", "1", "+687000001", st.now(), "mesh:famille Tu es bien arrivé ?")
	waitFor("SMS reçu → paquet", func() bool { return len(n.packets()) == 1 })
	if p := n.packets()[0]; string(p.Payload) != "Jeanne Fictive : Tu es bien arrivé ?" || p.Channel != 1 {
		t.Fatalf("%+v", p)
	}

	n.set(func(n *simNode) { n.Unreachable = true })
	st.insertReceived("tel", "2", "+687000003", st.now(), "mesh:famille nœud coupé")
	waitFor("nœud perdu", func() bool { return countEvents(t, st, "mesh_node_lost") == 1 })
	stop()

	n.set(func(n *simNode) { n.Unreachable = false })
	_, stop = startServe(t, e, &fakePhone{}, "--no-poll")
	defer stop()
	waitFor("reprise après redémarrage", func() bool { return len(n.packets()) == 2 })
	waitFor("nœud de retour", func() bool { return countEvents(t, st, "mesh_node_back") == 1 })
	waitFor("deux remis, rien d'autre", func() bool {
		got := meshStates(t, st)
		return got["sent"] == 2 && len(got) == 1
	})
}

// 027: with a trusted node, serve keeps one session with the node
// (research.md R4), and goes back to the short passes without it.
func TestServeMeshLink(t *testing.T) {
	_, st, n := meshPassEnv(t)
	e := newTestEnv(t)
	e.db = st.path
	e.clock = &fakeClock{t: st.now()}
	every, retry, beat := meshLoopEvery, meshRetry, meshHeartbeatEvery
	meshLoopEvery, meshRetry, meshHeartbeatEvery = 20*time.Millisecond, 50*time.Millisecond, 100*time.Millisecond
	onText := meshOnText
	var mu sync.Mutex
	var heard []meshPacket
	meshOnText = func(_ *store, own uint32, p meshPacket) error {
		mu.Lock()
		defer mu.Unlock()
		if own == 0x0a {
			heard = append(heard, p)
		}
		return nil
	}
	t.Cleanup(func() {
		meshLoopEvery, meshRetry, meshHeartbeatEvery = every, retry, beat
		meshOnText = onText
	})
	n.setNodes(meshNodeInfo{Num: 0x0b, LongName: "Poche", PublicKey: simKey(0x0b)})
	trustNode(t, st, 0x0b, "Poche")
	putSetting(st.db, meshEnabledS, "true")
	putSetting(st.db, meshSinceS, ts(st.now().Add(-time.Hour)))

	_, stop := startServe(t, e, &fakePhone{}, "--no-poll")
	defer stop()
	waitUntil(t, "session ouverte", func() bool { s, _ := n.counts(); return s == 1 })
	queueMesh(t, st, "pub", "a")
	waitUntil(t, "file passée", func() bool { return len(n.packets()) == 1 })
	queueDirect(t, st, meshQueued{Origin: "ack", Dest: 0x0b, ReplyTo: 7, Emoji: true}, "✅")
	waitUntil(t, "accusé passé", func() bool { return len(n.packets()) == 2 })
	if s, _ := n.counts(); s != 1 {
		t.Fatalf("une seule session : %d", s)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if release, err := acquireMeshLock(ctx, st.path); !errors.Is(err, errMeshBusy) {
		release()
		t.Fatalf("verrou mesh tenu : %v", err)
	}
	waitUntil(t, "heartbeat", func() bool { return n.heartbeatCount() > 0 })

	n.announce(meshNodeInfo{Num: 0x00de0001, LongName: "Vieux"})
	waitUntil(t, "node_info copié", func() bool {
		list, _ := st.meshNodes()
		return len(list) == 2
	})
	n.inject(n.dm(0x0b, 5, "bonjour", 0))
	waitUntil(t, "message direct entendu", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(heard) == 1 && heard[0].From == 0x0b && heard[0].ID == 5
	})

	n.set(func(n *simNode) { n.Unreachable = true; n.current.Close() })
	waitUntil(t, "nœud perdu", func() bool { return countEvents(t, st, "mesh_node_lost") == 1 })
	n.set(func(n *simNode) { n.Unreachable = false })
	waitUntil(t, "nœud de retour", func() bool { return countEvents(t, st, "mesh_node_back") == 1 })
	if s, _ := n.counts(); s != 2 {
		t.Fatalf("nouvelle session : %d", s)
	}

	if _, err := st.meshUntrust(0x0b); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "déconnexion", func() bool { _, d := n.counts(); return d == 1 })
	queueMesh(t, st, "pub", "b")
	waitUntil(t, "retour aux passes courtes", func() bool { return len(n.packets()) == 3 })
	waitUntil(t, "session fermée après la passe", func() bool { s, d := n.counts(); return s == 3 && d == 2 })
}

// 027 T019: SMS mesh: → direct message → reply → SMS sent, ⏳ then ✅
// (SC-001), without any text in the journal (SC-006).
func TestServeMeshReply(t *testing.T) {
	start := time.Now()
	_, st, n := meshPassEnv(t)
	e := newTestEnv(t)
	e.db = st.path
	e.clock = &fakeClock{t: st.now()}
	every, retry, beat := meshLoopEvery, meshRetry, meshHeartbeatEvery
	meshLoopEvery, meshRetry, meshHeartbeatEvery = 20*time.Millisecond, 50*time.Millisecond, 100*time.Millisecond
	t.Cleanup(func() { meshLoopEvery, meshRetry, meshHeartbeatEvery = every, retry, beat })
	seedBook(t, st)
	n.setNodes(meshNodeInfo{Num: 0x0b, LongName: "Poche", PublicKey: simKey(0x0b)})
	trustNode(t, st, 0x0b, "Poche")
	putSetting(st.db, meshEnabledS, "true")
	putSetting(st.db, meshSinceS, ts(st.now().Add(-time.Hour)))
	putSetting(st.db, meshRepliesS, "true")
	if _, _, err := st.setMeshRight("jeanne", meshDirect, true); err != nil {
		t.Fatal(err)
	}
	if err := st.setInboxEnabled("true"); err != nil {
		t.Fatal(err)
	}
	f := &fakePhone{devices: onePhone}
	f.receive("+687000001", e.clock.now(), "mesh: Tu es bien arrivé ?")
	_, stop := startServe(t, e, f)
	defer stop()

	var dm meshPacket
	waitFor(t, "message direct émis", func() bool {
		for _, p := range n.packets() {
			if p.To == 0x0b && string(p.Payload) == "Jeanne Fictive : Tu es bien arrivé ?" {
				dm = p
				return true
			}
		}
		return false
	})
	if !n.inject(n.dm(0x0b, 900, "Oui, bien arrivé", dm.ID)) {
		t.Fatal("réponse non injectée")
	}
	waitFor(t, "SMS envoyé", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return slices.Contains(f.sent, "+687000001|Oui, bien arrivé")
	})
	acks := func() []string {
		var out []string
		for _, p := range n.packets() {
			if p.To == 0x0b && p.ReplyID == 900 {
				out = append(out, fmt.Sprintf("%d %s", p.Emoji, p.Payload))
			}
		}
		return out
	}
	waitFor(t, "⏳ puis ✅", func() bool { return len(acks()) == 2 })
	if got := acks(); got[0] != "1 ⏳" || got[1] != "1 ✅" {
		t.Fatalf("accusés %q", got)
	}
	var leaks int
	for _, s := range []string{"arrivé", "Jeanne", "jeanne", "687"} {
		if err := st.db.QueryRow(`SELECT count(*) FROM event WHERE instr(coalesce(cause, '') || coalesce(state, '') ||
			coalesce(channel, '') || coalesce(node, '') || coalesce(network, ''), ?) > 0`, s).Scan(&leaks); err != nil || leaks != 0 {
			t.Fatalf("%q dans %d événements : %v", s, leaks, err)
		}
	}
	for _, name := range []string{"mesh_enqueued", "mesh_sent", "mesh_rx_queued", "enqueued", "sent"} {
		if countEvents(t, st, name) == 0 {
			t.Errorf("%s absent", name)
		}
	}
	if d := time.Since(start); d > 15*time.Second {
		t.Fatalf("aller et retour en %v", d)
	}
}

// Under --console, serve writes nothing: the console owns the screen.
func TestServeQuiet(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	var out, errOut bytes.Buffer
	a := &app{opts: &options{mask: true}, lockDir: e.lockDir, stdout: &out, stderr: &errOut,
		phone: &fakePhone{devices: onePhone}}
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan []string, 1)
	done := make(chan error, 1)
	go func() {
		done <- a.serve(ctx, st, serveOptions{quiet: true, ready: func(urls []string) { ready <- urls }})
	}()
	select {
	case urls := <-ready:
		if code, _ := request(t, "GET", urls[0]+"/health", "", ""); code != 200 {
			t.Errorf("/health : %d", code)
		}
	case err := <-done:
		t.Fatal(err)
	case <-time.After(10 * time.Second):
		t.Fatal("serve ne démarre pas")
	}
	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if out.Len()+errOut.Len() != 0 {
		t.Errorf("serve --console a écrit : %q %q", out.String(), errOut.String())
	}
}

// scheduleEnv runs serve with the copies of backup.schedule, checked every
// 20 ms.
func scheduleEnv(t *testing.T) (*testEnv, string) {
	oldOn, oldEvery := scheduledBackups, backupCheckEvery
	scheduledBackups, backupCheckEvery = true, 20*time.Millisecond
	t.Cleanup(func() { scheduledBackups, backupCheckEvery = oldOn, oldEvery })
	return backupEnv(t)
}

func backupEvents(t *testing.T, e *testEnv) int {
	return sqlCount(t, e.db, `SELECT count(*) FROM event WHERE name = 'backup_done'`)
}

func autoCopies(dir string) int {
	names, _ := filepath.Glob(filepath.Join(dir, "*-auto.db"))
	return len(names)
}

// serve copies the database at each slot of backup.schedule, follows a
// change of the setting without restarting, and stops with off (US2).
func TestServeScheduledBackups(t *testing.T) {
	e, dir := scheduleEnv(t)
	st := e.open()
	_, stop := startServe(t, e, &fakePhone{}, "--no-poll", "--json")
	defer stop()
	waitFor(t, "copie au démarrage", func() bool { return backupEvents(t, e) == 1 })
	if _, err := os.Stat(filepath.Join(dir, "bsms-20261230-223000-auto.db")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond) // 22:30, after the slot of 21:00
	if n := autoCopies(dir); n != 1 {
		t.Fatalf("copies avant le créneau : %d", n)
	}
	e.clock.add(90 * time.Minute) // 00:00 passed
	waitFor(t, "copie de minuit", func() bool { return backupEvents(t, e) == 2 })
	if err := st.setSetting(backupScheduleS, "off"); err != nil {
		t.Fatal(err)
	}
	e.clock.add(6 * time.Hour)
	time.Sleep(100 * time.Millisecond)
	if n := autoCopies(dir); n != 2 {
		t.Fatalf("copies avec off : %d", n)
	}
	if err := st.setSetting(backupScheduleS, "*/5 * * * *"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "copie du nouveau calendrier", func() bool { return backupEvents(t, e) == 3 })
	if out, _, _ := stop(); autoCopies(dir) != 3 || !strings.Contains(out, `"backup_done"`) {
		t.Errorf("copies %d, %s", autoCopies(dir), out)
	}
}

// A copy that fails leaves serve running, with one event per slot.
func TestServeScheduledBackupFails(t *testing.T) {
	e, dir := scheduleEnv(t)
	os.MkdirAll(filepath.Dir(dir), 0o700)
	os.WriteFile(dir, nil, 0o600)
	_, stop := startServe(t, e, &fakePhone{}, "--no-poll", "--json")
	waitFor(t, "échec journalisé", func() bool {
		return sqlCount(t, e.db, `SELECT count(*) FROM event WHERE name = 'backup_failed'`) == 1
	})
	time.Sleep(100 * time.Millisecond)
	if n := sqlCount(t, e.db, `SELECT count(*) FROM event WHERE name = 'backup_failed'`); n != 1 {
		t.Errorf("backup_failed : %d", n)
	}
	home, _ := os.UserHomeDir()
	if n := sqlCount(t, e.db, fmt.Sprintf(`SELECT count(*) FROM event WHERE cause LIKE '%%%s%%'`, home)); n != 0 {
		t.Error("dossier personnel dans le journal")
	}
	os.Remove(dir)
	waitFor(t, "copie après correction", func() bool { return backupEvents(t, e) == 1 })
	if _, _, code := stop(); code != 0 {
		t.Errorf("serve : code %d", code)
	}
}

// After a stop, serve catches up a missed slot at once; a recent copy, of
// any kind, is enough (US3).
func TestServeScheduledBackupCatchUp(t *testing.T) {
	e, dir := scheduleEnv(t)
	e.open().Close()
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "bsms-20261230-210500.db"), nil, 0o600) // manual, after 21:00
	_, stop := startServe(t, e, &fakePhone{}, "--no-poll", "--json")
	time.Sleep(100 * time.Millisecond)
	if n := autoCopies(dir); n != 0 {
		t.Fatalf("copie malgré une copie récente : %d", n)
	}
	stop()
	e.clock.add(5 * time.Hour) // stopped for 5 h, or asleep
	_, stop = startServe(t, e, &fakePhone{}, "--no-poll", "--json")
	defer stop()
	waitFor(t, "rattrapage", func() bool { return backupEvents(t, e) == 1 })
	time.Sleep(100 * time.Millisecond)
	if n := autoCopies(dir); n != 1 {
		t.Errorf("copies de rattrapage : %d", n)
	}
}
