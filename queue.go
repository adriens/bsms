package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// parseDays parses a Go duration or a number of days such as "30d".
func parseDays(s string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil {
			return 0, err
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	return time.ParseDuration(s)
}

// keepForever is the retention that never erases anything, the default.
// It is negative because openStore reads a retention of 0 as « use the
// setting ».
const keepForever time.Duration = -1

// parseRetention parses a retention period ("30d", "72h"), from the setting
// retention or BSMS_RETENTION (source, for the error); "" (the default) and
// "0" keep everything.
func parseRetention(source, s string) (time.Duration, error) {
	if s == "" || s == "0" {
		return keepForever, nil
	}
	d, err := parseDays(s)
	if err != nil || d <= 0 {
		return 0, usagef("%s invalide : %q (exemples : 30d, 72h ; 0 = illimitée)", source, s)
	}
	return d, nil
}

// parseTTL returns the deadline of an SMS: now + 24 h by default, now + a
// duration ("30m", "3d") or an RFC 3339 date. It must be in the future.
func parseTTL(s string, now time.Time) (time.Time, error) {
	if s == "" {
		return now.Add(24 * time.Hour), nil
	}
	deadline, err := time.Parse(time.RFC3339, s)
	if err != nil {
		d, derr := parseDays(s)
		if derr != nil {
			return time.Time{}, usagef("--ttl invalide : %q (exemples : 30m, 2h, 3d, 2026-12-31T18:00:00+11:00)", s)
		}
		deadline = now.Add(d)
	}
	if !deadline.After(now) {
		return time.Time{}, usagef("--ttl doit désigner un instant futur : %q", s)
	}
	return deadline.UTC(), nil
}

func parsePriority(s string) (priority, error) {
	for i, name := range priorityNames {
		if s == name {
			return priority(i), nil
		}
	}
	return 0, usagef("priorité invalide : %q (low, high ou urgent)", s)
}

// parseID accepts "12" and "#12".
func parseID(s string) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimPrefix(s, "#"), 10, 64)
	if err != nil || id <= 0 {
		return 0, usagef("identifiant invalide : %q", s)
	}
	return id, nil
}

// event is one entry of the event journal (data-model.md, Événement). It
// never holds a phone number, a text, an alias or a group.
type event struct {
	Seq      int64   `json:"seq,omitempty"`
	Time     instant `json:"time"`
	Event    string  `json:"event"`
	Source   string  `json:"source,omitempty"`
	Level    string  `json:"level,omitempty"`
	ID       int64   `json:"id,omitempty"`
	Ref      int64   `json:"ref,omitempty"`
	Queue    string  `json:"queue"`
	Priority string  `json:"priority,omitempty"`
	State    string  `json:"state,omitempty"`
	Cause    string  `json:"cause,omitempty"`
	RetryIn  string  `json:"retry_in,omitempty"`
	Count    int     `json:"count,omitempty"`
	Events   int     `json:"events,omitempty"`
	// Network is the state of the phone, for the network events (019).
	Network *networkState `json:"network,omitempty"`
	// Channel is the key of the mesh channel, for the mesh events (025).
	Channel string `json:"channel,omitempty"`
	// Node is the Meshtastic node (!%08x) of a direct message (027): a
	// device, not a contact.
	Node string `json:"node,omitempty"`
	// SMSID is the SMS queued from a mesh reply (027), when ID is the
	// received SMS.
	SMSID int64 `json:"sms_id,omitempty"`
}

// passSummary is the outcome of one processing pass.
type passSummary struct {
	Queue    string  `json:"queue"`
	Device   *string `json:"device"`
	Sent     int     `json:"sent"`
	Rejected int     `json:"rejected"`
	Unknown  int     `json:"unknown"`
	Expired  int     `json:"expired"`
	// Cancelled counts the SMS cancelled because their recipient refuses SMS.
	Cancelled int `json:"cancelled"`
	Pending   int `json:"pending"`

	pickErr    error      // no phone could be chosen
	connectErr error      // the phone could not be reached
	failed     *queuedSMS // SMS charged with the connection failure
	busy       bool       // the transfer lock was not obtained within lockWait
	yielded    bool       // stopped between two SMS for an overdue fetch
}

