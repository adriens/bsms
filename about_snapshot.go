package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
)

// part is one domain of the snapshot: available with its fields, or
// unavailable with a short French reason (data-model « Part »).
type part[T any] struct {
	ok     bool
	reason string
	v      T
}

func okPart[T any](v T) part[T]           { return part[T]{ok: true, v: v} }
func noPart[T any](reason string) part[T] { return part[T]{reason: reason} }
func (p part[T]) MarshalJSON() ([]byte, error) {
	if !p.ok {
		return json.Marshal(struct {
			Available bool   `json:"available"`
			Reason    string `json:"reason"`
		}{false, p.reason})
	}
	b, err := json.Marshal(p.v)
	if err != nil {
		return nil, err
	}
	if string(b) == "{}" {
		return []byte(`{"available":true}`), nil
	}
	return append([]byte(`{"available":true,`), b[1:]...), nil
}

// sysInfo describes the system without login nor machine name, so that the
// output of bsms about can be shared as is.
type sysInfo struct {
	Distro        string `json:"distro,omitempty"`         // PRETTY_NAME
	DistroID      string `json:"distro_id,omitempty"`      // ID
	DistroVersion string `json:"distro_version,omitempty"` // VERSION_ID
	Kernel        string `json:"kernel"`
	Desktop       string `json:"desktop,omitempty"` // XDG_CURRENT_DESKTOP, whatever the desktop
	Session       string `json:"session,omitempty"` // wayland, x11, tty or ssh
}

type btStack struct {
	Stack   string `json:"stack"`
	Version string `json:"version,omitempty"`
	Adapter string `json:"adapter,omitempty"`
	Powered bool   `json:"powered"`
}

type obexInfo struct {
	Running     bool `json:"running"`
	Activatable bool `json:"activatable"`
}

type dbusInfo struct {
	SystemBus  bool   `json:"system_bus"`
	SessionBus bool   `json:"session_bus"`
	Daemon     string `json:"daemon,omitempty"`
	Version    string `json:"version,omitempty"`
	Godbus     string `json:"godbus,omitempty"`
}

type phoneInfo struct {
	Name       string `json:"name"`
	Address    string `json:"address"`
	Connected  bool   `json:"connected"`
	Battery    *int   `json:"battery,omitempty"`
	Others     int    `json:"others"`
	SelectedBy string `json:"selected_by"`
}

// numberInfo is the country and the number of the phone (settings country
// and phone.number): the number is only ever given masked, "+687 84 ••••".
type numberInfo struct {
	CountryCode string `json:"country_code,omitempty"`
	ISO3        string `json:"iso3,omitempty"` // ISO 3166-1 alpha-3
	Number      string `json:"number,omitempty"`
}

type dbInfo struct {
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	Schema  int    `json:"schema"`
	Current bool   `json:"current"`
	Demo    bool   `json:"demo"`
}

type queueInfo struct {
	Name    string `json:"name"`
	Pending int    `json:"pending"`
	DLQ     int    `json:"dlq"`
}

type inboxInfo struct {
	Enabled  bool   `json:"enabled"`
	Interval string `json:"interval,omitempty"`
	File     string `json:"file,omitempty"` // inbox.file, ~ for the home directory
	// LiveWindow is inbox.live_window as set; empty for the default (24h).
	LiveWindow string `json:"live_window,omitempty"`
	Total      int    `json:"total"`
	Unread     int    `json:"unread"`
}

type serveInfo struct {
	Running bool       `json:"running"`
	Port    int        `json:"port,omitempty"`
	Since   *time.Time `json:"since,omitempty"`
}

type journalInfo struct {
	Events    int        `json:"events"`
	LastSeq   int64      `json:"last_seq,omitempty"`
	LastEvent string     `json:"last_event,omitempty"`
	LastAt    *time.Time `json:"last_at,omitempty"`
	File      string     `json:"file,omitempty"`       // events.file, ~ for the home directory
	FileError string     `json:"file_error,omitempty"` // its failure in progress
}

// networkInfo is the last network state recorded by serve (research R9):
// about never contacts the phone for it.
type networkInfo struct {
	Enabled bool `json:"enabled"`
	*networkState
	// Stale is set when the state is older than three periods.
	Stale bool `json:"stale,omitempty"`
	// Reason is the cause of the last failed reading, when it follows the
	// last state: reserved, refused or unreachable.
	Reason string `json:"reason,omitempty"`
}

