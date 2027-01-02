package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// setInteractive simulates (or not) a terminal for the rest of the test.
func setInteractive(t *testing.T, on bool) {
	t.Helper()
	old := interactive
	interactive = func(io.Reader, io.Writer) bool { return on }
	t.Cleanup(func() { interactive = old })
}

// mustRun runs bsms and fails the test on a non-zero exit code.
func (e *testEnv) mustRun(f *fakePhone, stdin io.Reader, args ...string) string {
	e.t.Helper()
	out, errOut, code := e.run(f, stdin, args...)
	if code != 0 {
		e.t.Fatalf("%q : code %d, %s%s", args, code, out, errOut)
	}
	return out
}

func TestContactCLI(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{}
	e.mustRun(f, nil, "config", "set", "country", "+33")
	if out := e.mustRun(f, nil, "contact", "add", "lucie", "06 39 98 00 01"); !strings.Contains(out, "+33639980001") {
		t.Errorf("conversion : %q", out)
	}
	e.mustRun(f, nil, "config", "set", "country", "+687")
	out := e.mustRun(f, nil, "contact", "add", "michele", "+687000001", "--name", "Michèle")
	if !strings.Contains(out, "contact michele ajouté : Michèle (+687000001)") {
		t.Errorf("add : %q", out)
	}
	for _, args := range [][]string{
		{"contact", "add", "Michele", "+687000009"},
		{"contact", "add", "2pac", "+687000002"},
		{"contact", "add", "paul", "abc"},
		{"contact", "add", "paul"},
		{"contact", "edit", "michele"},
		{"contact", "show", "michel"},
		{"config", "set", "pays", "+687"},
		{"config", "set", "country", "687"},
		{"config", "get", "pays"},
	} {
		if _, errOut, code := e.run(f, nil, args...); code != 2 {
			t.Errorf("%q : code %d %q", args, code, errOut)
		}
	}
	if _, errOut, _ := e.run(f, nil, "contact", "add", "2pac", "+687000002"); !strings.Contains(errOut, "une lettre d'abord") {
		t.Errorf("règle d'alias absente : %q", errOut)
	}
	_, errOut, _ := e.run(f, nil, "contact", "show", "michel")
	if !strings.Contains(errOut, "contact introuvable : michel") || !strings.Contains(errOut, "vouliez-vous dire : michele ?") {
		t.Errorf("suggestion : %q", errOut)
	}
	out, _, _ = e.run(f, nil, "contact", "show", "michel", "--json")
	if m := decode(t, out); m["error"] != "contact introuvable : michel" || m["code"] != 2.0 ||
		m["suggestions"].([]any)[0] != "michele" {
		t.Errorf("suggestion JSON : %v", m)
	}

	e.mustRun(f, nil, "config", "unset", "country")
	_, errOut, code := e.run(f, nil, "contact", "add", "paul", "0639980002")
	if code != 0 || !strings.Contains(errOut, "bsms config set country") {
		t.Errorf("sans indicatif : %d %q", code, errOut)
	}
	out = e.mustRun(f, nil, "contact", "add", "zoe", "0639980003", "--json")
	if m := decode(t, out); m["warnings"] == nil || m["contact"].(map[string]any)["number"] != "0639980003" {
		t.Errorf("avertissement JSON : %v", m)
	}
	if out := e.mustRun(f, nil, "config", "get"); !strings.Contains(out, "country : (non défini)") {
		t.Errorf("config get : %q", out)
	}

	out = e.mustRun(f, nil, "contact", "list")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 5 || !strings.HasPrefix(lines[0], "ALIAS") || !strings.HasPrefix(lines[1], "lucie") ||
		!strings.HasPrefix(lines[2], "michele") {
		t.Errorf("list : %q", out)
	}
	for frag, want := range map[string]string{"MICH": "michele", "michèle": "michele", "980003": "zoe"} {
		if out := e.mustRun(f, nil, "contact", "list", frag); !strings.Contains(out, want) || strings.Count(out, "\n") != 2 {
			t.Errorf("list %s : %q", frag, out)
		}
	}
	if out := e.mustRun(f, nil, "contact", "list", "xyz"); out != "aucun contact\n" {
		t.Errorf("list vide : %q", out)
	}

	e.mustRun(f, nil, "send", "--queue", "--no-poll", "michele", "Test")
	e.mustRun(f, nil, "contact", "edit", "michele", "--alias", "mimi", "--name", "", "--number", "+687000003")
	out = e.mustRun(f, nil, "contact", "show", "mimi", "--json")
	c := decode(t, out)["contact"].(map[string]any)
	if c["alias"] != "mimi" || c["name"] != nil || c["number"] != "+687000003" || c["groups"] == nil {
		t.Errorf("edit : %v", c)
	}
	out = e.mustRun(f, nil, "contact", "rm", "MIMI", "--json")
	if m := decode(t, out); m["removed"] != "mimi" {
		t.Errorf("rm : %v", m)
	}
	out = e.mustRun(f, nil, "queue", "list", "--json")
	sms := decode(t, out)["sms"].([]any)[0].(map[string]any)
	if sms["number"] != "+687000001" || sms["alias"] != "michele" {
		t.Errorf("SMS en file modifié : %v", sms)
	}
	if out := e.mustRun(f, nil, "queue", "list"); !strings.Contains(out, "michele (+687000001)") {
		t.Errorf("queue list : %q", out)
	}
}

