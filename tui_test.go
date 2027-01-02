package main

import (
	"context"
	"fmt"
	"io"
	"math"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// testTUI is a console model driven without a bubbletea program.
type testTUI struct {
	*tuiModel
	t    *testing.T
	e    *testEnv
	f    *fakePhone
	msgs chan tea.Msg // what the pass sends to the program
}

func newTestTUI(t *testing.T, e *testEnv) *testTUI {
	t.Helper()
	f := &fakePhone{devices: onePhone}
	a := &app{opts: &options{timeout: 5 * time.Second}, phone: f, lockDir: e.lockDir}
	m, err := newTUIModel(a, e.open(), context.Background(), newStyles(true), viewQueue)
	if err != nil {
		t.Fatal(err)
	}
	msgs := make(chan tea.Msg, 100)
	m.send = func(msg tea.Msg) { msgs <- msg }
	tt := &testTUI{m, t, e, f, msgs}
	tt.update(tea.WindowSizeMsg{Width: 100, Height: 30})
	t.Cleanup(m.stopPass)
	return tt
}

func (tt *testTUI) update(msg tea.Msg) tea.Cmd {
	_, cmd := tt.Update(msg)
	return cmd
}

var tuiKeys = map[string]tea.KeyPressMsg{
	"enter": {Code: tea.KeyEnter}, "esc": {Code: tea.KeyEscape}, "backspace": {Code: tea.KeyBackspace},
	"down": {Code: tea.KeyDown}, "up": {Code: tea.KeyUp}, "pgdown": {Code: tea.KeyPgDown}, "pgup": {Code: tea.KeyPgUp},
	"ctrl+c": {Code: 'c', Mod: tea.ModCtrl}, "ctrl+d": {Code: 'd', Mod: tea.ModCtrl},
	"delete": {Code: tea.KeyDelete},
	"tab":    {Code: tea.KeyTab}, "shift+tab": {Code: tea.KeyTab, Mod: tea.ModShift}, "space": {Code: tea.KeySpace, Text: " "},
	"ctrl+s": {Code: 's', Mod: tea.ModCtrl}, "ctrl+u": {Code: 'u', Mod: tea.ModCtrl}, "left": {Code: tea.KeyLeft},
	"home": {Code: tea.KeyHome}, "f1": {Code: tea.KeyF1},
}

// press sends keys: a name of tuiKeys, or text typed one rune at a time. It
// returns the command of the last key.
func (tt *testTUI) press(keys ...string) tea.Cmd {
	var cmd tea.Cmd
	for _, k := range keys {
		if msg, ok := tuiKeys[k]; ok {
			cmd = tt.update(msg)
			continue
		}
		for _, r := range k {
			cmd = tt.update(tea.KeyPressMsg{Code: r, Text: string(r)})
		}
	}
	return cmd
}

func (tt *testTUI) tick() { tt.update(tuiTickMsg{}) }

func (tt *testTUI) screen() string { return ansi.Strip(tt.tuiModel.screen()) }

func (tt *testTUI) wantScreen(want ...string) {
	tt.t.Helper()
	s := tt.screen()
	for _, w := range want {
		if !strings.Contains(s, w) {
			tt.t.Fatalf("%q absent de l'écran :\n%s", w, s)
		}
	}
}

func (tt *testTUI) wantStatus(want string) {
	tt.t.Helper()
	if !strings.Contains(tt.status, want) {
		tt.t.Fatalf("ligne d'état %q, attendu %q", tt.status, want)
	}
}

// waitPass delivers the pass messages until its end and returns the command
// of passDoneMsg.
func (tt *testTUI) waitPass() tea.Cmd {
	tt.t.Helper()
	for {
		select {
		case msg := <-tt.msgs:
			cmd := tt.update(msg)
			if _, ok := msg.(passDoneMsg); ok {
				return cmd
			}
		case <-time.After(10 * time.Second):
			tt.t.Fatal("la passe ne finit pas")
		}
	}
}

func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

// finish moves an SMS to a final state, as a pass would.
func finish(t *testing.T, st *store, id int64, state string) {
	t.Helper()
	if _, err := st.db.Exec(`UPDATE sms SET state = ?, finished_at = ?, last_error = ? WHERE id = ?`,
		state, ts(st.now()), "refusé par le réseau", id); err != nil {
		t.Fatal(err)
	}
}

// holdServe makes a bsms serve appear on the database for the test.
func holdServe(t *testing.T, e *testEnv, poll bool) {
	t.Helper()
	f, _, err := acquireServeLock(e.db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	if err := writeServeState(f, serveState{Port: 8080, Poll: poll}); err != nil {
		t.Fatal(err)
	}
}

func TestTUIRefusals(t *testing.T) {
	cases := []struct {
		args     []string
		terminal bool
		want     string
	}{
		{[]string{"tui"}, false, "bsms queue list"},
		{[]string{"tui", "--json"}, true, `"error"`},
		{[]string{"tui", "--verbose"}, true, "--verbose n'est pas disponible"},
	}
	old := tuiTerminal
	t.Cleanup(func() { tuiTerminal = old })
	for _, c := range cases {
		tuiTerminal = func(io.Reader, io.Writer) bool { return c.terminal }
		e := newTestEnv(t)
		out, errOut, code := e.run(&fakePhone{devices: onePhone}, nil, c.args...)
		if code != 2 || !strings.Contains(out+errOut, c.want) {
			t.Errorf("%v : code %d, sortie %q %q", c.args, code, out, errOut)
		}
	}
}

func TestTUIExitCodes(t *testing.T) {
	old := tuiTerminal
	t.Cleanup(func() { tuiTerminal = old })
	tuiTerminal = func(io.Reader, io.Writer) bool { return true }

	e := newTestEnv(t)
	enqueue(t, e.open(), "+687000001", low)
	if _, errOut, code := e.run(&fakePhone{devices: onePhone}, strings.NewReader("q"), "tui"); code != 0 || errOut != "" {
		t.Fatalf("q : code %d, stderr %q", code, errOut)
	}

	e = newTestEnv(t)
	st := e.open()
	if _, err := st.db.Exec(`UPDATE schema_version SET version = 999`); err != nil {
		t.Fatal(err)
	}
	if _, errOut, code := e.run(&fakePhone{devices: onePhone}, strings.NewReader("q"), "tui"); code != 1 ||
		!strings.Contains(errOut, "plus récente") {
		t.Fatalf("schéma récent : code %d, stderr %q", code, errOut)
	}
}

func TestTUIQueue(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	low1 := enqueue(t, st, "+687000001", low)
	urg := enqueue(t, st, "+687000002", urgent)
	tt := newTestTUI(t, e)

	s := tt.screen()
	if strings.Index(s, fmt.Sprintf("#%d", urg.ID)) > strings.Index(s, fmt.Sprintf("#%d", low1.ID)) {
		t.Fatalf("urgent après low :\n%s", s)
	}
	tt.wantScreen("en attente 2 · en cours 0", "traitement : aucun", "> 1     #"+fmt.Sprint(urg.ID), "1/2",
		"file · ordre d'envoi", "RANG  SMS  PRIORITÉ")

	// Another process adds an SMS and cancels one: seen at the next tick.
	other := e.open()
	added := enqueue(t, other, "+687000003", high)
	if _, err := other.cancel(low1.ID); err != nil {
		t.Fatal(err)
	}
	tt.tick()
	tt.wantScreen(fmt.Sprintf("#%d", added.ID), "en attente 2")
	if strings.Contains(tt.screen(), fmt.Sprintf("#%d ", low1.ID)) {
		t.Fatalf("#%d annulé toujours affiché", low1.ID)
	}

	// No change: the rows are not read again.
	tt.view().rows[0].Number = "marqueur"
	tt.tick()
	if tt.view().rows[0].Number != "marqueur" {
		t.Fatal("rechargé sans changement")
	}

	holdServe(t, e, true)
	tt.tick()
	tt.wantScreen("traitement : serve (envoi)")

	if !isQuit(tt.press("q")) || !isQuit(tt.press("ctrl+c")) {
		t.Fatal("q ou Ctrl-C ne quittent pas")
	}
	tt.update(tea.WindowSizeMsg{Width: 79, Height: 24})
	tt.wantScreen("agrandis le terminal (80×24 minimum)")
}

func TestTUIServeWithoutSending(t *testing.T) {
	e := newTestEnv(t)
	holdServe(t, e, false)
	tt := newTestTUI(t, e)
	tt.wantScreen("traitement : serve (sans envoi)", "aucun SMS")
}

func TestTUIControlCharacters(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	if _, err := st.enqueue("+687000001", "a😀\nb\x1b[2Jc\u202e", "ucs2", 1, low, st.now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	tt := newTestTUI(t, e)
	raw := tt.tuiModel.screen()
	if strings.Contains(raw, "\x1b[2J") || strings.Contains(raw, "\u202e") {
		t.Fatal("séquence de contrôle à l'écran")
	}
	tt.wantScreen("« a😀 b [2Jc  »")
	for i, l := range strings.Split(tt.screen(), "\n") {
		if w := ansi.StringWidth(l); w > 100 {
			t.Fatalf("ligne %d de largeur %d", i, w)
		}
	}
	if n := strings.Count(tt.screen(), "\n"); n != 29 {
		t.Fatalf("%d lignes, attendu 30", n+1)
	}
	tt.press("enter")
	tt.wantScreen("  a😀", "  b [2Jc")
}

func TestTUIViewsAndNavigation(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	var ids []int64
	for i := range 40 {
		ids = append(ids, enqueue(t, st, fmt.Sprintf("+6870000%02d", i), low).ID)
		e.clock.add(time.Second)
	}
	finish(t, st, ids[0], stateSent)
	finish(t, st, ids[1], stateRejected)
	tt := newTestTUI(t, e)
	page := tt.pageSize()

	tt.press("j", "down", "k")
	if tt.view().cursor != 1 {
		t.Fatalf("curseur %d", tt.view().cursor)
	}
	tt.press("G")
	tt.wantScreen("38/38", fmt.Sprintf("> 38    #%d", ids[39]))
	tt.press("down", "pgdown")
	if tt.view().cursor != 37 {
		t.Fatal("dépasse la fin")
	}
	tt.press("g", "up", "pgup")
	if v := tt.view(); v.cursor != 0 || v.offset != 0 {
		t.Fatal("dépasse le début")
	}
	tt.press("pgdown")
	if v := tt.view(); v.cursor != page || v.cursor < v.offset || v.cursor >= v.offset+page {
		t.Fatalf("sélection invisible : %+v", v.cursor)
	}

	tt.press("2")
	tt.wantScreen("─ historique", "FIN", "envoyé")
	tt.press(":", "dlq", "enter")
	tt.wantScreen("─ DLQ", "ERREUR", "refusé par le réseau")
	tt.press(":", "hist", "enter")
	tt.wantScreen("─ historique")
	tt.press(":", "queue", "enter")
	tt.wantScreen("─ file")
	tt.press(":", "bogus", "enter")
	tt.wantStatus("commande inconnue : :bogus")
	tt.press("3", "?")
	tt.wantScreen("Aide — DLQ", "rejouer")
	tt.press("x")
	if tt.overlay != overlayNone {
		t.Fatal("aide toujours ouverte")
	}
	if !isQuit(tt.press(":", "q", "enter")) {
		t.Fatal(":q ne quitte pas")
	}
	if !isQuit(tt.press("?", "q")) || !isQuit(tt.press("1", "c", "ctrl+c")) {
		t.Fatal("q dans l'aide ou Ctrl-C dans une confirmation ne quittent pas")
	}
}

func TestTUILimitAndFilter(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	recipients := make([]recipient, tuiLimit+20)
	for i := range recipients {
		recipients[i] = recipient{Number: fmt.Sprintf("+687%06d", i)}
	}
	list, err := st.enqueueAll(recipients, "", "x", "gsm7", 1, low, st.now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range list {
		finish(t, st, m.ID, stateSent)
	}
	rows := []queuedRecipient{{recipient{Alias: "maman", Number: "+687000999"}, "famille"}}
	msg, err := st.enqueueMessage("msg-1", rows, "x", "gsm7", 1, low, st.now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	fam := msg.SMS[0]
	if _, _, err := st.addContact(contactInput{Alias: strPtr("maman"), Number: strPtr("+687000999"), DisplayName: strPtr("Maman")}, nil); err != nil {
		t.Fatal(err)
	}
	finish(t, st, fam.ID, stateRejected)
	// The oldest SMS, out of the 500 shown.
	if _, err := st.db.Exec(`UPDATE sms SET finished_at = ? WHERE id = ?`, ts(st.now().Add(-time.Hour)), fam.ID); err != nil {
		t.Fatal(err)
	}

	tt := newTestTUI(t, e)
	tt.press("2")
	tt.wantScreen(fmt.Sprintf("1/%d (%d sur %d)", tuiLimit, tuiLimit, tuiLimit+21))
	tt.press("/", "fAm", "enter")
	tt.wantScreen("filtre : fAm", "1/1", fmt.Sprintf("> #%d", fam.ID))
	tt.press("1")
	if strings.Contains(tt.screen(), "filtre :") {
		t.Fatal("filtre partagé entre les vues")
	}
	tt.press("2", "enter")
	tt.wantScreen("contact       Maman", "groupe        famille", "message API   msg-1", "refusé par le réseau")

	// The detail follows the database.
	other := e.open()
	if _, err := other.replay(fam.ID, nil, other.now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	tt.tick()
	tt.wantScreen("rejoué en")
	tt.press("esc")
	tt.wantScreen("filtre : fAm")
	tt.press("esc")
	tt.wantScreen(fmt.Sprintf("(%d sur %d)", tuiLimit, tuiLimit+21))
	tt.press("/", "xy", "backspace", "esc")
	if tt.view().filter != "" {
		t.Fatal("Échap a validé le filtre")
	}
}

func TestTUIActions(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	rows := []queuedRecipient{{recipient{Alias: "maman", Number: "+687000001"}, "famille"}}
	list, err := st.enqueueAll([]recipient{rows[0].recipient}, "famille", "Rappel", "gsm7", 1, low, st.now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	first := list[0]
	if _, _, err := st.addContact(contactInput{Alias: strPtr("maman"), Number: strPtr("+687000001"), DisplayName: strPtr("Maman")}, nil); err != nil {
		t.Fatal(err)
	}
	e.clock.add(time.Second)
	second := enqueue(t, st, "+687000002", low)
	tt := newTestTUI(t, e)

	tt.press("c")
	tt.wantScreen(fmt.Sprintf("Annuler #%d ?", first.ID), "famille/maman — Maman (+687000001)", "« Rappel »")
	tt.press("n")
	tt.wantStatus("abandonné")
	tt.press("c", "esc")
	tt.wantStatus("abandonné")
	if m, _ := st.get(first.ID); m.State != statePending {
		t.Fatal("annulé sans confirmation")
	}

	// Cancelled elsewhere between the display and the confirmation.
	tt.press("c")
	if _, err := e.open().cancel(first.ID); err != nil {
		t.Fatal(err)
	}
	tt.press("o")
	tt.wantStatus(fmt.Sprintf("#%d n'est pas en attente (état : ", first.ID))

	// Priority: second goes first.
	tt.press("g", "o", "u", "o")
	tt.wantStatus(fmt.Sprintf("#%d : priorité urgent", second.ID))
	if m, _ := st.get(second.ID); m.Priority != urgent {
		t.Fatal("priorité inchangée")
	}
	tt.press("o", "z")
	tt.wantStatus("abandonné")

	tt.press("r")
	tt.wantStatus("rejouer : seulement depuis la DLQ")

	// Priority from the detail, which shows the new one.
	tt.press("g", "enter", "o", "h", "o")
	tt.wantStatus(fmt.Sprintf("#%d : priorité high", second.ID))
	tt.wantScreen(fmt.Sprintf("file › #%d", second.ID), "high")
	tt.press("esc")

	tt.press("2", "c")
	tt.wantStatus("annuler : seulement depuis la file")
	tt.press("ctrl+d", "o")
	tt.wantStatus(fmt.Sprintf("#%d effacé", first.ID))
	if _, err := st.get(first.ID); err == nil {
		t.Fatal("pas effacé")
	}

	// Suppr erases a pending SMS from the queue, after confirmation.
	tt.press("1", "delete")
	tt.wantScreen(fmt.Sprintf("Effacer définitivement #%d ?", second.ID))
	tt.press("n", "delete", "o")
	tt.wantStatus(fmt.Sprintf("#%d effacé", second.ID))
	if _, err := st.get(second.ID); err == nil {
		t.Fatal("SMS en attente pas effacé")
	}
}

func TestTUIReplay(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	rejected := enqueue(t, st, "+687000001", high)
	finish(t, st, rejected.ID, stateRejected)
	tt := newTestTUI(t, e)

	tt.press("3", "r", "o")
	tt.wantStatus(fmt.Sprintf("#%d rejoué en #", rejected.ID))
	tt.wantStatus("passe lancée")
	tt.wantScreen("traitement : passe de la console")
	tt.waitPass()
	tt.wantStatus("passe terminée : envoyés 1 · rejetés 0")
	if len(tt.f.sent) != 1 || tt.f.sent[0] != "+687000001|texte" {
		t.Fatalf("envoyés : %v", tt.f.sent)
	}
	if tt.pass.running {
		t.Fatal("passe toujours en cours")
	}
}

func TestTUIReplayWithServe(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	rejected := enqueue(t, st, "+687000001", high)
	finish(t, st, rejected.ID, stateRejected)
	holdServe(t, e, true)
	tt := newTestTUI(t, e)
	tt.press("3", "r", "o")
	tt.wantStatus("bsms serve va l'envoyer")
	if tt.pass.running {
		t.Fatal("passe lancée malgré serve")
	}
}

func TestTUIReplayUnknown(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	unknown := enqueue(t, st, "+687000003", low)
	finish(t, st, unknown.ID, stateUnknown)
	holdServe(t, e, true)
	tt := newTestTUI(t, e)

	tt.press("3", "r")
	tt.wantScreen("⚠ résultat inconnu", "doublon à +687000003", "Tape « oui »")
	tt.press("o", "enter")
	tt.press("enter")
	tt.wantStatus("tape « oui »")
	if m, _ := st.get(unknown.ID); m.ReplayedAs != nil {
		t.Fatal("rejoué sans « oui »")
	}
	tt.press("ouix", "backspace", "enter")
	tt.wantStatus(fmt.Sprintf("#%d rejoué en #", unknown.ID))

	tt.press("r", "esc")
	if tt.overlay != overlayNone || tt.action != nil {
		t.Fatal("Échap n'abandonne pas")
	}
}

func TestTUIPassKey(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	enqueue(t, st, "+687000001", low)
	enqueue(t, st, "+687000002", low)
	tt := newTestTUI(t, e)
	release := make(chan struct{})
	tt.f.onSend = func(ctx context.Context, _, _ string) error {
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	tt.press("p")
	tt.wantStatus("passe lancée")
	tt.press("p")
	tt.wantStatus("une passe est déjà en cours")

	// The SMS claimed by the console's own pass shows as being sent.
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(tt.screen(), "en cours 1") {
		if time.Now().After(deadline) {
			t.Fatalf("SMS en cours invisible :\n%s", tt.screen())
		}
		select {
		case msg := <-tt.msgs:
			tt.update(msg)
		case <-time.After(100 * time.Millisecond):
		}
	}

	// q asks; any other key keeps the pass.
	if isQuit(tt.press("q")) || tt.overlay != overlayQuit {
		t.Fatal("q quitte pendant une passe")
	}
	tt.wantScreen("Une passe est en cours")
	tt.press("n")
	tt.wantStatus("la passe continue")

	close(release)
	tt.waitPass()
	tt.wantStatus("passe terminée : envoyés 2")

	holdServe(t, e, true)
	tt.press("p")
	tt.wantStatus("bsms serve envoie déjà la file")
}

func TestTUIQuitDuringPass(t *testing.T) {
	e := newTestEnv(t)
	enqueue(t, e.open(), "+687000001", low)
	tt := newTestTUI(t, e)
	tt.f.onSend = func(ctx context.Context, _, _ string) error { <-ctx.Done(); return ctx.Err() }
	tt.press("p", "q", "o")
	if !tt.quitting {
		t.Fatal("pas d'arrêt demandé")
	}
	if !isQuit(tt.waitPass()) {
		t.Fatal("ne quitte pas à la fin de la passe")
	}
}

// TestTUIPerformance checks SC-004: switching views, filtering and
// reloading 10 000 SMS each take less than 100 ms.
func TestTUIPerformance(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("mesure faussée par -short ou -race")
	}
	e := newTestEnv(t)
	st := e.open()
	recipients := make([]recipient, 10000)
	for i := range recipients {
		recipients[i] = recipient{Number: fmt.Sprintf("+687%06d", i)}
	}
	if _, err := st.enqueueAll(recipients, "", "x", "gsm7", 1, low, st.now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`UPDATE sms SET state = ?, finished_at = ?`, stateSent, ts(st.now())); err != nil {
		t.Fatal(err)
	}
	tt := newTestTUI(t, e)
	// Shared CI runners are noisy: each step is timed five times, after a GC
	// and outside its setup, and only the best run must meet SC-004. A real
	// slowdown fails every run.
	measure := func(name string, setup, fn func()) {
		best := time.Duration(math.MaxInt64)
		for range 5 {
			setup()
			runtime.GC()
			start := time.Now()
			fn()
			tt.screen()
			best = min(best, time.Since(start))
		}
		t.Logf("%s : %v", name, best)
		if best > 100*time.Millisecond {
			t.Errorf("%s : %v", name, best)
		}
	}
	measure("vue historique", func() { tt.press("1") }, func() { tt.press("2") })
	measure("filtre", func() { tt.press("esc") }, func() { tt.press("/", "0099", "enter") })
	measure("rechargement", func() { enqueue(t, st, "+687000001", low) }, func() { tt.tick() })
}
