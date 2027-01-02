package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func (e *testEnv) pass(st *store, f *fakePhone) pass {
	return pass{st: st, phone: f, lockDir: e.lockDir, step: time.Second,
		pick: func(ctx context.Context) (string, error) { return pickDevice(ctx, f, "") }}
}

func TestPassSendsAll(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	for i := range 3 {
		enqueue(t, st, fmt.Sprintf("+68700000%d", i), low)
	}
	f := &fakePhone{devices: onePhone}
	sum, err := e.pass(st, f).run(context.Background())
	if err != nil || sum.Sent != 3 || sum.Pending != 0 || f.opened != 1 || sum.err() != nil || *sum.Device != onePhone[0].Address {
		t.Fatalf("%+v, %v, ouvertures %d", sum, err, f.opened)
	}
	// An empty queue needs no phone.
	f2 := &fakePhone{}
	if sum, err := e.pass(st, f2).run(context.Background()); err != nil || f2.opened != 0 || sum.Device != nil || sum.err() != nil {
		t.Errorf("file vide : %+v %v", sum, err)
	}
}

func TestPassSendInterval(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	for i := range 3 {
		enqueue(t, st, fmt.Sprintf("+68700000%d", i), low)
	}
	if err := st.setSetting("send.interval", "1500ms"); err != nil {
		t.Fatal(err)
	}
	var pauses []time.Duration
	f := &fakePhone{devices: onePhone}
	ps := e.pass(st, f)
	ps.sleep = func(_ context.Context, d time.Duration) error {
		pauses = append(pauses, d)
		if len(f.sent) != len(pauses) {
			t.Errorf("pause %d après %d envois", len(pauses), len(f.sent))
		}
		return nil
	}
	sum, err := ps.run(context.Background())
	// Between two SMS only: none before the first nor after the last.
	if err != nil || sum.Sent != 3 || !slices.Equal(pauses, []time.Duration{1500 * time.Millisecond, 1500 * time.Millisecond}) {
		t.Fatalf("%+v %v, pauses %v", sum, err, pauses)
	}
	for _, bad := range []string{"2", "-1s", "11m", "vite"} {
		if err := st.setSetting("send.interval", bad); exitCode(err) != 2 {
			t.Errorf("%q accepté : %v", bad, err)
		}
	}
}

func TestPassConnectFailure(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	a := enqueue(t, st, "+687000001", low)
	b := enqueue(t, st, "+687000002", low)
	f := &fakePhone{devices: onePhone, openErr: errors.New("hôte injoignable")}
	sum, err := e.pass(st, f).run(context.Background())
	if err != nil || sum.Pending != 2 || exitCode(sum.err()) != 4 || len(f.sent) != 0 {
		t.Fatalf("%+v %v", sum, err)
	}
	a, _ = st.get(a.ID)
	b, _ = st.get(b.ID)
	if a.Attempts != 1 || *a.LastError != "hôte injoignable" || a.State != statePending || b.Attempts != 0 || b.LastError != nil {
		t.Errorf("tête %+v, suivant %+v", a, b)
	}
	// No phone to choose: exit code 1.
	if sum, _ := e.pass(st, &fakePhone{}).run(context.Background()); exitCode(sum.err()) != 1 {
		t.Errorf("aucun téléphone : %v", sum.err())
	}
}

func TestPassOutcomes(t *testing.T) {
	for _, tt := range []struct {
		err   error
		state string
		code  int
	}{
		{errRefused, stateRejected, 1},
		{errUnknown, stateUnknown, 3},
		{errors.New("D-Bus coupé"), stateUnknown, 3},
	} {
		e := newTestEnv(t)
		st := e.open()
		m := enqueue(t, st, "+687000001", low)
		f := &fakePhone{devices: onePhone, sendErr: tt.err}
		sum, err := e.pass(st, f).run(context.Background())
		if m, _ = st.get(m.ID); err != nil || m.State != tt.state || exitCode(sum.err()) != tt.code {
			t.Errorf("%v : %+v, %v, code %d", tt.err, m, err, exitCode(sum.err()))
		}
		// SC-007: never sent again.
		if sum, _ := e.pass(st, f).run(context.Background()); len(f.sent) != 1 || sum.err() != nil {
			t.Errorf("%v : relancé (%d envois)", tt.err, len(f.sent))
		}
	}
}

// A session lost mid-pass stops the pass: the next SMS stay pending and
// keep their attempts.
func TestPassSessionLost(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	a := enqueue(t, st, "+687000001", low)
	b := enqueue(t, st, "+687000002", low)
	f := &fakePhone{devices: onePhone, sendErr: errUnknown}
	sum, err := e.pass(st, f).run(context.Background())
	if err != nil || sum.Unknown != 1 || sum.Pending != 1 || sum.connectErr == nil || exitCode(sum.err()) != 3 {
		t.Fatalf("%+v %v", sum, err)
	}
	a, _ = st.get(a.ID)
	b, _ = st.get(b.ID)
	if a.State != stateUnknown || b.State != statePending || b.Attempts != 0 {
		t.Errorf("a %+v, b %+v", a, b)
	}
}

// A result settled by orphan recovery is never overwritten by finish.
func TestFinishKeepsSettled(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	enqueue(t, st, "+687000001", low)
	m, _, _ := st.claimNext("00:00:00:00:00:01")
	if _, err := st.recoverOrphans(); err != nil {
		t.Fatal(err)
	}
	if m, err := st.finish(m.ID, stateSent, ""); err != nil || m.State != stateUnknown {
		t.Errorf("%+v %v", m, err)
	}
}

