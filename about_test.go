package main

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestVersionAndAbout(t *testing.T) {
	defer func(v string) { version = v }(version)
	version = "v1.2.3"

	out, _, code := runCLI(t, &fakePhone{}, nil, "version")
	if code != 0 || !strings.HasPrefix(out, "bsms 1.2.3\n") {
		t.Errorf("version : code %d, %q", code, out)
	}
	for _, want := range []string{repoURL, "\nversion         1.2.3\n", "\ncompilateur     gc\n", "\nplateforme      "} {
		if !strings.Contains(out, want) {
			t.Errorf("version : %q absent de %q", want, out)
		}
	}
	out, _, _ = runCLI(t, &fakePhone{}, nil, "version", "--json")
	if m := decode(t, out); m["version"] != "1.2.3" || m["compiler"] != "gc" || m["os"] == "" || m["license"] != nil {
		t.Errorf("version --json : %v", m)
	}

	out, _, code = runCLI(t, &fakePhone{}, nil, "about")
	for _, want := range []string{"v1.2.3", "github.com/adriens/bsms", "adriens/tap/bsms", "rastadidi/bsms",
		"licence    " + licenseNote, "interfaces " + interfacesNote, "bsms@linux", "Test OS 1.0 · noyau 7.0.0-test", "bureau     aucun · console", "obexd actif (bus de session)"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("about : code %d, %q absent de %q", code, want, out)
		}
	}
	if strings.Contains(out, "\x1b") {
		t.Errorf("séquence d'échappement hors terminal : %q", out)
	}

	out, _, _ = runCLI(t, &fakePhone{}, nil, "about", "--json")
	m := decode(t, out)
	b := currentBuild()
	for k, want := range map[string]any{"name": "bsms", "version": "1.2.3", "repository": repoURL, "go": b.Go,
		"compiler": b.Compiler, "os": b.OS, "arch": b.Arch, "homebrew": brewCask, "docker": dockerRepo, "license": licenseID} {
		if m[k] != want {
			t.Errorf("about --json %s = %v, attendu %v", k, m[k], want)
		}
	}
	for _, k := range []string{"system", "bluetooth", "obex", "dbus", "phone", "database", "queue", "inbox", "serve", "journal"} {
		if _, ok := part2map(t, m, k)["available"]; !ok {
			t.Errorf("%s sans available : %v", k, m[k])
		}
	}

	version = ""
	out, _, _ = runCLI(t, &fakePhone{}, nil, "about")
	if !strings.Contains(out, "bsms       dev ·") || strings.Contains(out, "vdev") {
		t.Errorf("about sans version : %q", out)
	}
}

func fullSnapshot() snapshot {
	battery := 76
	since := time.Date(2027, 1, 1, 11, 0, 0, 0, time.UTC)
	last := time.Date(2027, 1, 1, 12, 57, 0, 0, time.UTC)
	b := currentBuild()
	b.Version, b.Commit = "0.20.0", "a1b2c3d"
	return snapshot{buildInfo: b, License: licenseID,
		System:    okPart(sysInfo{Distro: "Ubuntu 26.04.1 LTS", DistroID: "ubuntu", DistroVersion: "26.04", Kernel: "7.0.0-56-generic", Desktop: "KDE Plasma 6", Session: "wayland"}),
		Bluetooth: okPart(btStack{Stack: "BlueZ", Version: "5.85", Adapter: "hci0", Powered: true}),
		Obex:      okPart(obexInfo{Activatable: true}),
		DBus:      okPart(dbusInfo{SystemBus: true, SessionBus: true, Daemon: "dbus-daemon", Version: "1.16.2", Godbus: "v5.2.4"}),
		Phone:     okPart(phoneInfo{Name: "Pixel de test", Address: "00:11:22:33:44:55", Connected: true, Battery: &battery, Others: 1}),
		Database:  okPart(dbInfo{Path: "/srv/bsms/bsms.db", Size: 2202009, Schema: 5, Demo: true}),
		Queue:     okPart(queueInfo{Name: "default", Pending: 3}),
		Inbox:     okPart(inboxInfo{Total: 12, Unread: 2}),
		Serve:     okPart(serveInfo{Running: true, Port: 8080, Since: &since}),
		Journal:   okPart(journalInfo{Events: 2149, LastSeq: 2149, LastEvent: "sent", LastAt: &last}),
		Network: okPart(networkInfo{Enabled: true, networkState: &networkState{Service: true, Signal: 4,
			Operator: "Démo Télécom", At: instant{last.Add(time.Minute)}}}),
		Number: okPart(numberInfo{CountryCode: "+687", ISO3: "NCL", Number: "+687 00.••.••"}),
		Audio: okPart(audioStack{Server: "PipeWire", ServerVersion: "1.6.2", Manager: "WirePlumber", ManagerVersion: "0.5.13",
			Handsfree: handsfreeFree}),
	}
}