func TestContactImportCLI(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{}
	out := e.mustRun(f, nil, "contact", "import", "testdata/contacts-21.vcf", "--dry-run")
	if !strings.Contains(out, "+ michèle-dupont +687000102 (2 numéros : mobile retenu)") ||
		!strings.Contains(out, "2 ajoutés, 0 remplacé, 0 ignoré") || !strings.Contains(out, "essai à blanc") {
		t.Errorf("dry-run : %q", out)
	}
	if out := e.mustRun(f, nil, "contact", "list"); out != "aucun contact\n" {
		t.Errorf("dry-run a écrit : %q", out)
	}
	e.mustRun(f, nil, "contact", "import", "testdata/contacts-21.vcf")
	out = e.mustRun(f, nil, "contact", "import", "testdata/contacts-21.vcf")
	if !strings.Contains(out, "0 ajouté, 0 remplacé, 2 ignorés") ||
		!strings.Contains(out, "! paul ignorée : alias déjà utilisé (contact)") {
		t.Errorf("réimport : %q", out)
	}
	stdin, _ := os.ReadFile("testdata/contacts-40.vcf")
	out = e.mustRun(f, strings.NewReader(string(stdin)), "contact", "import", "-", "--replace", "--json")
	m := decode(t, out)
	if m["added"] != 1.0 || m["replaced"] != 1.0 || m["skipped"] != 0.0 {
		t.Errorf("import JSON : %v", m)
	}
	if out := e.mustRun(f, nil, "contact", "show", "paul"); !strings.Contains(out, "+687000302") {
		t.Errorf("--replace : %q", out)
	}
	for _, path := range []string{"testdata/not-vcard.txt", "testdata/absent.vcf"} {
		if _, _, code := e.run(f, nil, "contact", "import", path); code != 2 {
			t.Errorf("%s : code %d", path, code)
		}
	}
}