// SC-004: concurrent passes on the same queue never send twice nor open two
// sessions at once.
func TestPassConcurrent(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	for i := range 100 {
		enqueue(t, st, fmt.Sprintf("+687000%03d", i), low)
	}
	f := &fakePhone{devices: onePhone}
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			if _, err := e.pass(e.open(), f).run(context.Background()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	seen := map[string]bool{}
	for _, s := range f.sent {
		if seen[s] {
			t.Errorf("doublon %s", s)
		}
		seen[s] = true
	}
	list, _ := st.history(stateSent, 1000)
	if len(f.sent) != 100 || len(list) != 100 || f.maxActive != 1 {
		t.Errorf("%d envois, %d envoyés, %d sessions simultanées", len(f.sent), len(list), f.maxActive)
	}
}

func TestParseTTL(t *testing.T) {
	now := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	for s, want := range map[string]time.Time{
		"":                          now.Add(24 * time.Hour),
		"30m":                       now.Add(30 * time.Minute),
		"2h":                        now.Add(2 * time.Hour),
		"3d":                        now.Add(72 * time.Hour),
		"2026-12-31T18:00:00+11:00": time.Date(2026, 12, 31, 7, 0, 0, 0, time.UTC).Add(0),
		"2027-01-01T18:00:00+11:00": time.Date(2027, 1, 1, 7, 0, 0, 0, time.UTC),
	} {
		got, err := parseTTL(s, now)
		if s == "2026-12-31T18:00:00+11:00" {
			if err == nil {
				t.Errorf("%q : date passée acceptée", s)
			}
			continue
		}
		if err != nil || !got.Equal(want) {
			t.Errorf("%q : %v %v", s, got, err)
		}
	}
	for _, s := range []string{"0", "-1h", "0d", "demain", "2026-12-31"} {
		if _, err := parseTTL(s, now); exitCode(err) != 2 {
			t.Errorf("%q : %v", s, err)
		}
	}
}

// SC-002: an SMS past its deadline is never pushed.
func TestPassExpires(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	m, _ := st.enqueue("+687000001", "x", "gsm7", 1, urgent, e.clock.now().Add(time.Hour))
	e.clock.add(2 * time.Hour)
	f := &fakePhone{devices: onePhone}
	sum, err := e.pass(st, f).run(context.Background())
	m, _ = st.get(m.ID)
	if err != nil || sum.Expired != 1 || sum.err() != nil || f.opened != 0 || m.State != stateExpired || m.FinishedAt == nil {
		t.Errorf("%+v %v %+v", sum, err, m)
	}
}

// SC-003: urgent, then high, then low; FIFO within a priority; an urgent SMS
// enqueued during a pass goes right after the current transfer.
func TestPassOrder(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	enqueue(t, st, "+687000001", low)
	enqueue(t, st, "+687000002", low)
	enqueue(t, st, "+687000003", high)
	enqueue(t, st, "+687000004", urgent)
	first := true
	f := &fakePhone{devices: onePhone, onSend: func(context.Context, string, string) error {
		if first {
			first = false
			enqueue(t, e.open(), "+687000005", urgent)
		}
		return nil
	}}
	if _, err := e.pass(st, f).run(context.Background()); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range f.sent {
		got = append(got, strings.TrimSuffix(strings.TrimPrefix(s, "+687000"), "|texte"))
	}
	if strings.Join(got, ",") != "004,005,003,001,002" {
		t.Errorf("ordre %v", got)
	}
}

func TestWatchBackoff(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	enqueue(t, st, "+687000001", urgent)
	f := &fakePhone{devices: onePhone, openErr: errors.New("hôte injoignable")}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var events []event
	ps := e.pass(st, f)
	ps.log = func(ev event) { events = append(events, ev) }
	failures := 0
	sleep := func(_ context.Context, d time.Duration) error {
		if d > watchPoll {
			t.Fatalf("attente de %v", d)
		}
		n := 0
		for _, ev := range events {
			if ev.Event == "connect_failed" {
				n++
			}
		}
		switch {
		case len(f.sent) == 2:
			cancel()
			return ctx.Err()
		case n == 3 && failures == 2:
			enqueue(t, e.open(), "+687000002", low) // resets the delay
		case n == 8:
			f.mu.Lock()
			f.openErr = nil
			f.mu.Unlock()
		}
		failures = n
		return nil
	}
	if err := ps.watch(ctx, sleep); err != nil {
		t.Fatal(err)
	}
	var retries, names []string
	for _, ev := range events {
		names = append(names, ev.Event)
		if ev.Event == "connect_failed" {
			retries = append(retries, ev.RetryIn)
		}
	}
	if strings.Join(retries, " ") != "1s 2s 4s 1s 2s 4s 8s 16s" {
		t.Errorf("délais %v", retries)
	}
	if names[0] != "started" || names[len(names)-1] != "stopped" ||
		!strings.Contains(strings.Join(names, " "), "connect_failed phone_back sent sent stopped") {
		t.Errorf("événements %v", names)
	}
}

func TestWatchCap(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	enqueue(t, st, "+687000001", low)
	f := &fakePhone{devices: onePhone, openErr: errors.New("hôte injoignable")}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var retries []string
	ps := e.pass(st, f)
	ps.log = func(ev event) {
		if ev.Event == "connect_failed" {
			if retries = append(retries, ev.RetryIn); len(retries) == 8 {
				cancel()
			}
		}
	}
	ps.watch(ctx, func(ctx context.Context, _ time.Duration) error { return ctx.Err() })
	if strings.Join(retries, " ") != "1s 2s 4s 8s 16s 30s 30s 30s" {
		t.Errorf("délais %v", retries)
	}
}

func TestWatchStopDuringSend(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	m := enqueue(t, st, "+687000001", low)
	ctx, cancel := context.WithCancel(context.Background())
	f := &fakePhone{devices: onePhone, onSend: func(ctx context.Context, _, _ string) error {
		cancel()
		<-ctx.Done()
		return errUnknown
	}}
	var events []event
	ps := e.pass(st, f)
	ps.log = func(ev event) { events = append(events, ev) }
	if err := ps.watch(ctx, sleepCtx); err != nil {
		t.Fatal(err)
	}
	if m, _ = st.get(m.ID); m.State != stateUnknown || events[len(events)-1].Event != "stopped" {
		t.Errorf("%+v %v", m, events)
	}
}

// The --watch JSON Lines never contain a number nor a text (constitution II).
func TestWatchJSON(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	enqueue(t, st, "+687000001", urgent)
	st.enqueue("+687000002", "secret", "gsm7", 1, low, e.clock.now().Add(time.Minute))
	e.clock.add(time.Hour) // the second one expires
	defer func(s func(context.Context, time.Duration) error) { watchSleep = s }(watchSleep)
	watchSleep = func(context.Context, time.Duration) error { return context.Canceled }
	f := &fakePhone{devices: onePhone}
	out, _, code := e.run(f, nil, "queue", "poll", "--watch", "--json", "--verbose")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	var names []string
	for _, l := range lines {
		var ev map[string]any
		if err := json.Unmarshal([]byte(l), &ev); err != nil {
			t.Fatalf("ligne %q : %v", l, err)
		}
		names = append(names, ev["event"].(string))
	}
	if code != 0 || strings.Join(names, " ") != "started expired sent stopped" {
		t.Errorf("code %d, %v", code, names)
	}
	enqueue(t, st, "+687000003", low)
	_, errOut, _ := e.run(&fakePhone{devices: onePhone}, nil, "queue", "poll", "--watch", "--verbose")
	if !strings.Contains(errOut, "level=INFO msg=envoyé event=sent queue=default id=3 priority=low") {
		t.Errorf("journal humain %q", errOut)
	}
	for _, s := range []string{out, errOut} {
		if strings.Contains(s, "687000") || strings.Contains(s, "texte") || strings.Contains(s, "secret") {
			t.Errorf("numéro ou texte dans le journal : %q", s)
		}
	}
}

func TestWatchHidesAlias(t *testing.T) {
	e := newTestEnv(t)
	addressBook(e)
	e.mustRun(&fakePhone{}, nil, "send", "--queue", "--no-poll", "--force", "famille", "Repas")
	defer func(s func(context.Context, time.Duration) error) { watchSleep = s }(watchSleep)
	watchSleep = func(context.Context, time.Duration) error { return context.Canceled }
	for _, args := range [][]string{{"--json"}, {}} {
		out, errOut, _ := e.run(&fakePhone{devices: onePhone}, nil, append([]string{"queue", "poll", "--watch", "--verbose"}, args...)...)
		for _, s := range []string{"michele", "famille", "687000", "Repas"} {
			if strings.Contains(out+errOut, s) {
				t.Errorf("%q dans le journal : %q %q", s, out, errOut)
			}
		}
	}
}

// squeeze collapses runs of spaces, to check a line without its alignment.
func squeeze(s string) string {
	var lines []string
	for l := range strings.Lines(s) {
		lines = append(lines, strings.Join(strings.Fields(l), " "))
	}
	return strings.Join(lines, "\n")
}

// fakeTerminal makes stdout and stderr look like terminals, without redraws.
func fakeTerminal(t *testing.T) {
	t.Helper()
	tty, refresh := isTTY, liveRefresh
	isTTY, liveRefresh = func(io.Writer) bool { return true }, 0
	t.Setenv("TERM", "xterm-256color")
	t.Cleanup(func() { isTTY, liveRefresh = tty, refresh })
}

func TestPassPublishesStatus(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	enqueue(t, st, "+687000001", low)
	enqueue(t, st, "+687000002", urgent)
	var got []liveStatus
	ps := e.pass(st, &fakePhone{devices: onePhone})
	ps.status = func(s liveStatus) { got = append(got, s) }
	if _, err := ps.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Phase != phaseConnecting ||
		got[1] != (liveStatus{Phase: phaseSending, ID: 2, Priority: "urgent", Done: 0, Total: 2, Since: got[0].Since}) ||
		got[2] != (liveStatus{Phase: phaseSending, ID: 1, Priority: "low", Done: 1, Total: 2, Since: got[0].Since}) {
		t.Errorf("%+v", got)
	}
}

func TestPollLive(t *testing.T) {
	fakeTerminal(t)
	e := newTestEnv(t)
	st := e.open()
	enqueue(t, st, "+687000001", low)
	st.enqueue("+687000002", "secret", "gsm7", 1, high, e.clock.now().Add(24*time.Hour))
	out, errOut, code := e.run(&fakePhone{devices: onePhone}, nil, "queue", "poll", "--verbose")
	if code != 0 || !strings.Contains(squeeze(errOut), "INFO ✓ Envoyé #2 high") || !strings.Contains(squeeze(errOut), "INFO ✓ Envoyé #1 low") ||
		!strings.Contains(errOut, "bsms: session MAP ouverte") || !strings.HasSuffix(errOut, cursorShow) {
		t.Errorf("code %d, stderr %q", code, errOut)
	}
	for _, s := range []string{"envoyés           2", "en attente", "file default traitée en"} {
		if !strings.Contains(stripANSI(out), s) {
			t.Errorf("récapitulatif sans %q : %q", s, out)
		}
	}
	// SC-006
	if strings.Contains(out+errOut, "687000") || strings.Contains(out+errOut, "secret") || strings.Contains(out+errOut, "texte") {
		t.Errorf("numéro ou texte affiché : %q %q", out, errOut)
	}
}

// Off a terminal, with --plain, --json or TERM=dumb, the output stays the
// plain log of v0.3.2 (SC-003).
func TestPollPlainUnchanged(t *testing.T) {
	defer func(s func(context.Context, time.Duration) error) { watchSleep = s }(watchSleep)
	watchSleep = func(context.Context, time.Duration) error { return context.Canceled }
	run := func(tty bool, term string, args ...string) string {
		t.Helper()
		e := newTestEnv(t)
		st := e.open()
		enqueue(t, st, "+687000001", low)
		enqueue(t, st, "+687000002", urgent)
		saved := isTTY
		isTTY = func(io.Writer) bool { return tty }
		defer func() { isTTY = saved }()
		t.Setenv("TERM", term)
		out, errOut, code := e.run(&fakePhone{devices: onePhone}, nil, append([]string{"queue", "poll"}, args...)...)
		return fmt.Sprintf("%d|%s|%s", code, out, errOut)
	}
	for _, args := range [][]string{{}, {"--watch"}, {"--json"}, {"--watch", "--json"}, {"--verbose"}} {
		want := run(false, "xterm", args...)
		if strings.Contains(want, "\x1b") {
			t.Errorf("%q : séquence ANSI hors terminal : %q", args, want)
		}
		for _, got := range []string{
			run(false, "xterm", append(args, "--plain")...),
			run(true, "xterm", append(args, "--plain")...),
			run(true, "dumb", args...),
		} {
			if got != want {
				t.Errorf("%q : sortie modifiée\n%q\nattendu\n%q", args, got, want)
			}
		}
	}
	if got := run(true, "xterm", "--json"); got != run(false, "xterm", "--json") {
		t.Errorf("--json modifié dans un terminal : %q", got)
	}
}

func TestWatchPublishesStatus(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	enqueue(t, st, "+687000001", low)
	f := &fakePhone{devices: onePhone, openErr: errors.New("hôte injoignable")}
	ps := e.pass(st, f)
	var got []liveStatus
	ps.status = func(s liveStatus) { got = append(got, s) }
	sleeps := 0
	before := time.Now()
	err := ps.watch(context.Background(), func(ctx context.Context, d time.Duration) error {
		sleeps++
		switch sleeps {
		case 1: // after the connection failure: the phone is back
			f.mu.Lock()
			f.openErr = nil
			f.mu.Unlock()
		case 3:
			return context.Canceled
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var phases []string
	for _, s := range got {
		phases = append(phases, string(s.Phase))
	}
	if strings.Join(phases, " ") != "connecting retrying connecting sending waiting waiting stopping" {
		t.Fatalf("%v", phases)
	}
	if d := got[1].RetryAt.Sub(before); d < backoffMin || d > backoffMin+time.Second {
		t.Errorf("nouvel essai dans %v", d)
	}
	// "waiting since" is kept across the empty passes.
	if got[4].Since.IsZero() || got[5].Since != got[4].Since {
		t.Errorf("attente : %+v %+v", got[4], got[5])
	}
}

func TestPollWatchLive(t *testing.T) {
	fakeTerminal(t)
	e := newTestEnv(t)
	st := e.open()
	enqueue(t, st, "+687000001", low)
	st.enqueue("+687000002", "secret", "gsm7", 1, low, e.clock.now().Add(time.Minute))
	e.clock.add(time.Hour)
	enqueue(t, st, "+687000003", urgent)
	defer func(s func(context.Context, time.Duration) error) { watchSleep = s }(watchSleep)
	watchSleep = func(context.Context, time.Duration) error { return context.Canceled }
	f := &fakePhone{devices: onePhone, sendErr: errRefused}
	out, errOut, code := e.run(f, nil, "queue", "poll", "--watch")
	for _, s := range []string{"INFO ▸ Démarré", "WARN ⧗ Expiré #2 low", "WARN ✗ Rejeté #3 urgent refusé par le téléphone", "INFO ■ Arrêté"} {
		if !strings.Contains(squeeze(stripANSI(errOut)), s) {
			t.Errorf("stderr sans %q : %q", s, errOut)
		}
	}
	plain := stripANSI(out)
	for _, row := range [][]string{{"rejetés", "2"}, {"expirés", "1"}, {"en attente", "0"}} {
		if !regexp.MustCompile(row[0] + `\s+` + row[1] + `\b`).MatchString(plain) {
			t.Errorf("récapitulatif sans %v : %q", row, plain)
		}
	}
	if code != 0 || !strings.HasSuffix(errOut, cursorShow) || strings.Contains(out+errOut, "687000") || strings.Contains(out+errOut, "secret") {
		t.Errorf("code %d : %q %q", code, out, errOut)
	}
}

// SC-004: compare with -bench 'Pass(Plain|Live)'; the live status only adds
// one count per SMS and a mutex-protected store.
func benchmarkPass(b *testing.B, live bool) {
	for range b.N {
		b.StopTimer()
		e := newTestEnv(b)
		st, _ := e.openStore()
		for range 10 {
			st.enqueue("+687000001", "texte", "gsm7", 1, low, st.now().Add(time.Hour))
		}
		ps := e.pass(st, &fakePhone{devices: onePhone})
		var d *liveDisplay
		if live {
			d = newLiveDisplay(io.Discard, liveInterval)
			ps.status = d.Set
		}
		b.StartTimer()
		if _, err := ps.run(context.Background()); err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		if d != nil {
			d.Stop()
		}
		st.Close()
	}
}

func BenchmarkPassPlain(b *testing.B) { benchmarkPass(b, false) }
func BenchmarkPassLive(b *testing.B)  { benchmarkPass(b, true) }

// SC-005 (015): compare with -bench 'Pass(Journal|NoJournal)' -count 6; a
// pass of 200 SMS with a phone without delay, so that only the database
// counts. Without journal, insertEvent skips the insertion as on a schema
// older than the event table.
func benchmarkJournal(b *testing.B, journal bool) {
	for range b.N {
		b.StopTimer()
		e := newTestEnv(b)
		st, _ := e.openStore()
		for range 200 {
			st.enqueue("+687000001", "texte", "gsm7", 1, low, st.now().Add(time.Hour))
		}
		if !journal {
			st.schema = 5
		}
		ps := e.pass(st, &fakePhone{devices: onePhone})
		b.StartTimer()
		if sum, err := ps.run(context.Background()); err != nil || sum.Sent != 200 {
			b.Fatal(sum, err)
		}
		b.StopTimer()
		st.Close()
	}
}

func BenchmarkPassJournal(b *testing.B)   { benchmarkJournal(b, true) }
func BenchmarkPassNoJournal(b *testing.B) { benchmarkJournal(b, false) }

// hidesContacts fails if an output shows a number, an alias or a text.
func hidesContacts(t *testing.T, outputs ...string) {
	t.Helper()
	for _, s := range outputs {
		for _, secret := range []string{"+687", "michele", "secret"} {
			if strings.Contains(s, secret) {
				t.Errorf("%q dans %q", secret, s)
			}
		}
	}
}

// US1: purge with confirmation, refusal, --force, --json, empty queue.
func TestQueuePurgeCLI(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	if out, _, code := e.run(f, nil, "queue", "purge"); code != 0 || out != "file default déjà vide\n" {
		t.Errorf("vide : %d %q", code, out)
	}
	e.mustRun(f, nil, "contact", "add", "michele", "+687000001")
	e.mustRun(f, nil, "send", "--queue", "--no-poll", "--priority", "urgent", "michele", "secret 1")
	e.mustRun(f, nil, "send", "--queue", "--no-poll", "+687000002", "secret 2")
	e.mustRun(f, nil, "send", "--queue", "--no-poll", "+687000003", "secret 3")

	for _, args := range [][]string{{"queue", "purge"}, {"queue", "purge", "--json"}} {
		out, errOut, code := e.run(f, nil, args...)
		if code != 2 || !strings.Contains(out+errOut, "vider la file hors terminal : ajoute --force") {
			t.Errorf("%v hors terminal : %d %q %q", args, code, out, errOut)
		}
	}
	setInteractive(t, true)
	for _, answer := range []string{"n\n", "", "oui mais non\n"} {
		_, errOut, code := e.run(f, strings.NewReader(answer), "queue", "purge")
		if code != 1 || !strings.Contains(errOut, "vidage annulé, rien n'est effacé") ||
			!strings.Contains(errOut, "File default : 3 SMS en attente (urgent 1, high 0, low 2)") {
			t.Errorf("refus %q : %d %q", answer, code, errOut)
		}
	}
	if ids := pendingIDs(t, e.open()); len(ids) != 3 {
		t.Fatalf("refus : %v", ids)
	}
	out, errOut, code := e.run(f, strings.NewReader("o\n"), "queue", "purge")
	if code != 0 || out != "3 SMS retirés de la file default\n" || !strings.Contains(errOut, "Vider la file default ? [o/N]") {
		t.Errorf("accord : %d %q %q", code, out, errOut)
	}
	hidesContacts(t, out, errOut)
	if out, _, _ := e.run(f, nil, "queue", "list"); out != "file default : vide\n" {
		t.Errorf("list %q", out)
	}
	if out, _, _ := e.run(f, nil, "queue", "history"); !strings.Contains(out, "vide") {
		t.Errorf("history %q", out)
	}

	// --force --json, with one SMS being sent left in place.
	setInteractive(t, false)
	e.mustRun(f, nil, "send", "--queue", "--no-poll", "+687000002", "secret 4")
	e.mustRun(f, nil, "send", "--queue", "--no-poll", "+687000002", "secret 5")
	st := e.open()
	st.claimNext("AA:BB:CC:DD:EE:FF")
	out, _, code = e.run(f, nil, "queue", "purge", "--force", "--json")
	m := decode(t, out)
	if code != 0 || m["queue"] != "default" || m["all"] != false || m["removed"].(map[string]any)["pending"] != 1.0 ||
		fmt.Sprint(m["ids"]) != "[5]" || fmt.Sprint(m["sending"]) != "[4]" || m["remaining"] != 0.0 {
		t.Errorf("JSON %d %v", code, m)
	}
	hidesContacts(t, out)
	out, errOut, code = e.run(f, nil, "queue", "purge", "--force")
	if code != 0 || out != "file default déjà vide\n" || !strings.Contains(errOut, "#4 en cours d'envoi : laissé en place") {
		t.Errorf("en cours : %d %q %q", code, out, errOut)
	}
}

// US3: --all erases history and DLQ too.
func TestQueuePurgeAllCLI(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	e.mustRun(f, nil, "send", "--queue", "--no-poll", "+687000001", "a")
	e.mustRun(f, nil, "send", "--queue", "--no-poll", "+687000002", "b")
	e.mustRun(f, nil, "queue", "poll")
	e.mustRun(f, nil, "send", "--queue", "--no-poll", "+687000003", "c")
	e.mustRun(f, nil, "queue", "cancel", "3")
	e.mustRun(f, nil, "send", "--queue", "--no-poll", "+687000003", "d")

	setInteractive(t, true)
	out, errOut, code := e.run(f, strings.NewReader("o\n"), "queue", "purge", "--all")
	if code != 0 || out != "4 SMS effacés de la file default (en attente 1, envoyé 2, annulé 1)\n" ||
		!strings.Contains(errOut, "File default : 1 SMS en attente (urgent 0, high 0, low 1), 3 SMS terminés (envoyé 2, annulé 1)") {
		t.Errorf("--all : %d %q %q", code, out, errOut)
	}
	for _, cmd := range []string{"list", "history", "dlq"} {
		out, _, _ := e.run(f, nil, "queue", cmd, "--json")
		if list, _ := decode(t, out)["sms"].([]any); len(list) != 0 {
			t.Errorf("%s : %v", cmd, list)
		}
	}
	if out, _, code := e.run(f, nil, "queue", "purge", "--all"); code != 0 || out != "file default : rien à effacer\n" {
		t.Errorf("rien : %d %q", code, out)
	}
}

// US2: delete by id.
func TestQueueDeleteCLI(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	for i := range 5 {
		e.mustRun(f, nil, "send", "--queue", "--no-poll", fmt.Sprintf("+68700000%d", i+1), "secret")
	}
	e.mustRun(f, nil, "queue", "cancel", "1")
	e.mustRun(f, nil, "queue", "cancel", "2")

	// Finished SMS only: no question, even off a terminal.
	if out, errOut, code := e.run(f, nil, "queue", "delete", "#1"); code != 0 || out != "#1 effacé\n" || errOut != "" {
		t.Errorf("terminé : %d %q %q", code, out, errOut)
	}
	for _, args := range [][]string{{"queue", "delete", "3"}, {"queue", "delete", "2", "3", "--json"}} {
		out, errOut, code := e.run(f, nil, args...)
		if code != 2 || !strings.Contains(out+errOut, "effacer un SMS en attente hors terminal : ajoute --force") {
			t.Errorf("%v : %d %q %q", args, code, out, errOut)
		}
	}
	for args, want := range map[string]int{"queue delete": 2, "queue delete x": 2, "queue delete 2 x": 2} {
		if _, _, code := e.run(f, nil, strings.Fields(args)...); code != want {
			t.Errorf("%s : code %d", args, code)
		}
	}
	setInteractive(t, true)
	_, errOut, code := e.run(f, strings.NewReader("n\n"), "queue", "delete", "2", "3", "4")
	if code != 1 || !strings.Contains(errOut, "Effacer définitivement #3, #4 (en attente) ? [o/N]") ||
		!strings.Contains(errOut, "effacement annulé, rien n'est effacé") {
		t.Errorf("refus : %d %q", code, errOut)
	}
	if _, err := e.open().get(2); err != nil {
		t.Error("refus : #2 effacé")
	}
	out, errOut, code := e.run(f, strings.NewReader("o\n"), "queue", "delete", "3", "#3", "99", "2")
	if code != 1 || out != "#3 effacé\n#2 effacé\n" || !strings.Contains(errOut, "#99 introuvable\n") ||
		!strings.Contains(errOut, "1 SMS sur 3 non effacé") {
		t.Errorf("partiel : %d %q %q", code, out, errOut)
	}
	hidesContacts(t, out, errOut)
	_, cancelErr, _ := e.run(f, nil, "queue", "cancel", "98")
	_, deleteErr, code := e.run(f, nil, "queue", "delete", "98")
	if code != 1 || deleteErr != cancelErr {
		t.Errorf("introuvable : %d %q ≠ %q", code, deleteErr, cancelErr)
	}

	setInteractive(t, false)
	out, _, code = e.run(f, nil, "queue", "delete", "4", "--force", "--json")
	if m := decode(t, out); code != 0 || fmt.Sprint(m["deleted"]) != "[map[id:4 state:pending]]" || m["failed"] != nil {
		t.Errorf("JSON : %d %v", code, m)
	}
	out, _, code = e.run(f, nil, "queue", "delete", "5", "97", "--force", "--json")
	m := decode(t, out)
	if code != 1 || m["error"] != "1 SMS sur 2 non effacé" || m["code"] != 1.0 ||
		fmt.Sprint(m["failed"]) != "[map[error:#97 introuvable id:97]]" || fmt.Sprint(m["deleted"]) != "[map[id:5 state:pending]]" {
		t.Errorf("JSON échec : %d %v", code, m)
	}
	if out, _, _ := e.run(f, nil, "queue", "list"); out != "file default : vide\n" {
		t.Errorf("list %q", out)
	}
}

// A bounded wait for the transfer lock leaves the SMS pending (research R3).
func TestPassLockWait(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	m := enqueue(t, st, "+687000001", low)
	release, err := acquireTransferLock(context.Background(), e.lockDir)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	f := &fakePhone{devices: onePhone}
	ps := e.pass(st, f)
	ps.lockWait = 200 * time.Millisecond
	start := time.Now()
	sum, err := ps.run(context.Background())
	if err != nil || !sum.busy || sum.Pending != 1 || exitCode(sum.err()) != 4 || f.opened != 0 ||
		!strings.Contains(sum.err().Error(), "un autre transfert Bluetooth est en cours") || time.Since(start) > time.Second {
		t.Fatalf("%+v, %v, %v", sum, err, sum.err())
	}
	if m, _ = st.get(m.ID); m.State != statePending || m.Attempts != 0 {
		t.Errorf("%+v", m)
	}
}

// send --queue enqueues, then processes the whole queue (FR-001, FR-003, FR-006).
func TestSendQueuePoll(t *testing.T) {
	e := newTestEnv(t)
	addressBook(e)
	up := &fakePhone{devices: onePhone}
	e.mustRun(up, nil, "send", "--queue", "--no-poll", "+687000009", "ancien")
	e.mustRun(up, nil, "send", "--queue", "--no-poll", "--priority", "urgent", "+687000008", "urgent")
	out, errOut, code := e.run(up, nil, "send", "--queue", "michele", "secret")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if code != 0 || len(lines) != 3 || !strings.HasPrefix(lines[0], "en file #3 ") ||
		lines[1] != "file default : 3 envoyés, 0 rejeté, 0 inconnu, 0 expiré, 0 en attente" ||
		lines[2] != "✓ #3 accepté par le téléphone pour Michèle (+687000001) (livraison non garantie)" {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out, errOut)
	}
	if want := []string{"+687000008|urgent", "+687000009|ancien", "+687000001|secret"}; !slices.Equal(up.sent, want) {
		t.Errorf("ordre %v", up.sent)
	}
	hidesContacts(t, errOut, lines[1])

	// Unreachable phone: the SMS stays queued, exit code 4.
	down := &fakePhone{devices: onePhone, openErr: errors.New("hôte injoignable")}
	out, errOut, code = e.run(down, nil, "send", "--queue", "+687000002", "secret")
	if code != 4 || !strings.Contains(out, "1 en attente") || !strings.Contains(errOut, stillQueuedHint) ||
		!strings.Contains(errOut, "hôte injoignable") {
		t.Errorf("injoignable : code %d, stdout %q, stderr %q", code, out, errOut)
	}
	st := e.open()
	if m, _ := st.get(4); m.State != statePending {
		t.Errorf("injoignable : %+v", m)
	}
	// Rejected: exit code 1; the reminder of an urgent SMS is only for --no-poll.
	refused := &fakePhone{devices: onePhone, sendErr: errRefused}
	if _, errOut, code := e.run(refused, nil, "send", "--queue", "--priority", "urgent", "+687000003", "x"); code != 1 ||
		strings.Contains(errOut, "rappel") || len(refused.sent) != 2 {
		t.Errorf("rejet : code %d, stderr %q, envois %v", code, errOut, refused.sent)
	}
	// A group is enqueued then sent in the same pass.
	grp := &fakePhone{devices: onePhone}
	if out := e.mustRun(grp, nil, "send", "--queue", "--force", "famille", "Repas"); len(grp.sent) != 4 ||
		!strings.Contains(out, "4 SMS mis en file pour le groupe famille") || !strings.Contains(out, "4 envoyés") {
		t.Errorf("groupe : %q, envois %v", out, grp.sent)
	}
}

// One JSON document: the enqueued SMS and the summary of the pass (FR-009).
func TestSendQueuePollJSON(t *testing.T) {
	e := newTestEnv(t)
	m := decode(t, e.mustRun(&fakePhone{devices: onePhone}, nil, "send", "--queue", "--json", "+687000001", "x"))
	sms, _ := m["sms"].(map[string]any)
	poll, _ := m["poll"].(map[string]any)
	if m["queued"] != true || sms["id"] != 1.0 || poll["sent"] != 1.0 || poll["pending"] != 0.0 || poll["device"] != onePhone[0].Address {
		t.Errorf("%v", m)
	}
	out, errOut, code := e.run(&fakePhone{devices: onePhone, openErr: errors.New("hôte injoignable")}, nil,
		"send", "--queue", "--json", "+687000002", "x")
	m = decode(t, out)
	sms, _ = m["sms"].(map[string]any)
	poll, _ = m["poll"].(map[string]any)
	if code != 4 || errOut != "" || m["code"] != 4.0 || !strings.Contains(m["error"].(string), "encore en attente") ||
		m["queued"] != true || sms["id"] != 2.0 || poll["pending"] != 1.0 {
		t.Errorf("code %d, %v, stderr %q", code, m, errOut)
	}
}

// --no-poll keeps the v0.5.0 behaviour (FR-004).
func TestSendQueueNoPoll(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	out := e.mustRun(f, nil, "send", "--queue", "--no-poll", "+687000001", "x")
	if f.opened != 0 || len(f.sent) != 0 || strings.Count(out, "\n") != 1 {
		t.Errorf("ouvert %d, stdout %q", f.opened, out)
	}
	m := decode(t, e.mustRun(f, nil, "send", "--queue", "--no-poll", "--json", "+687000001", "x"))
	if _, ok := m["poll"]; ok || f.opened != 0 {
		t.Errorf("%v", m)
	}
	// Without --queue too: every send is queued (022).
	if out, _, code := e.run(f, nil, "send", "--no-poll", "+687000001", "x"); code != 0 || f.opened != 0 ||
		!strings.HasPrefix(out, "en file #3 ") {
		t.Errorf("sans --queue : code %d, %q", code, out)
	}
}

// Another pass holds the transfer lock: send --queue returns within
// --timeout, the SMS stays queued and is never sent twice (US3).
func TestSendQueueBusy(t *testing.T) {
	e := newTestEnv(t)
	release, err := acquireTransferLock(context.Background(), e.lockDir)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakePhone{devices: onePhone}
	start := time.Now()
	out, errOut, code := e.run(f, nil, "send", "--queue", "--timeout", "300ms", "+687000001", "x")
	if code != 4 || f.opened != 0 || time.Since(start) > 1300*time.Millisecond ||
		!strings.Contains(errOut, "un autre transfert Bluetooth est en cours") || !strings.Contains(out, "1 en attente") {
		t.Fatalf("code %d, ouvert %d, stdout %q, stderr %q", code, f.opened, out, errOut)
	}
	release()
	// The other pass sends it; the next send --queue does not send it again.
	e.mustRun(f, nil, "queue", "poll")
	e.mustRun(f, nil, "send", "--queue", "+687000002", "y")
	if want := []string{"+687000001|x", "+687000002|y"}; !slices.Equal(f.sent, want) {
		t.Errorf("envois %v", f.sent)
	}
}

// Ctrl+C during send --queue: the SMS stays queued, code 4, and the JSON
// still names it.
func TestSendQueueInterrupted(t *testing.T) {
	e := newTestEnv(t)
	release, err := acquireTransferLock(context.Background(), e.lockDir)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithCancel(context.Background())
	e.ctx = ctx
	time.AfterFunc(100*time.Millisecond, cancel)
	f := &fakePhone{devices: onePhone}
	out, _, code := e.run(f, nil, "send", "--queue", "--json", "--timeout", "5s", "+687000001", "x")
	m := decode(t, out)
	sms, _ := m["sms"].(map[string]any)
	poll, _ := m["poll"].(map[string]any)
	if code != 4 || f.opened != 0 || sms["id"] != 1.0 || poll["pending"] != 1.0 || !strings.Contains(m["error"].(string), "passe interrompue") {
		t.Errorf("code %d, %v", code, m)
	}
}

// A wake-up starts a pass at once, without waiting for the polling interval
// (research R7); every sets the interval.
func TestWatchWake(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	f := &fakePhone{devices: onePhone}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	wake := make(chan struct{}, 1)
	ps := e.pass(st, f)
	ps.wake, ps.every = wake, time.Hour
	var waits []time.Duration
	sleep := func(ctx context.Context, d time.Duration) error {
		waits = append(waits, d)
		if len(f.sent) == 1 {
			cancel()
		}
		if len(waits) == 1 {
			enqueue(t, st, "+687000001", low)
			wake <- struct{}{}
		}
		<-ctx.Done() // only a wake-up or the end of the test ends the wait
		return ctx.Err()
	}
	done := make(chan error, 1)
	go func() { done <- ps.watch(ctx, sleep) }()
	select {
	case err := <-done:
		if err != nil || len(f.sent) != 1 || waits[0] != time.Hour {
			t.Errorf("%v, envois %v, attentes %v", err, f.sent, waits)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("pas de réveil")
	}
}

// US2: an SMS whose recipient refused SMS after it was queued is cancelled
// before the transfer, never sent; an overridden SMS is sent; a replay does
// not inherit the override.
func TestPassCancelsOptedOut(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	yes := true
	if _, _, err := st.addContact(contactInput{Alias: strPtr("jeanne"), Number: strPtr("+687000001"), OptOut: &yes}, nil); err != nil {
		t.Fatal(err)
	}
	refused := enqueue(t, st, "+687000001", urgent)
	other := enqueue(t, st, "+687000002", low)
	forced, err := st.enqueueAll([]recipient{{Number: "+687000001", IgnoreOptOut: true}}, "", "x", "gsm7", 1, low,
		e.clock.now().Add(time.Hour))
	if err != nil || !forced[0].IgnoreOptOut {
		t.Fatalf("%+v %v", forced, err)
	}
	if m, ok, err := st.head(); err != nil || !ok || m.ID != other.ID {
		t.Errorf("tête : %+v %v %v", m, ok, err)
	}
	f := &fakePhone{devices: onePhone}
	sum, err := e.pass(st, f).run(context.Background())
	if err != nil || sum.Cancelled != 1 || sum.Sent != 2 || strings.Join(f.sent, ";") != "+687000002|texte;+687000001|x" {
		t.Errorf("%+v %v %v", sum, err, f.sent)
	}
	if m, _ := st.get(refused.ID); m.State != stateCancelled || deref(m.LastError) != causeOptOut || m.Attempts != 0 {
		t.Errorf("refusé : %+v", m)
	}
	if _, err := st.db.Exec(`UPDATE sms SET state = 'rejected' WHERE id = ?`, forced[0].ID); err != nil {
		t.Fatal(err)
	}
	if m, err := st.replay(forced[0].ID, nil, e.clock.now().Add(time.Hour)); err != nil || m.IgnoreOptOut {
		t.Errorf("rejoué : %+v %v", m, err)
	}
}
