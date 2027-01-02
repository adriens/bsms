package main

import (
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// notificationsOf runs cmd and returns the desktop notifications it sends.
func notificationsOf(t *testing.T, cmd tea.Cmd) []tea.Notification {
	t.Helper()
	if cmd == nil {
		return nil
	}
	var out []tea.Notification
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			out = append(out, notificationsOf(t, c)...)
		}
	default:
		v, typ := reflect.ValueOf(msg), reflect.TypeOf(tea.Notification{})
		if !v.Type().ConvertibleTo(typ) {
			t.Fatalf("message inattendu : %T", msg)
		}
		out = append(out, v.Convert(typ).Interface().(tea.Notification))
	}
	return out
}

func notifyTUI(t *testing.T) (*testTUI, *store) {
	t.Helper()
	e := newTestEnv(t)
	addressBook(e)
	st := e.open()
	// Before the console: never notified.
	if _, _, err := st.insertReceived(onePhone[0].Address, "0", "+687000004", st.now(), "Ancien"); err != nil {
		t.Fatal(err)
	}
	return newTestTUI(t, e), st
}

func receiveSMS(t *testing.T, st *store, handle, sender, text string) {
	t.Helper()
	if _, _, err := st.insertReceived(onePhone[0].Address, handle, sender, st.now().Add(-time.Minute), text); err != nil {
		t.Fatal(err)
	}
}

func TestTUINotifyReceived(t *testing.T) {
	tt, st := notifyTUI(t)
	receiveSMS(t, st, "1", "+687000001", "Rendez-vous secret à 10h")
	got := notificationsOf(t, tt.refresh())
	if len(got) != 1 || got[0].Title != "bsms — SMS reçu" || got[0].Body != "de michele" ||
		!got[0].OnlyWhenUnfocused || got[0].Urgency != tea.UrgencyNormal {
		t.Fatalf("notification : %+v", got)
	}
	if n := notificationsOf(t, tt.refresh()); len(n) != 0 {
		t.Fatalf("rien de neuf, notifié : %+v", n)
	}

	// One pass, one notification; an unknown number is masked, never the text.
	receiveSMS(t, st, "2", "+687000002", "Code 1234")
	receiveSMS(t, st, "3", "+687123456", "Mot de passe")
	receiveSMS(t, st, "4", "INFO", "Votre forfait")
	receiveSMS(t, st, "5", "+687000003", "STOP")
	got = notificationsOf(t, tt.refresh())
	if len(got) != 2 || got[0].Title != "bsms — 3 SMS reçus" || got[0].Body != "de paul, +687 •••• 56, INFO" ||
		got[1].Title != "bsms — Demande STOP reçue" || !strings.HasPrefix(got[1].Body, "de zoe ·") {
		t.Fatalf("regroupement : %+v", got)
	}
	for _, n := range got {
		for _, text := range []string{"Code", "Mot de passe", "forfait", "123456"} {
			if strings.Contains(n.Title+n.Body, text) {
				t.Fatalf("texte ou numéro dans la notification : %+v", n)
			}
		}
	}

	// Masked (m, like --mask): the contact's number, masked, not its alias.
	tt.press("m")
	receiveSMS(t, st, "6", "+687000001", "Encore")
	if got = notificationsOf(t, tt.refresh()); len(got) != 1 || got[0].Body != "de +687 •••• 01" {
		t.Fatalf("masqué : %+v", got)
	}
}

