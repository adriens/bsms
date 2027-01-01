package main

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

// The setup uses a system bus connection without the --verbose tracer: the
// search receives the names and addresses of the neighbours (research R6).

const (
	bluezService = "org.bluez"
	agentPath    = dbus.ObjectPath("/fr/bsms/setup/agent")
	cleanupLimit = 3 * time.Second
)

type bluezObjects = map[dbus.ObjectPath]map[string]map[string]dbus.Variant

func bluezManaged(ctx context.Context, bus *dbus.Conn) (bluezObjects, error) {
	var objects bluezObjects
	err := bus.Object(bluezService, "/").
		CallWithContext(ctx, "org.freedesktop.DBus.ObjectManager.GetManagedObjects", 0).Store(&objects)
	if err != nil {
		return nil, fmt.Errorf("BlueZ : %w", err)
	}
	return objects, nil
}

// firstAdapter is the first adapter by path, like bluetoothInfo.
func firstAdapter(objects bluezObjects) (dbus.ObjectPath, bool) {
	var adapters []string
	for path, ifaces := range objects {
		if _, ok := ifaces["org.bluez.Adapter1"]; ok {
			adapters = append(adapters, string(path))
		}
	}
	if len(adapters) == 0 {
		return "", false
	}
	sort.Strings(adapters)
	return dbus.ObjectPath(adapters[0]), true
}

// cleanup is a context for the clean-up calls, still valid after Ctrl+C.
func cleanup(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), cleanupLimit)
}

func (p dbusPhone) setupState(ctx context.Context) (setupState, error) {
	var st setupState
	bus, err := dbus.ConnectSystemBus()
	if err != nil {
		return st, nil
	}
	defer bus.Close()
	if err := bus.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.NameHasOwner", 0, bluezService).
		Store(&st.Bluetooth); err != nil || !st.Bluetooth {
		st.Bluetooth = false
		return st, nil
	}
	objects, err := bluezManaged(ctx, bus)
	if err != nil {
		return st, err
	}
	adapter, ok := firstAdapter(objects)
	if !ok {
		return st, nil
	}
	st.Adapter = strings.TrimPrefix(string(adapter), "/org/bluez/")
	st.Powered, _ = objects[adapter]["org.bluez.Adapter1"]["Powered"].Value().(bool)
	for _, ifaces := range objects {
		props, ok := ifaces["org.bluez.Device1"]
		if !ok {
			continue
		}
		if a, _ := props["Adapter"].Value().(dbus.ObjectPath); a != adapter {
			continue
		}
		if paired, _ := props["Paired"].Value().(bool); !paired {
			continue
		}
		d := pairedDevice{}
		d.Address, _ = props["Address"].Value().(string)
		d.Name, _ = props["Alias"].Value().(string)
		d.Trusted, _ = props["Trusted"].Value().(bool)
		d.Connected, _ = props["Connected"].Value().(bool)
		class, _ := props["Class"].Value().(uint32)
		icon, _ := props["Icon"].Value().(string)
		d.Phone = deviceKind(class, icon) == kindPhone
		uuids, _ := props["UUIDs"].Value().([]string)
		for _, u := range uuids {
			d.MAP = d.MAP || strings.EqualFold(u, mapServerUID)
		}
		st.Paired = append(st.Paired, d)
	}
	sort.Slice(st.Paired, func(i, j int) bool { return st.Paired[i].Address < st.Paired[j].Address })
	return st, nil
}

// withDevice connects to the system bus and finds the adapter and the
// device at addr.
func withDevice(ctx context.Context, addr string, fn func(bus *dbus.Conn, adapter, dev dbus.ObjectPath) error) error {
	bus, err := dbus.ConnectSystemBus()
	if err != nil {
		return fmt.Errorf("bus système : %w", err)
	}
	defer bus.Close()
	objects, err := bluezManaged(ctx, bus)
	if err != nil {
		return err
	}
	adapter, ok := firstAdapter(objects)
	if !ok {
		return errNoAdapter
	}
	for path, ifaces := range objects {
		props, ok := ifaces["org.bluez.Device1"]
		if !ok {
			continue
		}
		a, _ := props["Address"].Value().(string)
		if ad, _ := props["Adapter"].Value().(dbus.ObjectPath); ad == adapter && strings.EqualFold(a, addr) {
			return fn(bus, adapter, path)
		}
	}
	return errors.New("appareil introuvable : relance la recherche")
}

