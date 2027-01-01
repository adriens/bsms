package main

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

type fakeLink struct {
	connected bool
	inRange   bool
	tries     int
}

func (f *fakeLink) isConnected(context.Context, string) (bool, error) { return f.connected, nil }

func (f *fakeLink) connect(context.Context, string) error {
	f.tries++
	if !f.inRange {
		return errors.New("org.bluez.Error.Failed: Page Timeout")
	}
	f.connected = true
	return nil
}

// Out of range for hours, the phone is asked for again and again, spaced
// up to 5 min; back in range, the connection returns, phone_back is logged
// once and the waiting loops are woken.
func TestReconnectLoop(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	link := &fakeLink{connected: true}
	woken, busy := 0, false
	l := &reconnectLoop{st: st, link: link, back: func() { woken++ }, busy: func() bool { return busy },
		pick: func(context.Context) (string, error) { return "02:00:00:00:00:00", nil }}
	names := func() []string {
		evs, err := st.events(eventFilter{Limit: 1000})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, ev := range evs {
			out = append(out, ev.Event)
		}
		return out
	}
	ctx := context.Background()
	step := func(d time.Duration) {
		e.clock.t = e.clock.t.Add(d)
		l.tick(ctx)
	}

	step(0)
	if link.tries != 0 || len(names()) != 0 {
		t.Fatalf("connecté : %d essais, %v", link.tries, names())
	}

	link.connected = false
	step(0)
	step(15 * time.Second) // before the 30 s
	if link.tries != 1 {
		t.Fatalf("essais avant 30 s : %d", link.tries)
	}
	for range 24 * 60 * 4 { // one day, a tick every 15 s
		step(reconnectTick)
	}
	if link.tries < 280 || link.tries > 300 {
		t.Errorf("un jour hors de portée : %d essais (un toutes les 5 min attendu)", link.tries)
	}
	if woken != 0 {
		t.Errorf("réveil sans retour")
	}

	busy = true // the queue logs its own failures
	before := len(names())
	step(reconnectMax)
	if len(names()) != before {
		t.Errorf("connect_failed en double pendant un envoi")
	}

	link.inRange = true
	step(reconnectMax)
	step(reconnectTick)
	got := names()
	if got[0] != "phone_back" || slices.Contains(got[1:], "phone_back") || woken != 1 {
		t.Fatalf("retour : %v…, réveils %d", got[:2], woken)
	}

	if err := st.setSetting(phoneReconnectS, "false"); err != nil {
		t.Fatal(err)
	}
	link.connected, link.tries = false, 0
	step(reconnectMax)
	if link.tries != 0 {
		t.Errorf("reconnexion désactivée : %d essais", link.tries)
	}
}