func TestTUINotifyFailuresAndPhone(t *testing.T) {
	tt, st := notifyTUI(t)
	for _, e := range []event{{Event: "rejected", ID: 12}, {Event: "expired", ID: 13},
		{Event: "connect_failed", Cause: "hors de portée", RetryIn: "30s"}, {Event: "enqueued", ID: 14}} {
		if _, err := st.record(e); err != nil {
			t.Fatal(err)
		}
	}
	got := notificationsOf(t, tt.refresh())
	if len(got) != 2 || got[0].Title != "bsms — 2 SMS en échec (DLQ)" || got[0].Body != "#12 rejeté, #13 expiré" ||
		got[0].Urgency != tea.UrgencyHigh || got[1].Title != "bsms — Téléphone déconnecté" ||
		got[1].Body != "hors de portée · nouvel essai dans 30s" || got[1].Urgency != tea.UrgencyHigh {
		t.Fatalf("échecs : %+v", got)
	}
	// The retries of the same outage stay quiet; the return notifies.
	st.record(event{Event: "connect_failed", Cause: "hors de portée", RetryIn: "1m"})
	if got = notificationsOf(t, tt.refresh()); len(got) != 0 {
		t.Fatalf("nouvel essai notifié : %+v", got)
	}
	st.record(event{Event: "phone_back"})
	if got = notificationsOf(t, tt.refresh()); len(got) != 1 || got[0].Title != "bsms — Téléphone de retour" ||
		got[0].Urgency != tea.UrgencyNormal {
		t.Fatalf("retour : %+v", got)
	}
}

func TestTUINotifyOff(t *testing.T) {
	tt, st := notifyTUI(t)
	tt.press("n")
	tt.wantStatus("notifications coupées")
	receiveSMS(t, st, "1", "+687000001", "Bonjour")
	if got := notificationsOf(t, tt.refresh()); len(got) != 0 {
		t.Fatalf("coupées, notifié : %+v", got)
	}
	// Back on: only what happens from now on.
	tt.press("n")
	tt.wantStatus("notifications activées")
	if got := notificationsOf(t, tt.update(passEventMsg{})); len(got) != 0 {
		t.Fatalf("rattrapage : %+v", got)
	}
	st.record(event{Event: "unknown", ID: 7})
	if got := notificationsOf(t, tt.update(passEventMsg{})); len(got) != 1 || got[0].Body != "#7 résultat inconnu" {
		t.Fatalf("après n : %+v", got)
	}

	// console.notify off: none from the start.
	e := newTestEnv(t)
	e.mustRun(&fakePhone{}, nil, "config", "set", "console.notify", "off")
	off := newTestTUI(t, e)
	receiveSMS(t, e.open(), "1", "+687000001", "Bonjour")
	if got := notificationsOf(t, off.refresh()); len(got) != 0 || off.notify {
		t.Fatalf("console.notify off : %+v", got)
	}
	if _, _, code := e.run(&fakePhone{}, nil, "config", "set", "console.notify", "peut-être"); code != 2 {
		t.Fatalf("valeur invalide acceptée : code %d", code)
	}
}

// bsms serve shows the notifications with the sequence of the terminal, never
// in one that would print it.
func TestTermNotification(t *testing.T) {
	n := tea.Notification{Title: "bsms — Téléphone de retour", Body: "connexion; rétablie\n", Urgency: tea.UrgencyHigh}
	env := func(kv ...string) func(string) string {
		return func(k string) string {
			for i := 0; i+1 < len(kv); i += 2 {
				if kv[i] == k {
					return kv[i+1]
				}
			}
			return ""
		}
	}
	for _, c := range []struct {
		env  func(string) string
		want string
	}{
		{env("TERM_PROGRAM", "ghostty"), "\x1b]777;notify;bsms — Téléphone de retour;connexion, rétablie \x07"},
		{env("TERM_PROGRAM", "iTerm.app"), "\x1b]9;bsms — Téléphone de retour: connexion, rétablie \x07"},
		{env("TERM", "xterm-256color"), ""},
		{env("TERM", "linux"), ""},
	} {
		if got := termNotification(n, c.env); got != c.want {
			t.Errorf("%q, attendu %q", got, c.want)
		}
	}
	if got := termNotification(n, env("KITTY_WINDOW_ID", "1")); !strings.HasPrefix(got, "\x1b]99;i=bsms:e=1:d=0:u=2;") {
		t.Errorf("kitty : %q", got)
	}
	if got := termNotification(n, env("TERM_PROGRAM", "ghostty", "TMUX", "/tmp/t")); !strings.HasPrefix(got, "\x1bPtmux;") {
		t.Errorf("tmux : %q", got)
	}
}