func setProperty(ctx context.Context, bus *dbus.Conn, path dbus.ObjectPath, iface, name string, v any) error {
	return bus.Object(bluezService, path).CallWithContext(ctx, "org.freedesktop.DBus.Properties.Set", 0,
		iface, name, dbus.MakeVariant(v)).Err
}

func (p dbusPhone) powerOn(ctx context.Context) error {
	bus, err := dbus.ConnectSystemBus()
	if err != nil {
		return fmt.Errorf("bus système : %w", err)
	}
	defer bus.Close()
	objects, err := bluezManaged(ctx, bus)
	if err != nil {
		return err
	}
	adapter, ok := firstAdapter(objects)
	if !ok {
		return errNoAdapter
	}
	return setProperty(ctx, bus, adapter, "org.bluez.Adapter1", "Powered", true)
}

func (p dbusPhone) trust(ctx context.Context, addr string) error {
	return withDevice(ctx, addr, func(bus *dbus.Conn, _, dev dbus.ObjectPath) error {
		return setProperty(ctx, bus, dev, "org.bluez.Device1", "Trusted", true)
	})
}

func (p dbusPhone) connect(ctx context.Context, addr string) error {
	return withDevice(ctx, addr, func(bus *dbus.Conn, _, dev dbus.ObjectPath) error {
		return bus.Object(bluezService, dev).CallWithContext(ctx, "org.bluez.Device1.Connect", 0).Err
	})
}

func (p dbusPhone) remove(ctx context.Context, addr string) error {
	return withDevice(ctx, addr, func(bus *dbus.Conn, adapter, dev dbus.ObjectPath) error {
		return bus.Object(bluezService, adapter).CallWithContext(ctx, "org.bluez.Adapter1.RemoveDevice", 0, dev).Err
	})
}

