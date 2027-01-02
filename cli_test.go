package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"charm.land/fang/v2"
)

type fakePhone struct {
	devices    []device
	devicesErr error
	openErr    error
	folders    []string
	sendErr    error
	// onSend, if set, decides the outcome of each Send instead of sendErr.
	onSend func(ctx context.Context, number, text string) error

	mu        sync.Mutex
	opened    int
	active    int // sessions open right now
	maxActive int
	sent      []string // number + "|" + text
	verbose   io.Writer

	// inbox is the phone's inbox; inboxErr fails Inbox, messageErr Message.
	inbox      mailbox
	outbox     mailbox // the sent folder (032)
	inboxErr   error
	messageErr error
	// readOnGet marks a message read when it is downloaded, like some
	// phones might (research R2).
	readOnGet bool
	// onMessage, if set, runs before each download (e.g. to enqueue an SMS).
	onMessage func()
	listed    int      // calls of Inbox
	gets      []string // handles downloaded
	changes   []string // changes made to the phone's messages (SC-005)

	// bt and btErr, or else btHook, answer bluetoothInfo (016).
	bt     *btInfo
	btErr  error
	btHook func(ctx context.Context) (btInfo, error)

	// setup is the fake Bluetooth of bsms setup (018); openHook, if set,
	// decides the outcome of each Open instead of openErr.
	setup    *fakeBT
	wrap     phone // if set, given to bsms instead of the fake itself
	openHook func() error
}

// assertNoEffect fails the test if a SMS was sent, downloaded or changed
// on the fake phone.
func (f *fakePhone) assertNoEffect(t *testing.T) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.sent) != 0 || len(f.gets) != 0 || len(f.changes) != 0 {
		t.Errorf("effet sur le téléphone : envois %q, téléchargements %q, changements %q", f.sent, f.gets, f.changes)
	}
}

// receive puts an unread SMS in the fake phone's inbox.
func (f *fakePhone) receive(sender string, at time.Time, text string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.inbox.add(sender, at, "sms-gsm", text)
}

// sentFromPhone puts an SMS typed on the fake phone in its sent folder;
// to may hold several recipients separated by ";".
func (f *fakePhone) sentFromPhone(to string, at time.Time, text string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.outbox.sent = true
	return f.outbox.add(to, at, "sms-gsm", text)
}

func (s *fakeSession) Sent(_ context.Context, since, until time.Time, max int) ([]inboxEntry, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	if s.f.inboxErr != nil {
		return nil, s.f.inboxErr
	}
	return s.f.outbox.list(since, until, max), nil
}

func (s *fakeSession) Inbox(_ context.Context, since, until time.Time, max int) ([]inboxEntry, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	s.f.listed++
	if s.f.inboxErr != nil {
		return nil, s.f.inboxErr
	}
	return s.f.inbox.list(since, until, max), nil
}

func (s *fakeSession) Message(_ context.Context, handle string, wasUnread bool) (string, bool, error) {
	s.f.mu.Lock()
	onMessage := s.f.onMessage
	s.f.mu.Unlock()
	if onMessage != nil {
		onMessage()
	}
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	s.f.gets = append(s.f.gets, handle)
	if s.f.messageErr != nil {
		return "", false, s.f.messageErr
	}
	m := s.f.inbox.find(handle)
	if m == nil {
		m = s.f.outbox.find(handle)
	}
	if m == nil {
		return "", false, errNoMessage
	}
	if s.f.readOnGet && !m.Read {
		m.Read = true
		s.f.changes = append(s.f.changes, "read "+handle)
	}
	if wasUnread && m.Read {
		m.Read = false
		s.f.changes = append(s.f.changes, "unread "+handle)
		return m.Text, true, nil
	}
	return m.Text, false, nil
}

func (f *fakePhone) Devices(context.Context) ([]device, error) { return f.devices, f.devicesErr }

// bluetoothInfo is f.bt, f.btErr, or else an adapter hci0 with f.devices.
func (f *fakePhone) bluetoothInfo(ctx context.Context) (btInfo, error) {
	if f.btHook != nil {
		return f.btHook(ctx)
	}
	if f.bt != nil || f.btErr != nil {
		return *cmp.Or(f.bt, &btInfo{}), f.btErr
	}
	info := btInfo{Adapter: "hci0", Powered: true}
	for _, d := range f.devices {
		info.Devices = append(info.Devices, btDevice{device: d})
	}
	return info, f.devicesErr
}

func (f *fakePhone) Open(context.Context, string) (session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened++
	err := f.openErr
	if f.openHook != nil {
		err = f.openHook()
	}
	if err != nil {
		return nil, err
	}
	f.active++
	f.maxActive = max(f.maxActive, f.active)
	return &fakeSession{f: f}, nil
}

type fakeSession struct{ f *fakePhone }

func (s *fakeSession) Folders(context.Context) ([]string, error) { return s.f.folders, nil }
func (s *fakeSession) Close() {
	s.f.mu.Lock()
	s.f.active--
	s.f.mu.Unlock()
}
func (s *fakeSession) Send(ctx context.Context, number, text string) error {
	s.f.mu.Lock()
	s.f.sent = append(s.f.sent, number+"|"+text)
	onSend, err := s.f.onSend, s.f.sendErr
	s.f.mu.Unlock()
	if onSend != nil {
		return onSend(ctx, number, text)
	}
	return err
}

var onePhone = []device{{Address: "AA:BB:CC:DD:EE:FF", Name: "Pixel", Connected: true}}

// fakeClock is the clock of the test databases.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// testEnv is a throwaway database and transfer lock directory.
type testEnv struct {
	t       testing.TB
	db      string
	lockDir string
	clock   *fakeClock
	ctx     context.Context // nil: context.Background()
}

func newTestEnv(t testing.TB) *testEnv {
	t.Helper()
	t.Setenv("BSMS_DEVICE", "")
	dir := t.TempDir()
	t.Setenv("BSMS_DB", filepath.Join(dir, "bsms.db"))
	fakeAboutProbes(t)
	return &testEnv{t: t, db: filepath.Join(dir, "bsms.db"), lockDir: filepath.Join(dir, "lock"),
		clock: &fakeClock{t: time.Date(2026, 12, 30, 22, 30, 0, 0, time.UTC)}}
}

func (e *testEnv) openStore() (*store, error) { return openStore(e.db, e.clock.now, 30*24*time.Hour) }

// open returns a store closed at the end of the test.
func (e *testEnv) open() *store {
	e.t.Helper()
	st, err := e.openStore()
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { st.Close() })
	return st
}

