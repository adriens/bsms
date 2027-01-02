package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// networkState is the mobile network state read from the phone
// (data-model.md NetworkState). It never holds a call state, a number, nor
// the name or address of the phone.
type networkState struct {
	Service  bool    `json:"service"`
	Signal   int     `json:"signal"`
	Roaming  bool    `json:"roaming"`
	Operator string  `json:"operator,omitempty"`
	Battery  *int    `json:"battery,omitempty"`
	At       instant `json:"at"`
}

// Causes of a reading that failed (research R3).
const (
	netReserved    = "reserved"
	netRefused     = "refused"
	netUnreachable = "unreachable"
)

// networkError is a reading that failed, with its cause.
type networkError struct {
	cause string
	err   error
}

func (e *networkError) Error() string {
	if e.err == nil {
		return e.cause
	}
	return e.cause + " : " + e.err.Error()
}

func (e *networkError) Unwrap() error { return e.err }

// errCallActive skips a reading: a call is in progress (research R2).
var errCallActive = errors.New("appel en cours : relevé sauté")

// networkCause is the cause of a failed reading, unreachable by default.
func networkCause(err error) string {
	var ne *networkError
	if errors.As(err, &ne) {
		return ne.cause
	}
	return netUnreachable
}

// netReader is implemented by the phones able to read the mobile network
// (research R12).
type netReader interface {
	readNetwork(ctx context.Context, addr string) (networkState, error)
}

// Settings of the reading (data-model.md Réglages).
const (
	networkEnabledS    = "network.enabled"
	networkIntervalS   = "network.interval"
	networkBatteryLowS = "network.battery_low"
	networkSignalLowS  = "network.signal_low"

	defaultNetworkInterval = 5 * time.Minute
	minNetworkInterval     = time.Minute
	maxNetworkInterval     = 24 * time.Hour
	defaultBatteryLow      = 15
	defaultSignalLow       = 1
)

func parseNetworkEnabled(s string) (bool, error) {
	if s == "" {
		return true, nil
	}
	b, err := strconv.ParseBool(s)
	if err != nil {
		return false, usagef("relevé du réseau invalide : %q (true ou false)", s)
	}
	return b, nil
}