func TestGroupCLI(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{}
	for _, c := range [][2]string{{"michele", "+687000001"}, {"paul", "+687000002"}, {"zoe", "+687000003"}} {
		e.mustRun(f, nil, "contact", "add", c[0], c[1])
	}
	out := e.mustRun(f, nil, "group", "create", "famille", "paul", "michele", "--description", "La famille")
	if !strings.Contains(out, "groupe famille créé : 2 membres (michele, paul)") {
		t.Errorf("create : %q", out)
	}
	for _, args := range [][]string{
		{"group", "create", "michele"},
		{"contact", "add", "famille", "+687000009"},
		{"group", "add", "famille", "zoe", "inconnu"},
		{"group", "show", "famile"},
		{"contact", "add", "lea", "+687000004", "--group", "amis"},
		{"group", "rename", "famille", "zoe"},
	} {
		if _, errOut, code := e.run(f, nil, args...); code != 2 {
			t.Errorf("%q : code %d %q", args, code, errOut)
		}
	}
	if out := e.mustRun(f, nil, "group", "show", "famille", "--json"); strings.Contains(out, "zoe") {
		t.Errorf("ajout partiel : %q", out)
	}
	if out := e.mustRun(f, nil, "contact", "list", "lea"); out != "aucun contact\n" {
		t.Errorf("contact avec groupe inconnu enregistré : %q", out)
	}
	_, errOut, _ := e.run(f, nil, "group", "add", "famille", "zoe", "paul")
	if !strings.Contains(errOut, "déjà membre : paul") {
		t.Errorf("déjà membre : %q", errOut)
	}
	e.mustRun(f, nil, "contact", "add", "lea", "+687000004", "--group", "FAMILLE")
	e.mustRun(f, nil, "group", "remove", "famille", "zoe")
	e.mustRun(f, nil, "contact", "rm", "paul")
	e.mustRun(f, nil, "group", "rename", "famille", "proches")
	m := decode(t, e.mustRun(f, nil, "group", "show", "proches", "--json"))["group"].(map[string]any)
	if strings.Join(toStrings(m["members"]), ",") != "lea,michele" || m["description"] != "La famille" {
		t.Errorf("show : %v", m)
	}
	out = e.mustRun(f, nil, "group", "list", "--json")
	g := decode(t, out)["groups"].([]any)[0].(map[string]any)
	if g["size"] != 2.0 || g["members"] != nil {
		t.Errorf("list JSON : %v", g)
	}
	if out := e.mustRun(f, nil, "group", "list"); !strings.Contains(out, "proches  2        La famille") {
		t.Errorf("list : %q", out)
	}
	if m := decode(t, e.mustRun(f, nil, "group", "rm", "proches", "--json")); m["removed"] != "proches" || m["members"] != 2.0 {
		t.Errorf("rm : %v", m)
	}
	if out := e.mustRun(f, nil, "contact", "list"); strings.Count(out, "\n") != 4 {
		t.Errorf("contacts supprimés avec le groupe : %q", out)
	}
}

func toStrings(v any) []string {
	var out []string
	for _, s := range v.([]any) {
		out = append(out, s.(string))
	}
	return out
}

func TestContactWizard(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{}
	if _, errOut, code := e.run(f, nil, "contact", "add"); code != 2 || !strings.Contains(errOut, "bsms contact add <alias> <numéro>") {
		t.Errorf("hors terminal : %d %q", code, errOut)
	}
	setInteractive(t, true)
	e.mustRun(f, nil, "config", "set", "country", "+33")
	e.mustRun(f, nil, "group", "create", "famille")
	// alias, number, first name, last name, display name, e-mail, client id,
	// other fields, note, groups, confirmation.
	answers := "2pac\nmichele\nabc\n0639980001\nMichèle\n\n\n\n\n\n\namis\nfamille\no\n"
	out, errOut, code := e.run(f, strings.NewReader(answers), "contact", "add")
	if code != 0 || !strings.Contains(errOut, "une lettre d'abord") || !strings.Contains(errOut, "→ +33639980001 (indicatif +33)") ||
		!strings.Contains(errOut, "groupe introuvable : amis") || !strings.Contains(out, "contact michele ajouté") {
		t.Errorf("assistant : %d %q %q", code, out, errOut)
	}
	if out := e.mustRun(f, nil, "group", "show", "famille"); !strings.Contains(out, "michele") {
		t.Errorf("groupe : %q", out)
	}
	answers = "zoe\n+687000003\nZoé\nMartin\n\nzoe@\nzoe@example.nc\nCRM-0001\no\nExample SARL\nGérante\n31/12\n--12-31\nfr-NC\n\n\no\n"
	out, errOut, code = e.run(f, strings.NewReader(answers), "contact", "add")
	if code != 0 || !strings.Contains(errOut, "Nom affiché [Zoé Martin]") || !strings.Contains(errOut, "e-mail invalide") ||
		!strings.Contains(errOut, "--12-31") || !strings.Contains(out, "contact zoe ajouté") {
		t.Errorf("assistant complet : %d %q %q", code, out, errOut)
	}
	if out := e.mustRun(f, nil, "contact", "show", "--client-id", "CRM-0001"); !strings.Contains(out, "Zoé Martin") ||
		!strings.Contains(out, "zoe@example.nc") || !strings.Contains(out, "Example SARL") || !strings.Contains(out, "fr-NC") {
		t.Errorf("fiche : %q", out)
	}
	answers = "lea\n+687000004\n\n\n\n\n CRM-0001 \nCRM-0002\n\n\n\no\n"
	if _, errOut, code := e.run(f, strings.NewReader(answers), "contact", "add"); code != 0 ||
		!strings.Contains(errOut, "identifiant client déjà utilisé par zoe") {
		t.Errorf("identifiant en double : %d %q", code, errOut)
	}
	for _, answers := range []string{"paul\n+687000002\n\n\n\n\n\n\n\n\nn\n", "paul\n+687000002\n"} {
		_, errOut, code := e.run(f, strings.NewReader(answers), "contact", "add")
		if code != 1 || !strings.Contains(errOut, "abandon, rien n'est enregistré") {
			t.Errorf("%q : %d %q", answers, code, errOut)
		}
	}
	if out := e.mustRun(f, nil, "contact", "list", "paul"); out != "aucun contact\n" {
		t.Errorf("abandon enregistré : %q", out)
	}
}