// run runs bsms like main does, with a fake phone. A nil stdin is an empty
// pipe.
func (e *testEnv) run(f *fakePhone, stdin io.Reader, args ...string) (stdout, stderr string, code int) {
	e.t.Helper()
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	var out, errOut bytes.Buffer
	opts := &options{json: wantsJSON(args)}
	root := newRootCmd(func(w io.Writer) phone {
		f.mu.Lock()
		f.verbose = w
		f.mu.Unlock()
		if f.wrap != nil {
			return f.wrap
		}
		return f
	}, func(create bool) (*store, error) {
		if !create && storeMissing(e.db) {
			return nil, errNoStore
		}
		return e.openStore()
	}, e.lockDir,
		opts, stdin, &out, &errOut)
	root.SetArgs(args)
	ctx := e.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	err := fang.Execute(ctx, root, fang.WithErrorHandler(errorHandler(opts, &out, &errOut)))
	return out.String(), errOut.String(), exitCode(err)
}

// runCLI runs bsms with a fresh database.
func runCLI(t *testing.T, f *fakePhone, stdin io.Reader, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	return newTestEnv(t).run(f, stdin, args...)
}

func decode(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("JSON invalide %q : %v", s, err)
	}
	return m
}

func TestUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"--json"},
		{"bogus"},
		{"queue", "bogus"},
		{"send", "--bogus", "+687123456", "x"},
		{"send"},
		{"send", "+687123456", "a", "b"},
		{"check", "extra"},
		{"devices", "extra"},
	} {
		f := &fakePhone{devices: onePhone}
		if _, _, code := runCLI(t, f, nil, args...); code != 2 {
			t.Errorf("%q : code %d, attendu 2", args, code)
		}
		if f.opened != 0 {
			t.Errorf("%q : téléphone ouvert", args)
		}
	}
}

func TestBareCommandShowsHelp(t *testing.T) {
	for _, args := range [][]string{{}, {"queue"}, {"contact"}, {"group"}, {"config"}} {
		f := &fakePhone{devices: onePhone}
		out, errOut, code := runCLI(t, f, nil, args...)
		if code != 0 || errOut != "" || !strings.Contains(out, "Usage") && !strings.Contains(out, "USAGE") {
			t.Errorf("%q : code %d, stdout %q, stderr %q", args, code, out, errOut)
		}
		if f.opened != 0 {
			t.Errorf("%q : téléphone ouvert", args)
		}
	}
}

func TestUsageErrorJSON(t *testing.T) {
	for _, args := range [][]string{
		{"send", "--bogus", "--json"},
		{"--json", "bogus"},
		{"send", "12+34", "x", "--json"},
	} {
		out, errOut, code := runCLI(t, &fakePhone{}, nil, args...)
		if code != 2 || errOut != "" {
			t.Errorf("%q : code %d, stderr %q", args, code, errOut)
		}
		if m := decode(t, out); m["code"] != 2.0 || m["error"] == "" {
			t.Errorf("%q : %v", args, m)
		}
	}
}

func TestVerboseWriter(t *testing.T) {
	f := &fakePhone{devices: onePhone}
	runCLI(t, f, nil, "devices")
	if f.verbose != nil {
		t.Error("writer verbose sans --verbose")
	}
	_, errOut, _ := runCLI(t, f, nil, "check", "--verbose")
	if f.verbose == nil || !strings.Contains(errOut, "téléphone choisi : AA:BB:CC:DD:EE:FF") {
		t.Errorf("--verbose : writer %v, stderr %q", f.verbose, errOut)
	}
}

func TestSend(t *testing.T) {
	tests := []struct {
		name  string
		stdin io.Reader
		args  []string
		sent  string
	}{
		{"argument", nil, []string{"send", "06 12.34-56.78", "hello"}, "0612345678|hello"},
		{"options after args", nil, []string{"send", "+687123456", "hello", "--timeout", "5s"}, "+687123456|hello"},
		{"double dash", nil, []string{"send", "+687123456", "--", "-1 °C"}, "+687123456|-1 °C"},
		{"pipe", strings.NewReader("up 3 days\n"), []string{"send", "+687123456"}, "+687123456|up 3 days"},
		{"dash", strings.NewReader("a\nb"), []string{"send", "+687123456", "-"}, "+687123456|a\r\nb"},
	}
	for _, tt := range tests {
		f := &fakePhone{devices: onePhone}
		out, _, code := runCLI(t, f, tt.stdin, tt.args...)
		if code != 0 || len(f.sent) != 1 || f.sent[0] != tt.sent {
			t.Errorf("%s : code %d, envoyé %q", tt.name, code, f.sent)
		}
		if !strings.Contains(out, "accepté par le téléphone") || strings.Contains(out, "\x1b[") {
			t.Errorf("%s : stdout %q", tt.name, out)
		}
	}
}

func TestSendRejectedBeforePhone(t *testing.T) {
	tests := []struct {
		name  string
		stdin io.Reader
		args  []string
		msg   string
	}{
		{"empty stdin", nil, []string{"send", "+687123456"}, "texte vide"},
		{"invalid number", nil, []string{"send", "12+34", "x"}, "numéro invalide"},
		{"too long", nil, []string{"send", "+687123456", strings.Repeat("a", 460)}, "texte trop long : 4 SMS (maximum 3)"},
	}
	for _, tt := range tests {
		f := &fakePhone{devices: onePhone}
		_, errOut, code := runCLI(t, f, tt.stdin, tt.args...)
		if code != 2 || f.opened != 0 || !strings.Contains(errOut, tt.msg) {
			t.Errorf("%s : code %d, ouvert %d, stderr %q", tt.name, code, f.opened, errOut)
		}
	}
}

func TestSendOutcomes(t *testing.T) {
	for _, tt := range []struct {
		err   error
		code  int
		state string
		line  string
	}{
		{errUnknown, 3, "unknown", "? #1 résultat inconnu pour +687123456 : vérifie sur le téléphone avant de relancer"},
		{errRefused, 1, "rejected", "✗ #1 rejeté par le téléphone pour +687123456"},
	} {
		e := newTestEnv(t)
		f := &fakePhone{devices: onePhone, sendErr: tt.err}
		if out, _, code := e.run(f, nil, "send", "+687123456", "x"); code != tt.code || !strings.Contains(out, tt.line) {
			t.Errorf("%v : code %d, %q", tt.err, code, out)
		}
		if m, _ := e.open().get(1); m.State != tt.state {
			t.Errorf("%v : état %q", tt.err, m.State)
		}
		out, _, code := e.run(f, nil, "send", "+687123456", "x", "--json")
		m := decode(t, out)
		sms, _ := m["sms"].(map[string]any)
		poll, _ := m["poll"].(map[string]any)
		if code != tt.code || m["code"] != float64(tt.code) || sms["number"] != "+687123456" || sms["segments"] != 1.0 ||
			poll["device"] != "AA:BB:CC:DD:EE:FF" || poll[tt.state] != 1.0 {
			t.Errorf("%v : code %d, JSON %v", tt.err, code, m)
		}
		if len(f.sent) != 2 {
			t.Errorf("%v : renvoyé automatiquement : %q", tt.err, f.sent)
		}
	}
}

