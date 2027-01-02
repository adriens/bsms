package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestIsStopRequest(t *testing.T) {
	for text, want := range map[string]bool{
		"STOP":           true,
		" stop ":         true,
		"Stop.":          true,
		"STOP SMS":       true,
		"stop  sms !":    true,
		"Arrêt":          true,
		"ARRET":          true,
		"désabonner":     true,
		"Unsubscribe":    true,
		"stop stop":      false,
		"stop svp":       false,
		"non-stop":       false,
		"ne pas arrêter": false,
		"":               false,
		"STOP 🙂":         true,
	} {
		if got := isStopRequest(text); got != want {
			t.Errorf("%q : %v", text, got)
		}
	}
}

// Migration 5 adds the inbox to an existing database without touching it.
func TestMigrationInbox(t *testing.T) {
	e := newTestEnv(t)
	all := migrations
	t.Cleanup(func() { migrations = all })
	migrations = all[:4]
	st := e.open()
	enqueue(t, st, "+687000001", low)
	if c, err := st.inboxConfig(); err != nil || c.Enabled {
		t.Fatalf("schéma 4 : %+v %v", c, err)
	}
	if n, err := st.unreadReceived(); err != nil || n != 0 {
		t.Fatalf("schéma 4 : %d %v", n, err)
	}
	st.Close()
	migrations = all
	st = e.open()
	if n := len(pendingIDs(t, st)); n != 1 {
		t.Errorf("file : %d SMS", n)
	}
	if _, isNew, err := st.insertReceived("AA", "1", "+687000001", e.clock.now(), "Bonjour"); err != nil || !isNew {
		t.Fatal(isNew, err)
	}
	for _, q := range []string{
		`UPDATE inbox SET stop_request = 2`,
		`INSERT INTO inbox (sender, received_at, fetched_at, text, fingerprint, stop_request)
			SELECT sender, received_at, fetched_at, text, fingerprint, 0 FROM inbox`,
		`INSERT INTO inbox_seen (device, handle, received_at) VALUES ('AA', '1', '2026-01-01T00:00:00Z')`,
	} {
		if _, err := st.db.Exec(q); err == nil {
			t.Errorf("accepté : %s", q)
		}
	}
}

func TestInboxSettings(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	for name, values := range map[string][]string{
		inboxEnabled:   {"peut-être", ""},
		inboxIntervalS: {"5s", "2h", "60"},
		inboxRetention: {"-1d", "toujours"},
	} {
		for _, v := range values {
			if err := st.setSetting(name, v); err == nil {
				t.Errorf("%s %q accepté", name, v)
			}
		}
	}
	c, err := st.inboxConfig()
	if err != nil || c.Enabled || c.Interval != time.Minute || c.Retention != 0 || !c.Since.IsZero() {
		t.Fatalf("défauts : %+v %v", c, err)
	}
	for name, v := range map[string]string{inboxIntervalS: "30s", inboxRetention: "0"} { // 0: the default, explicit
		if err := st.setSetting(name, v); err != nil {
			t.Fatal(name, err)
		}
	}
	enable := func(v string) time.Time {
		t.Helper()
		if err := st.setSetting(inboxEnabled, v); err != nil {
			t.Fatal(err)
		}
		c, err := st.inboxConfig()
		if err != nil {
			t.Fatal(err)
		}
		return c.Since
	}
	first := enable("true")
	if !first.Equal(e.clock.now()) {
		t.Errorf("since %v", first)
	}
	e.clock.add(time.Hour)
	if s := enable("true"); !s.Equal(first) {
		t.Errorf("réactivation sans arrêt : since déplacé à %v", s)
	}
	enable("false")
	e.clock.add(time.Hour)
	if s := enable("1"); !s.Equal(e.clock.now()) {
		t.Errorf("réactivation après arrêt : since %v", s)
	}
	c, _ = st.inboxConfig()
	if !c.Enabled || c.Interval != 30*time.Second || c.Retention != 0 {
		t.Errorf("%+v", c)
	}
	if all, _ := st.settings(); all[inboxSince] != nil || all[inboxEnabled] == nil {
		t.Errorf("réglages visibles : %v", all)
	}
}

