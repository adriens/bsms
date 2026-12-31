package main

import (
	"sync"
	"time"
)

// statusTracker keeps the last status published by the sending pass, for the
// home page and the dashboard.
type statusTracker struct {
	mu   sync.Mutex
	last liveStatus
}

func (t *statusTracker) set(s liveStatus) {
	t.mu.Lock()
	t.last = s
	t.mu.Unlock()
}

func (t *statusTracker) get() liveStatus {
	if t == nil {
		return liveStatus{}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.last
}

// phaseDisabled is shown instead of the pass with serve --no-poll.
const phaseDisabled livePhase = "disabled"

// serviceState is what the pages show of the service (data-model.md).
type serviceState struct {
	Version string
	Poll    bool
	Phase   livePhase
	RetryAt *time.Time
	Pending int
}

// serviceState reads the state of the service; Pending is left to the caller.
func (s *apiServer) serviceState() serviceState {
	st := serviceState{Version: displayVersion(version), Poll: s.poll, Phase: phaseDisabled}
	if !s.poll {
		return st
	}
	last := s.tracker.get()
	st.Phase = last.Phase
	if st.Phase == "" {
		st.Phase = phaseConnecting
	}
	if st.Phase == phaseRetrying && !last.RetryAt.IsZero() {
		at := last.RetryAt
		st.RetryAt = &at
	}
	return st
}

// Label is the state in words, as on the pages.
func (s serviceState) Label(now time.Time) string {
	switch s.Phase {
	case phaseDisabled:
		return "envoi désactivé"
	case phaseSending:
		return "envoi en cours"
	case phasePausing:
		return "pause entre deux envois"
	case phaseWaiting:
		return "en attente de SMS"
	case phaseStopping:
		return "arrêt en cours"
	case phaseRetrying:
		if s.RetryAt == nil {
			return "téléphone injoignable"
		}
		return "téléphone injoignable, nouvel essai dans " + shortDuration(s.RetryAt.Sub(now))
	}
	return "connexion au téléphone"
}

// Class is the CSS class of the state: ok, warn or off.
func (s serviceState) Class() string {
	switch s.Phase {
	case phaseDisabled, phaseStopping:
		return "off"
	case phaseRetrying:
		return "warn"
	}
	return "ok"
}

// shortDuration rounds to the second, at least 1 s.
func shortDuration(d time.Duration) string {
	return max(d.Round(time.Second), time.Second).String()
}

// ringSize is the number of events kept for the dashboard.
const ringSize = 50

// eventRing keeps the last events of the sending pass, newest first.
type eventRing struct {
	mu    sync.Mutex
	items []event
}

func (r *eventRing) add(e event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.items = append([]event{e}, r.items[:min(len(r.items), ringSize-1)]...)
}

func (r *eventRing) latest() []event {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]event(nil), r.items...)
}

// seedEvents fills the ring with the last finished SMS, so that the feed is
// not empty when serve starts.
func seedEvents(st *store, r *eventRing) error {
	sms, err := st.recentFinished(ringSize)
	if err != nil {
		return err
	}
	for i := len(sms) - 1; i >= 0; i-- {
		m := sms[i]
		e := event{Event: m.State, ID: m.ID, Queue: m.Queue, Priority: m.Priority.String(), State: m.State}
		if m.FinishedAt != nil {
			e.Time = *m.FinishedAt
		}
		if m.State != stateSent && m.LastError != nil {
			e.Cause = *m.LastError
		}
		r.add(e)
	}
	return nil
}
