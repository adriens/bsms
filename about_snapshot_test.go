package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
	"time"
)

// fakeAboutProbes replaces the local sources of bsms about, so that no test
// reads the real D-Bus, BlueZ or system files.
func fakeAboutProbes(t testing.TB) {
	t.Helper()
	old := probes
	t.Cleanup(func() { probes = old })
	dir := t.TempDir()
	osRelease := filepath.Join(dir, "os-release")
	if err := os.WriteFile(osRelease, []byte("NAME=Test\nPRETTY_NAME=\"Test OS 1.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	probes = aboutProbes{
		timeout:   800 * time.Millisecond,
		osRelease: []string{filepath.Join(dir, "absent"), osRelease},
		kernel:    func() string { return "7.0.0-test" },
		env:       func(string) string { return "" },
		buses: func(context.Context) busProbe {
			return busProbe{System: true, Session: true, ObexRunning: true, ObexActivatable: true}
		},
		procRoot: dir,
		buildInfo: func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{Deps: []*debug.Module{{Path: "github.com/godbus/dbus/v5", Version: "v5.2.4"}}}, true
		},
	}
}

func part2map(t *testing.T, m map[string]any, key string) map[string]any {
	t.Helper()
	p, ok := m[key].(map[string]any)
	if !ok {
		t.Fatalf("partie %q absente : %v", key, m)
	}
	return p
}

// Without a database, about says so, exits 0 and creates no file.
func TestAboutWithoutDatabase(t *testing.T) {
	e := newTestEnv(t)
	out, _, code := e.run(&fakePhone{}, nil, "about", "--json")
	m := decode(t, out)
	for _, k := range []string{"database", "queue", "inbox", "serve", "journal"} {
		if p := part2map(t, m, k); code != 0 || p["available"] != false || p["reason"] != reasonNoDB || len(p) != 2 {
			t.Errorf("%s : code %d, %v", k, code, p)
		}
	}
	out, _, code = e.run(&fakePhone{}, nil, "about")
	if code != 0 || !strings.Contains(out, "base       pas encore de base") || !strings.Contains(out, "file       —") {
		t.Errorf("about : code %d, %q", code, out)
	}
	if files, _ := os.ReadDir(filepath.Dir(e.db)); len(files) != 0 {
		t.Errorf("fichiers créés : %v", files)
	}
}