// snapshot is the local state read by bsms about in one pass (research R1,
// R10): the build fields stay at the root, one part per domain is added.
type snapshot struct {
	buildInfo
	License    string            `json:"license"`
	Interfaces []string          `json:"interfaces"`
	System     part[sysInfo]     `json:"system"`
	Bluetooth  part[btStack]     `json:"bluetooth"`
	Obex       part[obexInfo]    `json:"obex"`
	DBus       part[dbusInfo]    `json:"dbus"`
	Phone      part[phoneInfo]   `json:"phone"`
	Number     part[numberInfo]  `json:"number"`
	Database   part[dbInfo]      `json:"database"`
	Queue      part[queueInfo]   `json:"queue"`
	Inbox      part[inboxInfo]   `json:"inbox"`
	Serve      part[serveInfo]   `json:"serve"`
	Journal    part[journalInfo] `json:"journal"`
	Network    part[networkInfo] `json:"network"`
	Audio      part[audioStack]  `json:"audio"`
}

const (
	reasonLate    = "délai dépassé"
	reasonNoDB    = "pas encore de base"
	reasonBadDB   = "base illisible"
	reasonNoBT    = "indisponible : le service bluetooth tourne-t-il ?"
	reasonNoPhone = "aucun téléphone appairé : voir bsms devices"
	reasonNoBus   = "pas de bus de session (SSH ?) : envoi impossible"
)

// btInfo is what the Bluetooth stack already knows, read without contacting
// the phone (research R3).
type btInfo struct {
	Adapter string
	Powered bool
	Devices []btDevice // paired phones with message access (MAP)
}

type btDevice struct {
	device
	Battery *int // Battery1.Percentage, if BlueZ has it
	// For bsms compat (017): device ID, class of device and profiles.
	Modalias string
	Class    uint32
	UUIDs    []string
}

// bluetoothInformer is implemented by the phones able to describe the
// Bluetooth stack for bsms about.
type bluetoothInformer interface {
	bluetoothInfo(ctx context.Context) (btInfo, error)
}

var errNoAdapter = errors.New("aucun adaptateur Bluetooth")

// busProbe is what the D-Bus buses tell about obexd and the bus daemon.
type busProbe struct {
	System, Session              bool
	ObexRunning, ObexActivatable bool
	DaemonPID                    uint32
}

// aboutProbes are the local sources of bsms about; the tests replace them.
type aboutProbes struct {
	timeout     time.Duration
	osRelease   []string
	kernel      func() string
	env         func(string) string // desktop and session variables
	bluetoothd  []string            // "" entries are looked up in PATH
	buses       func(ctx context.Context) busProbe
	procRoot    string
	dbusBinDirs []string
	buildInfo   func() (*debug.BuildInfo, bool)
	rfkill      string          // radio blocks, for bsms setup
	unitDirs    func() []string // systemd user units, for bsms setup
	// userSystemd and restartAudio free the hands-free profile in bsms setup.
	userSystemd  func() bool
	restartAudio func(ctx context.Context) error
	zoneCountry  func() string                   // country of the time zone, for bsms setup
	enableServe  func(ctx context.Context) error // bsms setup --service
	enableLinger func(ctx context.Context) error // idem, start without a session
}

var probes = aboutProbes{
	timeout:   800 * time.Millisecond,
	osRelease: []string{"/etc/os-release", "/usr/lib/os-release"},
	env:       os.Getenv,
	kernel: func() string {
		var u syscall.Utsname
		if syscall.Uname(&u) != nil {
			return ""
		}
		var sb strings.Builder
		for _, c := range u.Release {
			if c == 0 {
				break
			}
			sb.WriteByte(byte(c))
		}
		return sb.String()
	},
	bluetoothd:   []string{"/usr/libexec/bluetooth/bluetoothd", "/usr/lib/bluetooth/bluetoothd", ""},
	buses:        probeBuses,
	procRoot:     "/proc",
	dbusBinDirs:  []string{"/usr/bin", "/bin"},
	buildInfo:    debug.ReadBuildInfo,
	rfkill:       "/sys/class/rfkill",
	unitDirs:     userUnitDirs,
	userSystemd:  hasUserSystemd,
	restartAudio: restartWireplumber,
	zoneCountry:  zoneCountry,
	enableServe:  enableServeUnit,
	enableLinger: enableLinger,
}

