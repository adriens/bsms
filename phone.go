package main

import "context"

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
	Close()
}
