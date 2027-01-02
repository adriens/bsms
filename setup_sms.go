package main

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// testSMSText is the text of the test SMS of bsms setup, sent by the phone
// to its own number.
const testSMSText = "Test appairage bsms"

// The wait for the test SMS (research R4); variables for the tests.
var (
	testSMSWait  = 60 * time.Second
	testSMSEvery = 5 * time.Second
	// testSMSSlack widens the listing before the send: the phone clock may
	// be behind the PC's.
	testSMSSlack = 2 * time.Minute
)

// testOutcome is what the test SMS did, for the closing suggestions.
type testOutcome struct {
	accepted bool // the phone accepted the SMS
}

// testSMS offers, in a terminal and after a complete setup with a saved
// number, to send the test SMS to the phone itself, then waits for its
// reception. It writes nothing to the database: the normal fetch stores the
// SMS later when the inbox is enabled.
func (r *setupRun) testSMS(ctx context.Context, rep setupReport) testOutcome {
	var t testOutcome
	number := r.stored(phoneNumberS)
	if r.ask == nil || r.a.opts.json || !rep.Complete || number == "" {
		return t
	}
	out := r.ask.out
	fmt.Fprintln(out)
	ok, err := r.ask.confirm(ctx, fmt.Sprintf("Envoyer un SMS de test à %s ? [O/n] ", r.showNumber(number)), true)
	if err != nil || !ok {
		return t
	}
	st := humanStyles(out)
	sentAt := time.Now()
	err = r.busy("Envoi du SMS de test…", func() error {
		sctx, cancel := r.step(ctx)
		defer cancel()
		s, release, err := r.a.openSession(sctx, r.device)
		if err != nil {
			return err
		}
		defer release()
		return s.Send(sctx, number, testSMSText)
	})
	switch {
	case errors.Is(err, errUnknown):
		fmt.Fprintln(out, st.warning.Render("! SMS de test : résultat inconnu, pas de nouvel essai (vérifie le téléphone)"))
		return t
	case err != nil:
		fmt.Fprintln(out, st.warning.Render("! SMS de test : "+causeOf(err)))
		return t
	}
	t.accepted = true
	fmt.Fprintln(out, st.success.Render("✓ SMS de test accepté par le téléphone"))

	var found bool
	_ = r.busy("Attente du SMS de test…", func() error {
		found = r.waitTestSMS(ctx, number, sentAt)
		return nil
	})
	if found {
		fmt.Fprintln(out, st.success.Render(fmt.Sprintf("✓ Réception du SMS de test (%d s)", int(time.Since(sentAt).Seconds()))))
	} else {
		fmt.Fprintln(out, st.warning.Render(fmt.Sprintf("! Réception du SMS de test : non retrouvé en %d s ; vérifie le téléphone, puis bsms inbox fetch",
			int(testSMSWait.Seconds()))))
	}
	return t
}

// waitTestSMS looks for the test SMS every testSMSEvery until testSMSWait,
// each look in its own session so the transfer lock is free in between.
func (r *setupRun) waitTestSMS(ctx context.Context, number string, sentAt time.Time) bool {
	deadline := sentAt.Add(testSMSWait)
	for {
		sctx, cancel := context.WithDeadline(ctx, deadline)
		s, release, err := r.a.openSession(sctx, r.device)
		if err == nil {
			found, ferr := findTestSMS(sctx, s, number, r.stored("country"), sentAt.Add(-testSMSSlack))
			release()
			if found {
				cancel()
				return true
			}
			err = ferr
		}
		cancel()
		if err != nil {
			stepf(r.a.verbose, "SMS de test : %v", err)
		}
		wait := min(testSMSEvery, time.Until(deadline))
		if wait <= 0 {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(wait):
		}
	}
}

// findTestSMS tells whether the inbox holds the test SMS from number
// received since since; a local sender gets the country code of country. It only reads: an unread message is left unread.
func findTestSMS(ctx context.Context, s session, number, country string, since time.Time) (bool, error) {
	entries, err := s.Inbox(ctx, since, time.Time{}, 50)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if !e.isSMS() {
			continue
		}
		if n, err := phoneNumber(e.Sender, country); err != nil || n != number {
			continue
		}
		text, _, err := s.Message(ctx, e.Handle, !e.Read)
		if err != nil {
			return false, err
		}
		if text == testSMSText {
			return true, nil
		}
	}
	return false, nil
}

// busy runs fn under an animated step line in a terminal (never around a
// question); otherwise, in a terminal, it prints label as before.
func (r *setupRun) busy(label string, fn func() error) error {
	return r.animate(label, true, fn)
}

// spin is busy for a step that had no line: off an animated terminal it
// prints nothing.
func (r *setupRun) spin(label string, fn func() error) error {
	return r.animate(label, false, fn)
}

func (r *setupRun) animate(label string, print bool, fn func() error) error {
	if r.ask == nil {
		return fn()
	}
	if !liveEnabled(r.ask.out, r.a.opts.json, false) {
		if print {
			fmt.Fprintln(r.ask.out, label)
		}
		return fn()
	}
	d := newLiveDisplay(r.ask.out, liveInterval)
	d.Set(liveStatus{Phase: phaseStep, Label: label, Since: time.Now()})
	d.tick() // at once: a quick step shows too
	if r.a.verbose != nil {
		saved := r.a.verbose
		r.a.verbose = d
		defer func() { r.a.verbose = saved }()
	}
	defer d.Stop()
	return fn()
}