func TestSendDryRun(t *testing.T) {
	f := &fakePhone{}
	out, _, code := runCLI(t, f, nil, "send", "--dry-run", "+687123456", "hello")
	if code != 0 || out != bmessage("+687123456", "hello") || f.opened != 0 {
		t.Errorf("code %d, ouvert %d, stdout %q", code, f.opened, out)
	}
	out, _, _ = runCLI(t, f, nil, "send", "--dry-run", "--json", "+687123456", "hello")
	m := decode(t, out)
	if m["dry_run"] != true || m["encoding"] != "gsm7" || m["bmessage"] != bmessage("+687123456", "hello") {
		t.Errorf("JSON %v", m)
	}
}

func TestSendJSON(t *testing.T) {
	out, errOut, code := runCLI(t, &fakePhone{devices: onePhone}, nil, "send", "--json", "+687123456", "hello")
	m := decode(t, out)
	sms, _ := m["sms"].(map[string]any)
	poll, _ := m["poll"].(map[string]any)
	if code != 0 || errOut != "" || m["queued"] != true || sms["number"] != "+687123456" || sms["encoding"] != "gsm7" ||
		sms["priority"] != "low" || poll["sent"] != 1.0 || poll["device"] != "AA:BB:CC:DD:EE:FF" {
		t.Errorf("code %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestSendWarning(t *testing.T) {
	_, errOut, code := runCLI(t, &fakePhone{devices: onePhone}, nil, "send", "+687123456", strings.Repeat("ê", 71))
	if code != 0 || !strings.Contains(errOut, "avertissement : texte de 2 SMS (ucs2), découpé par le téléphone") {
		t.Errorf("code %d, stderr %q", code, errOut)
	}
}

func TestCheck(t *testing.T) {
	f := &fakePhone{devices: onePhone, folders: []string{"inbox", "outbox"}}
	out, _, code := runCLI(t, f, nil, "check")
	if code != 0 || out != "AA:BB:CC:DD:EE:FF : accès aux messages OK (dossiers : inbox, outbox)\n" {
		t.Errorf("code %d, stdout %q", code, out)
	}
	out, _, _ = runCLI(t, f, nil, "check", "--json")
	if out != `{"device":"AA:BB:CC:DD:EE:FF","folders":["inbox","outbox"]}`+"\n" {
		t.Errorf("JSON %q", out)
	}
	two := append([]device{{Address: "00:11:22:33:44:55"}}, onePhone...)
	for name, f := range map[string]*fakePhone{
		"none":        {},
		"two":         {devices: two},
		"open failed": {devices: onePhone, openErr: errors.New("refus")},
	} {
		if _, errOut, code := runCLI(t, f, nil, "check"); code != 1 || errOut == "" {
			t.Errorf("%s : code %d, stderr %q", name, code, errOut)
		}
	}
	if _, _, code := runCLI(t, &fakePhone{devices: two}, nil, "check", "--device", "00:11:22:33:44:55"); code != 0 {
		t.Errorf("--device : code %d", code)
	}
}

func TestDevices(t *testing.T) {
	f := &fakePhone{devices: []device{
		{Address: "00:11:22:33:44:55", Name: "Vieux"},
		{Address: "AA:BB:CC:DD:EE:FF", Name: "Pixel", Connected: true},
	}}
	out, _, code := runCLI(t, f, nil, "devices")
	want := "00:11:22:33:44:55\tVieux\tdéconnecté\nAA:BB:CC:DD:EE:FF\tPixel\tconnecté\n"
	if code != 0 || out != want {
		t.Errorf("code %d, stdout %q", code, out)
	}
	out, _, _ = runCLI(t, f, nil, "devices", "--json")
	if !strings.HasPrefix(out, `{"devices":[{"address":"00:11:22:33:44:55","name":"Vieux","connected":false},`) {
		t.Errorf("JSON %q", out)
	}
	out, _, code = runCLI(t, &fakePhone{}, nil, "devices", "--json")
	if m := decode(t, out); code != 1 || m["error"] != "aucun téléphone appairé compatible" {
		t.Errorf("aucun : code %d, %v", code, m)
	}
}

func TestSendQueue(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devicesErr: errors.New("pas de Bluetooth")}
	start := time.Now()
	out, errOut, code := e.run(f, nil, "send", "--queue", "--no-poll", "+687 000 001", "Bonjour")
	if elapsed := time.Since(start); code != 0 || f.opened != 0 || elapsed > time.Second {
		t.Fatalf("code %d, ouvert %d, %v, stderr %q", code, f.opened, elapsed, errOut)
	}
	if !strings.HasPrefix(out, "en file #1 (file default, priorité low) pour +687000001, échéance ") || errOut != "" {
		t.Errorf("stdout %q, stderr %q", out, errOut)
	}
	out, errOut, code = e.run(f, nil, "send", "--queue", "--no-poll", "--json", "--priority", "urgent", "--ttl", "2h", "+687000002", "Alerte")
	m := decode(t, out)
	sms, _ := m["sms"].(map[string]any)
	if code != 0 || errOut != "" || m["queued"] != true || sms["id"] != 2.0 || sms["priority"] != "urgent" ||
		sms["state"] != "pending" || sms["last_error"] != nil {
		t.Errorf("code %d, JSON %v, stderr %q", code, m, errOut)
	}
	if _, errOut, _ = e.run(f, nil, "send", "--queue", "--no-poll", "--priority", "urgent", "+687000003", "x"); !strings.Contains(errOut, "rappel : ce SMS urgent") {
		t.Errorf("rappel urgent absent : %q", errOut)
	}
	for _, args := range [][]string{
		{"send", "--queue", "--no-poll", "12+34", "x"},
		{"send", "--queue", "--no-poll", "+687000001", strings.Repeat("a", 460)},
		{"send", "--queue", "--no-poll", "--dry-run", "+687000001", "x"},
		{"send", "--dry-run", "--ttl", "1h", "+687000001", "x"},
		{"send", "--dry-run", "--priority", "high", "+687000001", "x"},
		{"send", "--dry-run", "--no-poll", "+687000001", "x"},
		{"send", "--queue", "--no-poll", "--priority", "max", "+687000001", "x"},
		{"send", "--queue", "--no-poll", "--ttl", "-1h", "+687000001", "x"},
	} {
		if _, _, code := e.run(f, nil, args...); code != 2 {
			t.Errorf("%q : code %d", args, code)
		}
	}
	if list, _ := e.open().listPending(); len(list) != 3 {
		t.Errorf("%d SMS en file", len(list))
	}
	t.Setenv("BSMS_RETENTION", "jamais")
	if _, err := defaultStore(true); exitCode(err) != 2 {
		t.Errorf("BSMS_RETENTION invalide : %v", err)
	}
}

func TestQueuePoll(t *testing.T) {
	e := newTestEnv(t)
	down := &fakePhone{devices: onePhone, openErr: errors.New("hôte injoignable")}
	up := &fakePhone{devices: onePhone}
	if out, _, code := e.run(up, nil, "queue", "poll"); code != 0 || out != "file default : 0 envoyé, 0 rejeté, 0 inconnu, 0 expiré, 0 en attente\n" {
		t.Errorf("file vide : code %d, %q", code, out)
	}
	e.run(up, nil, "send", "--queue", "--no-poll", "+687000001", "a")
	e.run(up, nil, "send", "--queue", "--no-poll", "+687000002", "b")
	out, errOut, code := e.run(down, nil, "queue", "poll", "--json")
	m := decode(t, out)
	if code != 4 || errOut != "" || m["pending"] != 2.0 || m["code"] != 4.0 || m["device"] != nil {
		t.Errorf("injoignable : code %d, %v", code, m)
	}
	out, _, code = e.run(up, nil, "queue", "poll")
	if code != 0 || out != "file default : 2 envoyés, 0 rejeté, 0 inconnu, 0 expiré, 0 en attente\n" || len(up.sent) != 2 {
		t.Errorf("joignable : code %d, %q", code, out)
	}
	for err, want := range map[error]int{errRefused: 1, errUnknown: 3} {
		e.run(up, nil, "send", "--queue", "--no-poll", "+687000003", "c")
		out, _, code := e.run(&fakePhone{devices: onePhone, sendErr: err}, nil, "queue", "poll", "--json")
		if m := decode(t, out); code != want || m["code"] != float64(want) || m["device"] != onePhone[0].Address {
			t.Errorf("%v : code %d, %v", err, code, m)
		}
	}
	// --verbose shows the id, never the number nor the text.
	e.run(up, nil, "send", "--queue", "--no-poll", "+687000004", "confidentiel")
	_, errOut, _ = e.run(up, nil, "queue", "poll", "--verbose")
	if !strings.Contains(errOut, "#5 : envoyé") || strings.Contains(errOut, "687000004") || strings.Contains(errOut, "confidentiel") {
		t.Errorf("--verbose %q", errOut)
	}
}

// One Bluetooth transfer at a time, whatever the database (FR-010).
func TestTransferLockCLI(t *testing.T) {
	e := newTestEnv(t)
	release, err := acquireTransferLock(context.Background(), e.lockDir)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakePhone{devices: onePhone}
	// The SMS stays queued (code 4), sent by a later pass.
	if _, errOut, code := e.run(f, nil, "send", "--timeout", "300ms", "+687000001", "x"); code != 4 || f.opened != 0 ||
		!strings.Contains(errOut, "un autre transfert Bluetooth est en cours") || !strings.Contains(errOut, "le SMS reste en file") {
		t.Errorf("send : code %d, stderr %q", code, errOut)
	}
	release()

	other := newTestEnv(t)
	other.lockDir = e.lockDir
	for _, env := range []*testEnv{e, other} {
		for range 20 {
			env.run(f, nil, "send", "--queue", "--no-poll", "+687000001", "x")
		}
	}
	var wg sync.WaitGroup
	for _, env := range []*testEnv{e, other, e, other} {
		wg.Go(func() { env.run(f, nil, "queue", "poll") })
	}
	wg.Go(func() { e.run(f, nil, "send", "+687000002", "y") })
	wg.Wait()
	if f.maxActive != 1 || len(f.sent) != 42 {
		t.Errorf("%d sessions simultanées, %d envois", f.maxActive, len(f.sent))
	}
}

func TestQueueManage(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	if out, _, code := e.run(f, nil, "queue", "list"); code != 0 || out != "file default : vide\n" {
		t.Errorf("list vide : %d %q", code, out)
	}
	e.run(f, nil, "send", "--queue", "--no-poll", "+687000001", "premier SMS assez long pour être tronqué")
	e.run(f, nil, "send", "--queue", "--no-poll", "+687000002", "second")
	e.run(f, nil, "send", "--queue", "--no-poll", "+687000003", "troisième")

	if out, _, code := e.run(f, nil, "queue", "priority", "#3", "urgent"); code != 0 || out != "#3 : priorité low → urgent\n" {
		t.Errorf("priority : %d %q", code, out)
	}
	out, _, _ := e.run(f, nil, "queue", "list")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "SMS  PRIORITÉ  DESTINATAIRE  TEXTE") ||
		!regexp.MustCompile(`^#3 +urgent +\+687000003`).MatchString(lines[1]) ||
		!regexp.MustCompile(`« premier SMS assez lo… » +\d\d:\d\d +\d{4}-`).MatchString(lines[2]) {
		t.Errorf("list %q", out)
	}
	if out, _, code := e.run(f, nil, "queue", "cancel", "2"); code != 0 || out != "#2 annulé\n" {
		t.Errorf("cancel : %d %q", code, out)
	}
	for args, want := range map[string]int{
		"queue cancel 2":          1,
		"queue cancel 99":         1,
		"queue cancel x":          2,
		"queue priority 2 high":   1,
		"queue priority 1 max":    2,
		"queue replay 1":          1,
		"queue history --state x": 2,
		"queue dlq --state sent":  2,
		"queue history --limit 0": 2,
		"queue":                   0,
		"queue bogus":             2,
	} {
		if _, _, code := e.run(f, nil, strings.Fields(args)...); code != want {
			t.Errorf("%s : code %d, attendu %d", args, code, want)
		}
	}

	f.sendErr = errUnknown
	e.run(f, nil, "queue", "poll") // stops at #3: session presumed lost
	e.run(f, nil, "queue", "poll")
	out, _, _ = e.run(f, nil, "queue", "dlq")
	if !regexp.MustCompile(`(?m)^#3 +résultat inconnu +`).MatchString(out) ||
		!regexp.MustCompile(` 1 +interrompu pendant le transfert\n`).MatchString(out) ||
		!strings.HasSuffix(out, "DLQ file default : 2 SMS (résultat inconnu 2, expiré 0, rejeté 0)\n") {
		t.Errorf("dlq %q", out)
	}
	out, errOut, code := e.run(f, nil, "queue", "replay", "3", "--ttl", "1h")
	if code != 0 || !strings.HasPrefix(out, "#3 rejoué en #4 (priorité urgent, échéance ") || !strings.Contains(errOut, "rappel") {
		t.Errorf("replay : %d %q %q", code, out, errOut)
	}
	out, _, _ = e.run(f, nil, "queue", "dlq", "--json", "--state", "unknown", "--limit", "1")
	m := decode(t, out)
	list, _ := m["sms"].([]any)
	totals, _ := m["totals"].(map[string]any)
	if len(list) != 1 || totals["unknown"] != 2.0 || totals["rejected"] != 0.0 || list[0].(map[string]any)["replayed_as"] != 4.0 {
		t.Errorf("dlq JSON %v", m)
	}
	out, _, _ = e.run(f, nil, "queue", "replay", "3", "--priority", "low", "--json")
	if m := decode(t, out); m["replayed"] != 3.0 || m["sms"].(map[string]any)["replay_of"] != 3.0 {
		t.Errorf("replay JSON %v", m)
	}
	out, _, _ = e.run(f, nil, "queue", "history", "--state", "cancelled")
	if !regexp.MustCompile(`\n#2 +annulé `).MatchString(out) {
		t.Errorf("history %q", out)
	}
	for _, cmd := range []string{"list", "history", "dlq"} {
		out, _, code := e.run(f, nil, "queue", cmd, "--json")
		if m := decode(t, out); code != 0 || m["queue"] != "default" || m["sms"] == nil {
			t.Errorf("%s --json : %v", cmd, m)
		}
	}
	out, _, code = e.run(f, nil, "queue", "cancel", "1", "--json")
	if m := decode(t, out); code != 1 || !strings.Contains(m["error"].(string), "#1 n'est pas en attente (état : résultat inconnu)") {
		t.Errorf("cancel JSON %v", m)
	}
}

