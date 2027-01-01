package main

import (
	"context"
	"strconv"
	"sync"
	"time"
)

// btLink is implemented by the phones whose Bluetooth connection bsms serve
// can watch and restore.
type btLink interface {
	isConnected(ctx context.Context, addr string) (bool, error)
	connect(ctx context.Context, addr string) error
}

const (
	phoneReconnectS = "phone.reconnect"
	reconnectTick   = 15 * time.Second // reading Device1.Connected costs no radio
	reconnectMin    = 30 * time.Second
	reconnectMax    = 5 * time.Minute
	reconnectStep   = 15 * time.Second // bounds one Device1.Connect
)

func parseReconnect(s string) (bool, error) {
	if s == "" {
		return true, nil
	}
	b, err := strconv.ParseBool(s)
	if err != nil {
		return false, usagef("reconnexion invalide : %q (true ou false)", s)
	}
	return b, nil
}

// reconnectLoop gives bsms serve its phone back: when BlueZ says it is no
// longer connected (out of range, restart of the audio service), it asks
// for the connection (Device1.Connect, like bluetoothctl connect) after
// 30 s, 1 min, 2 min… up to 5 min. Each failed try is logged as
// connect_failed, the return as phone_back, and back calls the loops that
// waited (queue, reception, network). While SMS are in the queue, its own
// tries log the failures: this loop then only connects.
type reconnectLoop struct {
	st   *store
	link btLink
	pick func(context.Context) (string, error)
	busy func() bool // SMS in the queue
	back func()

	mu      sync.Mutex
	down    bool
	backoff time.Duration
	next    time.Time
}

func (a *app) newReconnectLoop(st *store, back func()) *reconnectLoop {
	l := &reconnectLoop{st: st, pick: a.pick, back: back}
	l.link, _ = a.phone.(btLink)
	l.busy = func() bool {
		pending, sending, err := st.countActive()
		return err == nil && pending+sending > 0
	}
	return l
}

func (l *reconnectLoop) tick(ctx context.Context) {
	if l.link == nil {
		return
	}
	v, err := getSetting(l.st.db, phoneReconnectS)
	if on, perr := parseReconnect(v); err != nil || perr != nil || !on {
		return
	}
	now := l.st.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	sctx, cancel := context.WithTimeout(ctx, reconnectStep)
	defer cancel()
	addr, err := l.pick(sctx)
	if err != nil {
		return // no phone chosen: nothing to restore
	}
	if ok, err := l.link.isConnected(sctx, addr); err == nil && ok {
		l.restored()
		return
	}
	if now.Before(l.next) {
		return
	}
	err = l.link.connect(sctx, addr)
	if ctx.Err() != nil {
		return
	}
	if err == nil {
		l.restored()
		return
	}
	l.down = true
	l.backoff = min(max(2*l.backoff, reconnectMin), reconnectMax)
	l.next = now.Add(l.backoff)
	if !l.busy() {
		l.st.record(event{Event: "connect_failed", Cause: causeOf(err), RetryIn: l.backoff.String()})
	}
}

// restored ends an outage: phone_back, then the waiting loops run at once.
func (l *reconnectLoop) restored() {
	l.backoff, l.next = 0, time.Time{}
	if !l.down {
		return
	}
	l.down = false
	l.st.record(event{Event: "phone_back"})
	if l.back != nil {
		l.back()
	}
}

func (l *reconnectLoop) loop(ctx context.Context) {
	for ctx.Err() == nil {
		l.tick(ctx)
		if sleepCtx(ctx, reconnectTick) != nil {
			return
		}
	}
}
