package main

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"time"
)

// Bounds of one fetch (research R6): the rest comes at the next one.
const (
	inboxPage    = 100
	inboxMaxNew  = 200
	inboxMaxTime = 60 * time.Second
	inboxMaxSeen = 100 * inboxPage // listing safety bound
)

// fetcher reads the new SMS of the phone's inbox into the database; it is
// shared by inbox fetch, serve and the demo. It never changes the phone,
// except to set unread again a message read by its download (research R2).
type fetcher struct {
	st      *store
	phone   phone
	pick    func(context.Context) (string, error)
	lockDir string
	// lockWait bounds the wait for the transfer lock; 0 waits until ctx is done.
	lockWait time.Duration
	step     time.Duration // timeout of each step: session, listing, one SMS
	verbose  io.Writer
	log      func(event)
	// since replaces inbox.since for this fetch (inbox fetch --since).
	since time.Time
	// yield, if set, stops the fetch between two downloads when it returns
	// true: an SMS waits to be sent (research R6).
	yield func() bool
	// maxNew and maxTime bound the fetch; 0 means inboxMaxNew, inboxMaxTime.
	maxNew  int
	maxTime time.Duration
}

// fetchResult is the outcome of a fetch (data-model.md, Relève); never a
// number nor a text.
type fetchResult struct {
	Seen         int  `json:"seen"`
	New          int  `json:"new"`
	Skipped      int  `json:"skipped"`
	Restored     int  `json:"restored_unread"`
	StoppedEarly bool `json:"stopped_early"`
	// Late counts the new SMS older than inbox.live_window, stored silently
	// (031); oldest is the age of the oldest of them.
	Late   int `json:"-"`
	oldest time.Duration
	// FileError is the first failure to write inbox.file, if any (research R5).
	FileError string `json:"-"`
}

// journal is the store whose committed events go to f.log, if set.
func (f fetcher) journal() *store {
	if f.log == nil {
		return f.st
	}
	return f.st.observing(f.log)
}

// record records a standalone event of the fetch (research R3); a journal
// failure does not stop the fetch.
func (f fetcher) record(e event) { f.journal().record(e) }

// start is the first reception date to list: the later of inbox.since (or
// --since) and now − inbox.retention (research R5).
func (f fetcher) start(c inboxConfig) time.Time {
	since := c.Since
	if !f.since.IsZero() {
		since = f.since
	}
	if c.Retention > 0 {
		if limit := f.st.now().Add(-c.Retention); since.Before(limit) {
			since = limit
		}
	}
	return since
}