// received stores a received SMS of a phone, at a time after the clock.
func received(t *testing.T, e *testEnv, st *store, handle, sender, text string, ago time.Duration) int64 {
	t.Helper()
	id, _, err := st.insertReceived("AA:BB:CC:DD:EE:FF", handle, sender, e.clock.now().Add(-ago), text)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestInboxStore(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	if err := st.setSetting("country", "+687"); err != nil {
		t.Fatal(err)
	}
	a := received(t, e, st, "1", "+687 000 001", "Bonjour", 3*time.Hour)
	b := received(t, e, st, "2", "INFO", "Votre colis arrive", 2*time.Hour)
	c := received(t, e, st, "3", "+687000002", "stop", time.Hour)
	// The same SMS under a new handle, or from another phone: not new.
	id, isNew, err := st.insertReceived("11:22:33:44:55:66", "9", "+687 000 001", e.clock.now().Add(-3*time.Hour), "Bonjour")
	if err != nil || isNew || id != a {
		t.Fatalf("doublon : %d %v %v", id, isNew, err)
	}
	for _, dev := range []string{"AA:BB:CC:DD:EE:FF", "11:22:33:44:55:66"} {
		if seen, err := st.inboxSeen(dev, map[bool]string{true: "1", false: "9"}[dev[0] == 'A']); err != nil || !seen {
			t.Errorf("%s : poignée non vue %v", dev, err)
		}
	}
	r, err := st.getReceived(a)
	if err != nil || deref(r.Number) != "+687000001" || r.StopRequest || r.ReadAt != nil {
		t.Fatalf("%+v %v", r, err)
	}
	if r, _ := st.getReceived(b); r.Number != nil {
		t.Errorf("INFO a un numéro : %v", *r.Number)
	}
	if r, _ := st.getReceived(c); deref(r.Number) != "+687000002" || !r.StopRequest {
		t.Errorf("STOP : %+v", r)
	}
	if _, err := st.getReceived(99); !errors.Is(err, errReceivedNotFound) {
		t.Errorf("absent : %v", err)
	}

	ids := func(f inboxFilter) []int64 {
		t.Helper()
		list, _, _, err := st.listReceived(f)
		if err != nil {
			t.Fatal(err)
		}
		var out []int64
		for _, r := range list {
			out = append(out, r.ID)
		}
		return out
	}
	eq := func(what string, got []int64, want ...int64) {
		t.Helper()
		if len(got) != len(want) {
			t.Errorf("%s : %v, attendu %v", what, got, want)
			return
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s : %v, attendu %v", what, got, want)
				return
			}
		}
	}
	eq("tout", ids(inboxFilter{}), c, b, a)
	eq("limit", ids(inboxFilter{Limit: 1, Offset: 1}), b)
	eq("stop", ids(inboxFilter{Stop: true}), c)
	eq("since", ids(inboxFilter{Since: e.clock.now().Add(-150 * time.Minute)}), c, b)
	eq("until", ids(inboxFilter{Until: e.clock.now().Add(-150 * time.Minute)}), a)
	eq("from vide", ids(inboxFilter{HasFrom: true}))
	eq("from", ids(inboxFilter{HasFrom: true, Numbers: []string{"+687000002"}, Senders: []string{"info"}}), c, b)

	if err := st.markReceivedRead(b); err != nil {
		t.Fatal(err)
	}
	e.clock.add(time.Minute)
	st.markReceivedRead(b)
	if r, _ := st.getReceived(b); r.ReadAt == nil || !r.ReadAt.Equal(e.clock.now().Add(-time.Minute)) {
		t.Errorf("lu : %v", r.ReadAt)
	}
	eq("non lus", ids(inboxFilter{Unread: true}), c, a)
	if _, total, unread, _ := st.listReceived(inboxFilter{Limit: 1}); total != 3 || unread != 2 {
		t.Errorf("compteurs : %d %d", total, unread)
	}
	if n, _ := st.countReceived(e.clock.now().Add(-150*time.Minute), e.clock.now()); n != 2 {
		t.Errorf("countReceived %d", n)
	}
}