func TestGroupWizard(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{}
	if _, _, code := e.run(f, nil, "group", "create"); code != 2 {
		t.Errorf("hors terminal : %d", code)
	}
	setInteractive(t, true)
	e.mustRun(f, nil, "contact", "add", "michele", "+687000001", "--name", "Michèle")
	e.mustRun(f, nil, "contact", "add", "paul", "+687000002")
	out, errOut, code := e.run(f, strings.NewReader("famille\nLa famille\n?mi\nmichele inconnu\nmichele paul\n\n"),
		"group", "create")
	if code != 0 || !strings.Contains(errOut, "michele  Michèle  +687000001") || !strings.Contains(errOut, "contact introuvable : inconnu") ||
		!strings.Contains(out, "groupe famille créé : 2 membres (michele, paul)") {
		t.Errorf("assistant : %d %q %q", code, out, errOut)
	}

	// A member removed while the wizard waits for the confirmation.
	st := e.open()
	out2 := &onWrite{trigger: "Enregistrer", fn: func() {
		if _, err := st.removeContact("paul"); err != nil {
			t.Error(err)
		}
	}}
	if _, err := groupWizard(t.Context(), newPrompter(strings.NewReader("amis\n\npaul\no\n"), out2), display{}, st); err == nil ||
		!strings.Contains(err.Error(), "contact introuvable : paul") {
		t.Errorf("membre disparu : %v", err)
	}
	if _, err := st.getGroup("amis"); err == nil {
		t.Error("groupe enregistré malgré le membre disparu")
	}
}

// onWrite calls fn the first time the output contains trigger.
type onWrite struct {
	trigger string
	fn      func()
	done    bool
}

func (w *onWrite) Write(b []byte) (int, error) {
	if !w.done && strings.Contains(string(b), w.trigger) {
		w.done = true
		w.fn()
	}
	return len(b), nil
}

func TestCompletion(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{}
	e.mustRun(f, nil, "contact", "add", "michele", "+687000001", "--name", "Michèle")
	e.mustRun(f, nil, "contact", "add", "paul", "+687000002")
	e.mustRun(f, nil, "group", "create", "Mimi-club", "paul")
	out := e.mustRun(f, nil, "__complete", "send", "Mi")
	if !strings.HasPrefix(out, "michele\tMichèle\nMimi-club\tgroupe\n:4\n") {
		t.Errorf("send : %q", out)
	}
	if out := e.mustRun(f, nil, "__complete", "send", "michele", ""); !strings.HasPrefix(out, ":4\n") {
		t.Errorf("2e argument : %q", out)
	}
	if out := e.mustRun(f, nil, "__complete", "group", "add", "Mimi-club", "p"); !strings.HasPrefix(out, "paul\t+687000002\n:4") {
		t.Errorf("group add : %q", out)
	}
	if out := e.mustRun(f, nil, "__complete", "config", "set", ""); !strings.HasPrefix(out, "country\t") {
		t.Errorf("config : %q", out)
	}
	e.db = t.TempDir() // not a database
	out, errOut, code := e.run(f, nil, "__complete", "send", "mi")
	if code != 0 || out != ":4\n" || strings.Contains(errOut, "bsms") {
		t.Errorf("base illisible : %d %q %q", code, out, errOut)
	}
}

