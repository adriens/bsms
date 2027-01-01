package main

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"
)

const compatAddr = "AA:BB:CC:00:11:22"

// compatPhone is a reachable fake Samsung named name, with fictitious SMS.
func compatPhone(name string) *fakePhone {
	battery := 76
	d := device{Address: compatAddr, Name: name, Connected: true}
	f := &fakePhone{devices: []device{d}, folders: []string{"inbox", "outbox", "sent"},
		bt: &btInfo{Adapter: "hci0", Powered: true, Devices: []btDevice{{device: d, Battery: &battery,
			Modalias: "bluetooth:v0075p0100d0200", Class: 0x5a020c,
			UUIDs: []string{"00001132-0000-1000-8000-00805f9b34fb", "0000112f-0000-1000-8000-00805f9b34fb"}}}}}
	f.receive("+687000011", time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC), "texte-secret de Alice")
	f.receive("+687000012", time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC), "autre texte")
	return f
}

// compatQuery decodes the query of the link of a report.
func compatQuery(t *testing.T, link string) url.Values {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil || !strings.HasPrefix(link, "https://github.com/adriens/bsms/issues/new?") {
		t.Fatalf("lien invalide %q : %v", link, err)
	}
	return u.Query()
}

func compatJSON(t *testing.T, out string) compatReport {
	t.Helper()
	var r compatReport
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("JSON invalide %q : %v", out, err)
	}
	return r
}

func TestCompatReachable(t *testing.T) {
	t.Setenv("XDG_CURRENT_DESKTOP", "GNOME")
	f := compatPhone("Galaxy S23")
	out, errOut, code := runCLI(t, f, nil, "compat", "--model", "Galaxy S23", "--android", "Android 15", "--json")
	if code != 0 {
		t.Fatalf("code %d : %s", code, errOut)
	}
	r := compatJSON(t, out)
	for i, name := range []string{"devices", "check", "inbox"} {
		if r.Checks[i].Name != name || r.Checks[i].Result != compatOK {
			t.Errorf("vérification %d : %+v", i, r.Checks[i])
		}
	}
	if r.Checks[2].Count != 2 || r.Facts.Brand != "Samsung" || r.Facts.VendorID != "0x0075" ||
		r.Facts.DeviceType != "smartphone" || strings.Join(r.Facts.Profiles, ",") != "MAP,PBAP" ||
		*r.Facts.Battery != 76 || r.Facts.Distro != "Test OS 1.0" || r.Facts.Desktop != "GNOME" {
		t.Errorf("informations : %+v", r)
	}
	q := compatQuery(t, r.Link)
	for k, want := range map[string]string{
		"template": "compatibilite.yml", "marque": "Samsung", "modele": "Galaxy S23", "android": "Android 15",
		"devices": "Oui", "check": "OK", "distribution": "Test OS 1.0", "bureau": "GNOME",
		"title": "Compatibilité : Samsung Galaxy S23",
	} {
		if q.Get(k) != want {
			t.Errorf("%s = %q, attendu %q", k, q.Get(k), want)
		}
	}
	if q.Get("bsms") == "" || !strings.Contains(q.Get("rapport"), "profils : MAP, PBAP") ||
		!strings.Contains(q.Get("rapport"), "réception : lisible (2 messages)") || q.Has("details") ||
		q.Has("envoi") || q.Has("reglage") {
		t.Errorf("lien : %v", q)
	}
	f.assertNoEffect(t)

	out, _, code = runCLI(t, compatPhone("Galaxy S23"), nil, "compat", "--model", "Galaxy S23")
	for _, want := range []string{"✓ apparaît dans bsms devices", "OK (dossiers : inbox, outbox, sent)",
		"lisible (2 messages)", "Samsung (0x0075)", "bsms send", "https://github.com/adriens/bsms/issues/new?"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("texte sans %q (code %d) :\n%s", want, code, out)
		}
	}
}

func TestCompatQuestions(t *testing.T) {
	setInteractive(t, true)
	out, errOut, code := runCLI(t, compatPhone("Galaxy S23"), strings.NewReader("\nAndroid 15, One UI 7\n"), "compat", "--json")
	r := compatJSON(t, out)
	if code != 0 || r.Answers != (compatAnswers{"Samsung", "Galaxy S23", "Android 15, One UI 7"}) {
		t.Errorf("code %d, réponses %+v", code, r.Answers)
	}
	if strings.Contains(errOut, "Marque") || !strings.Contains(errOut, "[Galaxy S23]") {
		t.Errorf("questions : %q", errOut)
	}

	// Unknown maker (Broadcom): the brand is asked; answers are cleaned.
	f := compatPhone("Galaxy S23")
	f.bt.Devices[0].Modalias = "bluetooth:v000Fp1200d1436"
	long := strings.Repeat("x", 200)
	out, errOut, _ = runCLI(t, f, strings.NewReader("Fair\tphone\n"+long+"\n\n"), "compat", "--json")
	r = compatJSON(t, out)
	if !strings.Contains(errOut, "Marque du téléphone") || r.Answers.Brand != "Fair phone" ||
		len(r.Answers.Model) != compatAnswerMax || r.Facts.VendorID != "0x000F" || r.Facts.Brand != "" {
		t.Errorf("marque inconnue : %+v, %q", r, errOut)
	}
}