func TestRenderAbout(t *testing.T) {
	now := time.Date(2027, 1, 1, 13, 0, 0, 0, time.UTC)
	s := fullSnapshot()
	keys := []string{"bsms", "interfaces", "système", "bureau", "bluetooth", "obex", "d-bus", "godbus", "téléphone", "numéro", "réseau", "audio", "base", "file", "reçus",
		"service", "journal", "licence", "liens"}
	for _, width := range []int{40, 59, 60, 80, 200} {
		for _, colored := range []bool{false, true} {
			out := renderAbout(s, width, display{}, newStyles(true), colored, now)
			plain := ansi.Strip(out)
			if !colored && plain != out {
				t.Errorf("%d colonnes : séquences d'échappement sans couleur", width)
			}
			for _, l := range strings.Split(out, "\n") {
				if w := ansi.StringWidth(l); w > width {
					t.Errorf("%d colonnes : ligne de %d : %q", width, w, ansi.Strip(l))
				}
			}
			at := 0
			for _, k := range keys {
				i := strings.Index(plain[at:], " "+k+" ")
				if i < 0 {
					t.Errorf("%d colonnes : %q absent ou mal placé dans %q", width, k, plain)
					break
				}
				at += i
			}
			if strings.Contains(plain, "███ ███") != colored {
				t.Errorf("%d colonnes : palette (couleur %v)", width, colored)
			}
			narrow := strings.HasPrefix(plain, "   ┃╲")
			if narrow != (width < 60) {
				t.Errorf("%d colonnes : logo compact %v : %q", width, narrow, plain)
			}
		}
	}

	out := renderAbout(s, 200, display{}, styles{}, false, now)
	for _, want := range []string{
		"bsms@ubuntu\n", "───────────\n",
		"bureau     KDE Plasma 6 · Wayland",
		"bsms       v0.20.0 · a1b2c3d · ",
		"bluetooth  BlueZ 5.85 · hci0 allumé",
		"obex       obexd démarrable à la demande",
		"téléphone  Pixel de test · connecté · ▕████░▏╸ 76 % · +1 autres",
		"numéro     +687 · NCL · +687 00.••.••",
		"réseau     Démo Télécom · ▂▄▆█ 4/5 · il y a 2 min",
		"audio      PipeWire 1.6.2 · WirePlumber 0.5.13 · mains-libres libre",
		"base       2,1 Mo · schéma 5 · démo · migrée au prochain usage · /srv/bsms/bsms.db",
		"file       3 en attente · 0 en échec",
		"reçus      12 · 2 non lus · relève désactivée (bsms config set inbox.enabled true)",
		"service    en marche · 127.0.0.1:8080 · depuis 2 h",
		"journal    2 149 événements · dernier : envoyé il y a 3 min",
		"liens      github.com/adriens/bsms\n",
		"           brew install --cask adriens/tap/bsms\n",
		"           docker pull rastadidi/bsms",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("%q absent de\n%s", want, out)
		}
	}
	if out := renderAbout(s, 80, display{}, styles{}, false, now); !strings.Contains(out, "…") {
		t.Errorf("valeur longue non tronquée à 80 colonnes :\n%s", out)
	}

	s.System = noPart[sysInfo](reasonLate)
	s.Database = noPart[dbInfo](reasonBadDB)
	s.Queue = noPart[queueInfo](reasonBadDB)
	out = renderAbout(s, 200, display{masked: true}, styles{}, false, now)
	for _, want := range []string{"bsms@linux\n", "système    —", "bureau     —", "base       base illisible", "file       —", "réseau     —", "téléphone  téléphone masqué"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q absent de\n%s", want, out)
		}
	}
}