func TestAboutDatabase(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{}
	e.mustRun(f, nil, "config", "set", "inbox.enabled", "true")
	st := e.open()
	rows := []queuedRecipient{{recipient{Number: "+687000001"}, ""}, {recipient{Number: "+687000002"}, ""}}
	if _, err := st.enqueueMessage("m1", rows, "x", "gsm7", 1, low, e.clock.now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var events int
	if err := st.db.QueryRow(`SELECT count(*) FROM event`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	lock, _, err := acquireServeLock(e.db)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := writeServeState(lock, serveState{Port: 8080}); err != nil {
		t.Fatal(err)
	}

	m := decode(t, e.mustRun(f, nil, "about", "--json"))
	db := part2map(t, m, "database")
	if db["available"] != true || db["schema"] != float64(len(migrations)) || db["current"] != true || db["demo"] != false ||
		db["path"] != e.db || db["size"].(float64) <= 0 {
		t.Errorf("database : %v", db)
	}
	if q := part2map(t, m, "queue"); q["pending"] != float64(2) || q["dlq"] != float64(0) {
		t.Errorf("queue : %v", q)
	}
	if in := part2map(t, m, "inbox"); in["enabled"] != true || in["interval"] != "60s" || in["total"] != float64(0) {
		t.Errorf("inbox : %v", in)
	}
	if sv := part2map(t, m, "serve"); sv["running"] != true || sv["port"] != float64(8080) {
		t.Errorf("serve : %v", sv)
	}
	if j := part2map(t, m, "journal"); j["events"] != float64(events) || events == 0 || j["last_event"] == nil {
		t.Errorf("journal : %v (attendu %d événements)", j, events)
	}

	out := e.mustRun(f, nil, "about")
	for _, want := range []string{"2 en attente · 0 en échec", "en marche · 127.0.0.1:8080", "relève toutes les 60s"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q absent de %q", want, out)
		}
	}
	if strings.Contains(out, "+687") || strings.Contains(out, "0000") {
		t.Errorf("numéro affiché : %q", out)
	}
}

func TestAboutPhone(t *testing.T) {
	battery := 76
	one := device{Address: "00:11:22:33:44:55", Name: "Pixel de test", Connected: true}
	two := device{Address: "AA:BB:CC:DD:EE:FF", Name: "Autre", Connected: false}
	for _, c := range []struct {
		name   string
		f      *fakePhone
		args   []string
		reason string
		by     string
	}{
		{"seul", &fakePhone{bt: &btInfo{Adapter: "hci0", Powered: true, Devices: []btDevice{{device: one, Battery: &battery}}}}, nil, "", "only"},
		{"aucun", &fakePhone{}, nil, reasonNoPhone, ""},
		{"deux", &fakePhone{devices: []device{one, two}}, nil, "2 téléphones compatibles : précise --device", ""},
		{"choisi", &fakePhone{devices: []device{one, two}}, []string{"--device", "aa:bb:cc:dd:ee:ff"}, "", "device"},
		{"inconnu", &fakePhone{devices: []device{one}}, []string{"--device", "11:11:11:11:11:11"},
			"téléphone choisi (--device) inconnu : voir bsms devices", ""},
		{"sans adaptateur", &fakePhone{btErr: errNoAdapter}, nil, "aucun adaptateur Bluetooth", ""},
		{"bluez absent", &fakePhone{btErr: errors.New("dbus")}, nil, reasonNoBT, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			out, _, code := runCLI(t, c.f, nil, append([]string{"about", "--json"}, c.args...)...)
			p := part2map(t, decode(t, out), "phone")
			if code != 0 {
				t.Errorf("code %d", code)
			}
			if c.reason != "" {
				if p["available"] != false || p["reason"] != c.reason {
					t.Errorf("phone : %v", p)
				}
				return
			}
			if p["available"] != true || p["selected_by"] != c.by {
				t.Errorf("phone : %v", p)
			}
		})
	}

	out, _, _ := runCLI(t, &fakePhone{bt: &btInfo{Adapter: "hci0", Devices: []btDevice{{device: one, Battery: &battery}}}}, nil, "about")
	for _, want := range []string{"Pixel de test · connecté · ▕████░▏╸ 76 %", "BlueZ · hci0 éteint"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q absent de %q", want, out)
		}
	}
	out, _, _ = runCLI(t, &fakePhone{devices: []device{one}}, nil, "about", "--mask")
	for _, hidden := range []string{"Pixel", "00:11:22", "test@pc"} {
		if strings.Contains(out, hidden) {
			t.Errorf("--mask : %q visible dans %q", hidden, out)
		}
	}
	if !strings.Contains(out, "bsms@linux") || !strings.Contains(out, "téléphone masqué") || !strings.Contains(out, maskedNote) {
		t.Errorf("--mask : %q", out)
	}
}

// A slow domain is reported late; the others are shown, within the timeout.
func TestAboutTimeout(t *testing.T) {
	e := newTestEnv(t)
	probes.timeout = 100 * time.Millisecond
	f := &fakePhone{btHook: func(ctx context.Context) (btInfo, error) {
		<-ctx.Done()
		time.Sleep(50 * time.Millisecond)
		return btInfo{}, ctx.Err()
	}}
	start := time.Now()
	out, _, code := e.run(f, nil, "about", "--json")
	if d := time.Since(start); d > time.Second {
		t.Errorf("about a pris %v", d)
	}
	m := decode(t, out)
	if bt := part2map(t, m, "bluetooth"); code != 0 || bt["reason"] != reasonLate {
		t.Errorf("bluetooth : code %d, %v", code, bt)
	}
	if sys := part2map(t, m, "system"); sys["available"] != true || sys["distro"] != "Test OS 1.0" || sys["kernel"] != "7.0.0-test" {
		t.Errorf("system : %v", sys)
	}
}

