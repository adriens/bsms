package main

import (
	"fmt"
	"testing"
	"time"
)

// selectEvent puts the journal's cursor on the first event named name about id.
func (tt *testTUI) selectEvent(name string, id int64) {
	tt.t.Helper()
	v := tt.view()
	for i, e := range v.events {
		if e.Event == name && e.ID == id {
			v.cursor = i
			return
		}
	}
	tt.t.Fatalf("pas d'événement %s #%d dans le journal", name, id)
}

func TestTUIEvents(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	pending := enqueue(t, st, "+687000001", low)
	rejected := enqueue(t, st, "+687000002", low)
	cancelled := enqueue(t, st, "+687000003", low)
	erased := enqueue(t, st, "+687000004", low)
	if _, err := st.db.Exec(`UPDATE sms SET state = 'sending' WHERE id = ?`, rejected.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.finish(rejected.ID, stateRejected, "refusé par le réseau"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.cancel(cancelled.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`DELETE FROM sms WHERE id = ?`, erased.ID); err != nil {
		t.Fatal(err)
	}
	received, _, err := st.insertReceived(onePhone[0].Address, "1", "+687000005", st.now(), "Bonjour")
	if err != nil {
		t.Fatal(err)
	}
	tt := newTestTUI(t, e)

	tt.press("7")
	if tt.cur != viewEvents {
		t.Fatalf("vue %s", tt.cur)
	}
	tt.wantScreen("7 journal", "ÉVÉNEMENT", "ORIGINE", eventTitle("enqueued"), eventTitle("rejected"),
		"refusé par le réseau", fmt.Sprintf("reçu #%d", received), "7 événements · lecture seule")
	if v := tt.view(); v.events[0].Event != "sms_received" {
		t.Fatalf("plus récent en tête : %s", v.events[0].Event)
	}
	tt.press("1", ":", "journal", "enter")
	if tt.cur != viewEvents {
		t.Fatal(":journal doit ouvrir le journal")
	}
	tt.press("c")
	tt.wantStatus("sans effet dans le journal")

	tt.press("/", fmt.Sprintf("#%d", rejected.ID), "enter")
	if v := tt.view(); v.len() != 2 || v.events[0].Event != "rejected" {
		t.Fatalf("filtre sur le SMS : %+v", v.events)
	}
	tt.press("esc", "/", "REJET", "enter")
	if v := tt.view(); v.len() != 1 {
		t.Fatalf("filtre sur le libellé : %d lignes", v.len())
	}
	tt.press("esc")

	// Enter opens the SMS where it is now.
	for _, c := range []struct {
		name string
		id   int64
		view string
	}{
		{"enqueued", pending.ID, viewQueue},
		{"rejected", rejected.ID, viewDLQ},
		{"cancelled", cancelled.ID, viewHistory},
		{"sms_received", received, viewInbox},
	} {
		tt.press("7")
		tt.selectEvent(c.name, c.id)
		tt.press("enter")
		if v := tt.view(); tt.cur != c.view || v.id(v.cursor) != c.id {
			t.Fatalf("%s #%d : vue %s, ligne #%d", c.name, c.id, tt.cur, v.id(v.cursor))
		}
	}
	tt.press("7")
	tt.selectEvent("enqueued", erased.ID)
	tt.press("enter")
	tt.wantStatus(fmt.Sprintf("#%d n'existe plus", erased.ID))
	if tt.cur != viewEvents {
		t.Fatal("un SMS effacé doit laisser sur le journal")
	}

	// An event of another process shows after a tick.
	e.clock.add(time.Second)
	enqueue(t, e.open().with(sourceAPI), "+687000006", high)
	tt.tick()
	if v := tt.view(); v.events[0].Source != sourceAPI {
		t.Fatalf("événement d'un autre processus absent : %+v", v.events[0])
	}
	tt.wantScreen("8 événements", sourceLabel(sourceAPI))

	// The console's actions are recorded with its origin.
	tt.press("1", "G", "c", "o")
	tt.wantStatus("annulé")
	tt.press("7")
	if ev := tt.view().events[0]; ev.Event != "cancelled" || ev.Source != sourceConsole {
		t.Fatalf("action de la console : %+v", ev)
	}
}
