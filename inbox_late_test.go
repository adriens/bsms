package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 031: a new SMS received longer than inbox.live_window before its fetch is
// stored silently: no sms_received, no inbox.file line; one inbox_late sums
// them up. 0 makes every SMS live again.
func TestInboxLate(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	enableInbox(t, e, f, 0)
	st := e.open()
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(os.Getenv("HOME"), "inbox.jsonl")
	e.mustRun(f, nil, "config", "set", "inbox.file", path)

	e.clock.add(5 * 24 * time.Hour)
	now := e.clock.now()
	f.receive("+687000002", now.Add(-3*24*time.Hour), "vieux")
	f.receive("+687000003", now.Add(-25*time.Hour), "STOP")
	f.receive("+687000004", now.Add(-time.Hour), "récent")
	f.receive("+687000005", now.Add(time.Hour), "téléphone en avance")
	out := e.mustRun(f, nil, "inbox", "fetch", "--json", "--since", "7d")
	if !strings.Contains(out, `"new":4`) || !strings.Contains(out, `"late":2`) {
		t.Errorf("relève : %s", out)
	}
	if n := countEvents(t, st, "sms_received"); n != 2 {
		t.Errorf("%d sms_received, attendu 2", n)
	}
	if ev := lastEvent(t, st, "inbox_late"); ev.Count != 2 || ev.Level != "info" ||
		ev.Cause != "reçus plus de 24 h avant la relève ; le plus ancien il y a 3 j" {
		t.Errorf("inbox_late : %+v", ev)
	}
	var stops, unread int
	st.db.QueryRow(`SELECT count(*) FILTER (WHERE stop_request), count(*) FILTER (WHERE read_at IS NULL) FROM inbox`).
		Scan(&stops, &unread)
	if stops != 1 || unread != 4 {
		t.Errorf("STOP %d, non lus %d", stops, unread)
	}
	data, _ := os.ReadFile(path)
	if s := string(data); strings.Count(s, "\n") != 2 || strings.Contains(s, "vieux") || strings.Contains(s, "STOP") {
		t.Errorf("fichier :\n%s", s)
	}
	var leak int
	st.db.QueryRow(`SELECT count(*) FROM event WHERE cause LIKE '%687%' OR cause LIKE '%vieux%'`).Scan(&leak)
	if leak != 0 {
		t.Error("numéro ou texte dans le journal")
	}

	// Nothing late: no inbox_late.
	e.clock.add(time.Minute)
	f.receive("+687000006", e.clock.now(), "frais")
	e.mustRun(f, nil, "inbox", "fetch")
	if n := countEvents(t, st, "inbox_late"); n != 1 {
		t.Errorf("%d inbox_late", n)
	}

	// 0: always live, as before 031.
	e.mustRun(f, nil, "config", "set", "inbox.live_window", "0")
	f.receive("+687000007", e.clock.now().Add(-30*24*time.Hour), "très vieux")
	e.mustRun(f, nil, "inbox", "fetch", "--since", "60d")
	if n := countEvents(t, st, "sms_received"); n != 4 {
		t.Errorf("fenêtre 0 : %d sms_received, attendu 4", n)
	}
}

// 031: a late SMS is never forwarded to the mesh, but mesh:stop still goes
// through its protection.
func TestInboxLateMesh(t *testing.T) {
	e, st := meshRouteEnv(t)
	old := e.clock.now().Add(-2 * time.Hour)
	if _, _, err := st.saveReceived("tel", "a", "+687000001", old, "mesh:famille à transférer", true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.saveReceived("tel", "b", "+687000099", old, "mesh:stop", true); err != nil {
		t.Fatal(err)
	}
	var names string
	st.db.QueryRow(`SELECT coalesce(group_concat(name), '') FROM event
		WHERE (name LIKE 'mesh_%' AND name != 'mesh_rights_changed') OR name = 'sms_received'`).
		Scan(&names)
	if names != "mesh_stop_refused" {
		t.Errorf("événements : %q", names)
	}
}

// 031: inbox.live_window is 0 or 1h to 365d, shown by about when set.
func TestInboxLiveWindowSetting(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	for _, v := range []string{"30m", "366d", "demain"} {
		if _, errOut, code := e.run(f, nil, "config", "set", "inbox.live_window", v); code != 2 ||
			!strings.Contains(errOut, "de 1h à 365d") {
			t.Errorf("%s : code %d %q", v, code, errOut)
		}
	}
	enableInbox(t, e, f, 0)
	if out := e.mustRun(f, nil, "about", "--json"); strings.Contains(out, "live_window") {
		t.Errorf("défaut affiché :\n%s", out)
	}
	for _, v := range []string{"1h", "365d", "0", "3d"} {
		e.mustRun(f, nil, "config", "set", "inbox.live_window", v)
	}
	if c, err := e.open().inboxConfig(); err != nil || c.LiveWindow != 3*24*time.Hour {
		t.Errorf("%v %v", c.LiveWindow, err)
	}
	if out := e.mustRun(f, nil, "about", "--json"); !strings.Contains(out, `"live_window":"3d"`) {
		t.Errorf("about --json :\n%s", out)
	}
	if out := e.mustRun(f, nil, "about"); !strings.Contains(out, "fenêtre de déclenchement") {
		t.Errorf("about :\n%s", out)
	}
}

// 031: inbox list --follow shows the live SMS saved with a late one, never
// the late one.
func TestInboxLateFollow(t *testing.T) {
	e := receivedBook(t)
	f := &fakePhone{}
	e.mustRun(f, nil, "config", "set", "inbox.enabled", "true")
	other := e.open()
	other.bell = newJournalBell()
	ctx, cancel := context.WithCancel(context.Background())
	run := *e
	run.ctx = ctx
	done := make(chan string, 1)
	go func() {
		out, _, _ := run.run(f, nil, "inbox", "list", "--follow", "--limit", "1")
		done <- out
	}()
	time.Sleep(300 * time.Millisecond)
	now := other.now()
	other.saveReceived(onePhone[0].Address, "20", "+687000001", now.Add(-72*time.Hour), "ancien", true)
	other.saveReceived(onePhone[0].Address, "21", "+687000001", now, "actuel", false)
	time.Sleep(1500 * time.Millisecond)
	cancel()
	if out := <-done; strings.Contains(out, "ancien") || !strings.Contains(out, "actuel") {
		t.Errorf("--follow :\n%s", out)
	}
}