// The D-Bus daemon and BlueZ versions come from their --version; without a
// session bus, obexd cannot be reached.
func TestAboutBuses(t *testing.T) {
	e := newTestEnv(t)
	dir := t.TempDir()
	script := func(name, line string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\necho '"+line+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	probes.bluetoothd = []string{filepath.Join(dir, "absent"), script("bluetoothd", "5.85")}
	script("dbus-daemon", "D-Bus Message Bus Daemon 1.16.2")
	probes.dbusBinDirs = []string{dir}
	if err := os.MkdirAll(filepath.Join(probes.procRoot, "42"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(probes.procRoot, "42", "comm"), []byte("dbus-daemon\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	probes.buses = func(context.Context) busProbe { return busProbe{System: true, DaemonPID: 42} }

	m := decode(t, e.mustRun(&fakePhone{}, nil, "about", "--json"))
	if bus := part2map(t, m, "dbus"); bus["daemon"] != "dbus-daemon" || bus["version"] != "1.16.2" ||
		bus["godbus"] != "v5.2.4" || bus["session_bus"] != false {
		t.Errorf("dbus : %v", bus)
	}
	if o := part2map(t, m, "obex"); o["available"] != false || o["reason"] != reasonNoBus {
		t.Errorf("obex : %v", o)
	}
	if bt := part2map(t, m, "bluetooth"); bt["version"] != "5.85" {
		t.Errorf("bluetooth : %v", bt)
	}
	out := e.mustRun(&fakePhone{}, nil, "about")
	for _, want := range []string{"système ✓ · session ✗ · dbus-daemon 1.16.2", "godbus     v5.2.4", "BlueZ 5.85", reasonNoBus} {
		if !strings.Contains(out, want) {
			t.Errorf("%q absent de %q", want, out)
		}
	}
}

// about reads the network from the journal, never from the phone (SC-003).
func TestAboutNetwork(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{}
	e.open().Close()
	m := decode(t, e.mustRun(f, nil, "about", "--json"))
	if n := part2map(t, m, "network"); n["available"] != true || n["enabled"] != true || n["service"] != nil {
		t.Errorf("network sans relevé : %v", n)
	}

	e.clock.t = time.Now().Add(-time.Minute)
	st := e.open()
	battery := 80
	s := networkState{Service: true, Signal: 4, Operator: "Démo Télécom", Battery: &battery, At: instant{e.clock.now()}}
	if _, err := st.record(event{Event: "network_state", Network: &s}); err != nil {
		t.Fatal(err)
	}
	m = decode(t, e.mustRun(f, nil, "about", "--json"))
	n := part2map(t, m, "network")
	if n["service"] != true || n["signal"] != float64(4) || n["operator"] != "Démo Télécom" || n["battery"] != float64(80) ||
		n["stale"] != nil || n["reason"] != nil {
		t.Errorf("network : %v", n)
	}
	if out := e.mustRun(f, nil, "about"); !strings.Contains(out, "Démo Télécom · ▂▄▆_ 3/4 · il y a") {
		t.Errorf("ligne réseau : %q", out)
	}

	if _, err := st.record(event{Event: "network_unavailable", Cause: netReserved}); err != nil {
		t.Fatal(err)
	}
	if n := part2map(t, decode(t, e.mustRun(f, nil, "about", "--json")), "network"); n["reason"] != netReserved || n["service"] != true {
		t.Errorf("network indisponible : %v", n)
	}

	e.clock.t = time.Now().Add(-time.Hour)
	s.At = instant{e.clock.now()}
	if _, err := st.record(event{Event: "network_lost", Network: &s}); err != nil {
		t.Fatal(err)
	}
	if n := part2map(t, decode(t, e.mustRun(f, nil, "about", "--json")), "network"); n["stale"] != true || n["reason"] != nil {
		t.Errorf("network ancien : %v", n)
	}
	if f.opened != 0 {
		t.Errorf("about a ouvert le téléphone %d fois", f.opened)
	}

	e.mustRun(f, nil, "config", "set", "network.enabled", "false")
	if out := e.mustRun(f, nil, "about"); !strings.Contains(out, "relevé désactivé") {
		t.Errorf("relevé désactivé absent : %q", out)
	}
}

// A database from before the inbox and the journal (schema 4) is read as is:
// no migration, the missing parts stay empty.
func TestAboutOldSchema(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	for _, q := range []string{`DROP VIEW dim_correspondent`, `DROP VIEW bridge_group`, `DROP VIEW fact_message`,
		`DROP VIEW fact_event`, `DROP VIEW fact_network`, `DROP VIEW fact_mesh`, `DROP VIEW dim_contact`,
		`DROP VIEW dim_group`, `DROP VIEW dim_queue`, `DROP VIEW dim_mesh_node`, `DROP VIEW dim_mesh_channel`,
		`DROP VIEW dim_mesh_trust`, `DROP VIEW bridge_mesh_right`, `DROP VIEW agg_message_minute`, `DROP VIEW agg_queue_minute`, `DROP INDEX sms_minute`, `DROP INDEX sms_enqueued_minute`, `DROP INDEX sms_finished_minute`, `DROP INDEX sms_at`, `DROP TABLE event`, `DROP TABLE inbox_seen`, `DROP TABLE inbox`, `DROP INDEX sms_mesh`,
		`ALTER TABLE sms DROP COLUMN mesh_rx_id`, `DROP TABLE mesh_rx`, `DROP TABLE mesh_trust`, `DROP TABLE mesh_node`,
		`DROP TRIGGER sms_finished_total`, `DROP TRIGGER sms_finished_total_insert`, `DROP TABLE phone_seen`,
		`DROP TABLE phone_sent`, `DROP TABLE metric_total`, `DROP TABLE events_file`,
		`UPDATE schema_version SET version = 4`} {
		if _, err := st.db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	st.Close()
	m := decode(t, e.mustRun(&fakePhone{}, nil, "about", "--json"))
	if db := part2map(t, m, "database"); db["schema"] != float64(4) || db["current"] != false {
		t.Errorf("database : %v", db)
	}
	if in := part2map(t, m, "inbox"); in["available"] != true || in["enabled"] != false || in["total"] != float64(0) {
		t.Errorf("inbox : %v", in)
	}
	if j := part2map(t, m, "journal"); j["available"] != true || j["events"] != float64(0) {
		t.Errorf("journal : %v", j)
	}
	if out := e.mustRun(&fakePhone{}, nil, "about"); !strings.Contains(out, "migrée au prochain usage") {
		t.Error("mise à jour non signalée")
	}
	var v int
	if err := e.open().db.QueryRow(`SELECT version FROM schema_version`).Scan(&v); err != nil || v != len(migrations) {
		// e.open migrates: about itself must not have.
		t.Fatal(v, err)
	}
}

// A write transaction in progress (a send) does not block about.
func TestAboutDuringWrite(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	tx, err := st.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO setting (name, value) VALUES ('about.test', '1')`); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	m := decode(t, e.mustRun(&fakePhone{}, nil, "about", "--json"))
	if d := time.Since(start); d > 900*time.Millisecond {
		t.Errorf("about a attendu %v", d)
	}
	if db := part2map(t, m, "database"); db["available"] != true {
		t.Errorf("database : %v", db)
	}
}

// Only counts are shown: no number, SMS text nor contact name, even
// without --mask.
func TestAboutShowsNoPersonalData(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{}
	e.mustRun(f, nil, "contact", "add", "marqueurcontact", "+687000042")
	st := e.open()
	rows := []queuedRecipient{{recipient{Number: "+687000043"}, ""}}
	if _, err := st.enqueueMessage("m1", rows, "MARQUEURTEXTE", "gsm7", 1, low, e.clock.now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.insertReceived("AA", "1", "+687000044", e.clock.now(), "MARQUEURRECU"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"about"}, {"about", "--mask"}} {
		out := e.mustRun(f, nil, args...)
		for _, secret := range []string{"687", "MARQUEUR", "marqueur"} {
			if strings.Contains(out, secret) {
				t.Errorf("%v : %q visible dans %q", args, secret, out)
			}
		}
		if !strings.Contains(out, "1 · 1 non lus") {
			t.Errorf("%v : reçus absents de %q", args, out)
		}
	}
	t.Setenv("BSMS_MASK", "1")
	if out := e.mustRun(f, nil, "about"); !strings.Contains(out, maskedNote) {
		t.Errorf("BSMS_MASK : %q", out)
	}
}

// The desktop comes from the XDG variables only, whatever the desktop.
func TestDesktopSession(t *testing.T) {
	fakeAboutProbes(t)
	for _, c := range []struct {
		env           map[string]string
		desktop, sess string
	}{
		{map[string]string{"XDG_CURRENT_DESKTOP": "ubuntu:GNOME", "XDG_SESSION_TYPE": "wayland"}, "ubuntu/GNOME", "wayland"},
		{map[string]string{"XDG_CURRENT_DESKTOP": "KDE", "KDE_SESSION_VERSION": "6", "XDG_SESSION_TYPE": "wayland"}, "KDE Plasma 6", "wayland"},
		{map[string]string{"DESKTOP_SESSION": "xfce", "XDG_SESSION_TYPE": "X11"}, "xfce", "x11"},
		{map[string]string{"SSH_CONNECTION": "10.0.0.1 1 10.0.0.2 22", "XDG_SESSION_TYPE": "tty"}, "", "ssh"},
		{map[string]string{}, "", "tty"},
	} {
		probes.env = func(k string) string { return c.env[k] }
		if d, s := desktopSession(); d != c.desktop || s != c.sess {
			t.Errorf("%v : %q, %q ; attendu %q, %q", c.env, d, s, c.desktop, c.sess)
		}
	}
}

// Neither the login nor the machine name is shown: about is meant to be shared.
func TestAboutHidesLoginAndHost(t *testing.T) {
	e := newTestEnv(t)
	host, _ := os.Hostname()
	for _, args := range [][]string{{"about"}, {"about", "--json"}} {
		out := e.mustRun(&fakePhone{}, nil, args...)
		for _, secret := range []string{`"user"`, `"host"`, "@" + host, os.Getenv("USER") + "@"} {
			if strings.Contains(out, secret) {
				t.Errorf("%v : %q visible dans %q", args, secret, out)
			}
		}
	}
}

// about shows the calling code, the ISO 3166-1 alpha-3 country and the
// number of the phone in the format of its country, masked after its first
// two digits; --mask keeps only the country.
func TestAboutNumber(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{}
	e.mustRun(f, nil, "config", "set", "inbox.enabled", "false")
	if out := e.mustRun(f, nil, "about"); !strings.Contains(out, "numéro     non réglé : bsms config set phone.number") {
		t.Errorf("non réglé :\n%s", out)
	}
	e.mustRun(f, nil, "config", "set", "country", "+1")
	probes.zoneCountry = func() string { return "CA" }
	if out := e.mustRun(f, nil, "about"); !strings.Contains(out, "numéro     +1 · CAN\n") {
		t.Errorf("indicatif seul :\n%s", out)
	}
	e.mustRun(f, nil, "config", "set", "phone.number", "+687000042")
	out := e.mustRun(f, nil, "about")
	if !strings.Contains(out, "numéro     +687 · NCL · +687 00.••.••\n") || strings.Contains(out, "0042") {
		t.Errorf("numéro :\n%s", out)
	}
	if out := e.mustRun(f, nil, "about", "--mask"); !strings.Contains(out, "numéro     +687 · NCL\n") {
		t.Errorf("--mask :\n%s", out)
	}
	js := e.mustRun(f, nil, "about", "--json")
	if !strings.Contains(js, `"number":{"available":true,"country_code":"+687","iso3":"NCL","number":"+687 00.••.••"}`) ||
		strings.Contains(js, "0042") {
		t.Errorf("--json :\n%s", js)
	}
	if js := e.mustRun(f, nil, "about", "--json", "--mask"); strings.Contains(js, "00.••") {
		t.Errorf("--json --mask :\n%s", js)
	}
}
