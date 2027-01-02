package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	obexService  = "org.bluez.obex"
	mapServerUID = "00001132-0000-1000-8000-00805f9b34fb" // MAP Message Access Server
)

// dbusPhone talks to BlueZ (system bus) and obexd (session bus). When verbose
// is not nil, every D-Bus message sent or received is written to it.
type dbusPhone struct {
	verbose io.Writer
}

var traceMu sync.Mutex

func (p dbusPhone) connOptions() []dbus.ConnOption {
	if p.verbose == nil {
		return nil
	}
	trace := func(dir string) dbus.Interceptor {
		return func(msg *dbus.Message) {
			traceMu.Lock()
			defer traceMu.Unlock()
			fmt.Fprintf(p.verbose, "%s %s\n", dir, msg)
		}
	}
	return []dbus.ConnOption{
		dbus.WithOutgoingInterceptor(trace("→")),
		dbus.WithIncomingInterceptor(trace("←")),
	}
}

// Devices lists the paired devices that advertise message access (MAP).
func (p dbusPhone) Devices(ctx context.Context) ([]device, error) {
	bus, err := dbus.ConnectSystemBus(p.connOptions()...)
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
	for _, d := range mapDevices(objects) {
		devices = append(devices, d.device)
	}
	return devices, nil
}

// bluetoothInfo reads the first adapter and the MAP phones with their
// battery, from what BlueZ already knows: one GetManagedObjects, no
// connection to the phone (research R3).
func (p dbusPhone) bluetoothInfo(ctx context.Context) (btInfo, error) {
	bus, err := dbus.ConnectSystemBus(p.connOptions()...)
	if err != nil {
		return btInfo{}, fmt.Errorf("bus système : %w", err)
	}
	defer bus.Close()
	var objects map[dbus.ObjectPath]map[string]map[string]dbus.Variant
	err = bus.Object("org.bluez", "/").
		CallWithContext(ctx, "org.freedesktop.DBus.ObjectManager.GetManagedObjects", 0).
		Store(&objects)
	if err != nil {
		return btInfo{}, fmt.Errorf("BlueZ : %w", err)
	}
	var adapters []string
	for path, ifaces := range objects {
		if _, ok := ifaces["org.bluez.Adapter1"]; ok {
			adapters = append(adapters, string(path))
		}
	}
	if len(adapters) == 0 {
		return btInfo{}, errNoAdapter
	}
	sort.Strings(adapters)
	info := btInfo{Adapter: filepath.Base(adapters[0]), Devices: mapDevices(objects)}
	info.Powered, _ = objects[dbus.ObjectPath(adapters[0])]["org.bluez.Adapter1"]["Powered"].Value().(bool)
	return info, nil
}

// mapDevices lists the paired devices that advertise message access (MAP),
// with their battery level when BlueZ has it.
func mapDevices(objects map[dbus.ObjectPath]map[string]map[string]dbus.Variant) []btDevice {
	var devices []btDevice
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
				d := btDevice{}
				d.Address, _ = props["Address"].Value().(string)
				d.Name, _ = props["Alias"].Value().(string)
				d.Connected, _ = props["Connected"].Value().(bool)
				d.Modalias, _ = props["Modalias"].Value().(string)
				d.Class, _ = props["Class"].Value().(uint32)
				d.UUIDs = uuids
				if pct, ok := ifaces["org.bluez.Battery1"]["Percentage"].Value().(byte); ok {
					b := int(pct)
					d.Battery = &b
				}
				devices = append(devices, d)
				break
			}
		}
	}
	sort.Slice(devices, func(i, j int) bool { return devices[i].Address < devices[j].Address })
	return devices
}

// mapSession is an open MAP session, positioned in telecom/msg.
type mapSession struct {
	bus     *dbus.Conn
	path    dbus.ObjectPath
	verbose io.Writer
	folder  string // current folder under telecom/msg: inbox, sent, or none
}

// errRestoreUnread: a message read by its download could not be set unread
// again; its text is still returned.
var errRestoreUnread = errors.New("remise à non lu sur le téléphone impossible")