func parseNetworkInterval(s string) (time.Duration, error) {
	if s == "" {
		return defaultNetworkInterval, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d < minNetworkInterval || d > maxNetworkInterval {
		return 0, usagef("intervalle de relevé du réseau invalide : %q (une durée de 1m à 24h, ex. 5m)", s)
	}
	return d, nil
}

func parseBatteryLow(s string) (int, error) {
	if s == "" {
		return defaultBatteryLow, nil
	}
	n, err := strconv.Atoi(strings.TrimSuffix(s, "%"))
	if err != nil || n < 5 || n > 50 {
		return 0, usagef("seuil de batterie faible invalide : %q (un entier de 5 à 50)", s)
	}
	return n, nil
}

// parseSignalLow reads network.signal_low: bars, 0 (off) to 3, 1 by default.
func parseSignalLow(s string) (int, error) {
	if s == "" {
		return defaultSignalLow, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > 3 {
		return 0, usagef("seuil de signal faible invalide : %q (barres de 0 à 3 ; 0 = désactivé)", s)
	}
	return n, nil
}

type networkConfig struct {
	Enabled    bool
	Interval   time.Duration
	BatteryLow int
	SignalLow  int // bars; 0: no signal_low
}

// networkConfig reads the settings of the reading.
func (st *store) networkConfig() (networkConfig, error) {
	return readNetworkConfig(st.db)
}

func readNetworkConfig(q querier) (networkConfig, error) {
	c := networkConfig{}
	var v [4]string
	for i, name := range []string{networkEnabledS, networkIntervalS, networkBatteryLowS, networkSignalLowS} {
		s, err := getSetting(q, name)
		if err != nil {
			return c, err
		}
		v[i] = s
	}
	var err error
	if c.Enabled, err = parseNetworkEnabled(v[0]); err != nil {
		return c, err
	}
	if c.Interval, err = parseNetworkInterval(v[1]); err != nil {
		return c, err
	}
	if c.BatteryLow, err = parseBatteryLow(v[2]); err != nil {
		return c, err
	}
	c.SignalLow, err = parseSignalLow(v[3])
	return c, err
}

// signalLevel turns the HFP signal (0 to 5) into the phone's bars (0 to 4):
// Android sends 0 without network, else its own level (0 to 4) + 1.
func signalLevel(n int) int {
	return min(max(n-1, 0), 4)
}

// signalText is the signal as shown by the phone, e.g. "▂▄▆_ 3/4".
func signalText(n int) string {
	return signalBars(n) + " " + strconv.Itoa(signalLevel(n)) + "/4"
}

// signalBars draws the signal 0 to 5 on four bars, like the phone.
func signalBars(n int) string {
	bars := []rune("▂▄▆█")
	lit := signalLevel(n)
	out := make([]rune, 4)
	for i := range out {
		out[i] = '_'
		if i < lit {
			out[i] = bars[i]
		}
	}
	return string(out)
}

// summary is the short text of a state, for the events and the journal.
func (s networkState) summary() string {
	if !s.Service {
		parts := []string{"pas de réseau"}
		if s.Battery != nil {
			parts = append(parts, fmt.Sprintf("batterie %d %%", *s.Battery))
		}
		return strings.Join(parts, " · ")
	}
	var parts []string
	if s.Operator != "" {
		parts = append(parts, s.Operator)
	}
	parts = append(parts, fmt.Sprintf("signal %d/4", signalLevel(s.Signal)))
	if s.Roaming {
		parts = append(parts, "itinérance")
	}
	if s.Battery != nil {
		parts = append(parts, fmt.Sprintf("batterie %d %%", *s.Battery))
	}
	return strings.Join(parts, " · ")
}

// networkCauseText explains a failed reading and what to do (research R3).
func networkCauseText(cause string) string {
	switch cause {
	case netReserved:
		return "profil mains-libres réservé (bsms setup)"
	case netRefused:
		return "le téléphone refuse (Réglages → Bluetooth → appels)"
	}
	return "téléphone injoignable"
}

// networkWatch decides which readings are worth an event (research R6, R7):
// the state in memory of serve.
type networkWatch struct {
	last        *networkState // last state recorded
	candidate   *int          // new signal seen once, recorded if seen again
	batteryLow  bool          // battery_low fired, rearmed at threshold + 10
	signalLow   bool          // signal_low fired, rearmed above the threshold
	unavailable string        // cause of the current failure, "" if none
}

// observe returns the events of one reading: s if err is nil, else the
// failure. A call in progress skips the reading.
func (w *networkWatch) observe(s networkState, err error, c networkConfig) []event {
	if errors.Is(err, errCallActive) {
		return nil
	}
	if err != nil {
		cause := networkCause(err)
		if cause == w.unavailable {
			return nil
		}
		// The next reading that succeeds records the state again: it marks
		// the return of the phone.
		w.unavailable, w.last, w.candidate = cause, nil, nil
		return []event{{Event: "network_unavailable", Cause: cause}}
	}
	w.unavailable = ""
	var evs []event
	rec := func(name, cause string) {
		c := s
		evs = append(evs, event{Event: name, Cause: cause, Network: &c})
	}
	switch last := w.last; {
	case last == nil:
		rec("network_state", "")
	case last.Service != s.Service && s.Service:
		rec("network_back", "")
	case last.Service != s.Service:
		rec("network_lost", "")
	case last.Operator != "" && s.Operator != "" && last.Operator != s.Operator:
		rec("network_changed", "opérateur")
	case last.Roaming != s.Roaming:
		rec("network_changed", "itinérance")
	case last.Signal != s.Signal && w.candidate != nil && *w.candidate == s.Signal:
		rec("network_changed", "signal")
	case last.Signal != s.Signal:
		n := s.Signal
		w.candidate = &n
	default:
		w.candidate = nil
	}
	if len(evs) > 0 {
		c := s
		w.last, w.candidate = &c, nil
	}
	if s.Battery != nil {
		switch b := *s.Battery; {
		case !w.batteryLow && b <= c.BatteryLow:
			w.batteryLow = true
			rec("battery_low", "")
		case w.batteryLow && b >= c.BatteryLow+10:
			w.batteryLow = false
		}
	}
	// Without network, it is network_lost: signal_low needs the service.
	switch level := signalLevel(s.Signal); {
	case !w.signalLow && c.SignalLow > 0 && s.Service && level <= c.SignalLow:
		w.signalLow = true
		rec("signal_low", "")
	case w.signalLow && (level > c.SignalLow || c.SignalLow == 0):
		w.signalLow = false
	}
	return evs
}

// networkTimeout bounds one reading (research R2).
const networkTimeout = 10 * time.Second

// networkLoop reads the network of the phone of serve every
// network.interval (research R8), and keeps the outcome for /health.
type networkLoop struct {
	st     *store
	reader netReader // nil: the phone cannot read the network
	pick   func(context.Context) (string, error)
	// yield postpones the reading while an SMS is being sent (principle VI).
	yield func() bool
	watch networkWatch

	mu        sync.Mutex
	next      time.Time
	lastRead  *instant
	lastError *string
	state     *networkState
}

func (a *app) newNetworkLoop(st *store) *networkLoop {
	l := &networkLoop{st: st, pick: a.pick}
	l.reader, _ = a.phone.(netReader)
	l.yield = func() bool {
		_, sending, err := st.countActive()
		return err == nil && sending > 0
	}
	return l
}

// tick reads the network if enabled and the interval elapsed.
func (l *networkLoop) tick(ctx context.Context) {
	if l.reader == nil {
		return
	}
	c, err := l.st.networkConfig()
	if err != nil || !c.Enabled {
		return
	}
	now := l.st.now()
	l.mu.Lock()
	due := !now.Before(l.next)
	l.mu.Unlock()
	if !due || l.yield != nil && l.yield() {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, networkTimeout)
	defer cancel()
	var s networkState
	addr, err := l.pick(rctx)
	if err != nil {
		err = &networkError{netUnreachable, err}
	} else {
		s, err = l.reader.readNetwork(rctx, addr)
	}
	if ctx.Err() != nil {
		return
	}
	s.At = instant{now}
	for _, e := range l.watch.observe(s, err, c) {
		l.st.record(e)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.next = now.Add(c.Interval)
	l.lastRead, l.lastError = &instant{now}, nil
	switch {
	case errors.Is(err, errCallActive):
	case err != nil:
		cause := networkCause(err)
		l.lastError = &cause
	default:
		l.state = &s
	}
}

// now makes the next tick read, whatever the interval.
func (l *networkLoop) now() {
	l.mu.Lock()
	l.next = time.Time{}
	l.mu.Unlock()
}

// networkTick is how often the loop checks whether a reading is due.
const networkTick = 5 * time.Second

func (l *networkLoop) loop(ctx context.Context) {
	for ctx.Err() == nil {
		l.tick(ctx)
		if sleepCtx(ctx, networkTick) != nil {
			return
		}
	}
}

// networkHealth is the reading in /health (contracts/api.md).
type networkHealth struct {
	Enabled   bool          `json:"enabled"`
	LastRead  *instant      `json:"last_read"`
	LastError *string       `json:"last_error"`
	State     *networkState `json:"state"`
}

func (l *networkLoop) health() networkHealth {
	var h networkHealth
	if c, err := l.st.networkConfig(); err == nil {
		h.Enabled = c.Enabled && l.reader != nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	h.LastRead, h.LastError, h.State = l.lastRead, l.lastError, l.state
	return h
}
