package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestInboxFetch(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	if _, errOut, code := e.run(f, nil, "inbox", "fetch"); code != 1 || !strings.Contains(errOut, inboxDisabledHint) {
		t.Fatalf("désactivée : code %d, %q", code, errOut)
	}
	enableInbox(t, e, f, 2)
	f.receive("+687000002", e.clock.now().Add(-72*time.Hour), "ancien")
	if out := e.mustRun(f, nil, "inbox", "fetch"); strings.TrimSpace(out) != "2 nouveaux SMS (2 vus sur le téléphone)" {
		t.Fatalf("relève %q", out)
	}
	if out := e.mustRun(f, nil, "inbox", "fetch"); strings.TrimSpace(out) != "aucun nouveau SMS" {
		t.Fatalf("seconde relève %q", out)
	}
	if out := e.mustRun(f, nil, "inbox", "fetch", "--since", "7d"); strings.TrimSpace(out) !=
		"1 nouveau SMS (3 vus sur le téléphone), dont 1 anciens rangés sans rien déclencher" {
		t.Fatalf("--since %q", out)
	}
	out := e.mustRun(f, nil, "inbox", "fetch", "--since", "7d", "--json")
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil || doc["new"] != 0.0 || doc["seen"] != 3.0 ||
		doc["stopped_early"] != false || len(doc) != 3 {
		t.Fatalf("JSON %q", out)
	}
	if err := e.open().setSetting(inboxRetention, "30d"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"--since", "40d"}, {"--since", "hier"}, {"--interval", "30s"},
		{"--watch", "--interval", "5s"}, {"--watch", "--interval", "2h"}} {
		if _, errOut, code := e.run(f, nil, append([]string{"inbox", "fetch"}, args...)...); code != 2 {
			t.Errorf("%v : code %d, %q", args, code, errOut)
		}
	}
	f.inboxErr = errors.New("liste impossible")
	if _, _, code := e.run(f, nil, "inbox", "fetch"); code != 1 {
		t.Errorf("téléphone en échec : code %d", code)
	}
	f.inboxErr = nil
	release, err := acquireTransferLock(context.Background(), e.lockDir)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, errOut, code := e.run(f, nil, "inbox", "fetch", "--timeout", "200ms"); code != 1 ||
		!strings.Contains(errOut, "téléphone occupé (envoi ou relève en cours)") {
		t.Errorf("occupé : code %d, %q", code, errOut)
	}
}

// watchSteps replaces watchSleep: each call runs the next step, and the
// loop stops once they are all done.
func watchSteps(t *testing.T, steps ...func()) {
	t.Helper()
	old := watchSleep
	t.Cleanup(func() { watchSleep = old })
	watchSleep = func(context.Context, time.Duration) error {
		if len(steps) == 0 {
			return context.Canceled
		}
		steps[0]()
		steps = steps[1:]
		return nil
	}
}

func TestInboxFetchWatch(t *testing.T) {
	e := newTestEnv(t)
	addressBook(e)
	f := &fakePhone{devices: onePhone}
	enableInbox(t, e, f, 1)
	watchSteps(t,
		func() { f.inboxErr = errors.New("liste impossible") },
		func() {
			f.inboxErr = nil
			f.receive("+687000099", e.clock.now(), "STOP")
		})
	out, errOut, code := e.run(f, nil, "inbox", "fetch", "--watch")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if code != 0 || len(lines) != 2 || !strings.Contains(lines[0], "michele — Michèle (+687000001)  Bonjour 0") ||
		!strings.HasSuffix(lines[1], "+687000099  STOP  ⚑ désinscription") {
		t.Fatalf("code %d :\n%s", code, out)
	}
	if !strings.Contains(errOut, "relève toutes les 1m0s") || !strings.Contains(errOut, "relève impossible") {
		t.Errorf("stderr %q", errOut)
	}

	watchSteps(t, func() { f.receive("+687000002", e.clock.now(), "Oui") })
	out, _, code = e.run(f, nil, "inbox", "fetch", "--watch", "--json", "--interval", "30s")
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); code != 0 || err != nil || doc["text"] != "Oui" || doc["id"] != 3.0 {
		t.Fatalf("JSON code %d : %q", code, out)
	}

	holdServe(t, e, false)
	if _, errOut, code := e.run(f, nil, "inbox", "fetch", "--watch"); code != 1 ||
		!strings.Contains(errOut, "bsms serve relève déjà ces SMS") {
		t.Errorf("avec serve : code %d, %q", code, errOut)
	}
}

// Without serve, a fetch that queued mesh chunks sends them (research R11);
// a node down only warns, the fetch succeeded.
func TestInboxFetchMesh(t *testing.T) {
	e, st, n := meshPassEnv(t)
	f := &fakePhone{devices: onePhone}
	enableInbox(t, e, f, 0)
	seedBook(t, st)
	putSetting(st.db, meshEnabledS, "true")
	putSetting(st.db, meshSinceS, ts(e.clock.now()))
	st.setMeshRight("jeanne", "famille", true)

	e.clock.add(time.Minute)
	f.receive("+687000001", e.clock.now(), "mesh:famille Bien arrivée")
	out := e.mustRun(f, nil, "inbox", "fetch")
	if !strings.Contains(out, "mesh : 1 message remis au nœud") || len(n.packets()) != 1 {
		t.Fatalf("%q", out)
	}
	if out = e.mustRun(f, nil, "inbox", "fetch"); strings.Contains(out, "mesh") {
		t.Fatalf("rien de nouveau : %q", out)
	}

	n.close()
	e.clock.add(time.Minute)
	f.receive("+687000001", e.clock.now(), "mesh:famille Toujours là")
	out, errOut, code := e.run(f, nil, "inbox", "fetch", "--json")
	var doc struct {
		Mesh meshFetchJSON `json:"mesh"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || code != 0 || doc.Mesh.Pending != 1 ||
		!strings.Contains(doc.Mesh.Error, "nœud injoignable") {
		t.Fatalf("%d %q %q", code, out, errOut)
	}
}

// Android lists only the 100 most recent messages and ignores the offsets
// past them: the fetch pages by date, even through messages of the same
// second, and a long history takes several fetches of at most 200.
func TestInboxFetchPagesByDate(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	enableInbox(t, e, f, 0)
	now := e.clock.now()
	for i := range 250 {
		// Three messages per second: the pages end in the middle of a second.
		f.receive("+687000002", now.Add(-time.Duration(i/3)*time.Hour-time.Duration(i%3)*time.Millisecond),
			fmt.Sprintf("message %d", i))
	}
	var doc struct {
		New          int  `json:"new"`
		Seen         int  `json:"seen"`
		StoppedEarly bool `json:"stopped_early"`
	}
	for i, want := range []struct{ new, seen int }{{200, 201}, {50, 250}, {0, 250}} {
		out := e.mustRun(f, nil, "inbox", "fetch", "--since", "30d", "--json")
		if err := json.Unmarshal([]byte(out), &doc); err != nil || doc.New != want.new || doc.Seen != want.seen ||
			doc.StoppedEarly != (want.new == 200) {
			t.Fatalf("relève %d : %q", i+1, out)
		}
	}
}
