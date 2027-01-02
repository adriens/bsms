package main

import (
	"errors"
	"fmt"
	"slices"
	"time"
)

// memMessage is a message of an in-memory inbox.
type memMessage struct {
	inboxEntry
	Text string
}

// mailbox is an in-memory phone inbox, for the demo phone and the tests;
// its owner locks it.
type mailbox struct {
	msgs []memMessage
	next uint64
	sent bool // the sent folder: handles apart from the inbox's
}

var errNoMessage = errors.New("message absent du téléphone")

// add puts an unread SMS in the inbox and returns its handle.
func (b *mailbox) add(sender string, at time.Time, typ, text string) string {
	b.next++
	base := uint64(1 << 54)
	if b.sent {
		base = 1 << 53
	}
	h := fmt.Sprintf("%016X", base+b.next)
	b.msgs = append(b.msgs, memMessage{inboxEntry{Handle: h, Sender: sender, Received: at, Type: typ}, text})
	return h
}

// mailboxListMax is the most messages an Android phone lists at once.
const mailboxListMax = 100

// list returns the most recent messages received from since to until (both
// included, zero: no bound), the most recent first, at most max and never
// more than an Android phone; at is truncated to the second as in MAP.
func (b *mailbox) list(since, until time.Time, max int) []inboxEntry {
	var all []inboxEntry
	for _, m := range b.msgs {
		e := m.inboxEntry
		e.Received = e.Received.Truncate(time.Second)
		if !e.Received.Before(since.Truncate(time.Second)) && (until.IsZero() || !e.Received.After(until)) {
			all = append(all, e)
		}
	}
	slices.SortStableFunc(all, func(x, y inboxEntry) int { return y.Received.Compare(x.Received) })
	return all[:min(max, mailboxListMax, len(all))]
}

func (b *mailbox) find(handle string) *memMessage {
	for i := range b.msgs {
		if b.msgs[i].Handle == handle {
			return &b.msgs[i]
		}
	}
	return nil
}

// renumber gives every message a new handle, as a phone may do.
func (b *mailbox) renumber() {
	for i := range b.msgs {
		b.next++
		b.msgs[i].Handle = fmt.Sprintf("%016X", 1<<55+b.next)
	}
}