// err maps the summary to the exit code of queue poll (research R8).
func (s passSummary) err() error {
	switch {
	case s.pickErr != nil:
		return s.pickErr
	case s.Unknown > 0:
		return fmt.Errorf("%d SMS : %w (bsms queue dlq)", s.Unknown, errUnknown)
	case s.Rejected > 0:
		return fmt.Errorf("%d SMS rejeté(s) par le téléphone (bsms queue dlq)", s.Rejected)
	case s.Pending > 0 && s.busy:
		return fmt.Errorf("%d %w : %w", s.Pending, errPending, errTransferBusy)
	case s.Pending > 0 && s.connectErr != nil:
		return fmt.Errorf("%d %w : %s", s.Pending, errPending, causeOf(s.connectErr))
	case s.Pending > 0:
		return fmt.Errorf("%d %w", s.Pending, errPending)
	}
	return nil
}

// pollError carries the summary of a pass that did not fully succeed.
type pollError struct {
	err error
	sum passSummary
}

func (e pollError) Error() string { return e.err.Error() }
func (e pollError) Unwrap() error { return e.err }

// causeOf describes an error for last_error and the logs. bsms and BlueZ
// errors never contain the number or the text of the SMS.
func causeOf(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "téléphone injoignable (délai dépassé)"
	case errors.Is(err, errUnknown):
		return "interrompu pendant le transfert"
	case errors.Is(err, errRefused):
		return "refusé par le téléphone"
	}
	return err.Error()
}

// pass sends the queued SMS through a single MAP session.
type pass struct {
	st      *store
	phone   phone
	pick    func(context.Context) (string, error)
	lockDir string
	// lockWait bounds the wait for the transfer lock; 0 waits until ctx is done.
	lockWait time.Duration
	step     time.Duration // timeout of each step: session, one SMS
	verbose  io.Writer
	log      func(event)
	opened   func() // called once the session is open
	status   func(liveStatus)
	// wake, if set, interrupts watch's wait: a new SMS was just enqueued.
	wake <-chan struct{}
	// every is watch's database polling interval (default watchPoll).
	every time.Duration
	// sleep waits between two SMS (setting send.interval); default sleepCtx.
	sleep func(context.Context, time.Duration) error
	// inbox, if set, fetches the received SMS when the queue is empty
	// (serve, research R6), or when inboxDue tells it waited too long.
	inbox    func(context.Context)
	inboxDue func() bool
	// retryIn is the delay before the next try after a connection failure,
	// recorded with it; set by watch, empty for a single pass.
	retryIn time.Duration
}

func (ps pass) publish(s liveStatus) {
	if ps.status != nil {
		ps.status(s)
	}
}

// journal is the store whose committed events go to ps.log, if set.
func (ps pass) journal() *store {
	if ps.log == nil {
		return ps.st
	}
	return ps.st.observing(ps.log)
}

