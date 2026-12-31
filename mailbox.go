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
}

var errNoMessage = errors.New("message absent du téléphone")

// add puts an unread SMS in the inbox and returns its handle.
func (b *mailbox) add(sender string, at time.Time, typ, text string) string {
	b.next++
	h := fmt.Sprintf("%016X", 1<<54+b.next)
	b.msgs = append(b.msgs, memMessage{inboxEntry{Handle: h, Sender: sender, Received: at, Type: typ}, text})
	return h
}

// list returns the messages received since since, the most recent first
// like the phones, max from offset; at is truncated to the second as in
// MAP.
func (b *mailbox) list(since time.Time, offset, max int) []inboxEntry {
	var all []inboxEntry
	for _, m := range b.msgs {
		e := m.inboxEntry
		e.Received = e.Received.Truncate(time.Second)
		if !e.Received.Before(since.Truncate(time.Second)) {
			all = append(all, e)
		}
	}
	slices.SortStableFunc(all, func(x, y inboxEntry) int { return y.Received.Compare(x.Received) })
	if offset >= len(all) {
		return nil
	}
	return all[offset:min(offset+max, len(all))]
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
