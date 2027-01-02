package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeBT is the Bluetooth of bsms setup in the tests: a scriptable state,
// the nearby devices found by a search, and the actions done.
type fakeBT struct {
	mu          sync.Mutex
	st          setupState
	nearby      []nearbyDevice
	powerErr    error
	connectErr  error
	actions     []string
	discovering bool
}

const (
	testPhone  = "AA:BB:CC:DD:EE:FF"
	testPhone2 = "AA:BB:CC:DD:EE:01"
	testNear   = "11:22:33:44:55:66"
	testNear2  = "11:22:33:44:55:77"
	testOther  = "11:22:33:44:55:88"
)

// readyBT is a complete installation: one trusted, connected phone with
// message access.
func readyBT() *fakeBT {
	return &fakeBT{st: setupState{Bluetooth: true, Adapter: "hci0", Powered: true, Paired: []pairedDevice{
		{Address: testPhone, Name: "Téléphone de test", Phone: true, MAP: true, Trusted: true, Connected: true},
	}}}
}

func (b *fakeBT) do(action string) {
	b.mu.Lock()
	b.actions = append(b.actions, action)
	b.mu.Unlock()
}

func (b *fakeBT) done() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.actions)
}

func (b *fakeBT) device(addr string) *pairedDevice {
	for i := range b.st.Paired {
		if b.st.Paired[i].Address == addr {
			return &b.st.Paired[i]
		}
	}
	return nil
}

func (f *fakePhone) setupState(context.Context) (setupState, error) {
	if f.setup == nil {
		return setupState{}, nil
	}
	f.setup.mu.Lock()
	defer f.setup.mu.Unlock()
	st := f.setup.st
	st.Paired = slices.Clone(st.Paired)
	return st, nil
}

func (f *fakePhone) powerOn(context.Context) error {
	b := f.setup
	b.do("power")
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.powerErr != nil {
		return b.powerErr
	}
	b.st.Powered = true
	return nil
}

func (f *fakePhone) discover(ctx context.Context, found chan<- nearbyDevice) error {
	b := f.setup
	b.do("discover")
	b.mu.Lock()
	b.discovering = true
	nearby := b.nearby
	b.mu.Unlock()
	for _, d := range nearby {
		select {
		case found <- d:
		case <-ctx.Done():
		}
	}
	<-ctx.Done()
	b.mu.Lock()
	b.discovering = false
	b.mu.Unlock()
	return nil
}

// pair asks to confirm the code 123456, like BlueZ would; a refusal
// leaves nothing paired.
func (f *fakePhone) pair(ctx context.Context, addr string, p pairPrompts) error {
	b := f.setup
	b.do("pair " + addr)
	if !p.confirm(ctx, 123456) {
		return errors.New("org.bluez.Error.AuthenticationRejected")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, d := range b.nearby {
		if d.Address == addr {
			b.st.Paired = append(b.st.Paired, pairedDevice{Address: addr, Name: d.Name, Phone: true, MAP: true})
		}
	}
	return nil
}

func (f *fakePhone) trust(_ context.Context, addr string) error {
	b := f.setup
	b.do("trust " + addr)
	b.mu.Lock()
	b.device(addr).Trusted = true
	b.mu.Unlock()
	return nil
}

func (f *fakePhone) connect(_ context.Context, addr string) error {
	b := f.setup
	b.do("connect " + addr)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.connectErr != nil {
		return b.connectErr
	}
	b.device(addr).Connected = true
	return nil
}

func (f *fakePhone) remove(_ context.Context, addr string) error {
	b := f.setup
	b.do("remove " + addr)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.st.Paired = slices.DeleteFunc(b.st.Paired, func(d pairedDevice) bool { return d.Address == addr })
	return nil
}

func setupPhone(bt *fakeBT) *fakePhone {
	return &fakePhone{setup: bt, folders: []string{"inbox", "outbox", "sent"}}
}

// osRelease makes the next reads of os-release return content.
func writeOSRelease(t *testing.T, content string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "os-release")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	probes.osRelease = []string{p}
}

