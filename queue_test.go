package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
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
	if !strings.Contains(errOut, "envoyé  #3  low") {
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
	e.mustRun(&fakePhone{}, nil, "send", "--queue", "--force", "famille", "Repas")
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
	if code != 0 || !strings.Contains(errOut, "✓ envoyé  #2 high") || !strings.Contains(errOut, "✓ envoyé  #1 low") ||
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
	for _, s := range []string{"▶ démarré", "⌛ expiré  #2 low", "✗ rejeté  #3 urgent  refusé par le téléphone", "■ arrêté"} {
		if !strings.Contains(errOut, s) {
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
