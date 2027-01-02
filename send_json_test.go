package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// queuedCount is the number of SMS in the queue database, pending or not.
func queuedCount(t *testing.T, e *testEnv) int {
	t.Helper()
	n, err := countSMS(e.open())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSendInputJSON(t *testing.T) {
	e := newTestEnv(t)
	addressBook(e)
	e.mustRun(&fakePhone{}, nil, "config", "set", phoneNumberS, "+687000009")

	// One object from a file, to a group with force.
	path := filepath.Join(t.TempDir(), "sms.json")
	os.WriteFile(path, []byte(`{"$schema": "x", "to": "famille", "text": "Repas dimanche", "priority": "urgent", "ttl": "2h", "force": true}`), 0o600)
	f := &fakePhone{devices: onePhone}
	out, errOut, code := e.run(f, nil, "send", "--input-json", path)
	if code != 0 || len(f.sent) != 4 || !strings.Contains(out, "4 SMS mis en file pour le groupe famille") ||
		!strings.Contains(out, "priorité urgent") {
		t.Errorf("objet : code %d, envoyé %q :\n%s%s", code, f.sent, out, errOut)
	}

	// A list on stdin: a number, an alias, and no "to" (to oneself).
	f = &fakePhone{devices: onePhone}
	in := `[{"to": "+687000005", "text": "Bonjour"}, {"to": "paul", "text": "Salut", "priority": "high"}, {"text": "Note"}]`
	out, errOut, code = e.run(f, strings.NewReader(in), "send", "--input-json", "-", "--json")
	m := decode(t, out)
	list, _ := m["sms"].([]any)
	poll, _ := m["poll"].(map[string]any)
	if code != 0 || len(list) != 3 || poll["sent"] != 3.0 || strings.Contains(errOut, "→") {
		t.Errorf("liste : code %d :\n%s%s", code, out, errOut)
	}
	sent := slices.Clone(f.sent)
	slices.Sort(sent)
	if strings.Join(sent, ";") != "+687000002|Salut;+687000005|Bonjour;+687000009|Note" {
		t.Errorf("liste : envoyé %q", f.sent)
	}
	if first, _ := list[1].(map[string]any); first["priority"] != "high" || first["alias"] != "paul" {
		t.Errorf("liste : %v", list[1])
	}

	// --no-poll only queues; the line "→ à toi-même" reminds the self send.
	f = &fakePhone{devices: onePhone}
	before := queuedCount(t, e)
	_, errOut, code = e.run(f, strings.NewReader(`{"text": "Plus tard"}`), "send", "--input-json", "-", "--no-poll")
	if code != 0 || len(f.sent) != 0 || f.opened != 0 || queuedCount(t, e) != before+1 ||
		!strings.Contains(errOut, "→ à toi-même (+687 00.00.09)") {
		t.Errorf("--no-poll : code %d, ouvert %d, %q", code, f.opened, errOut)
	}
}

func TestSendInputJSONInvalid(t *testing.T) {
	e := newTestEnv(t)
	addressBook(e)
	e.mustRun(&fakePhone{}, nil, "config", "set", phoneNumberS, "+687000009")
	for _, tt := range []struct{ name, in, want string }{
		{"priorité", `[{"to": "paul", "text": "a"}, {"to": "paul", "text": "b"}, {"to": "paul", "text": "c"},
			{"to": "paul", "text": "d", "priority": "urgente"}]`, "sms[3].priority : « urgente » inconnue (low, high, urgent)"},
		{"champ inconnu", `{"to": "paul", "txt": "a"}`, "sms : champ inconnu « txt »"},
		{"texte absent", `[{"to": "paul"}]`, "sms[0].text : obligatoire"},
		{"type", `[{"text": "a", "force": "oui"}]`, "sms[0].force : un booléen (true ou false) attendu, pas une chaîne"},
		{"ttl", `{"text": "a", "ttl": "demain"}`, `sms.ttl : invalide : "demain"`},
		{"contact inconnu", `[{"text": "a"}, {"to": "michel", "text": "b"}]`, "sms[1].to : contact ou groupe introuvable : michel"},
		{"pas un objet", `[{"text": "a"}, 3]`, "sms[1] : objet attendu, pas un nombre"},
		{"liste vide", `[]`, "liste vide"},
		{"JSON", "{\n\"text\": \"a\",,}", "JSON invalide ligne 2, colonne 13"},
		{"groupe sans force", `{"to": "famille", "text": "a"}`, `sms : envoi au groupe famille avec le JSON lu sur l'entrée standard : ajoute "force": true`},
	} {
		f := &fakePhone{devices: onePhone}
		before := queuedCount(t, e)
		_, errOut, code := e.run(f, strings.NewReader(tt.in), "send", "--input-json", "-")
		if code != 2 || !strings.Contains(errOut, tt.want) || f.opened != 0 || queuedCount(t, e) != before {
			t.Errorf("%s : code %d, ouvert %d, %q", tt.name, code, f.opened, errOut)
		}
	}

	// All or nothing: one invalid entry, nothing queued; every error is listed.
	f := &fakePhone{devices: onePhone}
	in := `[{"to": "paul", "text": "ok"}, {"to": "paul", "text": "a", "priority": "vite"}, {"text": "b", "ttl": "x"}]`
	out, _, code := e.run(f, strings.NewReader(in), "send", "--input-json", "-", "--json")
	m := decode(t, out)
	errs, _ := m["errors"].([]any)
	if code != 2 || m["code"] != 2.0 || m["valid"] != false || len(errs) != 2 || queuedCount(t, e) != 0 || f.opened != 0 {
		t.Errorf("tout ou rien : code %d, %s", code, out)
	}

	// Opt-out: refused like send, unless ignoreOptOut.
	e.mustRun(&fakePhone{}, nil, "contact", "edit", "michele", "--sms-opt-out")
	if _, errOut, code := e.run(f, strings.NewReader(`{"to": "michele", "text": "a"}`), "send", "--input-json", "-"); code != 2 ||
		!strings.Contains(errOut, "sms.to : Michèle (+687000001) refuse les SMS") {
		t.Errorf("refus : code %d, %q", code, errOut)
	}
	f = &fakePhone{devices: onePhone}
	if _, errOut, code := e.run(f, strings.NewReader(`{"to": "michele", "text": "a", "ignoreOptOut": true}`),
		"send", "--input-json", "-"); code != 0 || len(f.sent) != 1 || !strings.Contains(errOut, "ignoreOptOut") {
		t.Errorf("ignoreOptOut : code %d, %q", code, errOut)
	}

	// Without phone.number, an entry without "to" is an error.
	e.mustRun(&fakePhone{}, nil, "config", "unset", phoneNumberS)
	if _, errOut, code := e.run(f, strings.NewReader(`{"text": "a"}`), "send", "--input-json", "-"); code != 2 ||
		!strings.Contains(errOut, "sms.to : absent") || !strings.Contains(errOut, "bsms config set phone.number <numéro>") {
		t.Errorf("sans phone.number : code %d, %q", code, errOut)
	}

	// Usage: arguments and option fields are exclusive with --input-json.
	for _, args := range [][]string{
		{"send", "--input-json", "-", "+687000001", "Bonjour"},
		{"send", "--input-json", "-", "Bonjour"},
		{"send", "--input-json", "-", "--priority", "high"},
		{"send", "--input-json", "-", "--force"},
		{"send", "--input-json-schema", "paul"},
	} {
		if _, errOut, code := e.run(f, strings.NewReader(`{"text": "a"}`), args...); code != 2 || errOut == "" {
			t.Errorf("%v : code %d, %q", args, code, errOut)
		}
	}
	if _, _, code := e.run(f, nil, "send", "--input-json", filepath.Join(t.TempDir(), "absent.json")); code != 2 {
		t.Errorf("fichier absent : code %d", code)
	}
}

func TestSendInputJSONDryRun(t *testing.T) {
	e := newTestEnv(t)
	addressBook(e)
	e.mustRun(&fakePhone{}, nil, "config", "set", phoneNumberS, "+687000009")
	in := `[{"to": "famille", "text": "Repas", "priority": "urgent", "ttl": "2h"}, {"to": "michele", "text": "` +
		strings.Repeat("ê", 71) + `"}, {"text": "Note"}]`
	f := &fakePhone{devices: onePhone}
	out, errOut, code := e.run(f, strings.NewReader(in), "send", "--input-json", "-", "--dry-run")
	for _, want := range []string{"essai à blanc : 3 entrées valides, 6 SMS (7 segments)",
		"sms[0] → groupe famille, 4 destinataires, 1 SMS (gsm7) chacun, priorité urgent, échéance ",
		"confirmation demandée", "sms[1] → Michèle (+687000001), 2 SMS (ucs2), priorité low",
		"sms[2] → à toi-même (+687 00.00.09)", "+687000004"} {
		if !strings.Contains(out, want) {
			t.Errorf("dry-run : %q absent :\n%s", want, out)
		}
	}
	if code != 0 || f.opened != 0 || queuedCount(t, e) != 0 {
		t.Errorf("dry-run : code %d, ouvert %d, %q", code, f.opened, errOut)
	}

	out, _, code = e.run(f, strings.NewReader(in), "send", "--input-json", "-", "--dry-run", "--json")
	m := decode(t, out)
	list, _ := m["sms"].([]any)
	if code != 0 || m["dry_run"] != true || m["valid"] != true || m["count"] != 6.0 || m["segments"] != 7.0 || len(list) != 3 {
		t.Fatalf("dry-run --json : code %d, %s", code, out)
	}
	group, _ := list[0].(map[string]any)
	self, _ := list[2].(map[string]any)
	if rs, _ := group["recipients"].([]any); group["group"] != "famille" || len(rs) != 4 || group["priority"] != "urgent" ||
		self["self"] != true || group["deadline"] == nil {
		t.Errorf("dry-run --json : %s", out)
	}

	// Invalid: code 2 with the position, in JSON too; still nothing queued.
	bad := `[{"text": "a"}, {"to": "michel", "text": "b"}]`
	_, errOut, code = e.run(f, strings.NewReader(bad), "send", "--input-json", "-", "--dry-run")
	if code != 2 || !strings.Contains(errOut, "sms[1].to : contact ou groupe introuvable : michel") {
		t.Errorf("dry-run invalide : code %d, %q", code, errOut)
	}
	out, _, code = e.run(f, strings.NewReader(bad), "send", "--input-json", "-", "--dry-run", "--json")
	if m := decode(t, out); code != 2 || m["dry_run"] != true || m["valid"] != false || m["errors"] == nil {
		t.Errorf("dry-run invalide --json : code %d, %s", code, out)
	}
	if f.opened != 0 || queuedCount(t, e) != 0 {
		t.Errorf("dry-run : ouvert %d, %d SMS en file", f.opened, queuedCount(t, e))
	}

	// Numbers only, without a database: validated without creating it.
	e2 := newTestEnv(t)
	if _, errOut, code := e2.run(f, strings.NewReader(`{"to": "+687000001", "text": "a"}`), "send", "--input-json", "-",
		"--dry-run"); code != 0 || !storeMissing(e2.db) {
		t.Errorf("sans base : code %d, %q", code, errOut)
	}
}

// The schema printed by --input-json-schema and the parser agree (#121).
func TestSendInputSchema(t *testing.T) {
	out, _, code := runCLI(t, &fakePhone{}, nil, "send", "--input-json-schema")
	var schema struct {
		Schema string `json:"$schema"`
		Defs   struct {
			SMS struct {
				AdditionalProperties bool                       `json:"additionalProperties"`
				Required             []string                   `json:"required"`
				Properties           map[string]json.RawMessage `json:"properties"`
			} `json:"sms"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal([]byte(out), &schema); code != 0 || err != nil {
		t.Fatalf("code %d, %v", code, err)
	}
	sms := schema.Defs.SMS
	if schema.Schema != "https://json-schema.org/draft/2020-12/schema" || sms.AdditionalProperties ||
		!reflect.DeepEqual(sms.Required, []string{"text"}) {
		t.Errorf("schéma : %s", out)
	}
	props := slices.Sorted(func(yield func(string) bool) {
		for k := range sms.Properties {
			if !yield(k) {
				return
			}
		}
	})
	fields := sendInputFields()
	slices.Sort(fields)
	if !slices.Equal(props, fields) {
		t.Errorf("propriétés du schéma %v, champs de l'analyseur %v", props, fields)
	}
	var prio struct {
		Enum []string `json:"enum"`
	}
	json.Unmarshal(sms.Properties["priority"], &prio)
	if !slices.Equal(prio.Enum, priorityNames) {
		t.Errorf("priorités du schéma %v, de l'analyseur %v", prio.Enum, priorityNames)
	}
}