// rfkill makes a Bluetooth radio with the given soft and hard blocks.
func rfkill(t *testing.T, soft, hard string) {
	t.Helper()
	dir := t.TempDir()
	for name, v := range map[string]string{"type": "bluetooth", "soft": soft, "hard": hard} {
		p := filepath.Join(dir, "rfkill0", name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(v+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	probes.rfkill = dir
}

func TestDeviceKind(t *testing.T) {
	for _, c := range []struct {
		class uint32
		icon  string
		want  string
	}{
		{0x5a020c, "phone", kindPhone}, // smartphone
		{0x000200, "", kindPhone},      // major class phone, no icon
		{0, "phone", kindPhone},
		{0, "", kindUnknown},
		{0x240404, "audio-headset", ""}, // headset
		{0x000704, "", ""},              // wearable
		{0x5a010c, "computer", ""},
	} {
		if got := deviceKind(c.class, c.icon); got != c.want {
			t.Errorf("deviceKind(%#x, %q) = %q, attendu %q", c.class, c.icon, got, c.want)
		}
	}
}

// Off a terminal, each missing condition gives its hint, the next ones
// are unchecked, nothing is changed and the exit code is 1 (US4, SC-002).
func TestSetupConditionsOffTerminal(t *testing.T) {
	noObex := func(context.Context) busProbe { return busProbe{System: true, Session: true} }
	for _, c := range []struct {
		name  string
		bt    func(*fakeBT)
		env   func(t *testing.T)
		open  error
		want  string
		after string // first unchecked condition
	}{
		{name: "bluetooth", bt: func(b *fakeBT) { b.st = setupState{} },
			want: "✗ Service Bluetooth : démarre le service : sudo systemctl enable --now bluetooth", after: "· Service de transfert"},
		{name: "obex debian", env: func(t *testing.T) { probes.buses = noObex; writeOSRelease(t, "ID=ubuntu\nID_LIKE=debian\n") },
			want: "✗ Service de transfert (obexd) : sudo apt install bluez-obexd, puis systemctl --user start obex", after: "· Adaptateur"},
		{name: "obex fedora", env: func(t *testing.T) { probes.buses = noObex; writeOSRelease(t, "ID=fedora\n") },
			want: "sudo dnf install bluez-obexd"},
		{name: "obex arch", env: func(t *testing.T) { probes.buses = noObex; writeOSRelease(t, "ID=\"arch\"\n") },
			want: "sudo pacman -S bluez bluez-utils bluez-obex"},
		{name: "obex steamos", env: func(t *testing.T) { probes.buses = noObex; writeOSRelease(t, "ID=steamos\nID_LIKE=arch\n") },
			want: "SteamOS est en lecture seule : installe bluez-obex dans un conteneur distrobox"},
		{name: "obex nixos", env: func(t *testing.T) { probes.buses = noObex; writeOSRelease(t, "ID=nixos\n") },
			want: "hardware.bluetooth.enable = true;"},
		{name: "obex autre", env: func(t *testing.T) { probes.buses = noObex; writeOSRelease(t, "ID=gentoo\n") },
			want: "installe le paquet obexd de ta distribution"},
		{name: "sans bus de session", env: func(*testing.T) {
			probes.buses = func(context.Context) busProbe { return busProbe{System: true} }
		}, want: "aucun bus de session D-Bus"},
		{name: "adaptateur", bt: func(b *fakeBT) { b.st.Adapter = "" },
			want: "✗ Adaptateur : aucun adaptateur Bluetooth", after: "· Adaptateur allumé"},
		{name: "éteint", bt: func(b *fakeBT) { b.st.Powered = false },
			want: "✗ Adaptateur allumé : Bluetooth du PC éteint : lance bsms setup dans un terminal", after: "· Téléphone"},
		{name: "rfkill logiciel", bt: func(b *fakeBT) { b.st.Powered = false }, env: func(t *testing.T) { rfkill(t, "1", "0") },
			want: "rfkill unblock bluetooth"},
		{name: "rfkill matériel", bt: func(b *fakeBT) { b.st.Powered = false }, env: func(t *testing.T) { rfkill(t, "1", "1") },
			want: "l'interrupteur ou la touche du PC"},
		{name: "aucun téléphone", bt: func(b *fakeBT) { b.st.Paired = nil },
			want: "✗ Téléphone : aucun téléphone appairé : lance bsms setup dans un terminal", after: "· Accès aux messages annoncé"},
		{name: "deux téléphones", bt: func(b *fakeBT) {
			b.st.Paired = append(b.st.Paired, pairedDevice{Address: testPhone2, Name: "Autre", MAP: true})
		}, want: "2 téléphones appairés : précise --device"},
		{name: "sans MAP", bt: func(b *fakeBT) { b.st.Paired[0].MAP = false },
			want: "✗ Accès aux messages annoncé : sur le téléphone, Bluetooth → ⚙", after: "· Appareil de confiance"},
		{name: "pas de confiance", bt: func(b *fakeBT) { b.st.Paired[0].Trusted = false },
			want: "✗ Appareil de confiance : relance bsms setup dans un terminal", after: "· Connecté"},
		{name: "accès refusé", open: errors.New("ouverture refusée"),
			want: "✗ Accès aux messages : " + compatAccessHint},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newTestEnv(t)
			bt := readyBT()
			if c.bt != nil {
				c.bt(bt)
			}
			if c.env != nil {
				c.env(t)
			}
			f := setupPhone(bt)
			f.openErr = c.open
			out, errOut, code := e.run(f, nil, "setup")
			if code != 1 || !strings.Contains(out, c.want) || !strings.Contains(out, c.after) ||
				!strings.Contains(errOut, "installation incomplète") {
				t.Errorf("code %d, attendu %q puis %q :\n%s%s", code, c.want, c.after, out, errOut)
			}
			if a := bt.done(); len(a) != 0 {
				t.Errorf("actions sans terminal : %q", a)
			}
			f.assertNoEffect(t)
		})
	}
}

// A complete installation succeeds off a terminal, in text and JSON; the
// connection is only a warning (US4, FR-015).
func TestSetupCompleteOffTerminal(t *testing.T) {
	e := newTestEnv(t)
	bt := readyBT()
	bt.st.Paired[0].Connected = false
	out, _, code := e.run(setupPhone(bt), nil, "setup")
	for _, want := range []string{
		"✓ Service Bluetooth", "✓ Adaptateur hci0", "✓ Téléphone : Téléphone de test (AA:BB:CC:••:••:••)",
		"! Connecté : non connecté", "✓ Accès aux messages (dossiers : inbox, outbox, sent)",
		"Installation terminée", "bsms inbox",
	} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("code %d, %q absent :\n%s", code, want, out)
		}
	}
	if strings.Contains(out, "bsms-serve") || strings.Contains(out, "BSMS_DEVICE") {
		t.Errorf("suite inattendue :\n%s", out)
	}
	out, _, code = e.run(setupPhone(readyBT()), nil, "setup", "--json")
	m := decode(t, out)
	conds, _ := m["conditions"].([]any)
	if code != 0 || m["complete"] != true || m["device"] != testPhone || len(conds) != 10 {
		t.Errorf("JSON : code %d, %v", code, m)
	}
	first, _ := conds[0].(map[string]any)
	if first["id"] != condBluetooth || first["result"] != resultOK || first["title"] != "Service Bluetooth" {
		t.Errorf("condition : %v", first)
	}
	bt = readyBT()
	bt.st.Powered = false
	out, _, code = e.run(setupPhone(bt), nil, "setup", "--json")
	m = decode(t, out)
	conds, _ = m["conditions"].([]any)
	powered, _ := conds[3].(map[string]any)
	phone, _ := conds[4].(map[string]any)
	if code != 1 || m["code"] != 1.0 || m["complete"] != false || powered["result"] != resultMissing ||
		powered["hint"] == nil || phone["result"] != resultUnchecked {
		t.Errorf("JSON incomplet : code %d, %v", code, m)
	}
}