// discover searches BR/EDR devices (research R2).
func (p dbusPhone) discover(ctx context.Context, found chan<- nearbyDevice) error {
	bus, err := dbus.ConnectSystemBus()
	if err != nil {
		return fmt.Errorf("bus système : %w", err)
	}
	defer bus.Close()
	objects, err := bluezManaged(ctx, bus)
	if err != nil {
		return err
	}
	adapter, ok := firstAdapter(objects)
	if !ok {
		return errNoAdapter
	}
	for _, opts := range [][]dbus.MatchOption{
		{dbus.WithMatchSender(bluezService), dbus.WithMatchInterface("org.freedesktop.DBus.ObjectManager"),
			dbus.WithMatchMember("InterfacesAdded")},
		{dbus.WithMatchSender(bluezService), dbus.WithMatchInterface("org.freedesktop.DBus.Properties"),
			dbus.WithMatchMember("PropertiesChanged"), dbus.WithMatchPathNamespace(adapter)},
	} {
		if err := bus.AddMatchSignalContext(ctx, opts...); err != nil {
			return fmt.Errorf("abonnement D-Bus : %w", err)
		}
	}
	signals := make(chan *dbus.Signal, 256)
	bus.Signal(signals)
	defer bus.RemoveSignal(signals)

	ad := bus.Object(bluezService, adapter)
	if err := ad.CallWithContext(ctx, "org.bluez.Adapter1.SetDiscoveryFilter", 0,
		map[string]dbus.Variant{"Transport": dbus.MakeVariant("bredr")}).Err; err != nil {
		return err
	}
	defer func() {
		cctx, cancel := cleanup(ctx)
		defer cancel()
		ad.CallWithContext(cctx, "org.bluez.Adapter1.StopDiscovery", 0)
		ad.CallWithContext(cctx, "org.bluez.Adapter1.SetDiscoveryFilter", 0, map[string]dbus.Variant{})
	}()
	if err := ad.CallWithContext(ctx, "org.bluez.Adapter1.StartDiscovery", 0).Err; err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}

	known := map[dbus.ObjectPath]map[string]dbus.Variant{}
	for path, ifaces := range objects {
		if props, ok := ifaces["org.bluez.Device1"]; ok {
			known[path] = props
		}
	}
	emit := func(path dbus.ObjectPath, changed map[string]dbus.Variant) {
		props := known[path]
		if props == nil {
			props = map[string]dbus.Variant{}
			known[path] = props
		}
		for k, v := range changed {
			props[k] = v
		}
		if paired, _ := props["Paired"].Value().(bool); paired {
			return
		}
		addr, _ := props["Address"].Value().(string)
		class, _ := props["Class"].Value().(uint32)
		icon, _ := props["Icon"].Value().(string)
		kind := deviceKind(class, icon)
		if addr == "" || kind == "" {
			return
		}
		name, _ := props["Name"].Value().(string)
		select {
		case found <- nearbyDevice{Address: addr, Name: name, Kind: kind}:
		case <-ctx.Done():
		}
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case sig, ok := <-signals:
			if !ok {
				return nil
			}
			switch {
			case sig.Name == "org.freedesktop.DBus.ObjectManager.InterfacesAdded" && len(sig.Body) >= 2:
				path, _ := sig.Body[0].(dbus.ObjectPath)
				ifaces, _ := sig.Body[1].(map[string]map[string]dbus.Variant)
				if props, ok := ifaces["org.bluez.Device1"]; ok && strings.HasPrefix(string(path), string(adapter)+"/") {
					emit(path, props)
				}
			case sig.Name == "org.freedesktop.DBus.Properties.PropertiesChanged" && len(sig.Body) >= 2:
				if iface, _ := sig.Body[0].(string); iface != "org.bluez.Device1" {
					continue
				}
				changed, _ := sig.Body[1].(map[string]dbus.Variant)
				emit(sig.Path, changed)
			}
		}
	}
}

// pair registers bsms as the default pairing agent, pairs addr, and always
// gives the agent back: BlueZ then restores the previous default agent,
// the desktop one if any (research R1, R3).
func (p dbusPhone) pair(ctx context.Context, addr string, prompts pairPrompts) error {
	return withDevice(ctx, addr, func(bus *dbus.Conn, _, dev dbus.ObjectPath) error {
		agent := &setupAgent{ctx: ctx, target: dev, prompts: prompts}
		if err := bus.Export(agent, agentPath, "org.bluez.Agent1"); err != nil {
			return err
		}
		mgr := bus.Object(bluezService, "/org/bluez")
		if err := mgr.CallWithContext(ctx, "org.bluez.AgentManager1.RegisterAgent", 0, agentPath, "KeyboardDisplay").Err; err != nil {
			return fmt.Errorf("gestionnaire d'appairage : %w", err)
		}
		defer func() {
			agent.Cancel()
			cctx, cancel := cleanup(ctx)
			defer cancel()
			mgr.CallWithContext(cctx, "org.bluez.AgentManager1.UnregisterAgent", 0, agentPath)
		}()
		if err := mgr.CallWithContext(ctx, "org.bluez.AgentManager1.RequestDefaultAgent", 0, agentPath).Err; err != nil {
			return fmt.Errorf("gestionnaire d'appairage : %w", err)
		}
		device := bus.Object(bluezService, dev)
		call := device.Go("org.bluez.Device1.Pair", 0, make(chan *dbus.Call, 1))
		select {
		case <-call.Done:
			if call.Err != nil {
				return call.Err
			}
		case <-ctx.Done():
			cctx, cancel := cleanup(ctx)
			defer cancel()
			device.CallWithContext(cctx, "org.bluez.Device1.CancelPairing", 0)
			return ctx.Err()
		}
		// The profiles (UUIDs) are known once the services are resolved.
		wait, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		for wait.Err() == nil {
			v, err := device.GetProperty("org.bluez.Device1.ServicesResolved")
			if resolved, _ := v.Value().(bool); err == nil && resolved {
				break
			}
			select {
			case <-wait.Done():
			case <-time.After(250 * time.Millisecond):
			}
		}
		return nil
	})
}