func TestResolveSender(t *testing.T) {
	e := newTestEnv(t)
	addressBook(e)
	st := e.open()
	unknown := received(t, e, st, "1", "+687000009", "a", time.Hour)
	michele := received(t, e, st, "2", "+687000001", "b", time.Hour)
	paul := received(t, e, st, "3", "+687000002", "c", time.Hour)
	info := received(t, e, st, "4", "INFO", "d", time.Hour)
	zoe := received(t, e, st, "5", "+687000003", "e", time.Hour)
	for _, c := range []struct {
		id            int64
		clear, masked string
	}{
		{unknown, "+687000009", maskNumber("+687000009")},
		{michele, "michele — Michèle", "michele — " + display{true}.label("Michèle", "michele")},
		{paul, "paul", "paul"},
		{info, "INFO", "INFO"},
		{zoe, "zoe", "zoe"},
	} {
		r, err := st.getReceived(c.id)
		if err != nil {
			t.Fatal(err)
		}
		s, err := resolveSender(st.db, r)
		if err != nil {
			t.Fatal(err)
		}
		if got := s.label(display{}); got != c.clear {
			t.Errorf("#%d : %q", c.id, got)
		}
		if got := s.label(display{true}); got != c.masked {
			t.Errorf("#%d masqué : %q", c.id, got)
		}
	}
	if r, _ := st.getReceived(michele); r.Sender != "+687000001" {
		t.Error("expéditeur brut modifié")
	}

	nums, senders, err := st.fromFilter([]string{"famille", "info", "+687 000 009"})
	if err != nil || len(nums) != 5 || len(senders) != 1 {
		t.Errorf("--from : %v %v %v", nums, senders, err)
	}
	if _, _, err := st.fromFilter([]string{"inconnu"}); err == nil {
		t.Error("--from inconnu accepté")
	}
}

func TestApplyStop(t *testing.T) {
	e := newTestEnv(t)
	addressBook(e)
	st := e.open()
	stop := func(sender string) int64 { return received(t, e, st, sender, sender, "STOP", 2*time.Hour) }
	if _, err := st.applyStop(received(t, e, st, "x", "+687000001", "Merci", time.Hour)); err == nil {
		t.Error("SMS sans mot-clé appliqué")
	}
	for _, sender := range []string{"+687000009", "INFO"} {
		if _, err := st.applyStop(stop(sender)); err == nil {
			t.Errorf("%s : appliqué", sender)
		}
	}
	id := stop("+687000001")
	out, err := st.applyStop(id)
	if err != nil || out.Already || out.Contact.Alias != "michele" {
		t.Fatal(out, err)
	}
	c, _ := st.getContact("michele")
	if !c.SMSOptOut || c.SMSOptOutAt == nil || !c.SMSOptOutAt.Equal(e.clock.now().Add(-2*time.Hour)) {
		t.Errorf("refus : %+v", c)
	}
	if r, _ := st.getReceived(id); r.StopAppliedAt == nil {
		t.Error("stop_applied_at absent")
	}
	if out, err := st.applyStop(id); err != nil || !out.Already {
		t.Errorf("deuxième fois : %+v %v", out, err)
	}
}