// run fetches once. A failure, other than a busy lock (errTransferBusy) or
// the end of ctx, is logged as inbox_failed; what was fetched before it
// stays in the database.
func (f fetcher) run(ctx context.Context) (res fetchResult, err error) {
	defer func() {
		if err != nil && !errors.Is(err, errTransferBusy) && ctx.Err() == nil {
			f.record(event{Event: "inbox_failed", Cause: causeOf(err)})
		}
	}()
	st := f.journal()
	if _, sim := f.phone.(*simPhone); st.demo && !sim {
		return res, errDemoStore
	}
	c, err := st.inboxConfig()
	if err != nil {
		return res, err
	}
	since := f.start(c)

	lockCtx, cancelLock := ctx, context.CancelFunc(func() {})
	if f.lockWait > 0 {
		lockCtx, cancelLock = context.WithTimeout(ctx, f.lockWait)
	}
	release, err := acquireTransferLock(lockCtx, f.lockDir)
	cancelLock()
	if err != nil {
		return res, err
	}
	defer release()

	stepCtx, cancel := context.WithTimeout(ctx, f.step)
	addr, err := f.pick(stepCtx)
	var s session
	if err == nil {
		s, err = f.phone.Open(stepCtx, addr)
	}
	cancel()
	if err != nil {
		return res, err
	}
	defer s.Close()
	stepf(f.verbose, "session MAP ouverte (relève)")

	// Pages by date: Android lists only the 100 most recent messages and
	// ignores the offsets past them. Each page ends at the oldest message
	// of the previous one, included, so that messages of the same second
	// are not lost; the handles already listed are skipped.
	var entries []inboxEntry
	listed := map[string]bool{}
	var until time.Time
	for len(entries) < inboxMaxSeen {
		stepCtx, cancel := context.WithTimeout(ctx, f.step)
		page, err := s.Inbox(stepCtx, since, until, inboxPage)
		cancel()
		if err != nil {
			return res, err
		}
		added := 0
		for _, e := range page {
			if listed[e.Handle] {
				continue
			}
			listed[e.Handle] = true
			entries = append(entries, e)
			added++
			if until.IsZero() || e.Received.Before(until) {
				until = e.Received
			}
		}
		if added == 0 || len(page) < inboxPage {
			break
		}
	}
	// Oldest first, so that an early stop leaves the most recent for later
	// without a gap in the order of the ids.
	slices.SortStableFunc(entries, func(a, b inboxEntry) int { return a.Received.Compare(b.Received) })
	stepf(f.verbose, "%d messages listés", len(entries))

	maxNew, maxTime := f.maxNew, f.maxTime
	if maxNew <= 0 {
		maxNew = inboxMaxNew
	}
	if maxTime <= 0 {
		maxTime = inboxMaxTime
	}
	began := time.Now()
	file, err := getSetting(st.db, inboxFileS)
	if err != nil {
		return res, err
	}
	defer func() {
		if res.FileError != "" {
			f.record(event{Event: "inbox_file_failed", Cause: res.FileError})
		}
		if res.New > 0 {
			f.record(event{Event: "inbox_fetched", Count: res.New})
		}
		if res.Late > 0 {
			f.record(event{Event: "inbox_late", Count: res.Late, Cause: "reçus plus de " +
				ageText(c.LiveWindow) + " avant la relève ; le plus ancien il y a " + ageText(res.oldest)})
		}
		if res.Restored > 0 {
			f.record(event{Event: "inbox_unread_restored", Count: res.Restored})
		}
	}()
	for _, e := range entries {
		if e.Received.Before(since.Truncate(time.Second)) {
			continue
		}
		res.Seen++
		seen, err := st.inboxSeen(addr, e.Handle)
		if err != nil {
			return res, err
		}
		if seen {
			continue
		}
		if !e.isSMS() {
			res.Skipped++
			if err := st.markInboxSeen(addr, e.Handle, e.Received); err != nil {
				return res, err
			}
			continue
		}
		if res.New >= maxNew || time.Since(began) >= maxTime || (f.yield != nil && f.yield()) {
			res.StoppedEarly = true
			return res, nil
		}
		stepCtx, cancel := context.WithTimeout(ctx, f.step)
		text, restored, err := s.Message(stepCtx, e.Handle, !e.Read)
		cancel()
		if restored {
			res.Restored++
		}
		switch {
		case errors.Is(err, errRestoreUnread):
			f.record(event{Event: "inbox_failed", Cause: causeOf(err)})
		case err != nil:
			if ctx.Err() != nil {
				return res, ctx.Err()
			}
			return res, err
		}
		if strings.TrimSpace(text) == "" {
			res.Skipped++
			if err := st.markInboxSeen(addr, e.Handle, e.Received); err != nil {
				return res, err
			}
			continue
		}
		age := st.now().Sub(e.Received)
		late := c.LiveWindow > 0 && age > c.LiveWindow
		id, isNew, err := st.saveReceived(addr, e.Handle, e.Sender, e.Received, text, late)
		if err != nil {
			return res, err
		}
		if isNew {
			res.New++
			stepf(f.verbose, "SMS reçu #%d enregistré", id)
			if late {
				res.Late++
				res.oldest = max(res.oldest, age)
				continue
			}
			if file != "" {
				if err := st.appendInboxFile(file, id); err != nil && res.FileError == "" {
					res.FileError = homeless(err.Error())
				}
			}
		}
	}
	return res, nil
}

