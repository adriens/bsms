package main

import (
	"strings"
	"testing"
)

func newInboxTUI(t *testing.T) *testTUI {
	t.Helper()
	tt := newTestTUI(t, receivedBook(t))
	tt.press("6")
	return tt
}

func TestTUIInboxTab(t *testing.T) {
	tt := newInboxTUI(t)
	if tt.cur != viewInbox {
		t.Fatalf("vue %s", tt.cur)
	}
	tt.wantScreen("6 reçus (5)", "5 reçus · 5 non lus", "michele — Michèle", "paul|paulo (ambigu)", "INFO",
		"⚑ désinscription", "●", "« Bonjour, à demain po… »")
	tt.press("1", ":", "inbox", "enter")
	if tt.cur != viewInbox {
		t.Fatal(":inbox doit ouvrir l'onglet reçus")
	}
	tt.press("c")
	if tt.overlay != overlayNone {
		t.Fatal("c ne doit rien ouvrir dans l'onglet reçus")
	}
	tt.wantStatus("sans effet dans l'onglet reçus")
}

func TestTUIInboxFilter(t *testing.T) {
	tt := newInboxTUI(t)
	tt.press("/", "michèle", "enter")
	if v := tt.view(); v.len() != 1 || v.received[0].Sender != "+687000001" {
		t.Fatalf("filtre : %d lignes", v.len())
	}
	tt.press("esc", "/", "INFO", "enter")
	if v := tt.view(); v.len() != 1 || v.received[0].Sender != "INFO" {
		t.Fatalf("filtre expéditeur : %d lignes", v.len())
	}
}

func TestTUIInboxDetail(t *testing.T) {
	tt := newInboxTUI(t)
	tt.press("G", "enter")
	tt.wantScreen("reçus › #1", "identifiant client", "CRM-0001", "Bonjour, à demain pour la livraison du colis")
	if n, _ := tt.st.unreadReceived(); n != 4 {
		t.Fatalf("Entrée doit marquer lu : %d non lus", n)
	}
	tt.press("delete")
	if _, err := tt.st.getReceived(1); err != nil {
		t.Fatal("Suppr ne doit rien effacer")
	}
	tt.press("esc")
	tt.wantScreen("6 reçus (4)")
	if tt.received != nil {
		t.Fatal("Échap doit revenir à la liste")
	}
	tt.press("g", "down", "enter")
	tt.wantScreen("désinscription", "bsms inbox stop 4")
}

func TestTUIInboxRefreshAndMask(t *testing.T) {
	tt := newInboxTUI(t)
	st := tt.e.open()
	if _, _, err := st.insertReceived(onePhone[0].Address, "9", "+687000002", st.now(), "Nouveau message"); err != nil {
		t.Fatal(err)
	}
	tt.tick()
	tt.wantScreen("6 reçus (6)", "« Nouveau message »", "+687000099")
	tt.press("m")
	if s := tt.screen(); strings.Contains(s, "+687000099") || !strings.Contains(s, "+687 •••• 99") {
		t.Fatalf("mode masqué :\n%s", s)
	}
}

func TestTUIInboxEmpty(t *testing.T) {
	tt := newTestTUI(t, newTestEnv(t))
	tt.press("6")
	tt.wantScreen("aucun SMS reçu", "bsms config set inbox.enabled true")
}