func TestInboxRetention(t *testing.T) {
	e := newTestEnv(t)
	addressBook(e)
	st := e.open()
	if err := st.setSetting(inboxRetention, "30d"); err != nil {
		t.Fatal(err)
	}
	day := 24 * time.Hour
	old := received(t, e, st, "1", "+687000009", "ancien", 40*day)
	kept := received(t, e, st, "2", "+687000001", "STOP", 40*day)     // R9: michele accepts SMS
	stranger := received(t, e, st, "3", "+687000008", "STOP", 40*day) // no contact: nothing to apply
	recent := received(t, e, st, "4", "+687000009", "récent", day)
	exists := func(id int64) bool {
		_, err := st.getReceived(id)
		return err == nil
	}
	if err := st.cleanup(); err != nil {
		t.Fatal(err)
	}
	if exists(old) || exists(stranger) || !exists(kept) || !exists(recent) {
		t.Errorf("30 j : %v %v %v %v", exists(old), exists(kept), exists(stranger), exists(recent))
	}
	if seen, _ := st.inboxSeen("AA:BB:CC:DD:EE:FF", "1"); seen {
		t.Error("poignée de plus de 30 j conservée")
	}
	if seen, _ := st.inboxSeen("AA:BB:CC:DD:EE:FF", "4"); !seen {
		t.Error("poignée récente élaguée")
	}

	st.setSetting(inboxRetention, "0")
	again := received(t, e, st, "5", "+687000009", "très ancien", 400*day)
	st.cleanup()
	if !exists(again) {
		t.Error("conservation illimitée : effacé")
	}

	if n, err := st.purgeReceived(time.Time{}); err != nil || n != 3 {
		t.Fatal(n, err)
	}
	if seen, _ := st.inboxSeen("AA:BB:CC:DD:EE:FF", "4"); !seen {
		t.Error("purge a effacé les poignées")
	}
	var linked int
	st.db.QueryRow(`SELECT count(*) FROM inbox_seen WHERE inbox_id IS NOT NULL`).Scan(&linked)
	if linked != 0 {
		t.Errorf("%d poignées liées à un SMS effacé", linked)
	}
}

// fetchEnv is a store with the reception enabled and a fake phone.
type fetchEnv struct {
	*testEnv
	st     *store
	f      *fakePhone
	events []event
}

func newFetchEnv(t *testing.T) *fetchEnv {
	e := newTestEnv(t)
	st := e.open()
	if err := st.setSetting(inboxEnabled, "true"); err != nil {
		t.Fatal(err)
	}
	return &fetchEnv{testEnv: e, st: st, f: &fakePhone{}}
}

func (fe *fetchEnv) fetcher() fetcher {
	return fetcher{st: fe.st, phone: fe.f, lockDir: fe.lockDir, step: 5 * time.Second,
		pick: func(context.Context) (string, error) { return onePhone[0].Address, nil },
		log:  func(e event) { fe.events = append(fe.events, e) }}
}