func TestCompatFailures(t *testing.T) {
	// Access refused: check failed with a reason without address, code 0.
	f := compatPhone("Galaxy S23")
	f.openErr = errors.New("obexd : session refusée pour " + compatAddr + " (/org/bluez/hci0/dev_AA_BB_CC_00_11_22)")
	out, _, code := runCLI(t, f, nil, "compat", "--json")
	r := compatJSON(t, out)
	if code != 0 || r.Checks[1].Result != compatFailed || r.Checks[2].Result != compatUntested ||
		!strings.Contains(r.Checks[1].Reason, "Accès aux messages") || strings.Contains(out, "AA:BB") ||
		strings.Contains(out, "AA_BB") || compatQuery(t, r.Link).Get("check") != "Échec" ||
		!strings.Contains(compatQuery(t, r.Link).Get("details"), "check : obexd") {
		t.Errorf("accès refusé : code %d\n%s", code, out)
	}

	// No phone, or BlueZ missing: devices Non, the rest untested, a link.
	for _, f := range []*fakePhone{{}, {devicesErr: errors.New("BlueZ : service absent")}} {
		out, _, code := runCLI(t, f, nil, "compat", "--json")
		r := compatJSON(t, out)
		q := compatQuery(t, r.Link)
		if code != 0 || r.Checks[0].Result != compatFailed || r.Checks[1].Result != compatUntested ||
			q.Get("devices") != "Non" || q.Get("check") != "Non testé" {
			t.Errorf("sans téléphone : code %d\n%s", code, out)
		}
	}
}

func TestCompatSeveralPhones(t *testing.T) {
	f := compatPhone("Galaxy S23")
	f.devices = append(f.devices, device{Address: "AA:BB:CC:00:11:33", Name: "Pixel"})
	if _, _, code := runCLI(t, f, nil, "compat"); code != 2 {
		t.Errorf("hors terminal : code %d, attendu 2", code)
	}
	setInteractive(t, true)
	out, errOut, code := runCLI(t, f, strings.NewReader("9\n1\nModèle\nAndroid\n"), "compat", "--json")
	r := compatJSON(t, out)
	if code != 0 || r.Checks[0].Result != compatOK || r.Facts.Brand != "Samsung" ||
		!strings.Contains(errOut, "2) Pixel") || strings.Contains(errOut, "00:11:33") {
		t.Errorf("choix : code %d, %q\n%s", code, errOut, out)
	}
}

func TestCompatLinkBounded(t *testing.T) {
	r := compatReport{Checks: []compatCheck{
		{Name: "devices", Result: compatOK},
		{Name: "check", Result: compatFailed, Reason: strings.Repeat("é", 5000)},
		{Name: "inbox", Result: compatUntested},
	}, Facts: compatFacts{Profiles: []string{strings.Repeat("P", 3000)}, Bsms: "0.21.0"},
		Answers: compatAnswers{Brand: "Samsung", Model: "Galaxy S23", Android: "Android 15"}}
	link := compatLink(r)
	q := compatQuery(t, link)
	if len(link) > compatLinkMax || q.Get("marque") != "Samsung" || q.Get("android") != "Android 15" ||
		!strings.Contains(q.Get("rapport"), "PPP") {
		t.Errorf("lien de %d caractères : %v", len(link), q)
	}
}

func TestCompatPrivacy(t *testing.T) {
	setInteractive(t, true)
	e := newTestEnv(t)
	probes.hostname = func() (string, error) { return "machine-secrete", nil }
	probes.username = func() string { return "utilisateur-secret" }
	f := compatPhone("Téléphone de Alice")
	out, errOut, code := e.run(f, strings.NewReader("Pixel 8a\nAndroid 15\n"), "compat", "--json")
	link, _ := url.QueryUnescape(compatJSON(t, out).Link)
	text, _, _ := e.run(compatPhone("Téléphone de Alice"), strings.NewReader("Pixel 8a\nAndroid 15\n"), "compat")
	for _, s := range []string{out, link, text} {
		for _, secret := range []string{"Alice", "AA:BB", "+687", "texte-secret", "autre texte", "machine-secrete", "utilisateur-secret"} {
			if code != 0 || strings.Contains(s, secret) {
				t.Errorf("%q dans la sortie (code %d) :\n%s", secret, code, s)
			}
		}
	}
	if !strings.Contains(errOut, "[Téléphone de Alice]") {
		t.Errorf("le nom n'est pas proposé : %q", errOut)
	}
	f.assertNoEffect(t)
}

func TestCompatDemoRefused(t *testing.T) {
	e := newTestEnv(t)
	markDemo(t, e)
	f := compatPhone("Galaxy S23")
	_, errOut, code := e.run(f, nil, "compat")
	if code != 1 || !strings.Contains(errOut, errDemoStore.Error()) || f.opened != 0 {
		t.Errorf("base de démo : code %d, ouvertures %d, %q", code, f.opened, errOut)
	}
}

func TestCompatNonInteractive(t *testing.T) {
	out, errOut, code := runCLI(t, compatPhone("Galaxy S23"), nil, "compat", "--json")
	r := compatJSON(t, out)
	q := compatQuery(t, r.Link)
	if code != 0 || errOut != "" || r.Answers.Model != "" || r.Answers.Android != "" || q.Has("modele") ||
		q.Get("marque") != "Samsung" || strings.Count(out, `"checks"`) != 1 {
		t.Errorf("code %d, %q\n%s", code, errOut, out)
	}
}