// Open creates a MAP session with the phone at address.
func (p dbusPhone) Open(ctx context.Context, address string) (session, error) {
	bus, err := dbus.ConnectSessionBus(p.connOptions()...)
	if err != nil {
		return nil, fmt.Errorf("bus de session : %w", err)
	}
	s := &mapSession{bus: bus, verbose: p.verbose}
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

var (
	// errUnknown means the outcome is not known: the SMS may have been sent.
	errUnknown = errors.New("résultat inconnu : vérifie sur le téléphone avant de relancer")
	// errRefused means the phone ended the transfer in error.
	errRefused = errors.New("le téléphone a refusé le message (transfert en erreur)")
)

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
	status, err := s.transfer(ctx, func() (transfer dbus.ObjectPath, props map[string]dbus.Variant, err error) {
		err = s.call(ctx, "PushMessage", f.Name(), "outbox", map[string]dbus.Variant{}).Store(&transfer, &props)
		return
	})
	switch {
	case errors.Is(err, errTransferLost) || ctx.Err() != nil:
		return errUnknown
	case err != nil:
		return fmt.Errorf("envoi : %w", err)
	case status == "error":
		return errRefused
	}
	return nil
}

// errTransferLost: the end of a transfer was not seen.
var errTransferLost = errors.New("fin du transfert inconnue")

// transfer starts an obexd transfer and waits for its end: "complete" or
// "error".
func (s *mapSession) transfer(ctx context.Context,
	start func() (dbus.ObjectPath, map[string]dbus.Variant, error)) (string, error) {
	// Subscribe before starting: obexd may delete the transfer object as soon
	// as it completes, so polling its status could miss the result.
	if err := s.bus.AddMatchSignalContext(ctx,
		dbus.WithMatchSender(obexService),
		dbus.WithMatchInterface("org.freedesktop.DBus.Properties"),
		dbus.WithMatchMember("PropertiesChanged"),
		dbus.WithMatchPathNamespace(s.path),
	); err != nil {
		return "", fmt.Errorf("abonnement D-Bus : %w", err)
	}
	signals := make(chan *dbus.Signal, 64)
	s.bus.Signal(signals)
	defer s.bus.RemoveSignal(signals)

	transfer, props, err := start()
	if err != nil {
		return "", err
	}
	last := ""
	for {
		status, _ := props["Status"].Value().(string)
		if status != "" && status != last {
			stepf(s.verbose, "transfert : %s", status)
			last = status
		}
		if status == "complete" || status == "error" {
			return status, nil
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case sig, ok := <-signals:
			if !ok {
				return "", errTransferLost
			}
			props = nil
			if sig.Path == transfer && len(sig.Body) >= 2 {
				props, _ = sig.Body[1].(map[string]dbus.Variant)
			}
		}
	}
}

// errInboxAccess explains how to allow the access to the messages (R12).
var errInboxAccess = errors.New("lecture des SMS reçus impossible : sur le téléphone, autorise l'accès " +
	"aux messages pour cet ordinateur (Bluetooth → appareil → Accès aux messages)")

// mapTimeLayout is the MAP timestamp: local time, no zone (research R3).
const mapTimeLayout = "20060102T150405"

// parseMAPTime reads a MAP timestamp in local time, or with its offset.
func parseMAPTime(s string) (time.Time, error) {
	if len(s) > len(mapTimeLayout) {
		if t, err := time.Parse(mapTimeLayout+"-0700", s); err == nil {
			return t, nil
		}
		if t, err := time.Parse(mapTimeLayout+"Z", s); err == nil {
			return t, nil
		}
		s = s[:len(mapTimeLayout)]
	}
	return time.ParseInLocation(mapTimeLayout, s, time.Local)
}

// Inbox lists the inbox (research R1): the listing never changes the read
// state of the messages.
func (s *mapSession) Inbox(ctx context.Context, since, until time.Time, max int) ([]inboxEntry, error) {
	return s.list(ctx, "inbox", since, until, max)
}

