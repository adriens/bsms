package main

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// seedBook fills a fictitious address book: 3 contacts, 1 refusal, 2 groups.
func seedBook(t *testing.T, st *store) {
	t.Helper()
	if err := st.setSetting("country", "+687"); err != nil {
		t.Fatal(err)
	}
	add := func(in contactInput) {
		if _, _, err := st.addContact(in, nil); err != nil {
			t.Fatal(err)
		}
	}
	yes := true
	add(contactInput{Alias: strPtr("jeanne"), Number: strPtr("+687000001"), FirstName: strPtr("Jeanne"),
		LastName: strPtr("Fictive"), ClientID: strPtr("CRM-0001"), Email: strPtr("jeanne@example.nc")})
	add(contactInput{Alias: strPtr("jean"), Number: strPtr("+687000002"), DisplayName: strPtr("Jean Exemple"), OptOut: &yes})
	add(contactInput{Alias: strPtr("marie"), Number: strPtr("+687000003"), Organization: strPtr("Exemple SARL")})
	if _, err := st.createGroup("famille", "", []string{"jeanne", "marie"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.createGroup("equipe", "les collègues", nil); err != nil {
		t.Fatal(err)
	}
}

func newBookTUI(t *testing.T) *testTUI {
	t.Helper()
	e := newTestEnv(t)
	seedBook(t, e.open())
	tt := newTestTUI(t, e)
	tt.press("4")
	return tt
}

// pick selects the row of the contact or group name in the current view.
func (tt *testTUI) pick(name string) {
	tt.t.Helper()
	v := tt.view()
	for i := range v.len() {
		if (v.kind == viewContacts && v.contacts[i].Alias == name) || (v.kind == viewGroups && v.groups[i].Name == name) {
			v.cursor = i
			return
		}
	}
	tt.t.Fatalf("%s absent de la vue", name)
}

func TestTUITabs(t *testing.T) {
	tt := newBookTUI(t)
	tt.wantScreen("4 contacts", "5 groupes", "3 contacts · 1 refus · 2 groupes")
	for _, c := range []struct{ keys []string }{{[]string{"5"}}, {[]string{"1"}}, {[]string{":", "contacts", "enter"}},
		{[]string{":", "groups", "enter"}}, {[]string{":", "contact", "enter"}}} {
		tt.press(c.keys...)
	}
	if tt.cur != viewContacts {
		t.Fatalf("vue %s", tt.cur)
	}
	tt.press("/", "marie", "enter", "5")
	if tt.views[viewGroups].filter != "" || tt.views[viewContacts].filter != "marie" {
		t.Fatal("le filtre doit être propre à chaque onglet")
	}
	tt.press("4", "c")
	if tt.overlay != overlayNone {
		t.Fatal("c ne doit rien ouvrir dans l'onglet contacts")
	}
	tt.wantStatus("sans effet dans l'onglet contacts")
	tt.press("5", "o")
	tt.wantStatus("sans effet dans l'onglet groupes")
}

func TestTUIInput(t *testing.T) {
	in := newInput("Jéane")
	in.key(tea.KeyPressMsg{Code: tea.KeyLeft})
	in.key(tea.KeyPressMsg{Code: tea.KeyLeft})
	in.key(tea.KeyPressMsg{Code: 'n', Text: "n"})
	if in.value() != "Jéanne" {
		t.Fatalf("insertion au milieu : %q", in.value())
	}
	in.key(tea.KeyPressMsg{Code: tea.KeyBackspace})
	in.key(tea.KeyPressMsg{Code: tea.KeyDelete})
	if in.value() != "Jéae" {
		t.Fatalf("effacement : %q", in.value())
	}
	in.key(tea.KeyPressMsg{Code: tea.KeyEnd})
	in.insert("\x1b[2J🙂\n")
	if in.value() != "Jéae [2J🙂 " {
		t.Fatalf("contrôles : %q", in.value())
	}
	in.key(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	if in.value() != "" || in.pos != 0 {
		t.Fatalf("Ctrl-U : %q", in.value())
	}
}

func TestTUIContactsList(t *testing.T) {
	tt := newBookTUI(t)
	tt.wantScreen("NOM", "ALIAS", "NUMÉRO", "CLIENT", "GROUPES", "REFUS", "Jeanne Fictive", "Jean Exemple", "refus", "1/3")
	s := tt.screen()
	if strings.Index(s, "jean ") > strings.Index(s, "jeanne") || strings.Index(s, "jeanne") > strings.Index(s, "marie") {
		t.Fatalf("ordre de contact list attendu :\n%s", s)
	}
	for _, f := range []string{"CRM-0001", "SARL", "000003", "Fictive"} {
		tt.press("/", "ctrl+u", f, "enter")
		if v := tt.view(); len(v.contacts) != 1 {
			t.Fatalf("filtre %s : %d contacts", f, len(v.contacts))
		}
	}
	tt.press("/", "ctrl+u", "CRM-0001", "enter", "enter")
	tt.wantScreen("contacts › jeanne", "identifiant client", "CRM-0001", "jeanne@example.nc", "famille", "créé", "modifié")
	if strings.Contains(tt.screen(), "anniversaire") {
		t.Fatal("seuls les champs renseignés")
	}
	tt.press("esc", "esc")
	tt.pick("jean")
	tt.press("enter")
	tt.wantScreen("refus des SMS", "oui (depuis le 2026-12-3")

	tt.press("esc", "5")
	tt.wantScreen("GROUPE", "MEMBRES", "DESCRIPTION", "les collègues", "famille")

	other := tt.e.open()
	if _, _, err := other.addContact(contactInput{Alias: strPtr("paul"), Number: strPtr("+687000004")}, nil); err != nil {
		t.Fatal(err)
	}
	tt.press("4")
	tt.tick()
	tt.wantScreen("paul", "4 contacts")
}

func TestTUIEmptyBook(t *testing.T) {
	tt := newTestTUI(t, newTestEnv(t))
	tt.press("4")
	tt.wantScreen("carnet vide : a ajoute un contact, ou bsms contact import <fichier.vcf>", "0 contact · 0 refus · 0 groupe")
	tt.press("x", "delete", "e")
	if tt.overlay != overlayNone || tt.form != nil {
		t.Fatal("aucune action sur un carnet vide")
	}
}

func TestContactConsoleRefusals(t *testing.T) {
	old := tuiTerminal
	t.Cleanup(func() { tuiTerminal = old })
	for _, c := range []struct {
		args     []string
		terminal bool
		want     string
	}{
		{[]string{"contact", "console"}, false, "bsms contact console demande un terminal interactif : utilise bsms contact add, edit, rm, list et bsms group"},
		{[]string{"contact", "tui", "--json"}, true, `"error"`},
		{[]string{"contact", "console", "--verbose"}, true, "--verbose n'est pas disponible avec bsms contact console"},
	} {
		tuiTerminal = func(io.Reader, io.Writer) bool { return c.terminal }
		out, errOut, code := newTestEnv(t).run(&fakePhone{devices: onePhone}, nil, c.args...)
		if code != 2 || !strings.Contains(out+errOut, c.want) {
			t.Errorf("%v : code %d, sortie %q %q", c.args, code, out, errOut)
		}
	}
}

func TestTUIContactAdd(t *testing.T) {
	tt := newBookTUI(t)
	tt.press("a", "paul", "tab", "00687000004")
	tt.wantScreen("nouveau contact", "→ +687000004", "Autres champs", "[ ] refuse les SMS")
	tt.press("tab", "Paul", "tab", "Exemple")
	tt.wantScreen("→ Paul Exemple")
	tt.press("ctrl+s")
	tt.wantStatus("paul ajouté (+687000004)")
	if tt.form != nil {
		t.Fatal("le formulaire doit se fermer")
	}
	c, err := tt.st.getContact("paul")
	if err != nil || deref(c.FirstName) != "Paul" || c.Number != "+687000004" {
		t.Fatalf("%+v %v", c, err)
	}
	if v := tt.view(); v.contacts[v.cursor].Alias != "paul" {
		t.Fatal("le contact ajouté doit être sélectionné")
	}
}

// formErr types value in the field key of a new contact form and returns the
// error shown once the field is left.
func formErr(tt *testTUI, key, value string) string {
	tt.press("esc", "o", "esc")
	tt.status = ""
	tt.press("a", "zoe", "tab", "+687000009")
	f := tt.form
	for f.fields[f.focus].key != key {
		tt.press("tab")
	}
	tt.press(value, "tab")
	return f.field(key).err
}

func TestTUIContactValidation(t *testing.T) {
	tt := newBookTUI(t)
	e := tt.e
	for _, c := range []struct{ key, value, flag string }{
		{"email", "jeanne@exemple", "--email"},
		{"birthday", "2026-02-30", "--birthday"},
		{"language", "pas une langue", "--language"},
		{"client_id", "CRM-0001", "--client-id"},
		{"first_name", strings.Repeat("a", 101), "--first-name"},
	} {
		got := formErr(tt, c.key, c.value)
		_, errOut, code := e.run(&fakePhone{devices: onePhone}, nil, "contact", "add", "zoe", "+687000009", c.flag+"="+c.value)
		if got == "" || code == 0 || !strings.Contains(errOut, got) {
			t.Errorf("%s : formulaire %q, CLI %q", c.key, got, errOut)
		}
	}
	for _, c := range []struct{ value, want string }{{"famille", "alias déjà utilisé : famille (groupe)"}, {"a b", "alias"}} {
		tt.press("esc", "o", "a", c.value, "tab")
		if err := tt.form.field("alias").err; !strings.Contains(err, c.want) {
			t.Errorf("alias %q : %q", c.value, err)
		}
	}
	tt.press("esc", "o", "a", "zoe", "tab", "+687000009")
	for tt.form.fields[tt.form.focus].key != "email" {
		tt.press("tab")
	}
	tt.press("faux", "home")
	tt.form.focus = 0
	tt.press("ctrl+s")
	tt.wantStatus("corrige les champs signalés")
	if tt.form.fields[tt.form.focus].key != "email" {
		t.Fatal("le focus doit aller au premier champ en erreur")
	}
	if _, err := tt.st.getContact("zoe"); err == nil {
		t.Fatal("rien ne doit être créé")
	}
}

// 026: the form refuses a number of another contact and stays open.
func TestTUIContactTaken(t *testing.T) {
	tt := newBookTUI(t)
	tt.press("o", "a", "zoe", "tab", "+687000001")
	tt.press("ctrl+s")
	tt.wantStatus("numéro déjà utilisé par jeanne")
	if tt.form == nil {
		t.Fatal("le formulaire doit rester ouvert")
	}
	if _, err := tt.st.getContact("zoe"); err == nil {
		t.Fatal("zoe créée")
	}
}

func TestTUIContactEdit(t *testing.T) {
	tt := newBookTUI(t)
	other := tt.e.open()
	if _, _, err := other.updateContact("jeanne", contactInput{Note: strPtr("ligne 1\nligne 2")}); err != nil {
		t.Fatal(err)
	}
	tt.tick()
	tt.pick("jeanne")
	tt.press("enter", "e")
	tt.wantScreen("modifier jeanne", "ligne 1⏎ligne 2")
	if _, _, err := other.updateContact("jeanne", contactInput{Organization: strPtr("Exemple SARL")}); err != nil {
		t.Fatal(err)
	}
	f := tt.form
	for f.fields[f.focus].key != "email" {
		tt.press("tab")
	}
	tt.press("ctrl+u", "tab", "tab", "tab", "tab", "tab", "fr-NC", "ctrl+s")
	tt.wantStatus("jeanne modifié")
	c, _ := tt.st.getContact("jeanne")
	if c.Email != nil || deref(c.Language) != "fr-NC" || deref(c.Note) != "ligne 1\nligne 2" ||
		deref(c.Organization) != "Exemple SARL" || deref(c.ClientID) != "CRM-0001" {
		t.Fatalf("édition partielle : %+v", c)
	}
	tt.wantScreen("contacts › jeanne", "fr-NC")

	tt.press("e", "ctrl+u", "jeanne2")
	if _, err := other.removeContact("jeanne"); err != nil {
		t.Fatal(err)
	}
	tt.press("ctrl+s")
	tt.wantStatus("introuvable")
	if _, err := tt.st.getContact("jeanne2"); err == nil {
		t.Fatal("rien ne doit être créé")
	}
}

func TestTUIFormAbandon(t *testing.T) {
	tt := newBookTUI(t)
	tt.press("a", "esc")
	if tt.form != nil {
		t.Fatal("Échap sur un formulaire intact le ferme")
	}
	tt.press("a", "zoe", "esc")
	tt.wantScreen("Abandonner la saisie ?")
	tt.press("n")
	if tt.form == nil || tt.form.value("alias") != "zoe" {
		t.Fatal("autre touche : retour au formulaire")
	}
	tt.press("esc", "o")
	tt.wantStatus("abandonné")
	tt.press("a", "zoe", "ctrl+c")
	tt.wantScreen("Abandonner la saisie et quitter ?")
	if !isQuit(tt.press("o")) {
		t.Fatal("o doit quitter")
	}
	if _, err := tt.st.getContact("zoe"); err == nil {
		t.Fatal("rien ne doit être écrit")
	}
}

func TestTUIOptOut(t *testing.T) {
	tt := newBookTUI(t)
	sms := enqueue(t, tt.st, "+687000001", low)
	tt.pick("jeanne")
	tt.press("x")
	tt.wantScreen("Jeanne Fictive (+687000001) refusera les SMS.", "annulés au prochain envoi")
	tt.press("n")
	tt.wantStatus("abandonné")
	tt.press("x", "o")
	tt.wantStatus("jeanne refuse les SMS")
	c, _ := tt.st.getContact("jeanne")
	if !c.SMSOptOut || c.SMSOptOutAt == nil {
		t.Fatalf("%+v", c)
	}
	tt.press("x")
	tt.wantScreen("acceptera de nouveau les SMS")
	tt.press("o")
	tt.wantStatus("jeanne accepte de nouveau les SMS")
	if c, _ := tt.st.getContact("jeanne"); c.SMSOptOut {
		t.Fatal("refus levé attendu")
	}
	if s, _ := tt.st.get(sms.ID); s.State != statePending {
		t.Fatalf("SMS en file modifié : %s", s.State)
	}
}

func TestTUIContactDelete(t *testing.T) {
	tt := newBookTUI(t)
	sms := enqueue(t, tt.st, "+687000001", low)
	tt.pick("marie")
	tt.press("delete", "n")
	tt.wantStatus("abandonné")
	tt.pick("jeanne")
	tt.press("delete")
	tt.wantScreen("Supprimer Jeanne Fictive (jeanne, +687000001, client CRM-0001) ?", "Il sera retiré des groupes : famille.")
	tt.press("o")
	tt.wantStatus("jeanne supprimé")
	if _, err := tt.st.getContact("jeanne"); err == nil {
		t.Fatal("contact supprimé attendu")
	}
	if g, _ := tt.st.getGroup("famille"); len(g.Members) != 1 {
		t.Fatalf("membres : %v", g.Members)
	}
	if v := tt.view(); v.contacts[v.cursor].Alias != "marie" {
		t.Fatal("la sélection passe à la voisine")
	}
	if s, _ := tt.st.get(sms.ID); s.State != statePending {
		t.Fatal("SMS en file inchangé attendu")
	}
}

func TestTUIGroups(t *testing.T) {
	tt := newBookTUI(t)
	tt.press("5", "a", "jeanne", "tab")
	if err := tt.form.field("name").err; err != "alias déjà utilisé : jeanne (contact)" {
		t.Fatalf("nom pris : %q", err)
	}
	tt.press("shift+tab", "ctrl+u", "voisins", "tab", "rue des Exemples", "ctrl+s")
	tt.wantStatus("groupe voisins créé")
	g, err := tt.st.getGroup("voisins")
	if err != nil || deref(g.Description) != "rue des Exemples" {
		t.Fatalf("%+v %v", g, err)
	}
	tt.press("e", "ctrl+u", "amis", "ctrl+s")
	tt.wantStatus("groupe voisins renommé en amis")

	tt.press("enter")
	tt.wantScreen("groupes › amis · membres", "[ ] Jeanne Fictive")
	tt.press("down", "space", "down", "space")
	tt.wantStatus("marie ajouté à amis")
	tt.press("up", "space")
	tt.wantStatus("jeanne retiré de amis")
	tt.press("/", "jean", "enter")
	if len(tt.members.contacts) != 2 {
		t.Fatalf("filtre des membres : %d", len(tt.members.contacts))
	}
	tt.press("esc", "esc")
	if g, _ := tt.st.getGroup("amis"); fmt.Sprint(g.Members) != "[marie]" {
		t.Fatalf("membres : %v", g.Members)
	}

	tt.pick("famille")
	tt.press("delete")
	tt.wantScreen("Supprimer le groupe famille ? Ses 2 contacts sont conservés.")
	tt.press("o")
	tt.wantStatus("groupe famille supprimé")
	if _, err := tt.st.getContact("marie"); err != nil {
		t.Fatal("les contacts sont conservés")
	}
}

func TestTUIBookHelp(t *testing.T) {
	tt := newBookTUI(t)
	tt.press("?")
	tt.wantScreen("Aide — contacts", "x ", "marquer ou lever le refus")
	tt.press("n", "a", "f1")
	tt.wantScreen("Ctrl-S", "enregistrer")
	tt.press("q")
	if tt.form == nil {
		t.Fatal("q dans l'aide du formulaire ne quitte pas")
	}
}

// TestTUIBookNoLeak checks that the console writes nothing outside the screen.
func TestTUIBookNoLeak(t *testing.T) {
	tt := newBookTUI(t)
	var out, errOut bytes.Buffer
	tt.a.stdout, tt.a.stderr = &out, &errOut
	tt.press("a", "paul", "tab", "+687000004", "tab", "tab", "tab", "tab", "paul@example.nc", "tab", "CRM-0002", "ctrl+s")
	tt.press("e", "tab", "tab", "Paul", "ctrl+s", "x", "o")
	if out.Len()+errOut.Len() != 0 {
		t.Fatalf("écrit hors de l'écran : %q %q", out.String(), errOut.String())
	}
}

func TestTUIBookSpeed(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	tx, err := st.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	now := ts(st.now())
	for i := range 1000 {
		alias := fmt.Sprintf("contact%04d", i)
		if _, err := tx.Exec(`INSERT INTO contact (alias, key, number, client_id, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?)`, alias, alias, fmt.Sprintf("+68770%04d", i), fmt.Sprintf("CRM-%04d", i), now, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	tt := newTestTUI(t, e)
	start := time.Now()
	tt.press("4", "/", "CRM-0999", "enter")
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Fatalf("chargement et filtre : %v", d)
	}
	if len(tt.view().contacts) != 1 {
		t.Fatalf("%d contacts", len(tt.view().contacts))
	}
}
