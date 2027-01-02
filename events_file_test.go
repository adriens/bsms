package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fileSeqs reads the seq of each complete line of the file at path.
func fileSeqs(t *testing.T, path string) []int64 {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var seqs []int64
	for _, l := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		var e struct{ Seq int64 }
		if json.Unmarshal([]byte(l), &e) == nil && e.Seq > 0 {
			seqs = append(seqs, e.Seq)
		}
	}
	return seqs
}

// wantSeqs checks that the file has each event after from once, in order.
func wantSeqs(t *testing.T, st *store, path string, from int64) {
	t.Helper()
	last, err := st.lastSeq()
	if err != nil {
		t.Fatal(err)
	}
	got := fileSeqs(t, path)
	if int64(len(got)) != last-from {
		t.Fatalf("%d lignes, attendu %d : %v", len(got), last-from, got)
	}
	for i, s := range got {
		if s != from+1+int64(i) {
			t.Fatalf("ligne %d : seq %d, attendu %d (%v)", i, s, from+1+int64(i), got)
		}
	}
}

func TestEventsFile(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	e.mustRun(f, nil, "send", "--no-poll", "+687000001", "avant")
	if _, errOut, code := e.run(f, nil, "config", "set", "events.file", "relatif.jsonl"); code != 2 ||
		!strings.Contains(errOut, "fichier du journal invalide") {
		t.Errorf("relatif : code %d %q", code, errOut)
	}
	e.mustRun(f, nil, "config", "set", "events.file", "~/ev/events.jsonl")
	path := filepath.Join(dir, "ev", "events.jsonl")
	st := e.open()
	from, _ := st.lastSeq()
	if _, errOut, code := e.run(f, nil, "config", "set", "inbox.file", "~/ev/events.jsonl"); code != 2 ||
		!strings.Contains(errOut, "deux fichiers différents") {
		t.Errorf("même fichier : code %d %q", code, errOut)
	}
	e.mustRun(f, nil, "config", "set", "inbox.file", "~/ev/inbox.jsonl")
	if _, _, code := e.run(f, nil, "config", "set", "events.file", "~/ev/inbox.jsonl"); code != 2 {
		t.Errorf("même fichier, l'autre sens : code %d", code)
	}

	e.mustRun(f, nil, "send", "--no-poll", "+687000001", "un")
	e.mustRun(f, nil, "send", "--no-poll", "+687000002", "deux")
	wantSeqs(t, st, path, from)
	data, _ := os.ReadFile(path)
	if bytes.Contains(data, []byte("687000001")) || bytes.Contains(data, []byte(`"un"`)) {
		t.Errorf("donnée personnelle :\n%s", data)
	}
	evs, err := st.eventsAfter(from, 10, eventFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var want bytes.Buffer
	for _, ev := range evs.Events {
		printJSONLine(&want, ev)
	}
	if string(data) != want.String() {
		t.Errorf("fichier :\n%s\nattendu :\n%s", data, want.String())
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("fichier %v", info.Mode())
	}
	if info, _ := os.Stat(filepath.Dir(path)); info.Mode().Perm() != 0o700 {
		t.Errorf("dossier %v", info.Mode())
	}
	if out := e.mustRun(f, nil, "about", "--json"); !strings.Contains(out, `"file":"~/ev/events.jsonl"`) {
		t.Errorf("about :\n%s", out)
	}

	e.mustRun(f, nil, "config", "set", "events.file", "")
	e.mustRun(f, nil, "send", "--no-poll", "+687000003", "trois")
	if after, _ := os.ReadFile(path); !bytes.Equal(after, data) {
		t.Error("écrit après désactivation")
	}
}

// A failure does not fail the command, is reported once per series, and the
// file is completed when writing works again (US2).
func TestEventsFileFails(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	path := filepath.Join(t.TempDir(), "events.jsonl")
	e.mustRun(f, nil, "config", "set", "events.file", path)
	st := e.open()
	from, _ := st.lastSeq()
	if err := os.Mkdir(path, 0o700); err != nil { // a directory: every write fails
		t.Fatal(err)
	}
	_, errOut, code := e.run(f, nil, "send", "--no-poll", "+687000001", "un")
	if code != 0 || !strings.Contains(errOut, "fichier du journal") {
		t.Errorf("code %d %q", code, errOut)
	}
	if _, errOut, _ := e.run(f, nil, "send", "--no-poll", "+687000002", "deux"); errOut != "" {
		t.Errorf("deuxième avertissement : %q", errOut)
	}
	evs, err := st.events(eventFilter{Names: []string{"events_file_failed"}})
	if err != nil || len(evs) != 1 || strings.Contains(evs[0].Cause, path) {
		t.Fatalf("événements %+v %v", evs, err)
	}
	if out := e.mustRun(f, nil, "about"); !strings.Contains(out, "en échec") {
		t.Errorf("about :\n%s", out)
	}
	os.Remove(path)
	e.mustRun(f, nil, "send", "--no-poll", "+687000003", "trois")
	wantSeqs(t, st, path, from)
	if s, _ := st.eventsFileStatus(st.db); s.Error != "" {
		t.Errorf("échec non effacé : %q", s.Error)
	}
}

// Stopped between the write and the commit: no duplicate; an incomplete
// last line is ended; events pruned before written are counted (US2).
func TestEventsFileRecovery(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	path := filepath.Join(t.TempDir(), "events.jsonl")
	e.mustRun(f, nil, "config", "set", "events.file", path)
	st := e.open()
	from, _ := st.lastSeq()
	e.mustRun(f, nil, "send", "--no-poll", "+687000001", "un")
	if _, err := st.db.Exec(`UPDATE events_file SET seq = ?`, from); err != nil {
		t.Fatal(err)
	}
	e.mustRun(f, nil, "send", "--no-poll", "+687000002", "deux")
	wantSeqs(t, st, path, from)

	fh, _ := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	fh.WriteString(`{"seq":9`)
	fh.Close()
	e.mustRun(f, nil, "send", "--no-poll", "+687000003", "trois")
	wantSeqs(t, st, path, from)

	cur, _ := st.lastSeq()
	os.Remove(path)
	e.mustRun(f, nil, "send", "--no-poll", "+687000004", "quatre") // cur+1
	if _, err := st.db.Exec(`UPDATE events_file SET seq = ?`, cur); err != nil {
		t.Fatal(err)
	}
	os.Remove(path)
	if _, err := st.db.Exec(`DELETE FROM event WHERE seq <= ?`, cur+1); err != nil { // pruned
		t.Fatal(err)
	}
	st.record(event{Event: "phone_back"})
	evs, err := st.events(eventFilter{Names: []string{"events_file_missed"}})
	if err != nil || len(evs) != 1 || evs[0].Count != 1 {
		t.Fatalf("événements %+v %v", evs, err)
	}
	wantSeqs(t, st, path, cur+1)
}

// Two processes writing the journal at once: each event once, in order.
func TestEventsFileConcurrent(t *testing.T) {
	e := newTestEnv(t)
	path := filepath.Join(t.TempDir(), "events.jsonl")
	a, b := e.open(), e.open()
	if err := a.setSetting(eventsFileS, path); err != nil {
		t.Fatal(err)
	}
	from, _ := a.lastSeq()
	var wg sync.WaitGroup
	for _, st := range []*store{a, b} {
		wg.Go(func() {
			for range 40 {
				if _, err := st.record(event{Event: "phone_back"}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	wantSeqs(t, a, path, from)
}

// Renamed by logrotate: a new file; changed path: starts at the change (US3).
func TestEventsFileRotation(t *testing.T) {
	e := newTestEnv(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "events.jsonl")
	st := e.open()
	if err := st.setSetting(eventsFileS, path); err != nil {
		t.Fatal(err)
	}
	st.record(event{Event: "phone_back"})
	os.Rename(path, path+".1")
	from, _ := st.lastSeq()
	st.record(event{Event: "phone_back"})
	wantSeqs(t, st, path, from)
	if got := fileSeqs(t, path+".1"); len(got) != 1 || got[0] != from {
		t.Errorf("ancien fichier : %v", got)
	}

	other := filepath.Join(dir, "autre.jsonl")
	if err := st.setSetting(eventsFileS, other); err != nil {
		t.Fatal(err)
	}
	from, _ = st.lastSeq()
	st.record(event{Event: "phone_back"})
	wantSeqs(t, st, other, from)
	if got := fileSeqs(t, path); len(got) != 1 {
		t.Errorf("fichier précédent complété : %v", got)
	}
}

// serve completes the file after a failure without any new event (FR-006).
func TestServeEventsFile(t *testing.T) {
	old := eventsFileEvery
	eventsFileEvery = 50 * time.Millisecond
	t.Cleanup(func() { eventsFileEvery = old })
	e := newTestEnv(t)
	path := filepath.Join(t.TempDir(), "events.jsonl")
	st := e.open()
	if err := st.setSetting(eventsFileS, path); err != nil {
		t.Fatal(err)
	}
	from, _ := st.lastSeq()
	_, stop := startServe(t, e, &fakePhone{}, "--no-poll", "--json")
	defer stop()
	time.Sleep(100 * time.Millisecond)
	os.Mkdir(path, 0o700)
	st.record(event{Event: "phone_back"})
	os.Remove(path)
	deadline := time.Now().Add(5 * time.Second)
	for {
		last, _ := st.lastSeq()
		if data, _ := os.ReadFile(path); bytes.Count(data, []byte("\n")) == int(last-from) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fichier pas complété par serve")
		}
		time.Sleep(20 * time.Millisecond)
	}
	wantSeqs(t, st, path, from)
}