// collectSnapshot reads every domain in parallel, within probes.timeout: a
// domain still running then is reported late (research R1).
func collectSnapshot(ctx context.Context, ph phone, device string, dbPath string) snapshot {
	ctx, cancel := context.WithTimeout(ctx, probes.timeout)
	defer cancel()
	s := snapshot{buildInfo: currentBuild(), License: licenseID, Interfaces: interfaces,
		System: noPart[sysInfo](reasonLate), Bluetooth: noPart[btStack](reasonLate),
		Obex: noPart[obexInfo](reasonLate), DBus: noPart[dbusInfo](reasonLate),
		Phone: noPart[phoneInfo](reasonLate), Number: noPart[numberInfo](reasonLate), Database: noPart[dbInfo](reasonLate),
		Queue: noPart[queueInfo](reasonLate), Inbox: noPart[inboxInfo](reasonLate),
		Serve: noPart[serveInfo](reasonLate), Journal: noPart[journalInfo](reasonLate),
		Network: noPart[networkInfo](reasonLate), Audio: noPart[audioStack](reasonLate)}
	var bluez string
	tasks := []func() func(*snapshot){
		func() func(*snapshot) {
			sys := readSystem()
			return func(s *snapshot) { s.System = sys }
		},
		func() func(*snapshot) {
			bt, phone := readBluetooth(ctx, ph, device)
			return func(s *snapshot) { s.Bluetooth, s.Phone = bt, phone }
		},
		func() func(*snapshot) {
			v := bluezVersion(ctx)
			return func(*snapshot) { bluez = v }
		},
		func() func(*snapshot) {
			obex, bus := readBuses(ctx)
			return func(s *snapshot) { s.Obex, s.DBus = obex, bus }
		},
		func() func(*snapshot) {
			a := readAudio(ctx)
			return func(s *snapshot) { s.Audio = okPart(a) }
		},
		func() func(*snapshot) {
			var d snapshot
			readDatabase(ctx, dbPath, &d)
			return func(s *snapshot) {
				s.Database, s.Queue, s.Inbox, s.Serve, s.Journal = d.Database, d.Queue, d.Inbox, d.Serve, d.Journal
				s.Network, s.Number = d.Network, d.Number
			}
		},
	}
	done := make(chan func(*snapshot), len(tasks))
	for _, t := range tasks {
		go func() { done <- t() }()
	}
	for range tasks {
		select {
		case apply := <-done:
			apply(&s)
		case <-ctx.Done():
			return s
		}
	}
	if s.Bluetooth.ok {
		s.Bluetooth.v.Version = bluez
	}
	if n := s.Network.v; s.Audio.ok && s.Network.ok {
		switch {
		case n.Reason == netReserved:
			s.Audio.v.Handsfree = handsfreeReserved
		case n.Reason == "" && n.networkState != nil:
			s.Audio.v.Handsfree = handsfreeFree
		}
	}
	return s
}

func readSystem() part[sysInfo] {
	rel := osRelease()
	info := sysInfo{Distro: rel["PRETTY_NAME"], DistroID: rel["ID"], DistroVersion: rel["VERSION_ID"], Kernel: probes.kernel()}
	if info.Distro == "" {
		info.Distro = strings.TrimSpace(rel["NAME"] + " " + rel["VERSION"])
	}
	info.Desktop, info.Session = desktopSession()
	return okPart(info)
}

// osRelease reads the first readable os-release file of probes.osRelease.
func osRelease() map[string]string {
	for _, p := range probes.osRelease {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		fields := map[string]string{}
		for _, line := range strings.Split(string(data), "\n") {
			k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
			if !ok || strings.HasPrefix(k, "#") {
				continue
			}
			if u, err := strconv.Unquote(v); err == nil {
				v = u
			}
			fields[k] = strings.Trim(v, `"'`)
		}
		return fields
	}
	return nil
}

