package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 030: each new received SMS, and only a new one, adds the object of inbox
// list --json on one line to inbox.file (0600, in a 0700 directory).
func TestInboxFile(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	enableInbox(t, e, f, 2)
	e.mustRun(f, nil, "inbox", "fetch")
	dir := t.TempDir()
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatal("fichier créé sans réglage")
	}

	t.Setenv("HOME", dir)
	if _, errOut, code := e.run(f, nil, "config", "set", "inbox.file", "relatif.jsonl"); code != 2 ||
		!strings.Contains(errOut, "un chemin absolu") {
		t.Errorf("relatif : code %d %q", code, errOut)
	}
	e.mustRun(f, nil, "config", "set", "inbox.file", "~/in/inbox.jsonl")
	path := filepath.Join(dir, "in", "inbox.jsonl")
	if got, _ := getSetting(e.open().db, inboxFileS); got != path {
		t.Fatalf("réglage %q, attendu %q", got, path)
	}
	if out := e.mustRun(f, nil, "about", "--json"); !strings.Contains(out, `"file":"~/in/inbox.jsonl"`) {
		t.Errorf("about :\n%s", out)
	}

	e.clock.add(60e9)
	f.receive("+687000002", e.clock.now(), `a <b> & "c"`)
	e.clock.add(60e9)
	f.receive("+687000003", e.clock.now(), "deux")
	e.mustRun(f, nil, "inbox", "fetch")
	e.mustRun(f, nil, "inbox", "fetch", "--since", "7d") // nothing new: no line
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	list := e.mustRun(f, nil, "inbox", "list", "--json", "--limit", "2")
	var doc struct{ SMS []json.RawMessage }
	if err := json.Unmarshal([]byte(list), &doc); err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 || !strings.HasSuffix(string(data), "\n") || lines[0] != string(doc.SMS[1]) ||
		lines[1] != string(doc.SMS[0]) {
		t.Errorf("fichier :\n%s\nattendu :\n%s", data, list)
	}
	for p, want := range map[string]os.FileMode{path: 0o600, filepath.Dir(path): 0o700} {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s : %v %v", p, fi.Mode(), err)
		}
	}

	// Truncated by logrotate (copytruncate): the next line starts the file.
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	e.clock.add(60e9)
	f.receive("+687000004", e.clock.now(), "trois")
	e.mustRun(f, nil, "inbox", "fetch")
	if data, _ := os.ReadFile(path); strings.Count(string(data), "\n") != 1 || !strings.Contains(string(data), "trois") {
		t.Errorf("après troncature : %q", data)
	}

	// Disabled: nothing more is written, the file stays.
	e.mustRun(f, nil, "config", "set", "inbox.file", "")
	e.clock.add(60e9)
	f.receive("+687000005", e.clock.now(), "quatre")
	e.mustRun(f, nil, "inbox", "fetch")
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "quatre") {
		t.Errorf("désactivé : %q", data)
	}
}

// 030: a file that cannot be written warns once and never loses an SMS.
func TestInboxFileFails(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	enableInbox(t, e, f, 2)
	dir := t.TempDir() // a directory: every write fails
	e.mustRun(f, nil, "config", "set", "inbox.file", dir)
	out, errOut, code := e.run(f, nil, "inbox", "fetch")
	if code != 0 || !strings.Contains(out, "2 nouveaux SMS") || !strings.Contains(errOut, "fichier des SMS reçus : ") {
		t.Errorf("code %d\n%s\n%s", code, out, errOut)
	}
	if n := e.receivedCount(t); n != 2 {
		t.Errorf("%d SMS en base", n)
	}
	evs, err := e.open().events(eventFilter{Names: []string{"inbox_file_failed"}})
	if err != nil || len(evs) != 1 || evs[0].Cause == "" || strings.Contains(evs[0].Cause, "Bonjour") {
		t.Errorf("événements %+v %v", evs, err)
	}
}
