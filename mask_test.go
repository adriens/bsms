package main

import (
	"strings"
	"testing"
	"time"
)

func TestMaskRules(t *testing.T) {
	tests := []struct {
		name string
		rule func(string) string
		in   string
		want string
	}{
		{"numéro +687", maskNumber, "+687000012", "+687 •••• 12"},
		{"numéro +33", maskNumber, "+33600000042", "+33 •••• 42"},
		{"numéro +1", maskNumber, "+15550000099", "+1 •••• 99"},
		{"numéro +7", maskNumber, "+70000000077", "+7 •••• 77"},
		{"numéro local", maskNumber, "36000012", "•••• 12"},
		{"numéro court", maskNumber, "3615", "•••• 15"},
		{"trop court", maskNumber, "+68712", "+687 ••••"},
		{"vide", maskNumber, "", ""},
		{"nom de famille", maskLastName, "Dupont", "D."},
		{"particules", maskLastName, "de la Fontaine", "F."},
		{"élision", maskLastName, "d'Artagnan", "A."},
		{"composé", maskLastName, "Martin-Dubois", "M."},
		{"minuscule", maskLastName, "éluard", "É."},
		{"e-mail", maskEmail, "marie@example.nc", "m•••@•••.nc"},
		{"e-mail sans point", maskEmail, "marie@localhost", "m•••@•••"},
		{"pas un e-mail", maskEmail, "marie", "•••"},
		{"secret", maskSecret, "CRM-0001", "•••"},
		{"secret vide", maskSecret, "", ""},
		{"MAC", maskMAC, "AA:BB:CC:DD:EE:FF", "AA:BB:CC:••:••:••"},
		{"texte 20", maskText, "12345678901234567890", "12345678901234567890"},
		{"texte 21 accentué", maskText, "Réunion à 14h, salle 3", "Réunion à 14h, salle…"},
		{"texte emoji", maskText, "😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀", "😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀…"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.rule(tt.in); got != tt.want {
				t.Errorf("%q → %q, attendu %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestMaskLabel(t *testing.T) {
	for in, want := range map[string]string{
		"Marie Dupont":        "Marie D.",
		"Jean de la Fontaine": "Jean d. l. F.",
		"Marie":               "Marie",
		"marie":               "marie", // alias
	} {
		if got := maskLabel(in, "marie"); got != want {
			t.Errorf("%q → %q, attendu %q", in, got, want)
		}
	}
}

func TestScrubNumbers(t *testing.T) {
	for in, want := range map[string]string{
		`numéro invalide : "+687000012"`:            `numéro invalide : "+687 •••• 12"`,
		"Marie (+687 00 00 12) refuse les SMS":      "Marie (+687 •••• 12) refuse les SMS",
		"téléphone AA:BB:CC:DD:EE:FF injoignable":   "téléphone AA:BB:CC:••:••:•• injoignable",
		"SMS #1234567 expiré le 2027-01-01 à 15:04": "SMS #1234567 expiré le 2027-01-01 à 15:04",
		"code 42, 3 SMS":                            "code 42, 3 SMS",
		"CRM-000123456":                             "CRM-000123456",
	} {
		if got := scrubNumbers(in); got != want {
			t.Errorf("%q → %q, attendu %q", in, got, want)
		}
	}
}

func TestDisplayOff(t *testing.T) {
	var d display
	name := "Marie Dupont"
	r := recipient{Alias: "marie", Name: &name, Number: "+687000012"}
	for _, got := range []string{d.label(name, "marie"), d.lastName(name), d.number(name), d.email(name),
		d.secret(name), d.mac(name), d.text(name + " et sa famille au complet"), d.scrub(name + " +687000012")} {
		if got != name && got != name+" et sa famille au complet" && got != name+" +687000012" {
			t.Errorf("valeur modifiée sans masque : %q", got)
		}
	}
	if d.recipient(r) != r.label() {
		t.Errorf("destinataire modifié sans masque : %q", d.recipient(r))
	}
	if got := (display{true}).recipient(r); got != "Marie D. (+687 •••• 12)" {
		t.Errorf("destinataire masqué : %q", got)
	}
}

func TestParseMask(t *testing.T) {
	for in, want := range map[string]bool{"": false, "1": true, "true": true, "0": false, "false": false} {
		if got, err := parseMask(in); err != nil || got != want {
			t.Errorf("%q → %v, %v", in, got, err)
		}
	}
	if _, err := parseMask("peut-être"); exitCode(err) != 2 {
		t.Errorf("valeur invalide : %v", err)
	}
}

// seedMasked adds a fictitious contact with every personal field, in group
// equipe, and returns the values that must never appear masked.
func seedMasked(e *testEnv, f *fakePhone) []string {
	e.mustRun(f, nil, "contact", "add", "marie", "+687000012", "--first-name", "Marie", "--last-name", "Dupont",
		"--email", "marie@example.nc", "--client-id", "CRM-0001", "--organization", "Exemple SARL",
		"--title", "Gérante", "--birthday", "1990-05-01", "--note", "note privée")
	e.mustRun(f, nil, "group", "create", "equipe", "marie")
	return []string{"Dupont", "687000012", "marie@", "CRM-0001", "Exemple SARL", "Gérante", "1990-05-01", "note privée"}
}

func wantMasked(t *testing.T, what, out string, secrets []string) {
	t.Helper()
	for _, s := range secrets {
		if strings.Contains(out, s) {
			t.Errorf("%s : %q visible en mode masqué :\n%s", what, s, out)
		}
	}
}

func TestMaskedCLI(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	secrets := seedMasked(e, f)
	if out := e.mustRun(f, nil, "contact", "list"); !strings.Contains(out, "Marie Dupont") || !strings.Contains(out, "+687000012") {
		t.Fatalf("sans masque, la liste doit être complète :\n%s", out)
	}

	t.Setenv("BSMS_MASK", "1")
	for _, args := range [][]string{{"contact", "list"}, {"contact", "show", "marie"}, {"group", "show", "equipe"}} {
		out := e.mustRun(f, nil, args...)
		wantMasked(t, strings.Join(args, " "), out, secrets)
		if !strings.Contains(out, "marie") || !strings.Contains(out, "+687 •••• 12") {
			t.Errorf("%q : alias ou numéro masqué absent :\n%s", args, out)
		}
	}
	if out := e.mustRun(f, nil, "contact", "add", "paul", "+687000013", "--first-name", "Paul", "--last-name", "Martin"); strings.Contains(out, "Martin") || strings.Contains(out, "687000013") || !strings.Contains(out, "Paul M. (+687 •••• 13)") {
		t.Errorf("contact add masqué : %s", out)
	}
	out := e.mustRun(f, nil, "contact", "show", "marie")
	for _, want := range []string{"Marie D.", "D.", "m•••@•••.nc", "•••", "equipe"} {
		if !strings.Contains(out, want) {
			t.Errorf("contact show sans %q :\n%s", want, out)
		}
	}

	out, errOut, code := e.run(f, nil, "send", "marie", "Rendez-vous demain à 10 h pour la réunion")
	if code != 0 || len(f.sent) != 1 || f.sent[0] != "+687000012|Rendez-vous demain à 10 h pour la réunion" {
		t.Fatalf("envoi masqué : code %d, envoyé %q, %s", code, f.sent, errOut)
	}
	wantMasked(t, "send", out+errOut, secrets)
	if !strings.Contains(out, "Marie D. (+687 •••• 12)") {
		t.Errorf("confirmation d'envoi : %s", out)
	}

	e.mustRun(f, nil, "send", "--queue", "--no-poll", "marie", "Un texte de plus de vingt caractères")
	for _, args := range [][]string{{"queue", "list"}, {"queue", "history"}} {
		wantMasked(t, strings.Join(args, " "), e.mustRun(f, nil, args...), secrets)
	}

	out, errOut, _ = e.run(f, nil, "contact", "show", "marie", "--json")
	if !strings.Contains(out, "+687000012") || !strings.Contains(out, "Dupont") ||
		!strings.Contains(errOut, "la sortie JSON reste complète") {
		t.Errorf("JSON masqué : %s / %s", out, errOut)
	}

	e.mustRun(f, nil, "--mask=false", "contact", "edit", "marie", "--sms-opt-out")
	_, errOut, code = e.run(f, nil, "send", "marie", "test")
	if code != 1 || !strings.Contains(errOut, "Marie D. (+687 •••• 12)") {
		t.Errorf("erreur de refus masquée : code %d, %s", code, errOut)
	}
	wantMasked(t, "erreur", errOut, secrets)

	out = e.mustRun(f, nil, "devices")
	if strings.Contains(out, onePhone[0].Address) || !strings.Contains(out, maskMAC(onePhone[0].Address)) {
		t.Errorf("devices : adresse non masquée :\n%s", out)
	}

	if out := e.mustRun(f, nil, "--mask=false", "contact", "list"); !strings.Contains(out, "Marie Dupont") {
		t.Errorf("--mask=false doit l'emporter sur BSMS_MASK :\n%s", out)
	}
	if out := e.mustRun(f, nil, "version"); !strings.Contains(out, "affichage") || !strings.Contains(out, "masqué") {
		t.Errorf("version sans indicateur :\n%s", out)
	}
	if out := e.mustRun(f, nil, "version", "--json"); !strings.Contains(out, `"masked":true`) {
		t.Errorf("version --json sans masked :\n%s", out)
	}

	t.Setenv("BSMS_MASK", "peut-être")
	if _, errOut, code := e.run(f, nil, "contact", "list"); code != 2 || !strings.Contains(errOut, "BSMS_MASK invalide") {
		t.Errorf("BSMS_MASK invalide : code %d, %s", code, errOut)
	}
	t.Setenv("BSMS_MASK", "")
	if out := e.mustRun(f, nil, "version", "--json"); strings.Contains(out, "masked") {
		t.Errorf("version --json sans masque : %s", out)
	}
}

func TestMaskedTUI(t *testing.T) {
	tt := newBookTUI(t)
	tt.wantScreen("Fictive", "+687000001")
	tt.press("m")
	tt.wantScreen("● masqué", "Jeanne F.", "+687 •••• 01")
	wantMasked(t, "console", tt.screen(), []string{"Fictive", "+687000001", "CRM-0001", "Exemple"})
	tt.pick("jeanne")
	tt.press("enter")
	wantMasked(t, "fiche", tt.screen(), []string{"Fictive", "+687000001", "CRM-0001", "jeanne@"})
	tt.press("esc")
	for _, k := range []string{"a", "e", "x", "delete"} {
		tt.press(k)
		if tt.form != nil || tt.overlay != overlayNone {
			t.Fatalf("%s ne doit rien ouvrir en mode masqué", k)
		}
		tt.wantStatus(maskBlockedHint)
	}
	tt.press("/", "m", "esc")
	if !tt.show.masked {
		t.Fatal("m tapé dans le filtre ne doit pas basculer le masquage")
	}
	tt.press("m")
	tt.wantScreen("Fictive", "+687000001")
	if strings.Contains(tt.screen(), "● masqué") {
		t.Fatal("indicateur encore visible après la bascule")
	}
}

func TestMaskedWeb(t *testing.T) {
	at := newWebTest(t)
	now := at.st.now()
	at.st.enqueue("+687000002", "texte", "gsm7", 1, low, now.Add(time.Hour))
	at.st.record(event{Event: "rejected", ID: 1, Priority: "low", Cause: "numéro +687000002 refusé"})
	// The journal never keeps a number (SC-004): masked or not, the feed shows none.
	_, _, w := at.do("GET", "/dashboard", nil, htmlAccept)
	if body := w.Body.String(); strings.Contains(body, "● masqué") || strings.Contains(body, "687000002") ||
		!strings.Contains(body, "687 •••• 02 refusé") {
		t.Fatal("sans masque, le fil doit montrer la cause consignée, sans numéro")
	}
	if code, _, _ := at.do("POST", "/messages", map[string]any{"textMessage": map[string]any{"text": "api"}, "phoneNumbers": []string{"+687000002"}}); code != 202 {
		t.Fatalf("POST : %d", code)
	}
	code, _, rec := at.do("GET", "/messages", nil)
	apiBefore := rec.Body.String()
	if code != 200 || !strings.Contains(apiBefore, "+687000002") {
		t.Fatalf("API : %d %v", code, apiBefore)
	}

	at.api.masked = true
	_, _, w = at.do("GET", "/dashboard", nil, htmlAccept)
	body := w.Body.String()
	if !strings.Contains(body, "● masqué") || strings.Contains(body, "687000002") || !strings.Contains(body, "687 •••• 02 refusé") {
		t.Errorf("tableau de bord masqué :\n%s", body)
	}
	if _, _, rec := at.do("GET", "/messages", nil); rec.Body.String() != apiBefore {
		t.Errorf("l'API doit rester complète : %s", apiBefore)
	}
}