func TestHelpExamples(t *testing.T) {
	for _, args := range [][]string{
		{"send"}, {"check"}, {"devices"}, {"queue"}, {"queue", "list"}, {"queue", "history"},
		{"queue", "dlq"}, {"queue", "poll"}, {"queue", "cancel"}, {"queue", "priority"}, {"queue", "replay"},
		{"contact"}, {"contact", "add"}, {"contact", "list"}, {"contact", "show"}, {"contact", "edit"},
		{"contact", "rm"}, {"contact", "import"}, {"group"}, {"group", "create"}, {"group", "list"},
		{"group", "show"}, {"group", "add"}, {"group", "remove"}, {"group", "rename"}, {"group", "rm"},
		{"config"}, {"config", "get"}, {"config", "set"}, {"config", "unset"}, {"serve"}, {"console"}, {"tui"}, {"about"}, {"backup"}, {"restore"}, {"version"}, {},
	} {
		out, _, code := runCLI(t, &fakePhone{}, nil, append(args, "--help")...)
		if code != 0 || !strings.Contains(strings.ToLower(out), "example") || !strings.Contains(out, "bsms ") {
			t.Errorf("%q : code %d, %q", args, code, out)
		}
	}
	out, _, _ := runCLI(t, &fakePhone{}, nil, "--help")
	if !strings.Contains(out, "4 SMS encore en attente") || !strings.Contains(out, "BSMS_DB") {
		t.Errorf("aide racine %q", out)
	}
}