// desktopSession names the desktop and the session type from the standard
// XDG variables, identical under GNOME, KDE, XFCE… or no desktop at all.
func desktopSession() (desktop, session string) {
	if probes.env == nil {
		return "", ""
	}
	desktop = strings.ReplaceAll(probes.env("XDG_CURRENT_DESKTOP"), ":", "/")
	if desktop == "" {
		desktop = probes.env("DESKTOP_SESSION")
	}
	if v := probes.env("KDE_SESSION_VERSION"); v != "" && strings.Contains(strings.ToUpper(desktop), "KDE") {
		desktop = "KDE Plasma " + v
	}
	session = strings.ToLower(probes.env("XDG_SESSION_TYPE"))
	switch {
	case probes.env("SSH_CONNECTION") != "" || probes.env("SSH_TTY") != "":
		session = "ssh"
	case session == "" && desktop == "":
		session = "tty"
	}
	return desktop, session
}

var versionRe = regexp.MustCompile(`[0-9]+(\.[0-9]+)*`)

// runVersion runs "<bin> --version" for at most 300 ms and returns the last
// version number of its first line.
func runVersion(ctx context.Context, bin string) string {
	ctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "--version").Output()
	if err != nil {
		return ""
	}
	first, _, _ := strings.Cut(string(out), "\n")
	m := versionRe.FindAllString(first, -1)
	if len(m) == 0 {
		return ""
	}
	return m[len(m)-1]
}

// bluezVersion asks bluetoothd its version (research R4).
func bluezVersion(ctx context.Context) string {
	for _, p := range probes.bluetoothd {
		if p == "" {
			var err error
			if p, err = exec.LookPath("bluetoothd"); err != nil {
				continue
			}
		}
		if _, err := os.Stat(p); err != nil {
			continue
		}
		if v := runVersion(ctx, p); v != "" {
			return v
		}
	}
	return ""
}

// readBluetooth reads the adapter and picks the phone like pickDevice.
func readBluetooth(ctx context.Context, ph phone, addr string) (part[btStack], part[phoneInfo]) {
	bi, ok := ph.(bluetoothInformer)
	if !ok {
		return noPart[btStack](reasonNoBT), noPart[phoneInfo](reasonNoBT)
	}
	info, err := bi.bluetoothInfo(ctx)
	if errors.Is(err, errNoAdapter) {
		return noPart[btStack]("aucun adaptateur Bluetooth"), noPart[phoneInfo]("aucun adaptateur Bluetooth")
	}
	if err != nil {
		if ctx.Err() != nil {
			return noPart[btStack](reasonLate), noPart[phoneInfo](reasonLate)
		}
		return noPart[btStack](reasonNoBT), noPart[phoneInfo](reasonNoBT)
	}
	bt := okPart(btStack{Stack: "BlueZ", Adapter: info.Adapter, Powered: info.Powered})
	n := len(info.Devices)
	pick := func(d btDevice, by string, others int) part[phoneInfo] {
		return okPart(phoneInfo{Name: d.Name, Address: d.Address, Connected: d.Connected,
			Battery: d.Battery, Others: others, SelectedBy: by})
	}
	if addr != "" {
		for _, d := range info.Devices {
			if strings.EqualFold(d.Address, addr) {
				return bt, pick(d, "device", n-1)
			}
		}
		return bt, noPart[phoneInfo]("téléphone choisi (--device) inconnu : voir bsms devices")
	}
	switch n {
	case 0:
		return bt, noPart[phoneInfo](reasonNoPhone)
	case 1:
		return bt, pick(info.Devices[0], "only", 0)
	}
	return bt, noPart[phoneInfo](strconv.Itoa(n) + " téléphones compatibles : précise --device")
}

// readBuses reads obexd and the D-Bus daemon (research R4b).
func readBuses(ctx context.Context) (part[obexInfo], part[dbusInfo]) {
	p := probes.buses(ctx)
	info := dbusInfo{SystemBus: p.System, SessionBus: p.Session}
	if p.DaemonPID != 0 {
		comm, err := os.ReadFile(filepath.Join(probes.procRoot, strconv.FormatUint(uint64(p.DaemonPID), 10), "comm"))
		if err == nil {
			info.Daemon = strings.TrimSpace(string(comm))
		}
	}
	if info.Daemon != "" && !strings.ContainsAny(info.Daemon, "/.") {
		for _, dir := range probes.dbusBinDirs {
			bin := filepath.Join(dir, info.Daemon)
			if _, err := os.Stat(bin); err == nil {
				info.Version = runVersion(ctx, bin)
				break
			}
		}
	}
	if bi, ok := probes.buildInfo(); ok {
		for _, d := range bi.Deps {
			if d.Path == "github.com/godbus/dbus/v5" {
				info.Godbus = d.Version
				if d.Replace != nil && d.Replace.Version != "" {
					info.Godbus = d.Replace.Version
				}
			}
		}
	}
	obex := noPart[obexInfo](reasonNoBus)
	if p.Session {
		obex = okPart(obexInfo{Running: p.ObexRunning, Activatable: p.ObexActivatable})
	}
	return obex, okPart(info)
}

