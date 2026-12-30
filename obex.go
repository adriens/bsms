package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/godbus/dbus/v5"
)

const (
	obexService  = "org.bluez.obex"
	mapServerUID = "00001132-0000-1000-8000-00805f9b34fb" // MAP Message Access Server
)

type device struct {
	Address, Name string
	Connected     bool
}

// smsDevices lists the paired devices that advertise message access (MAP).
func smsDevices(ctx context.Context) ([]device, error) {
	bus, err := dbus.ConnectSystemBus()
	if err != nil {
		return nil, fmt.Errorf("bus système : %w", err)
	}
	defer bus.Close()

	var objects map[dbus.ObjectPath]map[string]map[string]dbus.Variant
	err = bus.Object("org.bluez", "/").
		CallWithContext(ctx, "org.freedesktop.DBus.ObjectManager.GetManagedObjects", 0).
		Store(&objects)
	if err != nil {
		return nil, fmt.Errorf("BlueZ : %w", err)
	}

	var devices []device
	for _, ifaces := range objects {
		props, ok := ifaces["org.bluez.Device1"]
		if !ok {
			continue
		}
		if paired, _ := props["Paired"].Value().(bool); !paired {
			continue
		}
		uuids, _ := props["UUIDs"].Value().([]string)
		for _, u := range uuids {
			if strings.EqualFold(u, mapServerUID) {
				d := device{}
				d.Address, _ = props["Address"].Value().(string)
				d.Name, _ = props["Alias"].Value().(string)
				d.Connected, _ = props["Connected"].Value().(bool)
				devices = append(devices, d)
				break
			}
		}
	}
	sort.Slice(devices, func(i, j int) bool { return devices[i].Address < devices[j].Address })
	return devices, nil
}

// mapSession is an open MAP session, positioned in telecom/msg.
type mapSession struct {
	bus  *dbus.Conn
	path dbus.ObjectPath
}

func openSession(ctx context.Context, address string) (*mapSession, error) {
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("bus de session : %w", err)
	}
	s := &mapSession{bus: bus}
	err = bus.Object(obexService, "/org/bluez/obex").
		CallWithContext(ctx, obexService+".Client1.CreateSession", 0, address,
			map[string]dbus.Variant{"Target": dbus.MakeVariant("map")}).
		Store(&s.path)
	if err != nil {
		bus.Close()
		return nil, fmt.Errorf("ouverture de la session MAP (téléphone à portée ? accès aux messages autorisé ?) : %w", err)
	}
	if err := s.call(ctx, "SetFolder", "telecom/msg").Err; err != nil {
		s.Close()
		return nil, fmt.Errorf("dossier telecom/msg : %w", err)
	}
	return s, nil
}

func (s *mapSession) call(ctx context.Context, method string, args ...any) *dbus.Call {
	return s.bus.Object(obexService, s.path).
		CallWithContext(ctx, obexService+".MessageAccess1."+method, 0, args...)
}

func (s *mapSession) Close() {
	s.bus.Object(obexService, "/org/bluez/obex").
		Call(obexService+".Client1.RemoveSession", 0, s.path)
	s.bus.Close()
}

// Folders lists the message folders exposed by the phone.
func (s *mapSession) Folders(ctx context.Context) ([]string, error) {
	var entries []map[string]dbus.Variant
	if err := s.call(ctx, "ListFolders", map[string]dbus.Variant{}).Store(&entries); err != nil {
		return nil, fmt.Errorf("liste des dossiers : %w", err)
	}
	var names []string
	for _, e := range entries {
		if n, ok := e["Name"].Value().(string); ok {
			names = append(names, n)
		}
	}
	return names, nil
}

// errUnknown means the outcome is not known: the SMS may have been sent.
var errUnknown = errors.New("résultat inconnu : vérifie sur le téléphone avant de relancer")

// Send pushes one SMS to the phone's outbox and waits for the end of the
// transfer. Success means that the phone accepted it, not that it was delivered.
func (s *mapSession) Send(ctx context.Context, number, text string) error {
	f, err := os.CreateTemp("", "bsms-*.bmsg")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(bmessage(number, text))
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}

	// Subscribe before pushing: obexd may delete the transfer object as soon as
	// it completes, so polling its status could miss the result.
	if err := s.bus.AddMatchSignalContext(ctx,
		dbus.WithMatchSender(obexService),
		dbus.WithMatchInterface("org.freedesktop.DBus.Properties"),
		dbus.WithMatchMember("PropertiesChanged"),
		dbus.WithMatchPathNamespace(s.path),
	); err != nil {
		return fmt.Errorf("abonnement D-Bus : %w", err)
	}
	signals := make(chan *dbus.Signal, 64)
	s.bus.Signal(signals)
	defer s.bus.RemoveSignal(signals)

	var transfer dbus.ObjectPath
	var props map[string]dbus.Variant
	err = s.call(ctx, "PushMessage", f.Name(), "outbox", map[string]dbus.Variant{}).
		Store(&transfer, &props)
	if err != nil {
		if ctx.Err() != nil {
			return errUnknown
		}
		return fmt.Errorf("envoi : %w", err)
	}

	for {
		switch status, _ := props["Status"].Value().(string); status {
		case "complete":
			return nil
		case "error":
			return errors.New("le téléphone a refusé le message (transfert en erreur)")
		}
		select {
		case <-ctx.Done():
			return errUnknown
		case sig, ok := <-signals:
			if !ok {
				return errUnknown
			}
			props = nil
			if sig.Path == transfer && len(sig.Body) >= 2 {
				props, _ = sig.Body[1].(map[string]dbus.Variant)
			}
		}
	}
}