func TestCompletionHelp(t *testing.T) {
	for args, want := range map[string]string{
		"completion":         "source <(bsms completion zsh)",
		"completion zsh":     "~/.zshrc",
		"completion bash":    "~/.local/share/bash-completion/completions/bsms",
		"completion fish":    "~/.config/fish/completions/bsms.fish",
		"completion nushell": "vendor/autoload",
	} {
		out, _, code := runCLI(t, &fakePhone{}, nil, append(strings.Fields(args), "--help")...)
		if code != 0 || !strings.Contains(out, want) || strings.Contains(out, "Generate the") {
			t.Errorf("%s --help : code %d, %q absent ou aide non traduite :\n%s", args, code, want, out)
		}
	}
	if _, _, code := runCLI(t, &fakePhone{}, nil, "completion", "powershell"); code == 0 {
		t.Error("completion powershell : accepté, bsms ne vise que Linux")
	}
	out, _, code := runCLI(t, &fakePhone{}, nil, "completion", "nushell")
	if code != 0 || !strings.Contains(out, `"bsms"`) || !strings.Contains(out, "__complete") {
		t.Errorf("completion nushell : code %d\n%s", code, out)
	}
}

// addressBook adds michele (Michèle), paul, zoe, lea and the group famille
// (all of them).
func addressBook(e *testEnv) {
	f := &fakePhone{}
	for _, c := range [][]string{{"michele", "+687000001", "--name", "Michèle"}, {"paul", "+687000002"},
		{"zoe", "+687000003"}, {"lea", "+687000004"}} {
		e.mustRun(f, nil, append([]string{"contact", "add"}, c...)...)
	}
	e.mustRun(f, nil, "group", "create", "famille", "zoe", "paul", "michele", "lea")
	e.mustRun(f, nil, "group", "create", "vide")
}

func TestSendAlias(t *testing.T) {
	e := newTestEnv(t)
	addressBook(e)
	f := &fakePhone{devices: onePhone}
	out, errOut, code := e.run(f, nil, "send", "--verbose", "Michele", "Bonjour")
	if code != 0 || !strings.Contains(out, "pour Michèle (+687000001)") || strings.Join(f.sent, ";") != "+687000001|Bonjour" {
		t.Errorf("send : %d %q %v", code, out, f.sent)
	}
	if strings.Contains(errOut, "687000") || strings.Contains(errOut, "michele") || !strings.Contains(errOut, "envoi (gsm7, 1 SMS)") {
		t.Errorf("--verbose : %q", errOut)
	}
	out, _, _ = e.run(&fakePhone{devices: onePhone}, nil, "send", "michele", "Bonjour", "--json")
	if sms, _ := decode(t, out)["sms"].(map[string]any); sms["alias"] != "michele" || sms["number"] != "+687000001" || sms["state"] != "pending" {
		t.Errorf("JSON : %s", out)
	}
	f = &fakePhone{devices: onePhone}
	_, errOut, code = e.run(f, nil, "send", "michel", "Bonjour")
	if code != 2 || !strings.Contains(errOut, "contact ou groupe introuvable : michel") ||
		!strings.Contains(errOut, "michele") || !strings.Contains(errOut, "bsms contact add michel <numéro>") || f.opened != 0 {
		t.Errorf("inconnu : %d %q", code, errOut)
	}
	_, errOut, _ = e.run(f, nil, "send", "--dry-run", "paul", "Bonjour")
	if !strings.Contains(errOut, "destinataire : paul (+687000002)") {
		t.Errorf("dry-run : %q", errOut)
	}

	// A literal number goes through the queue too: the database keeps it (022).
	e2 := newTestEnv(t)
	f = &fakePhone{devices: onePhone}
	if _, errOut, code := e2.run(f, nil, "send", "+687000001", "Bonjour"); code != 0 {
		t.Errorf("numéro littéral : %d %q", code, errOut)
	}
	if m, err := e2.open().get(1); err != nil || m.State != stateSent || m.Priority != low {
		t.Errorf("numéro littéral en base : %+v, %v", m, err)
	}
	// An unreadable database blocks every send: opt-outs cannot be checked.
	e2.db = t.TempDir()
	for _, dest := range []string{"+687000001", "michele"} {
		if _, errOut, code := e2.run(f, nil, "send", dest, "Bonjour"); code != 1 || errOut == "" {
			t.Errorf("base illisible %s : %d %q", dest, code, errOut)
		}
	}
}