// probeBuses connects to both buses, without autolaunching a session bus.
func probeBuses(ctx context.Context) busProbe {
	var p busProbe
	if sys, err := dbus.ConnectSystemBus(); err == nil {
		p.System = true
		var pid uint32
		if sys.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetConnectionUnixProcessID", 0,
			"org.freedesktop.DBus").Store(&pid) == nil {
			p.DaemonPID = pid
		}
		sys.Close()
	}
	addr := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	if addr == "" {
		if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" && !storeMissing(filepath.Join(dir, "bus")) {
			addr = "unix:path=" + filepath.Join(dir, "bus")
		}
	}
	if addr == "" {
		return p
	}
	ses, err := dbus.Connect(addr)
	if err != nil {
		return p
	}
	defer ses.Close()
	p.Session = true
	_ = ses.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.NameHasOwner", 0, obexService).Store(&p.ObexRunning)
	var names []string
	if ses.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.ListActivatableNames", 0).Store(&names) == nil {
		for _, n := range names {
			if n == obexService {
				p.ObexActivatable = true
			}
		}
	}
	return p
}

// readDatabase reads the database, its counts, the serve state and the
// journal in one read-only pass (research R2, R6): nothing is created,
// migrated nor cleaned.
func readDatabase(ctx context.Context, path string, s *snapshot) {
	fail := func(reason string) {
		s.Database, s.Queue, s.Inbox = noPart[dbInfo](reason), noPart[queueInfo](reason), noPart[inboxInfo](reason)
		s.Serve, s.Journal = noPart[serveInfo](reason), noPart[journalInfo](reason)
		s.Network, s.Number = noPart[networkInfo](reason), noPart[numberInfo](reason)
	}
	if path == "" {
		fail(reasonNoDB)
		return
	}
	fi, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		fail(reasonNoDB)
		return
	}
	if err != nil {
		fail(reasonBadDB)
		return
	}
	info := dbInfo{Path: path, Size: fi.Size()}
	if wal, err := os.Stat(path + "-wal"); err == nil {
		info.Size += wal.Size()
	}
	db, err := openReadOnly(path)
	if err != nil {
		fail(reasonBadDB)
		return
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		fail(reasonBadDB)
		return
	}
	defer tx.Rollback()

	tables := map[string]bool{}
	rows, err := tx.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		fail(reasonBadDB)
		return
	}
	for rows.Next() {
		var n string
		if rows.Scan(&n) == nil {
			tables[n] = true
		}
	}
	rows.Close()
	if !tables["schema_version"] || !tables["sms"] || !tables["setting"] {
		fail(reasonBadDB)
		return
	}
	if tx.QueryRowContext(ctx, `SELECT version FROM schema_version`).Scan(&info.Schema) != nil {
		fail(reasonBadDB)
		return
	}
	info.Current = info.Schema == len(migrations)
	demo, _ := getSetting(tx, demoSetting)
	info.Demo = demo == "1"

	q := queueInfo{Name: "default"}
	err = tx.QueryRowContext(ctx, `SELECT
		coalesce(sum(state IN ('pending', 'sending')), 0),
		coalesce(sum(state IN ('`+strings.Join(dlqStates, "', '")+`')), 0) FROM sms`).Scan(&q.Pending, &q.DLQ)
	if err != nil {
		fail(reasonBadDB)
		return
	}

	in := inboxInfo{}
	if tables["inbox"] {
		enabled, _ := getSetting(tx, inboxEnabled)
		in.Enabled = enabled == "true"
		if in.Enabled {
			if in.Interval, _ = getSetting(tx, "inbox.interval"); in.Interval == "" {
				in.Interval = "60s"
			}
			in.LiveWindow, _ = getSetting(tx, inboxLiveWindow)
		}
		if file, _ := getSetting(tx, inboxFileS); file != "" {
			in.File = homeless(file)
		}
		if err := tx.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(read_at IS NULL), 0) FROM inbox`).
			Scan(&in.Total, &in.Unread); err != nil {
			fail(reasonBadDB)
			return
		}
	}

	j := journalInfo{}
	sv := serveInfo{}
	if tables["event"] {
		var last sql.NullString
		var at sql.NullString
		var seq sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT count(*), max(seq) FROM event`).Scan(&j.Events, &seq); err != nil {
			fail(reasonBadDB)
			return
		}
		j.LastSeq = seq.Int64
		if file, _ := getSetting(tx, eventsFileS); file != "" && tables["events_file"] {
			j.File = homeless(file)
			var e sql.NullString
			tx.QueryRowContext(ctx, `SELECT error FROM events_file WHERE id = 1`).Scan(&e)
			j.FileError = homeless(e.String)
		}
		if j.Events > 0 {
			if tx.QueryRowContext(ctx, `SELECT name, at FROM event ORDER BY seq DESC LIMIT 1`).Scan(&last, &at) == nil {
				j.LastEvent, j.LastAt = last.String, parseAt(at.String)
			}
		}
		state, ok := readServeState(path)
		sv.Running, sv.Port = ok, state.Port
		var name string
		if tx.QueryRowContext(ctx, `SELECT name, at FROM event WHERE name IN ('started', 'stopped')
			ORDER BY seq DESC LIMIT 1`).Scan(&name, &at) == nil && (name == "started") == sv.Running {
			sv.Since = parseAt(at.String)
		}
	} else {
		state, ok := readServeState(path)
		sv.Running, sv.Port = ok, state.Port
	}
	s.Database, s.Queue, s.Inbox = okPart(info), okPart(q), okPart(in)
	s.Serve, s.Journal = okPart(sv), okPart(j)
	s.Network = okPart(readNetworkInfo(ctx, tx, info.Schema, tables["event"]))
	s.Number = okPart(readNumberInfo(tx))
}

