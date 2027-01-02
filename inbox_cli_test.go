package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// receivedBook is the address book with five received SMS, the most
// recent last: michele, paul (STOP), INFO, zoe (STOP),
// an unknown number (stop).
func receivedBook(t *testing.T) *testEnv {
	t.Helper()
	e := newTestEnv(t)
	addressBook(e)
	e.mustRun(&fakePhone{}, nil, "contact", "edit", "michele", "--client-id", "CRM-0001")
	st := e.open()
	now := st.now()
	for i, m := range []struct {
		sender, text string
		ago          time.Duration
	}{
		{"+687000001", "Bonjour, à demain pour la livraison du colis", 3 * time.Hour},
		{"+687000002", "STOP", 2 * time.Hour},
		{"INFO", "Votre forfait", time.Hour},
		{"+687000003", "STOP", 30 * time.Minute},
		{"+687000099", "stop", 10 * time.Minute},
	} {
		if _, _, err := st.insertReceived(onePhone[0].Address, string(rune('1'+i)), m.sender, now.Add(-m.ago), m.text); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func TestInboxList(t *testing.T) {
	e := receivedBook(t)
	f := &fakePhone{}
	out := e.mustRun(f, nil, "inbox", "list")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 7 || !strings.HasPrefix(strings.TrimSpace(lines[1]), "5") ||
		!strings.HasPrefix(strings.TrimSpace(lines[5]), "1") || lines[6] != "5 non lus" {
		t.Fatalf("liste :\n%s", out)
	}
	for _, want := range []string{"michele — Michèle", "paul", "INFO", "+687000099", "⚑ désinscription",
		"●", "« Bonjour, à demain po… »"} {
		if !strings.Contains(out, want) {
			t.Errorf("manque %q :\n%s", want, out)
		}
	}
	for args, want := range map[string]string{
		"--from famille":               "4,2,1",
		"--from INFO":                  "3",
		"--from +687000099 --from zoe": "5,4",
		"--stop":                       "5,4,2",
		"--since 90m":                  "5,4,3",
		"--until 2026-12-29":           "",
		"--limit 2":                    "5,4",
		"--unread --since 2026-12-30":  "5,4,3,2,1",
	} {
		doc := decode(t, e.mustRun(f, nil, append([]string{"inbox", "list", "--json"}, strings.Fields(args)...)...))
		var ids []string
		for _, s := range doc["sms"].([]any) {
			ids = append(ids, fmt.Sprint(s.(map[string]any)["id"]))
		}
		if strings.Join(ids, ",") != want {
			t.Errorf("%s : %v", args, ids)
		}
	}
	// list never marks read; the JSON is that of the API.
	doc := decode(t, e.mustRun(f, nil, "inbox", "list", "--json", "--from", "michele"))
	m := doc["sms"].([]any)[0].(map[string]any)
	from := m["from"].(map[string]any)
	c := from["contact"].(map[string]any)
	if doc["total"] != 1.0 || doc["unread"] != 1.0 || m["read"] != false ||
		c["alias"] != "michele" || c["name"] != "Michèle" || c["client_id"] != "CRM-0001" || from["number"] != "+687000001" {
		t.Errorf("JSON %v", doc)
	}
	doc = decode(t, e.mustRun(f, nil, "inbox", "list", "--json", "--from", "INFO"))
	from = doc["sms"].([]any)[0].(map[string]any)["from"].(map[string]any)
	if from["number"] != nil || from["contact"] != nil || from["sender"] != "INFO" {
		t.Errorf("alphanumérique %v", from)
	}
	for _, args := range [][]string{{"--limit", "0"}, {"--since", "hier"}, {"--until", "7d"}} {
		if _, _, code := e.run(f, nil, append([]string{"inbox", "list"}, args...)...); code != 2 {
			t.Errorf("%v : code %d", args, code)
		}
	}
	if _, _, code := e.run(f, nil, "inbox", "list", "--from", "inconnu"); code == 0 {
		t.Errorf("--from inconnu : code %d", code)
	}
	// Masked: neither the full number nor the full text.
	out = e.mustRun(f, nil, "inbox", "list", "--mask")
	if strings.Contains(out, "+687000099") || strings.Contains(out, "livraison") {
		t.Errorf("masqué :\n%s", out)
	}
}

func TestInboxListEmpty(t *testing.T) {
	e := newTestEnv(t)
	out, errOut, code := e.run(&fakePhone{}, nil, "inbox", "list")
	if code != 0 || out != "aucun SMS reçu\n" || !strings.Contains(errOut, inboxDisabledHint) {
		t.Errorf("code %d\n%s%s", code, out, errOut)
	}
}

func TestInboxShow(t *testing.T) {
	e := receivedBook(t)
	f := &fakePhone{}
	out := e.mustRun(f, nil, "inbox", "show", "1", "--keep-unread")
	for _, want := range []string{"michele — Michèle (+687000001)", "CRM-0001", "Bonjour, à demain pour la livraison du colis"} {
		if !strings.Contains(out, want) {
			t.Errorf("manque %q :\n%s", want, out)
		}
	}
	if doc := decode(t, e.mustRun(f, nil, "inbox", "list", "--json")); doc["unread"] != 5.0 {
		t.Errorf("--keep-unread a marqué lu : %v", doc["unread"])
	}
	if doc := decode(t, e.mustRun(f, nil, "inbox", "show", "1", "--json")); doc["read"] != true {
		t.Errorf("show --json ne marque pas lu : %v", doc)
	}
	if out := e.mustRun(f, nil, "inbox", "list"); !strings.Contains(out, "4 non lus") {
		t.Errorf("après show :\n%s", out)
	}
	if out := e.mustRun(f, nil, "inbox", "show", "4"); !strings.Contains(out, "demandée — bsms inbox stop 4 pour l'appliquer") {
		t.Errorf("STOP :\n%s", out)
	}
	out = e.mustRun(f, nil, "inbox", "show", "1", "--mask")
	if strings.Contains(out, "+687000001") || strings.Contains(out, "livraison") || strings.Contains(out, "CRM-0001") {
		t.Errorf("masqué :\n%s", out)
	}
	if _, errOut, code := e.run(f, nil, "inbox", "show", "99"); code != 1 || !strings.Contains(errOut, "SMS reçu #99 introuvable") {
		t.Errorf("inconnu : %d %s", code, errOut)
	}
}

func TestInboxStop(t *testing.T) {
	e := receivedBook(t)
	f := &fakePhone{}
	out := e.mustRun(f, nil, "inbox", "stop", "4")
	day := e.clock.now().Add(-30 * time.Minute).Local().Format("02/01/2006")
	if !strings.Contains(out, "zoe refuse désormais les SMS (depuis le "+day+", date du SMS reçu)") {
		t.Errorf("stop :\n%s", out)
	}
	if c := decode(t, e.mustRun(f, nil, "contact", "show", "zoe", "--json")); c["contact"].(map[string]any)["sms_opt_out"] != true {
		t.Errorf("contact %v", c)
	}
	if out := e.mustRun(f, nil, "inbox", "show", "4"); !strings.Contains(out, "appliquée le") {
		t.Errorf("show après stop :\n%s", out)
	}
	if out := e.mustRun(f, nil, "inbox", "stop", "4"); !strings.Contains(out, "zoe refusait déjà les SMS depuis le "+day+" : rien de changé") {
		t.Errorf("déjà :\n%s", out)
	}
	for id, want := range map[string]string{
		"1":  "le SMS #1 n'est pas une demande de désinscription",
		"5":  "expéditeur inconnu du carnet",
		"99": "SMS reçu #99 introuvable",
	} {
		if _, errOut, code := e.run(f, nil, "inbox", "stop", id); code != 1 || !strings.Contains(errOut, want) {
			t.Errorf("stop %s : %d %s", id, code, errOut)
		}
	}
	if _, errOut, _ := e.run(f, nil, "inbox", "stop", "5", "--mask"); strings.Contains(errOut, "+687000099") ||
		!strings.Contains(errOut, "expéditeur inconnu du carnet") {
		t.Errorf("stop masqué : %s", errOut)
	}
	// One number, one contact (026): the STOP of paul's number applies to paul.
	if out := e.mustRun(f, nil, "inbox", "stop", "2"); !strings.Contains(out, "paul refuse désormais les SMS") {
		t.Errorf("stop 2 :\n%s", out)
	}
}

func TestInboxPurge(t *testing.T) {
	e := receivedBook(t)
	f := &fakePhone{devices: onePhone}
	for _, args := range [][]string{{}, {"--json"}, {"--older-than", "1h", "--before", "2026-12-01"},
		{"--older-than", "hier"}, {"--before", "demain"}} {
		if _, errOut, code := e.run(f, nil, append([]string{"inbox", "purge"}, args...)...); code != 2 {
			t.Errorf("%v : code %d, %q", args, code, errOut)
		}
	}
	setInteractive(t, true)
	if _, errOut, code := e.run(f, strings.NewReader("n\n"), "inbox", "purge"); code != 1 ||
		!strings.Contains(errOut, "Effacer 5 SMS reçus ? [o/N]") || e.receivedCount(t) != 5 {
		t.Fatalf("refus : code %d, %q", code, errOut)
	}
	out, _, code := e.run(f, strings.NewReader("o\n"), "inbox", "purge", "--older-than", "1h")
	if code != 0 || out != "2 SMS reçus effacés de la base (rien n'est touché sur le téléphone)\n" || e.receivedCount(t) != 3 {
		t.Fatalf("--older-than : code %d, %q", code, out)
	}
	if out := e.mustRun(f, nil, "inbox", "purge", "--older-than", "1h"); out != "aucun SMS reçu à effacer\n" {
		t.Errorf("rien à effacer : %q", out)
	}
	tomorrow := e.clock.now().Add(24 * time.Hour).Format(time.RFC3339)
	if out := e.mustRun(f, nil, "inbox", "purge", "--before", tomorrow, "--force", "--json"); out != "{\n  \"removed\": 3\n}\n" &&
		strings.Join(strings.Fields(out), "") != `{"removed":3}` {
		t.Errorf("--before --json : %q", out)
	}
}

// An SMS erased by purge is not fetched again, and the phone is untouched.
func TestInboxPurgeNotRefetched(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	enableInbox(t, e, f, 2)
	e.mustRun(f, nil, "inbox", "fetch")
	e.mustRun(f, nil, "inbox", "purge", "--force")
	if out := e.mustRun(f, nil, "inbox", "fetch"); strings.TrimSpace(out) != "aucun nouveau SMS" || e.receivedCount(t) != 0 {
		t.Errorf("relevé à nouveau : %q", out)
	}
	if len(f.changes) != 0 {
		t.Errorf("téléphone modifié : %v", f.changes)
	}
}

// 030: --follow shows the last SMS of the filter, the oldest first, then
// each new one saved by another process, once, without marking them read.
func TestInboxListFollow(t *testing.T) {
	e := receivedBook(t)
	f := &fakePhone{}
	e.mustRun(f, nil, "config", "set", "inbox.enabled", "true")
	other := e.open()
	other.bell = newJournalBell()

	ctx, cancel := context.WithCancel(context.Background())
	run := *e
	run.ctx = ctx
	type result struct {
		out, errOut string
		code        int
	}
	done := make(chan result, 1)
	go func() {
		out, errOut, code := run.run(f, nil, "inbox", "list", "--follow", "--from", "famille", "--limit", "2", "--json")
		done <- result{out, errOut, code}
	}()
	time.Sleep(300 * time.Millisecond)
	now := other.now()
	for i, sender := range []string{"+687000099", "+687000001"} {
		if _, _, err := other.insertReceived(onePhone[0].Address, fmt.Sprint(10+i), sender, now, "nouveau "+sender); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(1500 * time.Millisecond)
	cancel()
	r := <-done
	var ids []string
	for line := range strings.Lines(r.out) {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("ligne %q : %v", line, err)
		}
		ids = append(ids, fmt.Sprint(m["id"]))
	}
	if r.code != 0 || strings.Join(ids, ",") != "2,4,7" {
		t.Errorf("--follow : code %d, %v\n%s", r.code, ids, r.out)
	}
	if !strings.Contains(r.errOut, "aucune relève en cours") {
		t.Errorf("avertissement manquant : %q", r.errOut)
	}
	if n, _ := other.unreadReceived(); n != 7 {
		t.Errorf("non lus %d, attendu 7", n)
	}
}

func TestInboxListFollowChecks(t *testing.T) {
	e := receivedBook(t)
	f := &fakePhone{}
	if _, errOut, code := e.run(f, nil, "inbox", "list", "--follow", "--until", "2027-01-01"); code != 2 ||
		!strings.Contains(errOut, "--until et --follow sont incompatibles") {
		t.Errorf("--until : code %d %q", code, errOut)
	}
	// Disabled reception, then a running inbox fetch --watch: the right warning, or none.
	for _, c := range []struct {
		watch bool
		want  string
	}{{false, inboxDisabledHint}, {true, ""}} {
		if c.watch {
			e.mustRun(f, nil, "config", "set", "inbox.enabled", "true")
			release := holdWatchLock(e.open().path)
			if release == nil {
				t.Fatal("verrou de watch")
			}
			defer release()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		run := *e
		run.ctx = ctx
		_, errOut, code := run.run(f, nil, "inbox", "list", "--follow")
		cancel()
		if code != 0 || (c.want == "") != (strings.TrimSpace(errOut) == "") || !strings.Contains(errOut, c.want) {
			t.Errorf("watch=%v : code %d %q", c.watch, code, errOut)
		}
	}
}

// 030: --timeout never ends a --follow (inbox list and events).
func TestFollowIgnoresTimeout(t *testing.T) {
	e := receivedBook(t)
	for _, args := range [][]string{{"inbox", "list"}, {"events"}} {
		ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
		run := *e
		run.ctx = ctx
		began := time.Now()
		_, errOut, code := run.run(&fakePhone{}, nil, append(args, "--follow", "--timeout", "100ms")...)
		cancel()
		if took := time.Since(began); code != 0 || took < 600*time.Millisecond {
			t.Errorf("%v : code %d après %s %q", args, code, took, errOut)
		}
	}
}