// The next steps name bsms-serve when its unit is installed, and
// BSMS_DEVICE when several phones are compatible (FR-012, US3).
func TestSetupNextSteps(t *testing.T) {
	e := newTestEnv(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, setupServeUnit), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	probes.unitDirs = func() []string { return []string{filepath.Join(dir, "absent"), dir} }
	bt := readyBT()
	bt.st.Paired = append(bt.st.Paired, pairedDevice{Address: testPhone2, Name: "Autre", MAP: true})
	out, _, code := e.run(setupPhone(bt), nil, "setup", "--device", testPhone)
	if code != 0 || !strings.Contains(out, "  "+setupServeCmd) || !strings.Contains(out, "export BSMS_DEVICE="+testPhone) {
		t.Errorf("code %d :\n%s", code, out)
	}
	out, _, _ = e.run(setupPhone(bt), nil, "setup", "--device", testPhone, "--mask")
	if strings.Contains(out, testPhone) {
		t.Errorf("adresse non masquée :\n%s", out)
	}
}

// --service enables bsms-serve once setup is complete, and otherwise
// explains why it did not, with exit code 1 and nothing run (issue #119).
func TestSetupService(t *testing.T) {
	e := newTestEnv(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, setupServeUnit), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	probes.unitDirs = func() []string { return []string{dir} }
	probes.userSystemd = func() bool { return true }
	var enabled int
	var fail error
	probes.enableServe = func(context.Context) error { enabled++; return fail }
	var lingerFail error
	probes.enableLinger = func(context.Context) error { return lingerFail }

	out, _, code := e.run(setupPhone(readyBT()), nil, "setup", "--service")
	if code != 0 || enabled != 1 || !strings.Contains(out, "bsms serve tourne en arrière-plan") ||
		strings.Contains(out, "  "+setupServeCmd) {
		t.Errorf("activé : code %d, %d appel(s) :\n%s", code, enabled, out)
	}
	out, _, code = e.run(setupPhone(readyBT()), nil, "setup", "--service", "--json")
	if m := decode(t, out); code != 0 || m["service"] != serviceEnabled || m["linger"] != serviceEnabled || enabled != 2 {
		t.Errorf("JSON activé : code %d, %v", code, m)
	}
	// A refused linger keeps the service and exit code 0, and says how.
	lingerFail = errors.New("Access denied")
	out, _, code = e.run(setupPhone(readyBT()), nil, "setup", "--service")
	if code != 0 || !strings.Contains(out, "Démarrage sans session refusé (Access denied)") || !strings.Contains(out, "loginctl enable-linger") {
		t.Errorf("linger refusé : code %d :\n%s", code, out)
	}
	out, _, _ = e.run(setupPhone(readyBT()), nil, "setup", "--service", "--json")
	if m := decode(t, out); m["linger"] != serviceFailed {
		t.Errorf("JSON linger refusé : %v", m)
	}
	enabled, lingerFail = 2, nil // the two runs above count no more

	bt := readyBT()
	bt.st.Powered = false
	out, _, code = e.run(setupPhone(bt), nil, "setup", "--service", "--json")
	if m := decode(t, out); code != 1 || m["service"] != nil || m["linger"] != nil || enabled != 2 {
		t.Errorf("incomplet : code %d, %d appel(s), %v", code, enabled, m)
	}

	fail = errors.New("Failed to enable unit")
	out, _, code = e.run(setupPhone(readyBT()), nil, "setup", "--service", "--json")
	if m := decode(t, out); code != 1 || m["service"] != serviceFailed || !strings.Contains(fmt.Sprint(m["error"]), "Failed to enable unit") {
		t.Errorf("échec : code %d, %v", code, m)
	}

	probes.userSystemd = func() bool { return false }
	out, _, code = e.run(setupPhone(readyBT()), nil, "setup", "--service", "--json")
	if m := decode(t, out); code != 1 || m["service"] != serviceNoSystemd || enabled != 3 {
		t.Errorf("sans systemd : code %d, %d appel(s), %v", code, enabled, m)
	}

	probes.userSystemd = func() bool { return true }
	probes.unitDirs = func() []string { return []string{filepath.Join(dir, "absent")} }
	out, errOut, code := e.run(setupPhone(readyBT()), nil, "setup", "--service")
	if code != 1 || enabled != 3 || !strings.Contains(out+errOut, "nix-profile") || !strings.Contains(out, "Installation terminée") {
		t.Errorf("unité absente : code %d, %d appel(s) :\n%s\n%s", code, enabled, out, errOut)
	}
	out, _, _ = e.run(setupPhone(readyBT()), nil, "setup", "--service", "--json")
	if m := decode(t, out); m["service"] != serviceUnitMissing {
		t.Errorf("JSON unité absente : %v", m)
	}
}

func TestSetupUsageAndDemo(t *testing.T) {
	e := newTestEnv(t)
	for _, args := range [][]string{
		{"setup", "--scan", "0s"},
		{"setup", "de-trop"},
		{"setup", "--device", testNear},
	} {
		bt := readyBT()
		if _, errOut, code := e.run(setupPhone(bt), nil, args...); code != 2 || len(bt.done()) != 0 {
			t.Errorf("%q : code %d, %s", args, code, errOut)
		}
	}
	markDemo(t, e)
	bt := readyBT()
	f := setupPhone(bt)
	if _, errOut, code := e.run(f, nil, "setup"); code != 1 || !strings.Contains(errOut, "démo") || f.opened != 0 {
		t.Errorf("démo : code %d, %s", code, errOut)
	}
}

// setupStderr runs bsms setup in a simulated terminal.
func setupInteractive(t *testing.T, f *fakePhone, stdin string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	e := newTestEnv(t)
	setInteractive(t, true)
	return e.run(f, strings.NewReader(stdin), append([]string{"setup"}, args...)...)
}