// readNumberInfo reads the settings phone.number and country: the number,
// when valid, gives its calling code and country, else the setting does.
func readNumberInfo(tx *sql.Tx) numberInfo {
	code, _ := getSetting(tx, "country")
	number, _ := getSetting(tx, phoneNumberS)
	if shown, cc, country, ok := formatNumber(number); ok {
		return numberInfo{CountryCode: cc, ISO3: country, Number: maskFormatted(shown, cc)}
	}
	n := numberInfo{CountryCode: code}
	if code != "" {
		zone := ""
		if probes.zoneCountry != nil {
			zone = probes.zoneCountry()
		}
		n.ISO3 = numberCountry(code, zone)
	}
	return n
}

// readNetworkInfo reads the last network state of the journal and the failed
// reading that follows it, if any; a database older than schema 7 has none.
func readNetworkInfo(ctx context.Context, tx *sql.Tx, schema int, events bool) networkInfo {
	c, err := readNetworkConfig(tx)
	if err != nil {
		c = networkConfig{Enabled: true, Interval: defaultNetworkInterval}
	}
	n := networkInfo{Enabled: c.Enabled}
	if !events || schema < 7 {
		return n
	}
	var seq int64
	var raw string
	if tx.QueryRowContext(ctx, `SELECT seq, network FROM event WHERE network IS NOT NULL
		ORDER BY seq DESC LIMIT 1`).Scan(&seq, &raw) == nil {
		var st networkState
		if json.Unmarshal([]byte(raw), &st) == nil {
			n.networkState = &st
			n.Stale = time.Since(st.At.Time) > 3*c.Interval
		}
	}
	var cause sql.NullString
	if tx.QueryRowContext(ctx, `SELECT cause FROM event WHERE name = 'network_unavailable' AND seq > ?
		ORDER BY seq DESC LIMIT 1`, seq).Scan(&cause) == nil {
		n.Reason = cause.String
	}
	return n
}

func parseAt(s string) *time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return nil
	}
	t = t.Local().Truncate(time.Second)
	return &t
}