func TestSendGroup(t *testing.T) {
	e := newTestEnv(t)
	addressBook(e)
	f := &fakePhone{devices: onePhone}
	for _, args := range [][]string{
		{"send", "famille", "Repas"}, // not a terminal
		{"send", "--queue", "--no-poll", "famille", "Repas"},
		{"send", "vide", "Repas", "--force"},
	} {
		if _, errOut, code := e.run(f, nil, args...); code != 2 {
			t.Errorf("%q : %d %q", args, code, errOut)
		}
	}
	if _, errOut, _ := e.run(f, strings.NewReader("Repas"), "send", "famille"); !strings.Contains(errOut, "ajoute --force") {
		t.Errorf("stdin sans --force : %q", errOut)
	}
	out, _, _ := e.run(f, nil, "send", "vide", "x", "--force", "--json")
	if m := decode(t, out); m["error"] != "le groupe vide est vide" {
		t.Errorf("vide JSON : %v", m)
	}
	out, _, code := e.run(f, nil, "send", "--dry-run", "famille", "Repas")
	if code != 0 || !strings.Contains(out, "4 destinataires") || len(f.sent) != 0 {
		t.Errorf("dry-run : %d %q", code, out)
	}

	setInteractive(t, true)
	for _, answer := range []string{"n\n", "\n", ""} {
		_, errOut, code := e.run(f, strings.NewReader(answer), "send", "famille", "Repas")
		if code != 1 || !strings.Contains(errOut, "envoi annulé") || !strings.Contains(errOut, "Envoyer à ces 4 destinataires ? [o/N]") ||
			!strings.Contains(errOut, "michele  Michèle  +687000001") || f.opened != 0 {
			t.Errorf("refus %q : %d %q", answer, code, errOut)
		}
	}
	out, _, code = e.run(f, strings.NewReader("o\n"), "send", "famille", "Repas")
	if code != 0 || f.opened != 1 || len(f.sent) != 4 || !strings.Contains(out, "4 SMS mis en file pour le groupe famille") ||
		!strings.Contains(out, "✓ #1 accepté par le téléphone pour lea (+687000004) (livraison non garantie)") ||
		!strings.Contains(out, "file default : 4 envoyés, 0 rejeté, 0 inconnu, 0 expiré, 0 en attente") {
		t.Errorf("confirmé : %d %q %v", code, out, f.sent)
	}

	out = e.mustRun(f, nil, "send", "--queue", "--no-poll", "--force", "famille", "Repas", "--json")
	list := decode(t, out)["sms"].([]any)
	if len(list) != 4 || list[0].(map[string]any)["group"] != "famille" || list[0].(map[string]any)["alias"] != "lea" {
		t.Errorf("--queue : %v", list)
	}
	if out := e.mustRun(f, nil, "queue", "list"); !strings.Contains(out, "famille/michele (+687000001)") {
		t.Errorf("queue list : %q", out)
	}

	// Rejected for the 2nd: go on; unknown for the 3rd: the pass stops and
	// the 4th stays queued. A fresh base: no SMS left over from above.
	fresh := func() *testEnv {
		e := newTestEnv(t)
		addressBook(e)
		return e
	}
	e = fresh()
	f = &fakePhone{devices: onePhone, onSend: func(_ context.Context, number, _ string) error {
		switch number {
		case "+687000001":
			return errRefused
		case "+687000002":
			return errUnknown
		}
		return nil
	}}
	out, _, code = e.run(f, nil, "send", "--force", "--verbose", "famille", "Repas")
	if code != 3 || f.opened != 1 || len(f.sent) != 3 || !strings.Contains(out, "✓ #1 accepté par le téléphone pour lea (+687000004)") ||
		!strings.Contains(out, "✗ #2 rejeté par le téléphone pour Michèle (+687000001)") ||
		!strings.Contains(out, "? #3 résultat inconnu pour paul (+687000002)") || !strings.Contains(out, "… #4 en attente pour zoe (+687000003)") {
		t.Errorf("immédiat : %d %q %v", code, out, f.sent)
	}
	e = fresh()
	f.sent, f.opened = nil, 0
	out, errOut, code := e.run(f, nil, "send", "--force", "--json", "--verbose", "famille", "Repas")
	m := decode(t, out)
	poll, _ := m["poll"].(map[string]any)
	if code != 3 || m["code"] != 3.0 || m["group"] != "famille" || poll["sent"] != 1.0 || poll["rejected"] != 1.0 ||
		poll["unknown"] != 1.0 || poll["pending"] != 1.0 || len(m["sms"].([]any)) != 4 {
		t.Errorf("JSON : %d %v", code, m)
	}
	if !strings.Contains(errOut, "#2 : rejeté") || strings.Contains(errOut, "687000") || strings.Contains(errOut, "michele") {
		t.Errorf("--verbose : %q", errOut)
	}
	e = fresh()
	f = &fakePhone{devices: onePhone, sendErr: errRefused}
	if _, _, code := e.run(f, nil, "send", "--force", "famille", "Repas"); code != 1 || len(f.sent) != 4 {
		t.Errorf("tous rejetés : %d %v", code, f.sent)
	}

	// --timeout bounds each SMS, not the whole group.
	f = &fakePhone{devices: onePhone, onSend: func(ctx context.Context, _, _ string) error {
		select {
		case <-time.After(150 * time.Millisecond):
			return nil
		case <-ctx.Done():
			return errUnknown
		}
	}}
	e = fresh()
	if out, _, code := e.run(f, nil, "send", "--force", "--timeout", "400ms", "famille", "Repas"); code != 0 || len(f.sent) != 4 {
		t.Errorf("délai par SMS : %d %q", code, out)
	}

	// Queued without confirmation: the recipients are still listed.
	out = e.mustRun(f, nil, "send", "--queue", "--no-poll", "--force", "famille", "Repas")
	if !regexp.MustCompile(`(?m)^#\d+ +michele +Michèle +\+687000001$`).MatchString(out) {
		t.Errorf("--queue --force : %q", out)
	}
}