// run performs one pass. Its error is a database, lock or context error;
// the sending outcomes are in the summary.
func (ps pass) run(ctx context.Context) (passSummary, error) {
	st := ps.journal()
	sum := passSummary{Queue: st.queue}
	if _, sim := ps.phone.(*simPhone); st.demo && !sim {
		return sum, errDemoStore
	}
	start := time.Now()
	expire := func() error {
		expired, err := st.expireDue()
		for i := range expired {
			stepf(ps.verbose, "#%d : expiré", expired[i].ID)
		}
		sum.Expired += len(expired)
		if err != nil {
			return err
		}
		cancelled, err := st.cancelOptedOut()
		for i := range cancelled {
			stepf(ps.verbose, "#%d : annulé (%s)", cancelled[i].ID, causeOptOut)
		}
		sum.Cancelled += len(cancelled)
		return err
	}
	countPending := func() error {
		var err error
		sum.Pending, _, err = st.countActive()
		return err
	}
	if err := expire(); err != nil {
		return sum, err
	}
	pending, sending, err := st.countActive()
	if err != nil || pending+sending == 0 {
		return sum, err
	}

	lockCtx, cancelLock := ctx, context.CancelFunc(func() {})
	if ps.lockWait > 0 {
		lockCtx, cancelLock = context.WithTimeout(ctx, ps.lockWait)
	}
	release, err := acquireTransferLock(lockCtx, ps.lockDir)
	cancelLock()
	if errors.Is(err, errTransferBusy) && ctx.Err() == nil && ps.lockWait > 0 {
		sum.busy = true
		return sum, countPending()
	}
	if err != nil {
		return sum, err
	}
	defer release()
	orphans, err := st.recoverOrphans()
	for i := range orphans {
		stepf(ps.verbose, "#%d : interrompu pendant le transfert, résultat inconnu", orphans[i].ID)
	}
	sum.Unknown += len(orphans)
	if err != nil {
		return sum, err
	}
	head, ok, err := st.head()
	if err != nil || !ok {
		return sum, errors.Join(err, countPending())
	}

	ps.publish(liveStatus{Phase: phaseConnecting, Since: start})
	stepCtx, cancel := context.WithTimeout(ctx, ps.step)
	addr, err := ps.pick(stepCtx)
	var s session
	if err == nil {
		s, err = ps.phone.Open(stepCtx, addr)
	}
	cancel()
	if err != nil {
		if ctx.Err() != nil {
			return sum, ctx.Err()
		}
		if addr == "" {
			sum.pickErr = err
		}
		sum.connectErr = err
		stepf(ps.verbose, "#%d : connexion impossible : %s", head.ID, causeOf(err))
		retryIn := ""
		if ps.retryIn > 0 {
			retryIn = ps.retryIn.String()
		}
		if err := st.recordConnectFailure(head.ID, causeOf(err), retryIn); err != nil {
			return sum, err
		}
		if head, err = st.get(head.ID); err != nil {
			return sum, err
		}
		sum.failed = &head
		return sum, countPending()
	}
	defer s.Close()
	sum.Device = &addr
	stepf(ps.verbose, "session MAP ouverte")
	if ps.opened != nil {
		ps.opened()
	}

	interval, err := st.sendInterval()
	if err != nil {
		return sum, err
	}
	done := 0
	for ctx.Err() == nil {
		if done > 0 && ps.inboxDue != nil && ps.inboxDue() {
			// A queue that never empties must not starve the reception (#168).
			sum.yielded = true
			break
		}
		if done > 0 && interval > 0 {
			if err := ps.pause(ctx, interval, done, start); err != nil {
				return sum, err
			}
		}
		if err := expire(); err != nil {
			return sum, err
		}
		m, ok, err := st.claimNext(addr)
		if err != nil {
			return sum, err
		}
		if !ok {
			break
		}
		if ps.status != nil {
			pending, sending, err := st.countActive()
			if err != nil {
				return sum, err
			}
			ps.publish(liveStatus{Phase: phaseSending, ID: m.ID, Priority: m.Priority.String(),
				Done: done, Total: done + pending + sending, Since: start})
		}
		done++
		stepf(ps.verbose, "#%d : envoi (%s, %d SMS)", m.ID, m.Encoding, m.Segments)
		sendCtx, cancel := context.WithTimeout(ctx, ps.step)
		err = s.Send(sendCtx, m.Number, m.Text)
		cancel()
		sendErr := err
		state, cause := stateSent, ""
		switch {
		case err == nil:
			sum.Sent++
		case errors.Is(err, errRefused):
			state, cause = stateRejected, causeOf(err)
			sum.Rejected++
		default:
			state, cause = stateUnknown, causeOf(err)
			sum.Unknown++
		}
		if m, err = st.finish(m.ID, state, cause); err != nil {
			return sum, err
		}
		stepf(ps.verbose, "#%d : %s", m.ID, stateLabels[state])
		if state == stateUnknown {
			// The session is probably lost: the next SMS keep their rank
			// and attempts instead of all ending up unknown.
			sum.connectErr = sendErr
			break
		}
	}
	return sum, countPending()
}

// pause waits interval before the next SMS, if any is still pending.
func (ps pass) pause(ctx context.Context, interval time.Duration, done int, start time.Time) error {
	pending, sending, err := ps.st.countActive()
	if err != nil || pending+sending == 0 {
		return err
	}
	ps.publish(liveStatus{Phase: phasePausing, Done: done, Total: done + pending + sending, Since: start,
		RetryAt: time.Now().Add(interval)})
	sleep := ps.sleep
	if sleep == nil {
		sleep = sleepCtx
	}
	return sleep(ctx, interval)
}