var errRejected = dbus.NewError("org.bluez.Error.Rejected", nil)

// setupAgent is the org.bluez.Agent1 of bsms setup: it only answers for
// the phone being paired.
type setupAgent struct {
	ctx     context.Context
	target  dbus.ObjectPath
	prompts pairPrompts

	mu     sync.Mutex
	cancel context.CancelFunc // of the pending question
}

// question is the context of one question, ended by Cancel or Release.
func (g *setupAgent) question() (context.Context, func()) {
	ctx, cancel := context.WithCancel(g.ctx)
	g.mu.Lock()
	if g.cancel != nil {
		g.cancel()
	}
	g.cancel = cancel
	g.mu.Unlock()
	return ctx, cancel
}

func (g *setupAgent) Release() *dbus.Error {
	g.Cancel()
	return nil
}

func (g *setupAgent) Cancel() *dbus.Error {
	g.mu.Lock()
	if g.cancel != nil {
		g.cancel()
	}
	g.mu.Unlock()
	return nil
}

func (g *setupAgent) RequestConfirmation(dev dbus.ObjectPath, passkey uint32) *dbus.Error {
	if dev != g.target {
		return errRejected
	}
	ctx, done := g.question()
	defer done()
	if !g.prompts.confirm(ctx, passkey) {
		return errRejected
	}
	return nil
}

func (g *setupAgent) DisplayPasskey(dev dbus.ObjectPath, passkey uint32, _ uint16) *dbus.Error {
	if dev == g.target {
		g.prompts.display(fmt.Sprintf("%06d", passkey))
	}
	return nil
}

func (g *setupAgent) DisplayPinCode(dev dbus.ObjectPath, code string) *dbus.Error {
	if dev != g.target {
		return errRejected
	}
	g.prompts.display(code)
	return nil
}

func (g *setupAgent) RequestPinCode(dev dbus.ObjectPath) (string, *dbus.Error) {
	if dev != g.target {
		return "", errRejected
	}
	ctx, done := g.question()
	defer done()
	code, ok := g.prompts.ask(ctx)
	if !ok {
		return "", errRejected
	}
	return code, nil
}

func (g *setupAgent) RequestPasskey(dev dbus.ObjectPath) (uint32, *dbus.Error) {
	if dev != g.target {
		return 0, errRejected
	}
	ctx, done := g.question()
	defer done()
	code, ok := g.prompts.ask(ctx)
	n, err := strconv.ParseUint(code, 10, 32)
	if !ok || err != nil {
		return 0, errRejected
	}
	return uint32(n), nil
}

func (g *setupAgent) RequestAuthorization(dev dbus.ObjectPath) *dbus.Error {
	if dev != g.target {
		return errRejected
	}
	return nil
}

func (g *setupAgent) AuthorizeService(dev dbus.ObjectPath, _ string) *dbus.Error {
	if dev != g.target {
		return errRejected
	}
	return nil
}

var _ btSetup = dbusPhone{}

func (p dbusPhone) isConnected(ctx context.Context, addr string) (bool, error) {
	var ok bool
	err := withDevice(ctx, addr, func(bus *dbus.Conn, _, dev dbus.ObjectPath) error {
		v, err := bus.Object(bluezService, dev).GetProperty("org.bluez.Device1.Connected")
		if err != nil {
			return err
		}
		ok, _ = v.Value().(bool)
		return nil
	})
	return ok, err
}