func TestNetworkRow(t *testing.T) {
	now := time.Date(2027, 1, 1, 13, 0, 0, 0, time.UTC)
	at := func(ago time.Duration) instant { return instant{now.Add(-ago)} }
	for _, c := range []struct {
		n    networkInfo
		want string
	}{
		{networkInfo{Enabled: true, networkState: &networkState{Service: true, Signal: 3, Roaming: true, Operator: "Opérateur", At: at(time.Minute)}},
			"Opérateur · ▂▄▆_ 3/5 · itinérance · il y a 1 min"},
		{networkInfo{Enabled: true, networkState: &networkState{At: at(4 * time.Minute)}}, "pas de réseau · il y a 4 min"},
		{networkInfo{Enabled: true, Stale: true, networkState: &networkState{Service: true, Signal: 4, Operator: "Opérateur", At: at(3 * time.Hour)}},
			"Opérateur · ▂▄▆█ 4/5 · ancien : il y a 3 h"},
		{networkInfo{Enabled: true}, "lance bsms serve pour relever le réseau"},
		{networkInfo{Enabled: true, Reason: netReserved, networkState: &networkState{Service: true, At: at(time.Hour)}},
			"indisponible : profil mains-libres réservé (bsms setup)"},
		{networkInfo{Enabled: true, Reason: netRefused}, "indisponible : le téléphone refuse (Réglages → Bluetooth → appels)"},
		{networkInfo{Reason: netRefused}, "relevé désactivé (bsms config set network.enabled true)"},
	} {
		if got := networkRow(c.n, now); got != c.want {
			t.Errorf("%+v : %q, attendu %q", c.n, got, c.want)
		}
	}
	// --mask hides the phone, not the operator.
	out := renderAbout(fullSnapshot(), 200, display{masked: true}, styles{}, false, now)
	if !strings.Contains(out, "réseau     Démo Télécom") {
		t.Errorf("opérateur masqué :\n%s", out)
	}
}

func TestBatteryGauge(t *testing.T) {
	plain := func(_ lipgloss.Style, s string) string { return s }
	for pct, want := range map[int]string{0: "▕░░░░░▏╸", 3: "▕█░░░░▏╸", 49: "▕██░░░▏╸", 76: "▕████░▏╸", 100: "▕█████▏╸", 140: "▕█████▏╸"} {
		if got := batteryGauge(pct, plain); got != want {
			t.Errorf("batteryGauge(%d) = %q, attendu %q", pct, got, want)
		}
	}
}

func TestFrenchNumbers(t *testing.T) {
	for n, want := range map[int64]string{0: "0 o", 1023: "1023 o", 1536: "1,5 Ko", 2202009: "2,1 Mo", 3 << 30: "3,0 Go"} {
		if got := frenchSize(n); got != want {
			t.Errorf("frenchSize(%d) = %q, attendu %q", n, got, want)
		}
	}
	for n, want := range map[int]string{0: "0", 999: "999", 2149: "2 149", 1234567: "1 234 567", -1000: "-1 000"} {
		if got := thousands(n); got != want {
			t.Errorf("thousands(%d) = %q, attendu %q", n, got, want)
		}
	}
}

func TestAboutAnim(t *testing.T) {
	ready := make(chan struct{})
	var m tea.Model = newAboutAnim("1.2.3", ready)
	if s := m.(aboutAnim).scene(); !strings.Contains(s, "◖ v1.2.3 ◗") || !strings.Contains(s, "envoi") {
		t.Errorf("départ : %q", s)
	}
	m, _ = m.Update(tea.BackgroundColorMsg{})

	// Ready at once: the bubble arrives after animMin frames, not before.
	m, _ = m.Update(animReadyMsg{})
	var cmd tea.Cmd
	for i := 1; i < animMin; i++ {
		m, cmd = m.Update(animTickMsg{})
	}
	if s := m.(aboutAnim).scene(); strings.Contains(s, "livré") || cmd == nil {
		t.Errorf("arrivée avant %d images : %q", animMin, s)
	}
	m, _ = m.Update(animTickMsg{})
	if s := m.(aboutAnim).scene(); !strings.Contains(s, "livré") {
		t.Errorf("arrivée : %q", s)
	}
	for i := 0; i < animHold; i++ {
		m, _ = m.Update(animTickMsg{})
	}
	if !m.(aboutAnim).done || m.View().Content != "" {
		t.Error("l'animation ne se termine pas")
	}

	// Never ready: it stops at animMax anyway.
	m = newAboutAnim("1.2.3", make(chan struct{}))
	for i := 0; i < animMax; i++ {
		m, _ = m.Update(animTickMsg{})
	}
	if !m.(aboutAnim).done {
		t.Errorf("l'animation dépasse %d images", animMax)
	}

	m, _ = newAboutAnim("1.2.3", ready).Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if !m.(aboutAnim).done {
		t.Error("une touche ne saute pas l'animation")
	}
}