// A new phone is paired from the terminal: power on, search, number typed
// during the search, code confirmed, trust, connection, access (US1, US2).
func TestSetupPairNewPhone(t *testing.T) {
	bt := readyBT()
	bt.st.Powered, bt.st.Paired = false, nil
	bt.nearby = []nearbyDevice{{Address: testNear2, Kind: kindUnknown}, {Address: testNear, Name: "Téléphone voisin", Kind: kindPhone}}
	f := setupPhone(bt)
	out, errOut, code := setupInteractive(t, f, "1\noui\n", "--verbose")
	want := []string{"power", "discover", "pair " + testNear, "trust " + testNear, "connect " + testNear}
	if code != 0 || !slices.Equal(bt.done(), want) {
		t.Fatalf("code %d, actions %q :\n%s%s", code, bt.done(), out, errOut)
	}
	for _, s := range []string{"✓ Bluetooth du PC allumé", "1) Téléphone voisin (11:22:33:••:••:••)",
		"Code d'appairage : 123456", "✓ téléphone appairé", "✓ téléphone marqué de confiance"} {
		if !strings.Contains(errOut, s) {
			t.Errorf("%q absent :\n%s", s, errOut)
		}
	}
	if !strings.Contains(out, "✓ Téléphone : Téléphone voisin") || !strings.Contains(out, "Installation terminée") {
		t.Errorf("résumé :\n%s", out)
	}
	// setup masks the end of the addresses, its output being shared.
	if strings.Contains(out+errOut, testNear) {
		t.Errorf("adresse complète affichée :\n%s%s", out, errOut)
	}
	if bt.discovering {
		t.Error("recherche non arrêtée")
	}
	// The --verbose steps never name the nearby devices (FR-017, SC-004).
	for _, line := range strings.Split(errOut, "\n") {
		if strings.HasPrefix(line, "bsms: ") && (strings.Contains(line, "voisin") ||
			strings.Contains(line, testNear) || strings.Contains(line, testNear2)) {
			t.Errorf("voisin dans la trace : %q", line)
		}
	}
	f.assertNoEffect(t)
}

// Phones are listed first, in order, then the devices of unknown type,
// after the search; other devices are never offered (FR-006).
func TestSetupSearchOrder(t *testing.T) {
	bt := readyBT()
	bt.st.Paired = nil
	bt.nearby = []nearbyDevice{
		{Address: testOther, Kind: kindUnknown},
		{Address: testNear, Name: "Premier", Kind: kindPhone},
		{Address: testNear2, Name: "Second", Kind: kindPhone},
		{Address: testNear, Name: "Premier", Kind: kindPhone},
	}
	out, errOut, code := setupInteractive(t, setupPhone(bt), "3\no\n", "--scan", "100ms")
	i1, i2, i3 := strings.Index(errOut, "1) Premier"), strings.Index(errOut, "2) Second"),
		strings.Index(errOut, "3) (sans nom) — type inconnu")
	if code != 0 || i1 < 0 || i2 < i1 || i3 < i2 || strings.Contains(errOut, "4)") ||
		!slices.Contains(bt.done(), "pair "+testOther) {
		t.Errorf("code %d, actions %q :\n%s%s", code, bt.done(), out, errOut)
	}
}

// A refused code cancels the pairing; declining a new search ends in
// failure with the search stopped (FR-008, SC-005).
func TestSetupPairRefused(t *testing.T) {
	bt := readyBT()
	bt.st.Paired = nil
	bt.nearby = []nearbyDevice{{Address: testNear, Name: "Voisin", Kind: kindPhone}}
	_, errOut, code := setupInteractive(t, setupPhone(bt), "1\nnon\nn\n")
	if code != 1 || !strings.Contains(errOut, "rien n'est resté appairé") || !strings.Contains(errOut, "aucun téléphone appairé") ||
		len(bt.st.Paired) != 0 || bt.discovering || slices.Contains(bt.done(), "trust "+testNear) {
		t.Errorf("code %d, actions %q :\n%s", code, bt.done(), errOut)
	}
}

// Nothing found: the search is offered again, then the user gives up.
func TestSetupNothingFound(t *testing.T) {
	bt := readyBT()
	bt.st.Paired = nil
	_, errOut, code := setupInteractive(t, setupPhone(bt), "o\nn\n", "--scan", "20ms")
	if code != 1 || strings.Count(errOut, "Aucun téléphone trouvé") != 2 ||
		!slices.Equal(bt.done(), []string{"discover", "discover"}) {
		t.Errorf("code %d, actions %q :\n%s", code, bt.done(), errOut)
	}
}

// An installation already done succeeds without search nor pairing; an
// untrusted phone is trusted and connected (US3).
func TestSetupKeepPairedPhone(t *testing.T) {
	bt := readyBT()
	out, errOut, code := setupInteractive(t, setupPhone(bt), "\n")
	if code != 0 || len(bt.done()) != 0 || !strings.Contains(errOut, "Le garder ? [O/n]") {
		t.Errorf("complet : code %d, actions %q :\n%s%s", code, bt.done(), out, errOut)
	}
	bt = readyBT()
	bt.st.Paired[0].Trusted, bt.st.Paired[0].Connected = false, false
	_, errOut, code = setupInteractive(t, setupPhone(bt), "\n")
	if want := []string{"trust " + testPhone, "connect " + testPhone}; code != 0 || !slices.Equal(bt.done(), want) {
		t.Errorf("confiance : code %d, actions %q :\n%s", code, bt.done(), errOut)
	}
	bt = readyBT()
	bt.connectErr = errors.New("indisponible")
	bt.st.Paired[0].Connected = false
	_, errOut, code = setupInteractive(t, setupPhone(bt), "\n")
	if code != 0 || !strings.Contains(errOut, "connexion impossible pour l'instant") {
		t.Errorf("connexion non bloquante : code %d :\n%s", code, errOut)
	}
}

// With several paired phones, a number chooses one, the last entry pairs a
// new one; --device skips the choice (US3, FR-013).
func TestSetupChoosePairedPhone(t *testing.T) {
	two := func() *fakeBT {
		bt := readyBT()
		bt.st.Paired = append(bt.st.Paired, pairedDevice{Address: testPhone2, Name: "Autre", Phone: true, MAP: true, Trusted: true})
		return bt
	}
	bt := two()
	out, errOut, code := setupInteractive(t, setupPhone(bt), "9\n2\n")
	if code != 0 || !strings.Contains(errOut, "3) appairer un nouveau téléphone") || !strings.Contains(errOut, "numéro invalide") ||
		!strings.Contains(out, "✓ Téléphone : Autre") || !strings.Contains(out, "export BSMS_DEVICE="+testPhone2) {
		t.Errorf("code %d :\n%s%s", code, out, errOut)
	}
	bt = two()
	bt.nearby = []nearbyDevice{{Address: testNear, Name: "Neuf", Kind: kindPhone}}
	_, errOut, code = setupInteractive(t, setupPhone(bt), "3\n1\no\n")
	if code != 0 || !slices.Contains(bt.done(), "pair "+testNear) {
		t.Errorf("nouveau : code %d, actions %q :\n%s", code, bt.done(), errOut)
	}
	bt = two()
	_, errOut, code = setupInteractive(t, setupPhone(bt), "", "--device", testPhone2)
	if code != 0 || strings.Contains(errOut, "Numéro : ") {
		t.Errorf("--device : code %d :\n%s", code, errOut)
	}
}