// US2: a contact who refuses SMS is never sent to by alias nor by number,
// is excluded from a group, unless --ignore-opt-out.
func TestSendOptOut(t *testing.T) {
	e := newTestEnv(t)
	addressBook(e)
	f := &fakePhone{devices: onePhone}
	e.mustRun(f, nil, "contact", "edit", "michele", "--sms-opt-out")
	for _, dest := range []string{"michele", "+687000001"} {
		_, errOut, code := e.run(f, nil, "send", dest, "Bonjour")
		if code != 1 || !strings.Contains(errOut, "Michèle (+687000001) refuse les SMS depuis le "+e.clock.now().Local().Format(time.DateOnly)) ||
			!strings.Contains(errOut, "--ignore-opt-out") {
			t.Errorf("%s : %d %q", dest, code, errOut)
		}
	}
	if n, _ := countSMS(e.open()); n != 0 || len(f.sent) != 0 {
		t.Fatalf("%d SMS en file, envoyés %v", n, f.sent)
	}
	out, _, _ := e.run(f, nil, "send", "--dry-run", "famille", "Bonjour")
	if !strings.Contains(out, "3 destinataires") || !strings.Contains(out, "exclus (refus des SMS) : Michèle (+687000001)") ||
		strings.Contains(out, "michele  Michèle") {
		t.Errorf("dry-run : %q", out)
	}
	m := decode(t, e.mustRun(f, nil, "send", "--dry-run", "--json", "famille", "Bonjour"))
	if ex := m["excluded"].([]any); len(ex) != 1 || ex[0].(map[string]any)["alias"] != "michele" {
		t.Errorf("JSON : %v", m)
	}
	out, errOut, code := e.run(f, nil, "send", "--force", "famille", "Bonjour")
	if code != 0 || slices.Contains(f.sent, "+687000001|Bonjour") || len(f.sent) != 3 ||
		!strings.Contains(out, "exclus (refus des SMS) : Michèle (+687000001)") {
		t.Errorf("groupe : %d %q %q %v", code, out, errOut, f.sent)
	}
	m = decode(t, e.mustRun(f, nil, "send", "--force", "--queue", "--no-poll", "--json", "famille", "Bonjour"))
	if ex, _ := m["excluded"].([]any); len(ex) != 1 || len(m["sms"].([]any)) != 3 {
		t.Errorf("groupe en file JSON : %v", m)
	}
	e.mustRun(f, nil, "group", "create", "seule", "michele")
	if _, errOut, code := e.run(f, nil, "send", "--force", "seule", "Bonjour"); code != 1 || !strings.Contains(errOut, "refus") {
		t.Errorf("tout exclu : %d %q", code, errOut)
	}
	m = decode(t, e.mustRun(f, nil, "send", "--queue", "--no-poll", "--json", "--ignore-opt-out", "michele", "Bonjour"))
	if sms := m["sms"].(map[string]any); sms["ignore_opt_out"] != true {
		t.Errorf("--ignore-opt-out : %v", m)
	}
}

// setStdinTerminal makes bsms see stdin as a terminal (or not).
func setStdinTerminal(t *testing.T, on bool) {
	t.Helper()
	old := stdinTerminal
	stdinTerminal = func(io.Reader) bool { return on }
	t.Cleanup(func() { stdinTerminal = old })
}

// bsms send "texte" sends to phone.number when the only argument, typed at
// a terminal, is neither a number nor a known alias (021).
func TestSendSelf(t *testing.T) {
	setStdinTerminal(t, true)
	const line = "→ à toi-même (+687 00.00.09)"
	e := newTestEnv(t)
	addressBook(e)
	e.mustRun(&fakePhone{}, nil, "config", "set", phoneNumberS, "+687000009")

	f := &fakePhone{devices: onePhone}
	out, errOut, code := e.run(f, nil, "send", "Réunion à 14 h")
	if code != 0 || !strings.Contains(errOut, line) || strings.Join(f.sent, ";") != "+687000009|Réunion à 14 h" ||
		!strings.Contains(out, "accepté par le téléphone") {
		t.Errorf("direct : code %d, envoyé %q :\n%s%s", code, f.sent, out, errOut)
	}
	f = &fakePhone{devices: onePhone}
	if _, _, code := e.run(f, nil, "send", "--", "-1 °C"); code != 0 || strings.Join(f.sent, ";") != "+687000009|-1 °C" {
		t.Errorf("-- : code %d, envoyé %q", code, f.sent)
	}
	f = &fakePhone{}
	out, errOut, code = e.run(f, nil, "send", "--dry-run", "Test")
	if code != 0 || out != bmessage("+687000009", "Test") || !strings.Contains(errOut, line) || f.opened != 0 {
		t.Errorf("--dry-run : code %d :\n%s%s", code, out, errOut)
	}
	_, errOut, code = e.run(&fakePhone{}, nil, "send", "--queue", "--no-poll", "Plus tard")
	if code != 0 || !strings.Contains(errOut, line) || !strings.Contains(e.mustRun(&fakePhone{}, nil, "queue", "list", "--json"), "+687000009") {
		t.Errorf("--queue : code %d :\n%s", code, errOut)
	}
	f = &fakePhone{devices: onePhone}
	out, errOut, code = e.run(f, nil, "send", "--json", "Test")
	if sms, _ := decode(t, out)["sms"].(map[string]any); code != 0 || sms["number"] != "+687000009" || strings.Contains(errOut, "→") {
		t.Errorf("--json : code %d, %s, %q", code, out, errOut)
	}
	_, errOut, _ = e.run(&fakePhone{devices: onePhone}, nil, "send", "--mask", "Test")
	if !strings.Contains(errOut, "→ à toi-même (") || strings.Contains(errOut, "00.00.09") {
		t.Errorf("--mask : %q", errOut)
	}

	// Unchanged: a known alias, a number, a pipe, two arguments.
	for _, args := range [][]string{{"send", "michele"}, {"send", "famille"}, {"send", "+687000001"}} {
		f = &fakePhone{devices: onePhone}
		if _, errOut, code := e.run(f, nil, args...); code != 2 || !strings.Contains(errOut, "texte manquant") ||
			strings.Contains(errOut, "phone.number") || len(f.sent) != 0 {
			t.Errorf("%v : code %d, %q", args, code, errOut)
		}
	}
	setStdinTerminal(t, false)
	f = &fakePhone{devices: onePhone}
	if _, _, code := e.run(f, strings.NewReader("up"), "send", "michele"); code != 0 || strings.Join(f.sent, ";") != "+687000001|up" {
		t.Errorf("pipe : code %d, envoyé %q", code, f.sent)
	}
	setStdinTerminal(t, true)
	f = &fakePhone{devices: onePhone}
	if _, _, code := e.run(f, nil, "send", "michele", "Bonjour"); code != 0 || strings.Join(f.sent, ";") != "+687000001|Bonjour" {
		t.Errorf("deux arguments : code %d, envoyé %q", code, f.sent)
	}

	// Without phone.number: the usual error, with the hint.
	e.mustRun(&fakePhone{}, nil, "config", "unset", phoneNumberS)
	f = &fakePhone{devices: onePhone}
	if _, errOut, code := e.run(f, nil, "send", "Réunion"); code != 2 || !strings.Contains(errOut, "texte manquant") ||
		!strings.Contains(errOut, "bsms config set phone.number <numéro>") || len(f.sent) != 0 {
		t.Errorf("sans phone.number : code %d, %q", code, errOut)
	}
	// Without a database: the hint, no database created.
	e2 := newTestEnv(t)
	if _, errOut, code := e2.run(&fakePhone{devices: onePhone}, nil, "send", "Réunion"); code != 2 ||
		!strings.Contains(errOut, "bsms config set phone.number <numéro>") || !storeMissing(e2.db) {
		t.Errorf("sans base : code %d, %q", code, errOut)
	}
}

