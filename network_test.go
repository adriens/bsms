package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func intp(n int) *int { return &n }

// A version 6 journal keeps its events and gains the network column.
func TestMigrationNetworkColumn(t *testing.T) {
	e := newTestEnv(t)
	all := migrations
	t.Cleanup(func() { migrations = all })
	migrations = all[:6]
	st := e.open()
	if _, err := st.record(event{Event: "started"}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	migrations = all
	st = e.open()
	evs := journalSince(t, st, 0)
	if journalNames(evs) != "started/cli" || evs[0].Network != nil {
		t.Fatalf("après migration : %+v", evs)
	}
}

func TestEventNetworkRoundTrip(t *testing.T) {
	st := newTestEnv(t).open()
	at := st.now().Truncate(time.Second)
	state := networkState{Service: true, Signal: 4, Operator: "Démo Télécom", Battery: intp(76), At: instant{at}}
	if _, err := st.record(event{Event: "network_state", Network: &state}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.record(event{Event: "network_unavailable", Cause: netReserved}); err != nil {
		t.Fatal(err)
	}
	evs := journalSince(t, st, 0)
	got := evs[0].Network
	if got == nil || !got.Service || got.Signal != 4 || got.Operator != "Démo Télécom" || *got.Battery != 76 ||
		!got.At.Equal(at) || evs[0].Level != "info" {
		t.Fatalf("état relu : %+v", evs[0])
	}
	if evs[1].Network != nil || evs[1].Level != "warn" || evs[1].Cause != netReserved {
		t.Fatalf("indisponible : %+v", evs[1])
	}
	b, _ := json.Marshal(evs[0])
	if !strings.Contains(string(b), `"network":{"service":true,"signal":4,"roaming":false,"operator":"Démo Télécom","battery":76,`) {
		t.Errorf("JSON : %s", b)
	}
}

func TestNetworkSettings(t *testing.T) {
	st := newTestEnv(t).open()
	c, err := st.networkConfig()
	if err != nil || !c.Enabled || c.Interval != 5*time.Minute || c.BatteryLow != 20 {
		t.Fatalf("défauts : %+v %v", c, err)
	}
	for name, bad := range map[string][]string{
		networkEnabledS:    {"peut-être"},
		networkIntervalS:   {"30s", "25h", "x"},
		networkBatteryLowS: {"4", "51", "vingt"},
	} {
		for _, v := range bad {
			if err := st.setSetting(name, v); err == nil {
				t.Errorf("%s=%s accepté", name, v)
			}
		}
	}
	for name, v := range map[string]string{networkEnabledS: "false", networkIntervalS: "10m", networkBatteryLowS: "15"} {
		if err := st.setSetting(name, v); err != nil {
			t.Fatal(err)
		}
	}
	if c, _ = st.networkConfig(); c.Enabled || c.Interval != 10*time.Minute || c.BatteryLow != 15 {
		t.Errorf("réglés : %+v", c)
	}
}

func TestSignalBars(t *testing.T) {
	for n, want := range []string{"____", "▂___", "▂▄__", "▂▄▆_", "▂▄▆█", "▂▄▆█"} {
		if got := signalBars(n); got != want {
			t.Errorf("%d : %q", n, got)
		}
	}
}

func netState(service bool, signal int, op string, roaming bool, battery int) networkState {
	return networkState{Service: service, Signal: signal, Operator: op, Roaming: roaming, Battery: intp(battery)}
}

// watchNames runs the readings and returns "name[:cause]" of each event.
func watchNames(w *networkWatch, readings ...any) []string {
	var out []string
	for _, r := range readings {
		var evs []event
		switch r := r.(type) {
		case networkState:
			evs = w.observe(r, nil, 20)
		case error:
			evs = w.observe(networkState{}, r, 20)
		}
		for _, e := range evs {
			n := e.Event
			if e.Cause != "" {
				n += ":" + e.Cause
			}
			out = append(out, n)
		}
	}
	return out
}

func TestNetworkWatchRules(t *testing.T) {
	op := "Démo Télécom"
	ok := netState(true, 4, op, false, 80)
	cases := []struct {
		name     string
		readings []any
		want     string
	}{
		{"premier relevé", []any{ok}, "network_state"},
		{"même état", []any{ok, ok, ok}, "network_state"},
		{"perte et retour", []any{ok, netState(false, 0, "", false, 80), netState(false, 0, "", false, 80), ok},
			"network_state network_lost network_back"},
		{"opérateur", []any{ok, netState(true, 4, "Autre", false, 80)}, "network_state network_changed:opérateur"},
		{"opérateur illisible", []any{ok, netState(true, 4, "", false, 80)}, "network_state"},
		{"itinérance", []any{ok, netState(true, 4, op, true, 80)}, "network_state network_changed:itinérance"},
		{"signal instable", []any{ok, netState(true, 2, op, false, 80), ok, netState(true, 3, op, false, 80), ok},
			"network_state"},
		{"signal stable", []any{ok, netState(true, 2, op, false, 80), netState(true, 2, op, false, 80),
			netState(true, 2, op, false, 80)}, "network_state network_changed:signal"},
		{"batterie faible une fois", []any{ok, netState(true, 4, op, false, 20), netState(true, 4, op, false, 15),
			netState(true, 4, op, false, 29), netState(true, 4, op, false, 18)}, "network_state battery_low"},
		{"batterie réarmée", []any{ok, netState(true, 4, op, false, 19), netState(true, 4, op, false, 30),
			netState(true, 4, op, false, 19)}, "network_state battery_low battery_low"},
		{"indisponible une fois par cause", []any{&networkError{cause: netReserved}, &networkError{cause: netReserved},
			&networkError{cause: netUnreachable}, ok, &networkError{cause: netUnreachable}},
			"network_unavailable:reserved network_unavailable:unreachable network_state network_unavailable:unreachable"},
		{"appel en cours", []any{errCallActive, ok, errCallActive, netState(false, 0, "", false, 80)},
			"network_state network_lost"},
	}
	for _, c := range cases {
		w := &networkWatch{}
		if got := strings.Join(watchNames(w, c.readings...), " "); got != c.want {
			t.Errorf("%s : %s", c.name, got)
		}
	}
}

// The events carry the state read, and nothing personal (SC-005).
func TestNetworkWatchEventContent(t *testing.T) {
	w := &networkWatch{}
	s := netState(true, 3, "Démo Télécom", true, 55)
	evs := w.observe(s, nil, 20)
	if len(evs) != 1 || evs[0].Network == nil || evs[0].Network.Signal != 3 || evs[0].Queue != "" {
		t.Fatalf("%+v", evs)
	}
	b, _ := json.Marshal(evs[0])
	for _, k := range []string{"call", "number", "address", "name\""} {
		if strings.Contains(string(b), k) {
			t.Errorf("%q dans %s", k, b)
		}
	}
	if evs := w.observe(networkState{}, &networkError{cause: netRefused}, 20); len(evs) != 1 || evs[0].Network != nil {
		t.Errorf("indisponible : %+v", evs)
	}
}
