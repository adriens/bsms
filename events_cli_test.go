package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestEventsCmd(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	if out := e.mustRun(f, nil, "events"); !strings.Contains(out, "aucun événement") {
		t.Errorf("vide : %q", out)
	}
	e.mustRun(f, nil, "send", "--queue", "--no-poll", "+687000001", "un")
	e.mustRun(f, nil, "send", "--queue", "--no-poll", "+687000002", "deux")
	st := e.open()
	st.db.Exec(`UPDATE sms SET state = 'sending' WHERE id = 1`)
	st.with(sourceServe).finish(1, stateRejected, "refusé par l'opérateur")
	e.clock.add(time.Minute)
	e.mustRun(f, nil, "queue", "replay", "1")
	e.mustRun(f, nil, "queue", "cancel", "2")

	out := e.mustRun(f, nil, "events")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 6 || !strings.Contains(lines[0], "annulé") || !strings.Contains(lines[5], "mis en file") {
		t.Fatalf("plus récents d'abord :\n%s", out)
	}
	if !strings.Contains(out, "serve") || !strings.Contains(out, "#1 → #3") || strings.Contains(out, "687000") {
		t.Errorf("origine, rejeu ou numéro :\n%s", out)
	}

	// SC-006: --sms follows an SMS from its queueing to its replay.
	out = e.mustRun(f, nil, "events", "--sms", "1", "--json")
	var doc struct {
		Events []event
		Total  int
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if journalNames(doc.Events) != "replayed/cli rejected/serve enqueued/cli" || doc.Total != 3 ||
		doc.Events[0].Ref != 3 || doc.Events[1].Cause != "refusé par l'opérateur" || doc.Events[1].Level != "warn" {
		t.Errorf("--sms : %s", out)
	}
	out = e.mustRun(f, nil, "events", "--level", "warn", "--source", "serve", "--name", "rejected", "--limit", "1", "--json")
	if err := json.Unmarshal([]byte(out), &doc); err != nil || len(doc.Events) != 1 || doc.Total != 1 {
		t.Errorf("filtres : %s", out)
	}
	if out := e.mustRun(f, nil, "events", "--since", "30s"); strings.Count(out, "\n") != 3 {
		t.Errorf("--since :\n%s", out)
	}

	// A trailing * selects a family.
	st.record(event{Event: "mesh_rights_changed", State: "allow", Count: 1, Channel: "famille"})
	out = e.mustRun(f, nil, "events", "--name", "mesh_*", "--name", "cancel*", "--json")
	if err := json.Unmarshal([]byte(out), &doc); err != nil || journalNames(doc.Events) != "mesh_rights_changed/cli cancelled/cli" ||
		doc.Events[0].Channel != "famille" {
		t.Errorf("--name mesh_* : %s", out)
	}

	for _, args := range [][]string{
		{"--level", "debug"}, {"--name", "inconnu"}, {"--name", "zz*"}, {"--source", "web"}, {"--limit", "0"},
		{"--follow", "--until", "2027-01-01"}, {"--since", "hier"}, {"x"},
	} {
		if _, errOut, code := e.run(f, nil, append([]string{"events"}, args...)...); code != 2 {
			t.Errorf("%v : code %d %s", args, code, errOut)
		}
	}
}

func TestEventsFollow(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{devices: onePhone}
	e.mustRun(f, nil, "send", "--queue", "--no-poll", "+687000001", "un")
	e.mustRun(f, nil, "send", "--queue", "--no-poll", "+687000002", "deux")
	other := e.open()
	other.bell = newJournalBell()

	ctx, cancel := context.WithCancel(context.Background())
	run := *e
	run.ctx = ctx
	done := make(chan string, 1)
	go func() {
		out, _, code := run.run(f, nil, "events", "--follow", "--limit", "1", "--json")
		if code != 0 {
			out += " code " + string(rune('0'+code))
		}
		done <- out
	}()
	time.Sleep(300 * time.Millisecond)
	other.with(sourceAPI).cancel(1)
	time.Sleep(1500 * time.Millisecond)
	cancel()
	out := <-done
	var got []event
	for line := range strings.Lines(out) {
		var ev event
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("ligne %q : %v", line, err)
		}
		got = append(got, ev)
	}
	if journalNames(got) != "enqueued/cli cancelled/api" || got[0].ID != 2 {
		t.Errorf("--follow : %s", out)
	}
}

// 027: the events of the replies name the node, never a contact, a number
// or a text (SC-006).
func TestMeshReplyEvents(t *testing.T) {
	e := newTestEnv(t)
	f := &fakePhone{}
	st := e.open()
	seedBook(t, st)
	st.record(event{Event: "mesh_rx_queued", Node: "!0000000b", Ref: 31, ID: 40, SMSID: 412})
	st.record(event{Event: "mesh_rx_refused", Node: "!0000000b", Ref: 32, Cause: "plafond horaire atteint"})
	st.record(event{Event: "mesh_rx_refused", Node: "!0000000b", Ref: 33, Cause: "plafond horaire atteint",
		Level: "info"})
	st.record(event{Event: "mesh_rx_rejected", Node: "!00de0001", Cause: "nœud non autorisé"})
	st.record(event{Event: "mesh_replies_off", Cause: "stop", ID: 41})
	st.record(event{Event: "mesh_trusted", Node: "!0000000b"})

	out := e.mustRun(f, nil, "events", "--name", "mesh_*")
	for _, want := range []string{"nœud !0000000b", "nœud !00de0001", "réponse #31", "SMS #412", "reçu #40", "reçu #41"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q absent :\n%s", want, out)
		}
	}
	for _, bad := range []string{"687000", "jeanne", "Jeanne", "mesh #31"} {
		if strings.Contains(out, bad) {
			t.Errorf("%q affiché :\n%s", bad, out)
		}
	}
	var doc struct{ Events []event }
	out = e.mustRun(f, nil, "events", "--name", "mesh_*", "--json")
	if err := json.Unmarshal([]byte(out), &doc); err != nil || len(doc.Events) != 6 {
		t.Fatalf("%v %s", err, out)
	}
	levels := map[string]string{}
	for _, ev := range doc.Events {
		levels[fmt.Sprintf("%s/%d", ev.Event, ev.Ref)] = ev.Level
	}
	if levels["mesh_rx_refused/32"] != "warn" || levels["mesh_rx_refused/33"] != "info" ||
		levels["mesh_rx_rejected/0"] != "warn" || levels["mesh_replies_off/0"] != "error" ||
		levels["mesh_trusted/0"] != "info" || levels["mesh_rx_queued/31"] != "info" {
		t.Errorf("niveaux : %v", levels)
	}
	q := doc.Events[len(doc.Events)-1]
	if q.Event != "mesh_rx_queued" || q.Node != "!0000000b" || q.ID != 40 || q.SMSID != 412 || q.Ref != 31 {
		t.Errorf("%+v", q)
	}
	if strings.Contains(out, "687000") || strings.Contains(out, "jeanne") {
		t.Errorf("donnée personnelle : %s", out)
	}
	if out := e.mustRun(f, nil, "events", "--sms", "412", "--json"); !strings.Contains(out, "mesh_rx_queued") {
		t.Errorf("--sms : %s", out)
	}
}
