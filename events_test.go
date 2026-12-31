package main

import (
	"sync"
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

func TestEventRing(t *testing.T) {
	r := &eventRing{}
	var wg sync.WaitGroup
	for i := range 80 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.add(event{Event: "sent", ID: int64(i + 1)})
		}()
	}
	wg.Wait()
	if n := len(r.latest()); n != ringSize {
		t.Fatalf("%d événements gardés", n)
	}
	r.add(event{Event: "rejected", ID: 999})
	if got := r.latest(); got[0].ID != 999 || len(got) != ringSize {
		t.Errorf("le plus récent n'est pas en tête : %+v", got[0])
	}
	if (*eventRing)(nil).latest() != nil {
		t.Error("anneau nil")
	}
}

func TestSeedEvents(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	now := e.clock.now()
	sent := finishedAt(t, st, stateSent, low, now.Add(-2*time.Hour))
	st.db.Exec(`UPDATE sms SET last_error = 'ancienne erreur' WHERE id = ?`, sent)
	rej := finishedAt(t, st, stateRejected, high, now.Add(-time.Hour))
	st.db.Exec(`UPDATE sms SET last_error = 'refusé' WHERE id = ?`, rej)
	finishedAt(t, st, stateCancelled, low, now)
	r := &eventRing{}
	if err := seedEvents(st, r); err != nil {
		t.Fatal(err)
	}
	got := r.latest()
	if len(got) != 2 || got[0].ID != rej || got[0].Event != "rejected" || got[0].Cause != "refusé" || got[0].Priority != "high" {
		t.Fatalf("amorçage : %+v", got)
	}
	if got[1].Event != "sent" || got[1].Cause != "" || !got[1].Time.Equal(now.Add(-2*time.Hour)) {
		t.Errorf("envoyé : %+v", got[1])
	}
}
