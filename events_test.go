package main

import (
	"testing"
	"time"
)

func TestServiceState(t *testing.T) {
	now := time.Now()
	tr := &statusTracker{}
	s := &apiServer{poll: true, tracker: tr}
	if st := s.serviceState(); st.Phase != phaseConnecting || st.Label(now) != "connexion au téléphone" {
		t.Errorf("avant la passe : %+v", st)
	}
	for phase, want := range map[livePhase]string{
		phaseSending: "envoi en cours",
		phasePausing: "pause entre deux envois",
		phaseWaiting: "en attente de SMS",
	} {
		tr.set(liveStatus{Phase: phase})
		if got := s.serviceState().Label(now); got != want {
			t.Errorf("%s : %q, attendu %q", phase, got, want)
		}
	}
	tr.set(liveStatus{Phase: phaseRetrying, RetryAt: now.Add(4 * time.Second)})
	st := s.serviceState()
	if st.Label(now) != "téléphone injoignable, nouvel essai dans 4s" || st.Class() != "warn" {
		t.Errorf("retrying : %q %q", st.Label(now), st.Class())
	}
	s.poll = false
	if st := s.serviceState(); st.Phase != phaseDisabled || st.Label(now) != "envoi désactivé" {
		t.Errorf("--no-poll : %+v", st)
	}
	if st := (&apiServer{poll: true}).serviceState(); st.Phase != phaseConnecting {
		t.Errorf("sans tracker : %+v", st)
	}
}