// API credentials: generated once, validated, masked in the full listing (R4).
func TestAPISettings(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{}
	st := e.open()
	user, pass, created, err := st.apiCredentials()
	if err != nil || user != "bsms" || len(pass) != 20 || !created || strings.Trim(pass, base62) != "" {
		t.Fatalf("%q %q %v %v", user, pass, created, err)
	}
	if _, again, created, _ := st.apiCredentials(); again != pass || created {
		t.Errorf("régénéré : %q", again)
	}
	if out := e.mustRun(f, nil, "config", "get"); !strings.Contains(out, "api.password : ********") ||
		strings.Contains(out, pass) || !strings.Contains(out, "api.user : (non défini)") {
		t.Errorf("config get : %q", out)
	}
	if m := decode(t, e.mustRun(f, nil, "config", "get", "--json")); strings.Contains(fmt.Sprint(m), pass) {
		t.Errorf("JSON : %v", m)
	}
	if out := e.mustRun(f, nil, "config", "get", "api.password"); !strings.Contains(out, pass) {
		t.Errorf("config get api.password : %q", out)
	}
	for _, args := range [][]string{
		{"config", "set", "api.password", "court"},
		{"config", "set", "api.user", "a:b"},
		{"config", "set", "api.user", ""},
	} {
		if _, errOut, code := e.run(f, nil, args...); code != 2 {
			t.Errorf("%v : code %d, %q", args, code, errOut)
		}
	}
	e.mustRun(f, nil, "config", "set", "api.user", "moi")
	e.mustRun(f, nil, "config", "set", "api.password", "un-mot-de-passe-long")
	if user, pass, _, _ := st.apiCredentials(); user != "moi" || pass != "un-mot-de-passe-long" {
		t.Errorf("%q %q", user, pass)
	}
}

// US1/US3/US4: the new fields from the command line, --name kept as an alias
// of --display-name, the client id unique and searchable, validators.
func TestContactFieldsCLI(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{}
	e.mustRun(f, nil, "contact", "add", "jeanne", "+687000001", "--first-name", "Jeanne", "--last-name", "Fictive",
		"--client-id", " CRM-0001 ", "--email", "Jeanne@Example.NC", "--organization", "Example SARL", "--title", "Gérante",
		"--birthday=--12-31", "--language", "fr-NC")
	m := decode(t, e.mustRun(f, nil, "contact", "show", "--client-id", "CRM-0001", "--json"))["contact"].(map[string]any)
	if m["alias"] != "jeanne" || m["client_id"] != "CRM-0001" || m["display_name"] != nil || m["label"] != "Jeanne Fictive" ||
		m["name"] != nil || m["email"] != "Jeanne@example.nc" || m["birthday"] != "--12-31" || m["sms_opt_out"] != false {
		t.Errorf("fiche : %v", m)
	}
	e.mustRun(f, nil, "contact", "add", "paul", "+687000002", "--name", "Paulo")
	if m := decode(t, e.mustRun(f, nil, "contact", "show", "paul", "--json"))["contact"].(map[string]any); m["display_name"] != "Paulo" || m["name"] != "Paulo" {
		t.Errorf("--name : %v", m)
	}
	for _, q := range []string{"CRM-0001", "sarl", "fictive"} {
		if out := e.mustRun(f, nil, "contact", "list", q); !strings.Contains(out, "jeanne") || strings.Contains(out, "paul") {
			t.Errorf("recherche %q : %q", q, out)
		}
	}
	for _, c := range []struct {
		args []string
		code int
		msg  string
	}{
		{[]string{"contact", "edit", "paul", "--client-id", "CRM-0001"}, 1, "identifiant client déjà utilisé par jeanne"},
		{[]string{"contact", "show", "--client-id", "CRM-9999"}, 1, "aucun contact avec l'identifiant client CRM-9999"},
		{[]string{"contact", "show", "paul", "--client-id", "CRM-0001"}, 2, ""},
		{[]string{"contact", "edit", "paul", "--name", "a", "--display-name", "b"}, 2, ""},
		{[]string{"contact", "edit", "paul", "--email", "pas-un-mail"}, 2, "e-mail invalide"},
		{[]string{"contact", "edit", "paul", "--birthday", "1990-02-30"}, 2, "anniversaire invalide"},
		{[]string{"contact", "edit", "paul", "--birthday", "2999-01-01"}, 2, "anniversaire"},
		{[]string{"contact", "edit", "paul", "--language", "français"}, 2, ""},
		{[]string{"contact", "edit", "paul", "--title", "a\nb"}, 2, ""},
	} {
		if _, errOut, code := e.run(f, nil, c.args...); code != c.code || !strings.Contains(errOut, c.msg) {
			t.Errorf("%q : %d %q", c.args, code, errOut)
		}
	}
	e.mustRun(f, nil, "contact", "edit", "jeanne", "--client-id", "", "--email", "")
	if m := decode(t, e.mustRun(f, nil, "contact", "show", "jeanne", "--json"))["contact"].(map[string]any); m["client_id"] != nil || m["email"] != nil {
		t.Errorf("effacement : %v", m)
	}
	e.mustRun(f, nil, "contact", "edit", "paul", "--client-id", "CRM-0001")   // freed by the clear
	e.mustRun(f, nil, "contact", "edit", "jeanne", "--client-id", "crm-0001") // case-sensitive
	// Opt-out: its date is kept when set again, cleared when lifted.
	e.mustRun(f, nil, "contact", "edit", "jeanne", "--sms-opt-out")
	at := decode(t, e.mustRun(f, nil, "contact", "show", "jeanne", "--json"))["contact"].(map[string]any)["sms_opt_out_at"]
	e.clock.add(time.Hour)
	e.mustRun(f, nil, "contact", "edit", "jeanne", "--sms-opt-out")
	m = decode(t, e.mustRun(f, nil, "contact", "show", "jeanne", "--json"))["contact"].(map[string]any)
	if at == nil || m["sms_opt_out_at"] != at || m["sms_opt_out"] != true {
		t.Errorf("refus reposé : %v %v", at, m)
	}
	if out := e.mustRun(f, nil, "contact", "list"); !strings.Contains(out, "REFUS") || !strings.Contains(out, "oui") {
		t.Errorf("liste : %q", out)
	}
	e.mustRun(f, nil, "contact", "edit", "jeanne", "--sms-opt-out=false")
	if m := decode(t, e.mustRun(f, nil, "contact", "show", "jeanne", "--json"))["contact"].(map[string]any); m["sms_opt_out"] != false || m["sms_opt_out_at"] != nil {
		t.Errorf("refus levé : %v", m)
	}
}

