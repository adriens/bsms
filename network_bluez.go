package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
)

// The network is read over the hands-free profile, bsms in the hands-free
// (HF) role, the phone as audio gateway (AG), registered only for the
// duration of one reading (research R1).
const (
	hfpHFUUID      = "0000111e-0000-1000-8000-00805f9b34fb"
	hfpAGUUID      = "0000111f-0000-1000-8000-00805f9b34fb"
	netProfilePath = dbus.ObjectPath("/fr/bsms/network/hf")
	atStep         = 2 * time.Second
)

// hfProfile is the org.bluez.Profile1 of a reading: it only accepts the
// channel of the phone being read.
type hfProfile struct {
	target dbus.ObjectPath
	conns  chan *os.File
}

func (h *hfProfile) Release() *dbus.Error { return nil }

func (h *hfProfile) NewConnection(dev dbus.ObjectPath, fd dbus.UnixFD, _ map[string]dbus.Variant) *dbus.Error {
	if dev != h.target {
		syscall.Close(int(fd))
		return errRejected
	}
	// Non-blocking, the file is pollable: closing it ends a pending read.
	if err := syscall.SetNonblock(int(fd), true); err != nil {
		syscall.Close(int(fd))
		return dbus.MakeFailedError(err)
	}
	f := os.NewFile(uintptr(fd), "rfcomm")
	select {
	case h.conns <- f:
	default:
		f.Close()
		return errRejected
	}
	return nil
}

func (h *hfProfile) RequestDisconnection(dbus.ObjectPath) *dbus.Error { return nil }

// readNetwork registers the hands-free profile, opens its channel to the
// phone at addr, reads the indicators without establishing the service
// level connection, then closes the channel and unregisters the profile.
// The other links of the phone (messages, audio) are left as they are.
func (p dbusPhone) readNetwork(ctx context.Context, addr string) (networkState, error) {
	var s networkState
	release, err := acquireNetworkLock(ctx)
	if err != nil {
		return s, &networkError{netUnreachable, err}
	}
	defer release()
	err = withDevice(ctx, addr, func(bus *dbus.Conn, _, dev dbus.ObjectPath) error {
		prof := &hfProfile{target: dev, conns: make(chan *os.File, 1)}
		if err := bus.Export(prof, netProfilePath, "org.bluez.Profile1"); err != nil {
			return &networkError{netUnreachable, err}
		}
		mgr := bus.Object(bluezService, "/org/bluez")
		opts := map[string]dbus.Variant{"Role": dbus.MakeVariant("client"), "AutoConnect": dbus.MakeVariant(false),
			"Name": dbus.MakeVariant("bsms")}
		if err := mgr.CallWithContext(ctx, "org.bluez.ProfileManager1.RegisterProfile", 0, netProfilePath, hfpHFUUID,
			opts).Err; err != nil {
			return registerError(err)
		}
		device := bus.Object(bluezService, dev)
		defer func() {
			cctx, cancel := cleanup(ctx)
			defer cancel()
			device.CallWithContext(cctx, "org.bluez.Device1.DisconnectProfile", 0, hfpAGUUID)
			mgr.CallWithContext(cctx, "org.bluez.ProfileManager1.UnregisterProfile", 0, netProfilePath)
		}()
		call := device.Go("org.bluez.Device1.ConnectProfile", 0, make(chan *dbus.Call, 1), hfpAGUUID)
		var f *os.File
		select {
		case f = <-prof.conns:
		case c := <-call.Done:
			if c.Err != nil {
				return connectError(c.Err)
			}
			select {
			case f = <-prof.conns:
			case <-ctx.Done():
				return &networkError{netUnreachable, ctx.Err()}
			}
		case <-ctx.Done():
			return &networkError{netUnreachable, ctx.Err()}
		}
		defer f.Close()
		var err error
		if s, err = atReadNetwork(ctx, f, atStep); err != nil {
			return err
		}
		// Battery1 is more precise than the 20 % steps of the hands-free
		// profile (research R4).
		if v, err := device.GetProperty("org.bluez.Battery1.Percentage"); err == nil {
			if pct, ok := v.Value().(byte); ok {
				n := int(pct)
				s.Battery = &n
			}
		}
		return nil
	})
	if err != nil {
		var ne *networkError
		if !errors.As(err, &ne) && !errors.Is(err, errCallActive) {
			err = &networkError{netUnreachable, err}
		}
		return networkState{}, err
	}
	return s, nil
}

// registerError: the hands-free role is already taken, most often by the
// audio service (PipeWire, research R3).
func registerError(err error) error {
	var de dbus.Error
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "already registered") || strings.Contains(msg, "already exists") ||
		errors.As(err, &de) && (de.Name == "org.bluez.Error.NotPermitted" || de.Name == "org.bluez.Error.AlreadyExists") {
		return &networkError{netReserved, err}
	}
	return &networkError{netUnreachable, err}
}

// connectError: the phone refuses the calls profile (setting of the phone)
// or cannot be reached.
func connectError(err error) error {
	msg := strings.ToLower(err.Error())
	for _, k := range []string{"refused", "denied", "profile-unavailable", "not supported", "notsupported", "rejected"} {
		if strings.Contains(msg, k) {
			return &networkError{netRefused, err}
		}
	}
	return &networkError{netUnreachable, err}
}
