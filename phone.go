package main

import (
	"context"
	"time"
)

// device is a paired phone that advertises message access (MAP).
type device struct {
	Address   string `json:"address"`
	Name      string `json:"name"`
	Connected bool   `json:"connected"`
}

// phone gives access to the paired phones; the D-Bus implementation is
// dbusPhone, tests use a fake.
type phone interface {
	Devices(ctx context.Context) ([]device, error)
	Open(ctx context.Context, address string) (session, error)
}

// session is an open message access session on one phone.
type session interface {
	Folders(ctx context.Context) ([]string, error)
	// Send returns nil once the phone accepted the SMS, errRefused if it
	// rejected it and errUnknown if the outcome is not known.
	Send(ctx context.Context, number, text string) error
	// Inbox lists the messages of the inbox received since since, at most
	// max from offset, without changing them (research R1).
	Inbox(ctx context.Context, since time.Time, offset, max int) ([]inboxEntry, error)
	// Message returns the text of a message of the inbox. If it was unread
	// and the download marked it read, it is set unread again and restored
	// is true (research R2).
	Message(ctx context.Context, handle string, wasUnread bool) (text string, restored bool, err error)
	Close()
}

// inboxEntry is a message of the phone's inbox, as listed (research R1).
type inboxEntry struct {
	Handle   string
	Sender   string
	Received time.Time
	Type     string // sms-gsm, sms-cdma, mms, email…
	Read     bool
}

// isSMS tells whether the entry is a text message.
func (e inboxEntry) isSMS() bool { return e.Type == "sms-gsm" || e.Type == "sms-cdma" }