// Every bsms send goes through the queue, then a pass sends it at once:
// the SMS, its events and its result stay in the database (022).
func TestSendQueuesByDefault(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	out, errOut, code := e.run(f, nil, "send", "+687000001", "Bonjour")
	want := "✓ #1 accepté par le téléphone pour +687000001 (livraison non garantie)"
	if code != 0 || !strings.HasPrefix(out, "en file #1 (file default, priorité low) pour +687000001") ||
		!strings.Contains(out, want) || strings.Join(f.sent, ";") != "+687000001|Bonjour" {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out, errOut)
	}
	if m, _ := e.open().get(1); m.State != stateSent || m.Priority != low {
		t.Errorf("en base : %+v", m)
	}
	var doc struct{ Events []event }
	if err := json.Unmarshal([]byte(e.mustRun(f, nil, "events", "--sms", "1", "--json")), &doc); err != nil ||
		journalNames(doc.Events) != "sent/cli enqueued/cli" {
		t.Errorf("événements : %v %v", journalNames(doc.Events), err)
	}

	// US2: --queue gives the same output, SMS number aside.
	out2, _, code := e.run(f, nil, "send", "--queue", "+687000001", "Bonjour")
	if code != 0 || strings.ReplaceAll(out2, "#2", "#1") != out {
		t.Errorf("--queue : %d %q", code, out2)
	}

	// Unreachable phone: kept in the queue, exit code 4.
	down := &fakePhone{devices: onePhone, openErr: errors.New("hôte injoignable")}
	out, errOut, code = e.run(down, nil, "send", "+687000002", "x")
	if code != 4 || !strings.Contains(out, "… #3 en attente pour +687000002") || !strings.Contains(errOut, stillQueuedHint) {
		t.Errorf("injoignable : %d %q %q", code, out, errOut)
	}
	if m, _ := e.open().get(3); m.State != statePending {
		t.Errorf("injoignable : %+v", m)
	}
	e.mustRun(f, nil, "queue", "poll")

	// Queue options without --queue; refused with --dry-run, which queues nothing.
	if _, errOut, code := e.run(f, nil, "send", "--priority", "urgent", "--ttl", "2h", "--no-poll", "+687000003", "x"); code != 0 {
		t.Errorf("options : %d %q", code, errOut)
	}
	if m, _ := e.open().get(4); m.Priority != urgent || m.State != statePending {
		t.Errorf("options : %+v", m)
	}
	for _, args := range [][]string{
		{"send", "--dry-run", "--queue", "+687000001", "x"},
		{"send", "--dry-run", "--priority", "urgent", "+687000001", "x"},
	} {
		if _, _, code := e.run(f, nil, args...); code != 2 {
			t.Errorf("%q : code %d", args, code)
		}
	}
	e.mustRun(f, nil, "send", "--dry-run", "+687000001", "x")
	if n, _ := countSMS(e.open()); n != 4 {
		t.Errorf("--dry-run a mis en file : %d SMS", n)
	}
}

// uptime | bsms send: without a recipient, the piped text goes to
// phone.number (022 US3).
func TestSendNoArgs(t *testing.T) {
	setStdinTerminal(t, false)
	const line = "→ à toi-même (+687 00.00.09)"

	// Without phone.number: a hint, nothing queued, no database created.
	e := newTestEnv(t)
	_, errOut, code := e.run(&fakePhone{devices: onePhone}, strings.NewReader("up"), "send")
	if code != 2 || !strings.Contains(errOut, "bsms config set phone.number") || !storeMissing(e.db) {
		t.Errorf("sans phone.number : %d %q", code, errOut)
	}

	e.mustRun(&fakePhone{}, nil, "config", "set", phoneNumberS, "+687000009")
	f := &fakePhone{devices: onePhone}
	out, errOut, code := e.run(f, strings.NewReader("up 3 days"), "send")
	if code != 0 || !strings.Contains(errOut, line) || strings.Join(f.sent, ";") != "+687000009|up 3 days" ||
		!strings.Contains(out, "en file #1") {
		t.Errorf("pipe : %d %q %q %v", code, out, errOut, f.sent)
	}
	out, errOut, _ = e.run(&fakePhone{devices: onePhone}, strings.NewReader("x"), "send", "--json")
	if sms, _ := decode(t, out)["sms"].(map[string]any); sms["number"] != "+687000009" || strings.Contains(errOut, "→") {
		t.Errorf("--json : %q %q", out, errOut)
	}
	_, errOut, _ = e.run(&fakePhone{devices: onePhone}, strings.NewReader("x"), "send", "--mask")
	if !strings.Contains(errOut, "→ à toi-même (") || strings.Contains(errOut, "00.00.09") {
		t.Errorf("--mask : %q", errOut)
	}
	if out, _, code := e.run(&fakePhone{}, strings.NewReader("Test"), "send", "--dry-run"); code != 0 || out != bmessage("+687000009", "Test") {
		t.Errorf("--dry-run : %d %q", code, out)
	}
	if _, errOut, code := e.run(&fakePhone{devices: onePhone}, strings.NewReader(""), "send"); code != 2 || !strings.Contains(errOut, "texte vide") {
		t.Errorf("entrée vide : %d %q", code, errOut)
	}

	setStdinTerminal(t, true)
	_, errOut, code = e.run(&fakePhone{devices: onePhone}, nil, "send")
	if code != 2 || !strings.Contains(errOut, "destinataire manquant") || strings.Contains(errOut, "arg(s)") {
		t.Errorf("terminal : %d %q", code, errOut)
	}
}