// On a terminal a yes/no question takes a single key, without Enter.
func TestConfirmKey(t *testing.T) {
	for _, c := range []struct {
		keys    string
		def     bool
		want    []bool
		aborted bool
	}{
		{keys: "o", want: []bool{true}},
		{keys: "N", def: true, want: []bool{false}},
		{keys: "\r", def: true, want: []bool{true}},
		{keys: "\r", want: []bool{false}},
		{keys: "x\x1b[Ay", want: []bool{true}},
		{keys: "on", want: []bool{true, false}},
		{keys: "\x03", aborted: true},
		{keys: "", aborted: true},
	} {
		var out strings.Builder
		p := newPrompter(strings.NewReader(c.keys), &out)
		restored := 0
		p.raw = func() (func(), error) { return func() { restored++ }, nil }
		var got []bool
		var err error
		for range max(len(c.want), 1) {
			var yes bool
			if yes, err = p.confirm(t.Context(), "? ", c.def); err != nil {
				break
			}
			got = append(got, yes)
		}
		if c.aborted != errors.Is(err, errAborted) || !c.aborted && !slices.Equal(got, c.want) ||
			restored != max(len(c.want), 1) {
			t.Errorf("%q : %v, %v, restauré %d fois, %q", c.keys, got, err, restored, out.String())
		}
	}
}