// Sent lists the sent folder (032, research R1), read only.
func (s *mapSession) Sent(ctx context.Context, since, until time.Time, max int) ([]inboxEntry, error) {
	return s.list(ctx, "sent", since, until, max)
}

func (s *mapSession) list(ctx context.Context, folder string, since, until time.Time, max int) ([]inboxEntry, error) {
	if s.folder != folder {
		if err := s.call(ctx, "SetFolder", "/telecom/msg/"+folder).Err; err != nil {
			stepf(s.verbose, "dossier %s : %v", folder, err)
			return nil, errInboxAccess
		}
		s.folder = folder
	}
	fields := []string{"timestamp", "sender-address", "sender", "type", "read", "size"}
	if folder == "sent" {
		fields = []string{"timestamp", "recipient-address", "recipient", "type", "size"}
	}
	filter := map[string]dbus.Variant{
		"MaxCount": dbus.MakeVariant(uint16(max)),
		"Fields":   dbus.MakeVariant(fields),
	}
	if !since.IsZero() {
		filter["PeriodBegin"] = dbus.MakeVariant(since.Local().Format(mapTimeLayout))
	}
	if !until.IsZero() {
		filter["PeriodEnd"] = dbus.MakeVariant(until.Local().Format(mapTimeLayout))
	}
	var listing map[dbus.ObjectPath]map[string]dbus.Variant
	if err := s.call(ctx, "ListMessages", "", filter).Store(&listing); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		stepf(s.verbose, "liste des messages : %v", err)
		return nil, errInboxAccess
	}
	address, name := "SenderAddress", "Sender"
	if folder == "sent" {
		address, name = "RecipientAddress", "Recipient"
	}
	entries := make([]inboxEntry, 0, len(listing))
	for path, props := range listing {
		e := inboxEntry{}
		_, e.Handle, _ = strings.Cut(strings.TrimPrefix(string(path), string(s.path)), "/message")
		e.Sender, _ = props[address].Value().(string)
		if e.Sender == "" {
			e.Sender, _ = props[name].Value().(string)
		}
		e.Type, _ = props["Type"].Value().(string)
		e.Read, _ = props["Read"].Value().(bool)
		stamp, _ := props["Timestamp"].Value().(string)
		t, err := parseMAPTime(stamp)
		if err != nil || e.Handle == "" {
			stepf(s.verbose, "message ignoré : date ou poignée illisible")
			continue
		}
		e.Received = t
		entries = append(entries, e)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Received.After(entries[j].Received) })
	return entries, nil
}

// Message downloads a message into a private temporary file and reads its
// text; an unread message read by the download is set unread again (R2).
func (s *mapSession) Message(ctx context.Context, handle string, wasUnread bool) (string, bool, error) {
	dir, err := os.MkdirTemp("", "bsms-inbox-*")
	if err != nil {
		return "", false, err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "message.bmsg")
	msg := s.bus.Object(obexService, s.path+dbus.ObjectPath("/message"+handle))
	status, err := s.transfer(ctx, func() (transfer dbus.ObjectPath, props map[string]dbus.Variant, err error) {
		err = msg.CallWithContext(ctx, obexService+".Message1.Get", 0, file, false).Store(&transfer, &props)
		return
	})
	switch {
	case err != nil:
		return "", false, fmt.Errorf("lecture d'un SMS reçu : %w", err)
	case status == "error":
		return "", false, errors.New("lecture d'un SMS reçu : transfert en erreur")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", false, err
	}
	text, err := parseBMessage(data)
	if err != nil {
		return "", false, err
	}
	if !wasUnread {
		return text, false, nil
	}
	v, err := msg.GetProperty(obexService + ".Message1.Read")
	if read, _ := v.Value().(bool); err != nil || !read {
		return text, false, nil
	}
	err = msg.CallWithContext(ctx, "org.freedesktop.DBus.Properties.Set", 0,
		obexService+".Message1", "Read", dbus.MakeVariant(false)).Err
	if err != nil {
		return text, false, fmt.Errorf("%w : %w", errRestoreUnread, err)
	}
	return text, true, nil
}
