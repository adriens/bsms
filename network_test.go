package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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
	if err != nil || !c.Enabled || c.Interval != 5*time.Minute || c.BatteryLow != 15 ||
		c.SignalLow != 1 {
		t.Fatalf("défauts : %+v %v", c, err)
	}
	for name, bad := range map[string][]string{
		networkEnabledS:    {"peut-être"},
		networkIntervalS:   {"30s", "25h", "x"},
		networkBatteryLowS: {"4", "51", "vingt"},
		networkSignalLowS:  {"-1", "4", "un"},
	} {
		for _, v := range bad {
			if err := st.setSetting(name, v); err == nil {
				t.Errorf("%s=%s accepté", name, v)
			}
		}
	}
	for name, v := range map[string]string{networkEnabledS: "false", networkIntervalS: "10m", networkBatteryLowS: "10",
		networkSignalLowS: "0"} {
		if err := st.setSetting(name, v); err != nil {
			t.Fatal(err)
		}
	}
	if c, _ = st.networkConfig(); c.Enabled || c.Interval != 10*time.Minute || c.BatteryLow != 10 ||
		c.SignalLow != 0 {
		t.Errorf("réglés : %+v", c)
	}
}

func TestSignalBars(t *testing.T) {
	// HFP on Android: 0 without network, else the phone's bars + 1.
	for n, want := range []string{"____", "____", "▂___", "▂▄__", "▂▄▆_", "▂▄▆█"} {
		if got := signalBars(n); got != want {
			t.Errorf("%d : %q", n, got)
		}
	}
}

func netState(service bool, signal int, op string, roaming bool, battery int) networkState {
	return networkState{Service: service, Signal: signal, Operator: op, Roaming: roaming, Battery: intp(battery)}
}

// watchConfig: battery_low at 20 %, no signal_low.
var watchConfig = networkConfig{BatteryLow: 20}