// 026 US1: the CLI refusal names the owner, code 2, and --json adds field
// and owner.
func TestContactTakenCLI(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{}
	e.mustRun(f, nil, "contact", "add", "maman", "+687000001", "--email", "maman@exemple.nc")
	e.mustRun(f, nil, "contact", "add", "papa", "+687000002")
	_, errOut, code := e.run(f, nil, "contact", "add", "claire", "+687000001")
	if code != 2 || !strings.Contains(errOut, "numéro déjà utilisé par maman : modifie-le (bsms contact edit maman --number …)") {
		t.Errorf("add : %d %q", code, errOut)
	}
	_, errOut, code = e.run(f, nil, "contact", "edit", "papa", "--email", "Maman@Exemple.nc")
	if code != 2 || !strings.Contains(errOut, "e-mail déjà utilisé par maman") {
		t.Errorf("edit : %d %q", code, errOut)
	}
	out, _, code := e.run(f, nil, "contact", "add", "claire", "+687000001", "--json")
	var doc struct {
		Code  int
		Field string
		Owner string
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || code != 2 || doc.Code != 2 || doc.Field != "number" || doc.Owner != "maman" {
		t.Errorf("--json : %d %q %v", code, out, err)
	}
}

// 025: the mesh settings are validated; the state is written by mesh on/off.
func TestMeshSettings(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{}
	for _, kv := range [][2]string{
		{"mesh.node", "192.0.2.10"}, {"mesh.node", "/dev/ttyACM0"}, {"mesh.channel", "famille"},
		{"mesh.max_parts", "8"}, {"mesh.rate", "120"}, {"mesh.spacing", "2s"}, {"mesh.ttl", "7d"},
	} {
		e.mustRun(f, nil, "config", "set", kv[0], kv[1])
	}
	c, err := loadMeshConfig(e.open().db)
	if err != nil || c.Node != "/dev/ttyACM0" || c.Channel != "famille" || c.MaxParts != 8 || c.Rate != 120 ||
		c.Spacing != 2*time.Second || c.TTL != 7*24*time.Hour || c.Enabled {
		t.Fatalf("%v %+v", err, c)
	}
	for _, args := range [][]string{
		{"set", "mesh.node", "a b"}, {"set", "mesh.channel", "pub"}, {"set", "mesh.channel", "trop-long-nom"},
		{"set", "mesh.max_parts", "9"}, {"set", "mesh.rate", "0"}, {"set", "mesh.spacing", "1s"},
		{"set", "mesh.ttl", "8d"}, {"set", "mesh.enabled", "true"}, {"set", "mesh.since", "2027-01-01"},
		{"set", "mesh.until", "2027-01-01"}, {"unset", "mesh.enabled"},
	} {
		_, errOut, code := e.run(f, nil, append([]string{"config"}, args...)...)
		if code != 2 {
			t.Errorf("%v : code %d, %q", args, code, errOut)
		}
		if strings.HasPrefix(args[1], "mesh.enabled") && !strings.Contains(errOut, "bsms mesh on/off") {
			t.Errorf("%v : %q", args, errOut)
		}
	}
}

// 027: the settings of the replies, and their states kept for bsms mesh.
func TestMeshReplySettings(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{}
	c, err := loadMeshConfig(e.open().db)
	if err != nil || c.ReplyWindow != 24*time.Hour || c.ReplyRate != 10 || c.ReplyDaily != 20 || c.Replies {
		t.Fatalf("défauts : %v %+v", err, c)
	}
	for _, kv := range [][2]string{{"mesh.reply_window", "72h"}, {"mesh.reply_rate", "60"}, {"mesh.reply_daily", "200"}} {
		e.mustRun(f, nil, "config", "set", kv[0], kv[1])
	}
	c, err = loadMeshConfig(e.open().db)
	if err != nil || c.ReplyWindow != 72*time.Hour || c.ReplyRate != 60 || c.ReplyDaily != 200 {
		t.Fatalf("%v %+v", err, c)
	}
	e.mustRun(f, nil, "config", "set", "mesh.reply_window", "1h")
	for _, args := range [][]string{
		{"set", "mesh.reply_window", "59m"}, {"set", "mesh.reply_window", "73h"}, {"set", "mesh.reply_window", "x"},
		{"set", "mesh.reply_rate", "0"}, {"set", "mesh.reply_rate", "61"}, {"set", "mesh.reply_daily", "0"},
		{"set", "mesh.reply_daily", "201"},
		{"set", "mesh.replies", "true"}, {"set", "mesh.replies_cause", "manual"}, {"set", "mesh.replies_by", "1"},
		{"set", "mesh.replies_at", "2027-01-01"}, {"unset", "mesh.replies"},
	} {
		_, errOut, code := e.run(f, nil, append([]string{"config"}, args...)...)
		if code != 2 {
			t.Errorf("%v : code %d, %q", args, code, errOut)
		}
		if strings.HasPrefix(args[1], "mesh.replies") && !strings.Contains(errOut, "utilise bsms mesh on --replies") {
			t.Errorf("%v : %q", args, errOut)
		}
	}
	st := e.open()
	if err := putSetting(st.db, meshRepliesS, "true"); err != nil {
		t.Fatal(err)
	}
	if c, _ := loadMeshConfig(st.db); !c.Replies || c.ReplyWindow != time.Hour {
		t.Fatalf("%+v", c)
	}
}