func (fe *fetchEnv) fetch(t *testing.T) fetchResult {
	t.Helper()
	res, err := fe.fetcher().run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// receive puts an SMS in the phone, received after the reception started.
func (fe *fetchEnv) receive(sender, text string) string {
	fe.clock.add(time.Minute)
	return fe.f.receive(sender, fe.clock.now(), text)
}

func (fe *fetchEnv) stored(t *testing.T) []receivedSMS {
	t.Helper()
	list, _, _, err := fe.st.listReceived(inboxFilter{})
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestFetch(t *testing.T) {
	fe := newFetchEnv(t)
	fe.receive("+687000001", "Bonjour")
	fe.receive("INFO", "Votre colis")
	if res := fe.fetch(t); res.New != 2 || res.Seen != 2 || res.StoppedEarly {
		t.Fatalf("%+v", res)
	}
	list := fe.stored(t)
	if len(list) != 2 || list[0].Text != "Votre colis" || list[1].Text != "Bonjour" || list[0].ID < list[1].ID {
		t.Fatalf("%+v", list)
	}
	// SC-002: fetched again and again, renumbered by the phone, still once.
	for range 100 {
		if res := fe.fetch(t); res.New != 0 {
			t.Fatalf("relève répétée : %+v", res)
		}
	}
	fe.f.inbox.renumber()
	if res := fe.fetch(t); res.New != 0 {
		t.Fatalf("renumérotation : %+v", res)
	}
	if len(fe.stored(t)) != 2 {
		t.Fatal("doublons")
	}
	if len(fe.f.gets) != 4 {
		t.Errorf("téléchargements : %v", fe.f.gets)
	}
	// SC-005: nothing changed on the phone.
	if len(fe.f.changes) != 0 {
		t.Errorf("téléphone modifié : %v", fe.f.changes)
	}
	var names []string
	for _, e := range fe.events {
		names = append(names, e.Event)
	}
	if strings.Join(names, " ") != "sms_received sms_received inbox_fetched" || fe.events[2].Count != 2 {
		t.Errorf("événements : %v", fe.events)
	}
}

func TestFetchSkips(t *testing.T) {
	fe := newFetchEnv(t)
	// Received before the reception was enabled: ignored.
	fe.f.receive("+687000001", fe.clock.now().Add(-time.Hour), "avant")
	fe.clock.add(time.Minute)
	fe.f.inbox.add("+687000001", fe.clock.now(), "mms", "photo")
	fe.receive("+687000001", "  ")
	fe.receive("+687000001", "après")
	res := fe.fetch(t)
	if res.New != 1 || res.Skipped != 2 || res.Seen != 3 {
		t.Fatalf("%+v", res)
	}
	if list := fe.stored(t); len(list) != 1 || list[0].Text != "après" {
		t.Fatalf("%+v", list)
	}
	gets := len(fe.f.gets)
	fe.fetch(t)
	if len(fe.f.gets) != gets {
		t.Error("MMS ou corps vide téléchargé de nouveau")
	}
	// --since goes back before inbox.since, within the retention.
	f := fe.fetcher()
	f.since = fe.clock.now().Add(-2 * time.Hour)
	if res, err := f.run(context.Background()); err != nil || res.New != 1 {
		t.Errorf("--since : %+v %v", res, err)
	}
}

func TestFetchRestoresUnread(t *testing.T) {
	fe := newFetchEnv(t)
	fe.f.readOnGet = true
	h := fe.receive("+687000001", "a")
	fe.receive("+687000001", "b")
	fe.f.inbox.find(h).Read = true // already read on the phone: left as is
	res := fe.fetch(t)
	if res.New != 2 || res.Restored != 1 {
		t.Fatalf("%+v", res)
	}
	for _, m := range fe.f.inbox.msgs {
		if m.Read != (m.Handle == h) {
			t.Errorf("%s lu : %v", m.Handle, m.Read)
		}
	}
	last := fe.events[len(fe.events)-1]
	if last.Event != "inbox_unread_restored" || last.Count != 1 {
		t.Errorf("%+v", last)
	}
}

func TestFetchStops(t *testing.T) {
	fe := newFetchEnv(t)
	for range 5 {
		fe.receive("+687000001", "x"+time.Duration(len(fe.f.inbox.msgs)).String())
	}
	f := fe.fetcher()
	f.maxNew = 2
	res, err := f.run(context.Background())
	if err != nil || res.New != 2 || !res.StoppedEarly {
		t.Fatalf("plafond : %+v %v", res, err)
	}
	// An SMS waits to be sent: the fetch yields after the current download.
	f = fe.fetcher()
	pending := false
	fe.f.onMessage = func() { pending = true }
	f.yield = func() bool { return pending }
	res, err = f.run(context.Background())
	if err != nil || res.New != 1 || !res.StoppedEarly {
		t.Fatalf("cède la place : %+v %v", res, err)
	}
	fe.f.onMessage = nil
	if res := fe.fetch(t); res.New != 2 || res.StoppedEarly {
		t.Fatalf("suite : %+v", res)
	}
	if list := fe.stored(t); len(list) != 5 {
		t.Errorf("%d SMS", len(list))
	}
}

func TestFetchFailures(t *testing.T) {
	fe := newFetchEnv(t)
	fe.receive("+687000001", "Bonjour")
	fe.f.inboxErr = errors.New("liste impossible")
	if _, err := fe.fetcher().run(context.Background()); err == nil {
		t.Fatal("erreur ignorée")
	}
	if e := fe.events[len(fe.events)-1]; e.Event != "inbox_failed" || e.Cause != "liste impossible" {
		t.Errorf("%+v", e)
	}
	fe.f.inboxErr = nil

	// Busy: another transfer holds the lock; nothing logged.
	release, err := acquireTransferLock(context.Background(), fe.lockDir)
	if err != nil {
		t.Fatal(err)
	}
	f := fe.fetcher()
	f.lockWait = 50 * time.Millisecond
	n := len(fe.events)
	if _, err := f.run(context.Background()); !errors.Is(err, errTransferBusy) || len(fe.events) != n {
		t.Errorf("verrou : %v %v", err, fe.events[n:])
	}
	release()
	if res := fe.fetch(t); res.New != 1 {
		t.Errorf("%+v", res)
	}
}

// SC-004: the logs of a fetch never show a number nor a text.
func TestFetchLogsPrivate(t *testing.T) {
	fe := newFetchEnv(t)
	fe.receive("+687000077", "Code secret 4242")
	fe.f.readOnGet = true
	fe.fetch(t)
	for _, pretty := range []bool{false, true} {
		var buf bytes.Buffer
		l := newLogSink(&buf, pretty)
		for _, e := range fe.events {
			l.event(e)
		}
		out := buf.String()
		if !strings.Contains(out, map[bool]string{false: "event=sms_received", true: "✆ SMS reçu"}[pretty]) ||
			!strings.Contains(out, map[bool]string{false: "id=1", true: "#1"}[pretty]) || strings.Contains(out, "687000077") ||
			strings.Contains(out, "4242") || strings.Contains(out, "secret") {
			t.Errorf("journal : %s", out)
		}
	}
}

func TestInboxConfigCLI(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{}
	e.mustRun(f, nil, "config", "set", "inbox.enabled", "true")
	e.mustRun(f, nil, "config", "set", "inbox.interval", "30s")
	out := e.mustRun(f, nil, "config", "get")
	if !strings.Contains(out, "inbox.enabled") || !strings.Contains(out, "30s") || strings.Contains(out, "inbox.since") {
		t.Errorf("config get : %s", out)
	}
	if _, stderr, code := e.run(f, nil, "config", "set", "inbox.interval", "5s"); code != 2 || !strings.Contains(stderr, "10s à 1h") {
		t.Errorf("intervalle invalide : %d %s", code, stderr)
	}
	if c, _ := e.open().inboxConfig(); !c.Enabled || c.Since.IsZero() {
		t.Errorf("%+v", c)
	}
}

// serve applies inbox.retention at each fetch, without reopening the base.
func TestInboxLoopPrunes(t *testing.T) {
	fe := newFetchEnv(t)
	if err := fe.st.setSetting(inboxRetention, "30d"); err != nil {
		t.Fatal(err)
	}
	old := received(t, fe.testEnv, fe.st, "1", "+687000009", "ancien", 40*24*time.Hour)
	l := &inboxLoop{fetcher: fe.fetcher()}
	l.tick(context.Background())
	if _, err := fe.st.getReceived(old); err == nil {
		t.Error("SMS de 40 j conservé par serve")
	}
	if n := len(fe.events); n == 0 || fe.events[n-1].Event != "inbox_pruned" || fe.events[n-1].Count != 1 {
		t.Errorf("journal %+v", fe.events)
	}
	fe.events = nil
	l.next = time.Time{}
	l.tick(context.Background())
	for _, e := range fe.events {
		if e.Event == "inbox_pruned" {
			t.Error("inbox_pruned sans SMS effacé")
		}
	}
}