// A refused access shows the hint and is tried again after Enter (US2).
func TestSetupAccessRetry(t *testing.T) {
	f := setupPhone(readyBT())
	tries := 0
	f.openHook = func() error {
		if tries++; tries == 1 {
			return errors.New("refusé")
		}
		return nil
	}
	out, errOut, code := setupInteractive(t, f, "\n\n")
	if code != 0 || tries != 2 || !strings.Contains(errOut, compatAccessHint) ||
		!strings.Contains(out, "✓ Accès aux messages (dossiers") {
		t.Errorf("code %d, essais %d :\n%s%s", code, tries, out, errOut)
	}
	f.assertNoEffect(t)
}

// A phone without message access: its pairing is removed only after an
// explicit yes (FR-010).
func TestSetupRemoveOnlyConfirmed(t *testing.T) {
	for _, c := range []struct {
		stdin  string
		remove bool
	}{{"\nn\n", false}, {"\n\n", false}, {"\no\n", true}} {
		bt := readyBT()
		bt.st.Paired[0].MAP = false
		_, errOut, code := setupInteractive(t, setupPhone(bt), c.stdin, "--scan", "20ms")
		if removed := slices.Contains(bt.done(), "remove "+testPhone); code != 1 || removed != c.remove {
			t.Errorf("%q : code %d, actions %q :\n%s", c.stdin, code, bt.done(), errOut)
		}
	}
}

// A missing prerequisite is checked again after Enter; end of input
// aborts with the report (FR-002, edge cases).
func TestSetupRecheckAndAbort(t *testing.T) {
	f := setupPhone(readyBT())
	calls := 0
	e := newTestEnv(t)
	probes.buses = func(context.Context) busProbe {
		calls++
		return busProbe{System: true, Session: true, ObexActivatable: calls > 1}
	}
	setInteractive(t, true)
	out, errOut, code := e.run(f, strings.NewReader("\n\n"), "setup")
	if code != 0 || !strings.Contains(errOut, "✗ Service de transfert (obexd)") || !strings.Contains(out, "Installation terminée") {
		t.Errorf("revérification : code %d :\n%s%s", code, out, errOut)
	}
	bt := readyBT()
	bt.st.Bluetooth = false
	out, errOut, code = setupInteractive(t, setupPhone(bt), "")
	if code != 1 || !strings.Contains(errOut, "abandon") || !strings.Contains(out, "✗ Service Bluetooth") {
		t.Errorf("abandon : code %d :\n%s%s", code, out, errOut)
	}
	bt = readyBT()
	bt.st.Powered, bt.powerErr = false, errors.New("org.bluez.Error.Blocked")
	_, errOut, code = setupInteractive(t, setupPhone(bt), "n\n")
	if code != 1 || !strings.Contains(errOut, "allumage impossible") {
		t.Errorf("allumage : code %d :\n%s", code, errOut)
	}
}