// inboxLockWait bounds serve's wait for the transfer lock: busy, the fetch
// waits for the next loop.
const inboxLockWait = 2 * time.Second

// inboxLoop runs the fetches of serve, at most every inbox.interval, and
// keeps the outcome of the last one for /health.
type inboxLoop struct {
	fetcher
	mu   sync.Mutex
	next time.Time // zero: at once
	// ran is the end of the last fetch; zero at start and when the phone
	// comes back. Once inbox.interval elapsed since, the fetch is overdue:
	// it goes before the queue instead of waiting for it to be empty (#168).
	ran       time.Time
	lastFetch *instant
	lastError *string
}

func (a *app) newInboxLoop(st *store, log func(event)) *inboxLoop {
	l := &inboxLoop{fetcher: fetcher{st: st, phone: a.phone, pick: a.pick, lockDir: a.lockDir,
		lockWait: inboxLockWait, step: a.opts.timeout, verbose: a.verbose, log: log}}
	l.yield = func() bool {
		pending, sending, err := st.countActive()
		return err == nil && pending+sending > 0
	}
	return l
}

// tick fetches if the reception is enabled and the interval elapsed. A
// fetch stopped early is followed by another one at the next tick.
func (l *inboxLoop) tick(ctx context.Context) {
	c, err := l.st.inboxConfig()
	if err != nil || !c.Enabled {
		return
	}
	now := l.st.now()
	l.mu.Lock()
	due := !now.Before(l.next)
	overdue := now.Sub(l.ran) >= c.Interval
	l.mu.Unlock()
	if !due && !overdue {
		return
	}
	f := l.fetcher
	if overdue {
		// Its turn came: it no longer gives way to the queue, within the
		// bounds of a fetch (inboxMaxNew, inboxMaxTime).
		f.yield = nil
	}
	res, err := f.run(ctx)
	if ctx.Err() != nil || errors.Is(err, errTransferBusy) {
		return
	}
	// serve runs for days: the retention applies without reopening the base.
	if _, perr := l.journal().pruneInbox(); perr != nil && err == nil {
		err = perr
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ran = l.st.now()
	l.next = now.Add(c.Interval)
	if res.StoppedEarly {
		l.next = time.Time{}
	}
	l.lastFetch, l.lastError = &instant{now}, nil
	if err != nil {
		cause := causeOf(err)
		l.lastError = &cause
	}
}

// now makes the next tick fetch, whatever the interval and the queue.
func (l *inboxLoop) now() {
	l.mu.Lock()
	l.next, l.ran = time.Time{}, time.Time{}
	l.mu.Unlock()
}

// overdue tells whether the reception is enabled and waited inbox.interval
// since the last fetch: the sending gives way to it between two SMS.
func (l *inboxLoop) overdue() bool {
	c, err := l.st.inboxConfig()
	if err != nil || !c.Enabled {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.st.now().Sub(l.ran) >= c.Interval
}

// loop fetches until ctx is done, for serve --no-poll which has no
// sending loop.
func (l *inboxLoop) loop(ctx context.Context, every time.Duration) {
	for ctx.Err() == nil {
		l.tick(ctx)
		if sleepCtx(ctx, every) != nil {
			return
		}
	}
}

// inboxHealth is the reception in /health (contracts/api.md): never a
// number nor a text.
type inboxHealth struct {
	Enabled   bool     `json:"enabled"`
	LastFetch *instant `json:"last_fetch"`
	LastError *string  `json:"last_error"`
}

func (l *inboxLoop) health() inboxHealth {
	var h inboxHealth
	if c, err := l.st.inboxConfig(); err == nil {
		h.Enabled = c.Enabled
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	h.LastFetch, h.LastError = l.lastFetch, l.lastError
	return h
}
