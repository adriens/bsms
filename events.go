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