// Ctrl+C during the search stops it and ends with code 1 (SC-005).
func TestSetupInterruptSearch(t *testing.T) {
	bt := readyBT()
	bt.st.Paired = nil
	e := newTestEnv(t)
	setInteractive(t, true)
	ctx, cancel := context.WithCancel(context.Background())
	e.ctx = ctx
	go func() {
		for {
			bt.mu.Lock()
			d := bt.discovering
			bt.mu.Unlock()
			if d {
				cancel()
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	pr, pw, _ := os.Pipe()
	defer pw.Close()
	_, errOut, code := e.run(setupPhone(bt), pr, "setup")
	bt.mu.Lock()
	defer bt.mu.Unlock()
	if code != 1 || bt.discovering {
		t.Errorf("code %d, recherche %v :\n%s", code, bt.discovering, errOut)
	}
}

func withNet(f *fakePhone, results ...func() (networkState, error)) *fakePhone {
	f.wrap = &netPhone{fakePhone: f, results: results}
	return f
}

func reads(f *fakePhone) int {
	p := f.wrap.(*netPhone)
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.reads
}

// netPhone is a fake phone able to read the network: each reading takes the
// next result, the last one repeats.
type netPhone struct {
	*fakePhone
	mu      sync.Mutex
	results []func() (networkState, error)
	reads   int
	number  string // answered to AT+CNUM
	mcc     string // country of the network (AT+COPS=3,2)
}

func (p *netPhone) readNetwork(ctx context.Context, _ string) (networkState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if id, ok := ctx.Value(identityKey{}).(*phoneIdentity); ok {
		id.number, id.mcc = p.number, p.mcc
	}
	r := p.results[min(p.reads, len(p.results)-1)]
	p.reads++
	return r()
}

var (
	netOK = func() (networkState, error) {
		return networkState{Service: true, Signal: 4, Operator: "Démo Télécom"}, nil
	}
	netReserve = func() (networkState, error) {
		return networkState{}, &networkError{netReserved, errors.New("already registered")}
	}
	netRefuse = func() (networkState, error) { return networkState{}, &networkError{netRefused, errors.New("refused")} }
)

// fakeAudio makes WirePlumber 0.5.13 run, the user config go to a temporary
// folder and the restart be recorded; it returns the config folder, the
// restart count and the function installing the probes, to call after
// newTestEnv (which installs its own).
func fakeAudio(t *testing.T) (string, *int, func()) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	proc := t.TempDir()
	bin := filepath.Join(proc, "wireplumber-bin")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho "+bin+"\necho 'Linked with libwireplumber 0.5.13'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(proc, "7"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proc, "7", "comm"), []byte("wireplumber\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(bin, filepath.Join(proc, "7", "exe")); err != nil {
		t.Fatal(err)
	}
	restarts := 0
	settle := audioSettle
	t.Cleanup(func() { audioSettle = settle })
	install := func() {
		audioSettle = time.Millisecond
		probes.procRoot = proc
		probes.userSystemd = func() bool { return true }
		probes.restartAudio = func(context.Context) error { restarts++; return nil }
	}
	return filepath.Join(dir, "wireplumber", "wireplumber.conf.d"), &restarts, install
}

// The network is an optional condition: read after the access, shown, but
// never missing nor counted in complete (US3, R10).
func TestSetupNetwork(t *testing.T) {
	conf, restarts, install := fakeAudio(t)
	written := filepath.Join(conf, wireplumberConfName)
	env := func() *testEnv {
		e := newTestEnv(t)
		install()
		return e
	}
	setupInteractive := func(t *testing.T, f *fakePhone, stdin string) (string, string, int) {
		e := env()
		setInteractive(t, true)
		return e.run(f, strings.NewReader(stdin), "setup")
	}

	out, _, code := env().run(withNet(setupPhone(readyBT()), netOK), nil, "setup")
	if code != 0 || !strings.Contains(out, "✓ Réseau du téléphone (Démo Télécom, 3/4)") {
		t.Errorf("relevé : code %d :\n%s", code, out)
	}

	// The phone's own number in the closing hint, never in JSON nor masked.
	withNumber := func() *fakePhone {
		f := withNet(setupPhone(readyBT()), netOK)
		f.wrap.(*netPhone).number = "+687000009"
		return f
	}
	if out, _, _ := env().run(withNumber(), nil, "setup"); !strings.Contains(out, `bsms send +687000009 "Test appairage bsms"`) {
		t.Errorf("numéro du téléphone absent :\n%s", out)
	}
	if out, _, _ := env().run(withNumber(), nil, "setup", "--mask"); strings.Contains(out, "687000009") ||
		!strings.Contains(out, `bsms send +687000001 "Test appairage bsms"`) {
		t.Errorf("masqué :\n%s", out)
	}
	if out, _, _ := env().run(withNumber(), nil, "setup", "--json"); strings.Contains(out, "687000009") {
		t.Errorf("numéro dans le JSON :\n%s", out)
	}

	// Off a terminal: reported, nothing written.
	p := withNet(setupPhone(readyBT()), netReserve)
	m := decode(t, env().mustRun(p, nil, "setup", "--json"))
	conds := m["conditions"].([]any)
	last := conds[len(conds)-1].(map[string]any)
	if m["complete"] != true || last["id"] != condNetwork || last["result"] != resultWarn ||
		last["hint"] != "profil mains-libres réservé par le service audio" {
		t.Errorf("réservé hors terminal : %v", m)
	}

	// Declined: nothing written, still complete.
	p = withNet(setupPhone(readyBT()), netReserve)
	out, errOut, code := setupInteractive(t, p, "\nn\n")
	if code != 0 || !strings.Contains(errOut, "Libérer le profil mains-libres ? [O/n]") ||
		!strings.Contains(out, "! Réseau du téléphone : profil mains-libres réservé") || *restarts != 0 {
		t.Errorf("refus : code %d, relances %d :\n%s%s", code, *restarts, out, errOut)
	}
	if _, err := os.Stat(written); !os.IsNotExist(err) {
		t.Errorf("fichier écrit malgré le refus : %v", err)
	}

	// Enter accepts: written, WirePlumber restarted, read again.
	p = withNet(setupPhone(readyBT()), netReserve, netOK)
	out, errOut, code = setupInteractive(t, p, "\n\n")
	raw, err := os.ReadFile(written)
	if code != 0 || err != nil || string(raw) != wireplumberConf || *restarts != 1 || reads(p) != 2 ||
		!strings.Contains(out, "✓ Réseau du téléphone (Démo Télécom, 3/4)") {
		t.Errorf("libération : code %d, relances %d, relevés %d, %v :\n%s%s", code, *restarts, reads(p), err, out, errOut)
	}
	// The phone does not come back by itself: setup asks for the connection.
	if !slices.Contains(p.setup.done(), "connect "+testPhone) {
		t.Errorf("reconnexion non demandée : %q", p.setup.done())
	}

	// bsms's own file is not the user's choice: still reserved, offered again.
	p = withNet(setupPhone(readyBT()), netReserve)
	_, errOut, code = setupInteractive(t, p, "\nn\n")
	if code != 0 || !strings.Contains(errOut, "[O/n]") || strings.Contains(errOut, "fixe déjà") {
		t.Errorf("fichier de bsms pris pour celui de l'utilisateur : code %d :\n%s", code, errOut)
	}

	// The roles are set by a user file: no offer.
	if err := os.WriteFile(filepath.Join(filepath.Dir(written), "60-perso.conf"),
		[]byte("monitor.bluez.properties = { bluez5.roles = [ a2dp_sink ] }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p = withNet(setupPhone(readyBT()), netReserve)
	_, errOut, code = setupInteractive(t, p, "\n")
	if code != 0 || strings.Contains(errOut, "Libérer") || !strings.Contains(errOut, "fixe déjà bluez5.roles") || *restarts != 1 {
		t.Errorf("rôles utilisateur : code %d :\n%s", code, errOut)
	}

	// Refused by the phone: a hint, no offer.
	p = withNet(setupPhone(readyBT()), netRefuse)
	out, errOut, code = setupInteractive(t, p, "\n")
	if code != 0 || strings.Contains(errOut, "Libérer") || !strings.Contains(out, "le téléphone refuse (Réglages → Bluetooth → appels)") {
		t.Errorf("refus du téléphone : code %d :\n%s%s", code, out, errOut)
	}
}

func TestAtLeast(t *testing.T) {
	for v, want := range map[string]bool{"0.5.13": true, "0.5": true, "0.4.17": false, "1.0": true, "": false, "0": false} {
		if atLeast(v, 0, 5) != want {
			t.Errorf("%q ≥ 0.5 : %v", v, !want)
		}
	}
}

// phone.number: asked at the end of setup when the phone does not give its
// number, saved, then used by the closing hint; never asked again.
func TestSetupPhoneNumber(t *testing.T) {
	e := newTestEnv(t)
	setInteractive(t, true)
	phone := func() *fakePhone { return withNet(setupPhone(readyBT()), netOK) }
	const question = "Numéro de ce téléphone"

	out, errOut, code := e.run(phone(), strings.NewReader("\nabc\n\n"), "setup")
	if code != 0 || !strings.Contains(errOut, question) || !strings.Contains(errOut, "numéro invalide") ||
		!strings.Contains(out, `bsms send +687000001 "Test appairage bsms"`) {
		t.Errorf("passé : code %d :\n%s%s", code, out, errOut)
	}
	if got := e.mustRun(phone(), nil, "config", "get", phoneNumberS); !strings.Contains(got, "non défini") {
		t.Errorf("enregistré malgré Entrée : %s", got)
	}

	out, errOut, code = e.run(phone(), strings.NewReader("\n+687 000 042\n"), "setup")
	if code != 0 || !strings.Contains(errOut, "✓ enregistré") || !strings.Contains(out, `bsms send "Test appairage bsms"`) ||
		strings.Contains(out, "bsms send +687000042") {
		t.Errorf("saisi : code %d :\n%s%s", code, out, errOut)
	}
	out, errOut, _ = e.run(phone(), strings.NewReader("\n"), "setup")
	if strings.Contains(errOut, question) || !strings.Contains(out, `bsms send "Test appairage bsms"`) {
		t.Errorf("redemandé :\n%s%s", out, errOut)
	}
	if got := e.mustRun(phone(), nil, "config", "get", phoneNumberS, "--mask"); strings.Contains(got, "687000042") {
		t.Errorf("config get --mask : %s", got)
	}
	if out, _, _ := e.run(phone(), nil, "setup", "--json"); strings.Contains(out, "687000042") {
		t.Errorf("numéro dans le JSON :\n%s", out)
	}
}

// bsms setup offers the calling code of the network, else of the time zone,
// when the country setting is unset (never in roaming, nor once set).
func TestSetupCountry(t *testing.T) {
	const question = "Indicatif du pays, pour les numéros locaux"
	phone := func(mcc string, roaming bool) *fakePhone {
		f := withNet(setupPhone(readyBT()), func() (networkState, error) {
			return networkState{Service: true, Signal: 4, Roaming: roaming}, nil
		})
		f.wrap.(*netPhone).mcc = mcc
		return f
	}
	country := func(e *testEnv) string { return e.mustRun(phone("", false), nil, "config", "get", "country") }

	e := newTestEnv(t)
	setInteractive(t, true)
	_, errOut, code := e.run(phone("546", false), strings.NewReader("\n\n\n"), "setup")
	if code != 0 || !strings.Contains(errOut, question+" : +687 (réseau du téléphone)") || !strings.Contains(country(e), "+687") {
		t.Errorf("réseau : code %d :\n%s", code, errOut)
	}
	if _, errOut, _ = e.run(phone("208", false), strings.NewReader("\n\n"), "setup"); strings.Contains(errOut, question) {
		t.Errorf("redemandé :\n%s", errOut)
	}

	e = newTestEnv(t)
	probes.zoneCountry = func() string { return "FR" }
	_, errOut, _ = e.run(phone("208", true), strings.NewReader("\nn\n0044\n+44\n\n"), "setup")
	if !strings.Contains(errOut, question+" : +33 (fuseau horaire)") || !strings.Contains(errOut, "indicatif invalide") ||
		!strings.Contains(country(e), "+44") {
		t.Errorf("fuseau, autre indicatif :\n%s", errOut)
	}

	e = newTestEnv(t)
	if _, errOut, _ = e.run(phone("208", true), strings.NewReader("\n\n"), "setup"); strings.Contains(errOut, question) {
		t.Errorf("itinérance sans fuseau :\n%s", errOut)
	}
	if _, errOut, _ = e.run(phone("546", false), nil, "setup", "--json"); strings.Contains(errOut, question) {
		t.Errorf("--json :\n%s", errOut)
	}
}

// bsms setup offers the number given by the phone, else asks it, and saves
// it in the international format (020, US1).
func TestSetupGuidedNumber(t *testing.T) {
	setInteractive(t, true)
	phone := func(given string) *fakePhone {
		f := withNet(setupPhone(readyBT()), netOK)
		f.wrap.(*netPhone).number = given
		return f
	}
	env := func() *testEnv {
		e := newTestEnv(t)
		e.mustRun(phone(""), nil, "config", "set", "country", "+687")
		return e
	}
	number := func(e *testEnv) string { return e.mustRun(phone(""), nil, "config", "get", phoneNumberS) }

	// Given by the phone: Enter keeps it, shown in the local format.
	e := env()
	_, errOut, code := e.run(phone("+687000009"), strings.NewReader("\n\n"), "setup")
	if code != 0 || !strings.Contains(errOut, "Numéro de ce téléphone : +687 00.00.09. Le garder ? [O/n]") ||
		!strings.Contains(number(e), "+687000009") {
		t.Errorf("proposé : code %d :\n%s", code, errOut)
	}
	// « n »: typed instead, in any format.
	e = env()
	e.run(phone("+687000009"), strings.NewReader("\nn\n+687 00.00.42\n"), "setup")
	if got := number(e); !strings.Contains(got, "+687000042") {
		t.Errorf("refusé puis saisi : %s", got)
	}
	// Invalid from the phone: typed.
	e = env()
	_, errOut, _ = e.run(phone("abc"), strings.NewReader("\n+687000043\n"), "setup")
	if strings.Contains(errOut, "Numéro de ce téléphone : ") || !strings.Contains(number(e), "+687000043") {
		t.Errorf("invalide du téléphone :\n%s", errOut)
	}
	// Skipped: a warning ends the report, exit code 0.
	e = env()
	out, _, code := e.run(phone(""), strings.NewReader("\n\n"), "setup")
	if code != 0 || !strings.Contains(out, "! Numéro du téléphone : non réglé : bsms config set phone.number <numéro>") {
		t.Errorf("passé : code %d :\n%s", code, out)
	}
	// Off a terminal and in JSON: neither question nor warning.
	for _, args := range [][]string{{"setup", "--json"}} {
		e = env()
		out, errOut, _ := e.run(phone("+687000009"), strings.NewReader("\n"), args...)
		if strings.Contains(errOut, "Numéro de ce téléphone") || strings.Contains(out, "non réglé") ||
			!strings.Contains(number(e), "non défini") {
			t.Errorf("%v :\n%s%s", args, out, errOut)
		}
	}
	setInteractive(t, false)
	e = env()
	if out, errOut, _ := e.run(phone("+687000009"), nil, "setup"); strings.Contains(errOut, "Numéro de ce téléphone") ||
		strings.Contains(out, "non réglé") {
		t.Errorf("hors terminal :\n%s%s", out, errOut)
	}
}

// bsms setup sends, on request, a test SMS to the phone itself and waits for
// its reception, without writing the inbox (020, US2).
func TestSetupTestSMS(t *testing.T) {
	setInteractive(t, true)
	defer func(w, e time.Duration) { testSMSWait, testSMSEvery = w, e }(testSMSWait, testSMSEvery)
	testSMSWait, testSMSEvery = 300*time.Millisecond, 20*time.Millisecond
	const question = "Envoyer un SMS de test à +687 00.00.09 ? [O/n]"
	env := func() *testEnv {
		e := newTestEnv(t)
		f := setupPhone(readyBT())
		e.mustRun(f, nil, "config", "set", "country", "+687")
		e.mustRun(f, nil, "config", "set", phoneNumberS, "+687000009")
		return e
	}
	phone := func() *fakePhone { return withNet(setupPhone(readyBT()), netOK) }

	// Accepted and received (the phone gives the sender in its own format).
	f := phone()
	f.onSend = func(_ context.Context, number, text string) error {
		go func() {
			time.Sleep(50 * time.Millisecond)
			f.receive("+687 00.00.09", time.Now(), text)
		}()
		return nil
	}
	e := env()
	out, errOut, code := e.run(f, strings.NewReader("\n\n"), "setup")
	if code != 0 || !strings.Contains(errOut, question) || !strings.Contains(errOut, "✓ SMS de test accepté par le téléphone") ||
		!strings.Contains(errOut, "✓ Réception du SMS de test") || strings.Contains(out, "bsms send") ||
		!strings.Contains(out, "Installation terminée.\n") || !strings.Contains(out, "Essaie :") {
		t.Errorf("reçu : code %d :\n%s%s", code, out, errOut)
	}
	if len(f.sent) != 1 || f.sent[0] != "+687000009|"+testSMSText || len(f.changes) != 0 {
		t.Errorf("envois %q, changements %q", f.sent, f.changes)
	}
	if got := e.mustRun(f, nil, "inbox", "list", "--json"); strings.Contains(got, testSMSText) {
		t.Errorf("écrit dans la boîte :\n%s", got)
	}

	// Accepted, never received.
	f = phone()
	_, errOut, code = env().run(f, strings.NewReader("\no\n"), "setup")
	if code != 0 || !strings.Contains(errOut, "! Réception du SMS de test : non retrouvé en 0 s ; vérifie le téléphone, puis bsms inbox fetch") {
		t.Errorf("non reçu : code %d :\n%s", code, errOut)
	}

	// Unknown outcome: no retry; refused: the cause. The example stays.
	for _, c := range []struct {
		err  error
		want string
	}{{errUnknown, "! SMS de test : résultat inconnu, pas de nouvel essai"}, {errRefused, "! SMS de test : "}} {
		f = phone()
		f.sendErr = c.err
		out, errOut, code = env().run(f, strings.NewReader("\n\n"), "setup")
		if code != 0 || !strings.Contains(errOut, c.want) || len(f.sent) > 1 || !strings.Contains(out, `bsms send "Test appairage bsms"`) {
			t.Errorf("%v : code %d :\n%s%s", c.err, code, out, errOut)
		}
	}

	// Declined, JSON, or no number: nothing sent.
	f = phone()
	out, _, _ = env().run(f, strings.NewReader("\nn\n"), "setup")
	f.assertNoEffect(t)
	if !strings.Contains(out, `bsms send "Test appairage bsms"`) || strings.Contains(out, "bsms send +") {
		t.Errorf("refusé :\n%s", out)
	}
	f = phone()
	if _, errOut, _ := env().run(f, strings.NewReader("\n"), "setup", "--json"); strings.Contains(errOut, "SMS de test") {
		t.Errorf("JSON :\n%s", errOut)
	}
	f.assertNoEffect(t)
	f = phone()
	if _, errOut, _ := newTestEnv(t).run(f, strings.NewReader("\n\n\n\n"), "setup"); strings.Contains(errOut, "SMS de test") {
		t.Errorf("sans numéro :\n%s", errOut)
	}
	f.assertNoEffect(t)
}

// findTestSMS matches the sender and the exact text, and leaves an unread
// SMS unread.
func TestFindTestSMS(t *testing.T) {
	f := &fakePhone{}
	s := &fakeSession{f: f}
	now := time.Now()
	f.receive("+687000009", now, "autre texte")
	f.receive("+687000010", now, testSMSText)
	f.receive("+687000009", now.Add(-time.Hour), testSMSText)
	if ok, err := findTestSMS(context.Background(), s, "+687000009", "+687", now.Add(-time.Minute)); ok || err != nil {
		t.Errorf("trouvé à tort : %v, %v", ok, err)
	}
	f.receive("+687 00.00.09", now, testSMSText)
	if ok, err := findTestSMS(context.Background(), s, "+687000009", "+687", now.Add(-time.Minute)); !ok || err != nil {
		t.Errorf("non trouvé : %v, %v", ok, err)
	}
	if len(f.changes) != 0 {
		t.Errorf("changements : %q", f.changes)
	}
}

// bsms setup animates its steps in a terminal only (020, US3).
func TestSetupAnimation(t *testing.T) {
	setInteractive(t, true)
	run := func(tty bool, args ...string) string {
		saved := isTTY
		isTTY = func(io.Writer) bool { return tty }
		defer func() { isTTY = saved }()
		t.Setenv("TERM", "xterm-256color")
		e := newTestEnv(t)
		_, errOut, _ := e.run(withNet(setupPhone(readyBT()), netOK), strings.NewReader("\n\n\n"), append([]string{"setup"}, args...)...)
		return errOut
	}
	if got := run(true); !strings.Contains(got, cursorHide) || !strings.Contains(got, "Lecture du réseau du téléphone") {
		t.Errorf("terminal : pas d'animation :\n%q", got)
	}
	for _, c := range []struct {
		tty  bool
		args []string
	}{{false, nil}, {true, []string{"--json"}}} {
		if got := run(c.tty, c.args...); strings.Contains(got, cursorHide) || strings.Contains(got, "\r") {
			t.Errorf("%v %v : séquences de contrôle :\n%q", c.tty, c.args, got)
		}
	}
}