const (
	watchPoll   = 2 * time.Second
	backoffMin  = time.Second
	backoffMax  = 30 * time.Second
	minDuration = time.Duration(0)
)

// watch runs passes until ctx is done: it polls the database every 2 s (or
// ps.every) and, while the phone is unreachable, retries after 1 s, 2 s, 4 s…
// up to 30 s. A new SMS in the queue, or a wake-up, resets the delay and
// starts a pass at once. It returns nil once stopped.
func (ps pass) watch(ctx context.Context, sleep func(context.Context, time.Duration) error) error {
	st := ps.journal()
	if _, err := st.record(event{Event: "started"}); err != nil {
		return err
	}
	show := ps.publish // watch's own statuses do not mark a pass as busy
	stopped := func() error {
		show(liveStatus{Phase: phaseStopping})
		_, err := st.record(event{Event: "stopped"})
		return err
	}
	// busy tells whether a pass did something since the last wait, so that
	// "waiting since" survives the empty passes.
	busy, idleSince := true, time.Time{}
	if inner := ps.status; inner != nil {
		ps.status = func(s liveStatus) {
			busy = true
			inner(s)
		}
	}
	backoff, down := minDuration, false
	ps.opened = func() {
		if down {
			st.record(event{Event: "phone_back"}) // best effort: the session is open
		}
		down = false
	}
	every := ps.every
	if every <= 0 {
		every = watchPoll
	}
	last, err := st.maxID()
	if err != nil {
		return err
	}
	for {
		next := min(max(2*backoff, backoffMin), backoffMax)
		ps.retryIn = next
		sum, err := ps.run(ctx)
		if ctx.Err() != nil {
			return stopped()
		}
		if err != nil {
			return err
		}
		wait := every
		if sum.connectErr != nil {
			down = true
			backoff = next
			wait = backoff
			show(liveStatus{Phase: phaseRetrying, RetryAt: time.Now().Add(wait)})
			if sum.failed == nil {
				// Lost during a send: no pending SMS was charged with it.
				if _, err := st.record(event{Event: "connect_failed", Cause: causeOf(sum.connectErr),
					RetryIn: wait.String()}); err != nil {
					return err
				}
			}
			busy = true
		} else {
			if sum.Device != nil {
				backoff = minDuration
			}
			if busy {
				idleSince, busy = time.Now(), false
			}
			show(liveStatus{Phase: phaseWaiting, Since: idleSince})
			idle := sum.Pending == 0 && !sum.busy
			if ps.inbox != nil && (idle || (ps.inboxDue != nil && ps.inboxDue())) {
				ps.inbox(ctx)
				if ctx.Err() != nil {
					return stopped()
				}
			}
			if sum.yielded {
				wait = minDuration
			}
		}
		for waited := minDuration; waited < wait; {
			d := min(every, wait-waited)
			woken, err := ps.sleepOrWake(ctx, sleep, d)
			if err != nil {
				return stopped()
			}
			if woken {
				backoff = minDuration
				if last, err = st.maxID(); err != nil {
					return err
				}
				break
			}
			waited += d
			id, err := st.maxID()
			if err != nil {
				return err
			}
			if id != last {
				last, backoff = id, minDuration
				break
			}
		}
	}
}

// sleepOrWake sleeps d, or less if a wake-up comes; its error is ctx's.
func (ps pass) sleepOrWake(ctx context.Context, sleep func(context.Context, time.Duration) error,
	d time.Duration) (woken bool, err error) {
	if ps.wake == nil {
		return false, sleep(ctx, d)
	}
	sctx, cancel := context.WithCancel(ctx)
	done := make(chan bool, 1)
	go func() {
		select {
		case <-ps.wake:
			cancel()
			done <- true
		case <-sctx.Done():
			done <- false
		}
	}()
	err = sleep(sctx, d)
	cancel()
	woken = <-done
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if woken {
		return true, nil
	}
	return false, err
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