// watchNames runs the readings and returns "name[:cause]" of each event.
func watchNames(w *networkWatch, readings ...any) []string {
	var out []string
	for _, r := range readings {
		var evs []event
		switch r := r.(type) {
		case networkState:
			evs = w.observe(r, nil, watchConfig)
		case error:
			evs = w.observe(networkState{}, r, watchConfig)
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
		{"retour hors de portée, même état", []any{ok, &networkError{cause: netUnreachable},
			&networkError{cause: netUnreachable}, ok, ok},
			"network_state network_unavailable:unreachable network_state"},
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

// #173: signal_low once at or under the threshold with the service,
// rearmed above it; never without network (network_lost) nor when off.
func TestNetworkWatchSignalLow(t *testing.T) {
	op := "Démo Télécom"
	bars := func(n int) networkState { return netState(true, n+1, op, false, 80) }
	lost := netState(false, 0, "", false, 80)
	for _, c := range []struct {
		name      string
		threshold int
		readings  []networkState
		want      int
	}{
		{"une fois", 1, []networkState{bars(3), bars(1), bars(0), bars(1)}, 1},
		{"réarmé", 1, []networkState{bars(1), bars(2), bars(1)}, 2},
		{"seuil 2", 2, []networkState{bars(3), bars(2)}, 1},
		{"sans réseau", 1, []networkState{bars(3), lost, lost}, 0},
		{"désactivé", 0, []networkState{bars(0), bars(1)}, 0},
	} {
		w := &networkWatch{}
		got := 0
		for _, r := range c.readings {
			for _, e := range w.observe(r, nil, networkConfig{BatteryLow: 20, SignalLow: c.threshold}) {
				if e.Event == "signal_low" {
					got++
				}
			}
		}
		if got != c.want {
			t.Errorf("%s : %d signal_low, attendu %d", c.name, got, c.want)
		}
	}
}

// The events carry the state read, and nothing personal (SC-005).
func TestNetworkWatchEventContent(t *testing.T) {
	w := &networkWatch{}
	s := netState(true, 3, "Démo Télécom", true, 55)
	evs := w.observe(s, nil, watchConfig)
	if len(evs) != 1 || evs[0].Network == nil || evs[0].Network.Signal != 3 || evs[0].Queue != "" {
		t.Fatalf("%+v", evs)
	}
	b, _ := json.Marshal(evs[0])
	for _, k := range []string{"call", "number", "address", "name\""} {
		if strings.Contains(string(b), k) {
			t.Errorf("%q dans %s", k, b)
		}
	}
	if evs := w.observe(networkState{}, &networkError{cause: netRefused}, watchConfig); len(evs) != 1 || evs[0].Network != nil {
		t.Errorf("indisponible : %+v", evs)
	}
}

// scriptReader gives the next result at each reading, the last one repeats.
type scriptReader struct {
	results []func() (networkState, error)
	reads   int
}

func (r *scriptReader) readNetwork(context.Context, string) (networkState, error) {
	res := r.results[min(r.reads, len(r.results)-1)]
	r.reads++
	return res()
}

// The loop reads once per period, gives way to a send, logs a repeated
// cause once and the state as soon as a reading succeeds, without restart.
func TestNetworkLoop(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	reserved := func() (networkState, error) {
		return networkState{}, &networkError{netReserved, errors.New("already registered")}
	}
	ok := func() (networkState, error) {
		return networkState{Service: true, Signal: 3, Operator: "Démo Télécom"}, nil
	}
	r := &scriptReader{results: []func() (networkState, error){reserved, reserved, ok}}
	sending := false
	l := &networkLoop{st: st, reader: r, pick: func(context.Context) (string, error) { return "02:00:00:00:00:00", nil },
		yield: func() bool { return sending }}
	names := func() []string {
		evs, err := st.events(eventFilter{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, ev := range evs {
			if isNetworkEvent(ev.Event) {
				out = append(out, ev.Event)
			}
		}
		return out
	}
	ctx := context.Background()

	l.tick(ctx)
	l.tick(ctx) // not due yet
	e.clock.t = e.clock.t.Add(5 * time.Minute)
	l.tick(ctx)
	if got := names(); r.reads != 2 || !slices.Equal(got, []string{"network_unavailable"}) {
		t.Fatalf("réservé deux fois : %d relevés, %v", r.reads, got)
	}
	if h := l.health(); !h.Enabled || h.LastError == nil || *h.LastError != netReserved || h.State != nil {
		t.Errorf("health : %+v", h)
	}

	e.clock.t = e.clock.t.Add(5 * time.Minute)
	sending = true
	l.tick(ctx)
	if r.reads != 2 {
		t.Errorf("relevé pendant un envoi")
	}
	sending = false
	l.tick(ctx)
	if got := names(); r.reads != 3 || !slices.Equal(got, []string{"network_state", "network_unavailable"}) {
		t.Errorf("rétabli : %d relevés, %v", r.reads, got)
	}
	if h := l.health(); h.LastError != nil || h.State == nil || h.State.Operator != "Démo Télécom" {
		t.Errorf("health : %+v", h)
	}

	if err := st.setSetting(networkEnabledS, "false"); err != nil {
		t.Fatal(err)
	}
	e.clock.t = e.clock.t.Add(time.Hour)
	l.tick(ctx)
	if r.reads != 3 || l.health().Enabled {
		t.Errorf("relevé désactivé : %d relevés", r.reads)
	}
}

func TestSignalText(t *testing.T) {
	if got := signalText(4); got != "▂▄▆_ 3/4" {
		t.Errorf("signalText(4) = %q", got)
	}
	if got := netState(true, 2, "Opérateur", false, 80).summary(); !strings.Contains(got, "signal 1/4") {
		t.Errorf("summary = %q", got)
	}
}

// bsms network reads once without serve and records the outcome, so that
// about, the journal and the API see it.
func TestNetworkCmd(t *testing.T) {
	e := newTestEnv(t)
	battery := 76
	ok := func() (networkState, error) {
		return networkState{Service: true, Signal: 4, Operator: "Démo Télécom", Battery: &battery}, nil
	}
	out, errOut, code := e.run(withNet(&fakePhone{devices: onePhone}, ok), nil, "network")
	if code != 0 || out != "AA:BB:CC:DD:EE:FF : Démo Télécom · signal 3/4 · batterie 76 %\n" {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out, errOut)
	}
	out, _, _ = e.run(withNet(&fakePhone{devices: onePhone}, ok), nil, "network", "--json")
	var doc struct {
		Device  string       `json:"device"`
		Network networkState `json:"network"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || doc.Device != "AA:BB:CC:DD:EE:FF" ||
		doc.Network.Battery == nil || *doc.Network.Battery != 76 || doc.Network.At.IsZero() {
		t.Errorf("JSON %q : %v", out, err)
	}
	_, errOut, code = e.run(withNet(&fakePhone{devices: onePhone}, netRefuse), nil, "network")
	if code != 1 || !strings.Contains(errOut, "le téléphone refuse") {
		t.Errorf("refus : code %d, stderr %q", code, errOut)
	}
	if _, _, code = e.run(&fakePhone{devices: onePhone}, nil, "network"); code != 1 {
		t.Errorf("sans lecture du réseau : code %d", code)
	}

	st := e.open()
	rows, err := st.db.Query(`SELECT name, COALESCE(cause, ''), network IS NOT NULL FROM event
		WHERE name LIKE 'network_%' ORDER BY seq`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var name, cause string
		var net bool
		if err := rows.Scan(&name, &cause, &net); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%s/%s/%v", name, cause, net))
	}
	if want := "network_state//true network_state//true network_unavailable/refused/false"; strings.Join(got, " ") != want {
		t.Errorf("journal %v, attendu %s", got, want)
	}
}
