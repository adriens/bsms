package main

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"time"
)

// simDeviceAddr is the address of the simulated phone: a locally
// administered address, never given to a real device.
const simDeviceAddr = "02:00:00:00:00:00"

var (
	errDemoStore = errors.New("base de démo : aucun envoi réel depuis cette base (bsms demo)")
	// errSimOutage is the failure of the simulated phone during an outage.
	errSimOutage = errors.New("téléphone injoignable (coupure simulée)")
)

// Outcomes of the simulated phone (research R1): accepted, refused, unknown.
const (
	simRefused = 0.06
	simUnknown = 0.03
)

// simPhone stands in for the phone in the demo: it never touches Bluetooth.
// It accepts most SMS after a short delay, refuses some, sometimes gives an
// unknown outcome, and is unreachable during scheduled outages.
type simPhone struct {
	mu   sync.Mutex
	rand *rand.Rand
	now  func() time.Time
	// minDelay and maxDelay bound the time taken by one SMS.
	minDelay, maxDelay time.Duration
	// outStart and outEnd delimit the next outage, [outStart, outEnd).
	outStart, outEnd time.Time
	inbox            mailbox
	sent             mailbox // the SMS it accepted (032)
}

func newSimPhone(seed uint64, now func() time.Time) *simPhone {
	p := &simPhone{rand: rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)), now: now,
		minDelay: time.Second, maxDelay: 3 * time.Second, sent: mailbox{sent: true}}
	// The first outage comes within the first minutes, so that a short demo
	// shows it (SC-003).
	p.outStart = now().Add(p.between(2*time.Minute, 3*time.Minute))
	p.outEnd = p.outStart.Add(p.between(30*time.Second, time.Minute))
	return p
}

// between draws a duration in [lo, hi); p.mu must be held or p unshared.
func (p *simPhone) between(lo, hi time.Duration) time.Duration {
	if hi <= lo {
		return lo
	}
	return lo + time.Duration(p.rand.Int64N(int64(hi-lo)))
}

// down reports whether the phone is in an outage, and schedules the next one
// once the current one is over.
func (p *simPhone) down() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	for !now.Before(p.outEnd) {
		p.outStart = p.outEnd.Add(p.between(6*time.Minute, 12*time.Minute))
		p.outEnd = p.outStart.Add(p.between(30*time.Second, time.Minute))
	}
	return !now.Before(p.outStart)
}

func (p *simPhone) Devices(context.Context) ([]device, error) {
	return []device{{Address: simDeviceAddr, Name: "Téléphone simulé", Connected: !p.down()}}, nil
}

func (p *simPhone) bluetoothInfo(ctx context.Context) (btInfo, error) {
	devices, _ := p.Devices(ctx)
	battery := 76
	return btInfo{Adapter: "hci0", Powered: true, Devices: []btDevice{{device: devices[0], Battery: &battery}}}, nil
}

// readNetwork gives the simulated network (research R11): « Démo Télécom »,
// signal 4; the outages are network losses, to show their events.
func (p *simPhone) readNetwork(ctx context.Context, address string) (networkState, error) {
	if err := ctx.Err(); err != nil {
		return networkState{}, err
	}
	if address != simDeviceAddr {
		return networkState{}, &networkError{netUnreachable, errors.New("appareil inconnu du téléphone simulé")}
	}
	battery := 76
	if p.down() {
		return networkState{Battery: &battery}, nil
	}
	return networkState{Service: true, Signal: 4, Operator: "Démo Télécom", Battery: &battery}, nil
}

func (p *simPhone) Open(ctx context.Context, address string) (session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if address != simDeviceAddr {
		return nil, errors.New("appareil inconnu du téléphone simulé : " + address)
	}
	if p.down() {
		return nil, errSimOutage
	}
	return simSession{p}, nil
}

type simSession struct{ p *simPhone }

func (s simSession) Folders(context.Context) ([]string, error) {
	return []string{"inbox", "outbox", "sent", "deleted"}, nil
}

func (s simSession) Send(ctx context.Context, number, text string) error {
	p := s.p
	p.mu.Lock()
	d, r := p.between(p.minDelay, p.maxDelay), p.rand.Float64()
	p.mu.Unlock()
	if d > 0 {
		t := time.NewTimer(d)
		select {
		case <-ctx.Done():
			t.Stop()
			return errUnknown
		case <-t.C:
		}
	}
	switch {
	case p.down():
		// The link dropped during the transfer: nobody knows if it left.
		return errUnknown
	case r < simRefused:
		return errRefused
	case r < simRefused+simUnknown:
		return errUnknown
	}
	p.mu.Lock()
	p.sent.add(number, p.now(), "sms-gsm", text)
	p.mu.Unlock()
	return nil
}

func (s simSession) Close() {}

// receive puts a fictitious SMS in the simulated inbox (research R11).
func (p *simPhone) receive(sender, text string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.inbox.add(sender, p.now(), "sms-gsm", text)
}

func (s simSession) Inbox(ctx context.Context, since, until time.Time, max int) ([]inboxEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.p.down() {
		return nil, errSimOutage
	}
	s.p.mu.Lock()
	defer s.p.mu.Unlock()
	return s.p.inbox.list(since, until, max), nil
}

func (s simSession) Sent(ctx context.Context, since, until time.Time, max int) ([]inboxEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.p.down() {
		return nil, errSimOutage
	}
	s.p.mu.Lock()
	defer s.p.mu.Unlock()
	return s.p.sent.list(since, until, max), nil
}

func (s simSession) Message(ctx context.Context, handle string, _ bool) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	s.p.mu.Lock()
	defer s.p.mu.Unlock()
	m := s.p.inbox.find(handle)
	if m == nil {
		m = s.p.sent.find(handle)
	}
	if m == nil {
		return "", false, errNoMessage
	}
	return m.Text, false, nil
}
