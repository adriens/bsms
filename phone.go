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
	// Inbox lists the most recent messages of the inbox received from since
	// to until (both included, zero: no bound), at most max, without
	// changing them (research R1). Android lists at most the 100 most recent
	// and ignores the offsets past them: callers page by date with until.
	Inbox(ctx context.Context, since, until time.Time, max int) ([]inboxEntry, error)
	// Sent lists the sent folder the same way (032): Sender holds the
	// recipients, separated by ";" or ",", and Received the sending date.
	Sent(ctx context.Context, since, until time.Time, max int) ([]inboxEntry, error)
	// Message returns the text of a message of the inbox or the sent folder. If it was unread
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
