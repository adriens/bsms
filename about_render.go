package main

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// bigLogo is the Bluetooth rune (ᛒ) drawn over ten lines, shown above the
// bsms logo (research R8).
var bigLogo = []string{
	"   ██▄",
	"   ████▄",
	"▄  ██ ▀██▄",
	"▀██▄██ ▄██▀",
	"  ▀████▀",
	"  ▄████▄",
	"▄██▀██ ▀██▄",
	"▀  ██ ▄██▀",
	"   ████▀",
	"   ██▀",
}

const (
	aboutLeft   = 19 // cells before the information lines, logo included
	aboutKey    = 11 // width of the keys column
	aboutNarrow = 60 // below, the compact logo goes above the lines
)

type aboutRow struct{ key, value string }

// renderAbout lays out the snapshot like fastfetch: the logo on the left, one
// aligned line per domain on the right (contracts/cli.md). Without color, the
// output holds no escape sequence.
func renderAbout(s snapshot, width int, d display, st styles, colored bool, now time.Time) string {
	width = max(width, 20)
	paint := func(style lipgloss.Style, v string) string {
		if !colored {
			return v
		}
		return style.Render(v)
	}
	narrow := width < aboutNarrow
	left := aboutLeft
	if narrow {
		left = 2
	}
	infoW := width - left

	var right []string
	header := aboutHeader(s)
	header = ansi.Truncate(header, infoW, "…")
	right = append(right, paint(st.header, header), paint(st.border, strings.Repeat("─", ansi.StringWidth(header))))
	for _, r := range aboutRows(s, d, now, paint) {
		key := fmt.Sprintf("%-*s", aboutKey, r.key)
		if r.key != "" {
			key = paint(st.key, r.key) + strings.Repeat(" ", aboutKey-ansi.StringWidth(r.key))
		}
		right = append(right, key+ansi.Truncate(r.value, max(infoW-aboutKey, 1), "…"))
	}
	if colored {
		var p []string
		for _, c := range []color.Color{bluetoothBlue, animPurple, animPink, animGreen, animGrey} {
			p = append(p, lipgloss.NewStyle().Foreground(c).Render("███"))
		}
		right = append(right, strings.Join(p, " "))
	}

	var out []string
	if narrow {
		art := aboutLogo
		if colored {
			art = gradient(aboutLogo, 3)
		}
		for _, l := range art {
			out = append(out, "  "+l)
		}
		out = append(out, "")
		for _, r := range right {
			out = append(out, "  "+r)
		}
		return strings.Join(out, "\n")
	}

	var logoCol []string
	for _, l := range bigLogo {
		logoCol = append(logoCol, "    "+paint(lipgloss.NewStyle().Foreground(bluetoothBlue), l))
	}
	logoCol = append(logoCol, "")
	small := logo
	if colored {
		small = gradientLogo()
	}
	for _, l := range small {
		logoCol = append(logoCol, "  "+l)
	}
	for i := range max(len(logoCol), len(right)) {
		l, r := "", ""
		if i < len(logoCol) {
			l = logoCol[i]
		}
		if i < len(right) {
			r = right[i]
			l += strings.Repeat(" ", max(left-ansi.StringWidth(l), 0))
		}
		out = append(out, l+r)
	}
	return strings.Join(out, "\n")
}

// aboutHeader never shows the login nor the machine name: the output is
// meant to be shared.
func aboutHeader(s snapshot) string {
	if s.System.ok && s.System.v.DistroID != "" {
		return "bsms@" + s.System.v.DistroID
	}
	return "bsms@linux"
}

func aboutRows(s snapshot, d display, now time.Time, paint func(lipgloss.Style, string) string) []aboutRow {
	reason := func(ok bool, why string) string {
		if !ok && why == "" {
			return "—"
		}
		return why
	}

	b := s.buildInfo
	rows := []aboutRow{{"bsms", dot(versionLabel(b.Version), b.Commit, b.Go, b.OS+"/"+b.Arch)}, {"interfaces", interfacesNote}}

	sys, desk := "—", "—"
	if s.System.ok {
		v := s.System.v
		sys = dot(v.Distro, "noyau "+v.Kernel)
		desk = dot(cmpOr(v.Desktop, "aucun"), map[string]string{"wayland": "Wayland", "x11": "X11", "tty": "console", "ssh": "SSH"}[v.Session])
	}
	rows = append(rows, aboutRow{"système", sys}, aboutRow{"bureau", desk})

	bt := reason(false, s.Bluetooth.reason)
	if s.Bluetooth.ok {
		v := s.Bluetooth.v
		adapter := ""
		if v.Adapter != "" {
			adapter = v.Adapter + map[bool]string{true: " allumé", false: " éteint"}[v.Powered]
		}
		bt = dot(strings.TrimSpace(v.Stack+" "+v.Version), adapter)
	}
	rows = append(rows, aboutRow{"bluetooth", bt})

	obex := reason(false, s.Obex.reason)
	if s.Obex.ok {
		switch v := s.Obex.v; {
		case v.Running:
			obex = "obexd actif (bus de session)"
		case v.Activatable:
			obex = "obexd démarrable à la demande"
		default:
			obex = "absent : installe bluez-obexd (envoi impossible)"
		}
	}
	rows = append(rows, aboutRow{"obex", obex})

	bus, godbus := reason(false, s.DBus.reason), "—"
	if s.DBus.ok {
		v := s.DBus.v
		mark := map[bool]string{true: "✓", false: "✗"}
		bus = dot("système "+mark[v.SystemBus], "session "+mark[v.SessionBus], strings.TrimSpace(v.Daemon+" "+v.Version))
		if v.Godbus != "" {
			godbus = v.Godbus
		}
	}
	rows = append(rows, aboutRow{"d-bus", bus}, aboutRow{"godbus", godbus})

	phone := reason(false, s.Phone.reason)
	if s.Phone.ok {
		v := s.Phone.v
		name := v.Name
		if d.masked {
			name = "téléphone masqué"
		}
		battery, others := "", ""
		if v.Battery != nil {
			battery = batteryGauge(*v.Battery, paint) + " " + strconv.Itoa(*v.Battery) + " %"
		}
		if v.Others > 0 {
			others = "+" + strconv.Itoa(v.Others) + " autres"
		}
		phone = dot(name, map[bool]string{true: "connecté", false: "déconnecté"}[v.Connected], battery, others)
	}
	rows = append(rows, aboutRow{"téléphone", phone})
	number := reason(false, s.Number.reason)
	if s.Number.ok {
		v := s.Number.v
		if d.masked {
			v.Number = ""
		}
		if number = dot(v.CountryCode, v.ISO3, v.Number); number == "" {
			number = "non réglé : bsms config set phone.number"
		}
	} else if !s.Database.ok {
		number = "—"
	}
	rows = append(rows, aboutRow{"numéro", number})
	network := reason(false, s.Network.reason)
	if s.Database.ok && s.Network.ok {
		network = networkRow(s.Network.v, now)
	} else if !s.Database.ok {
		network = "—"
	}
	audio := reason(false, s.Audio.reason)
	if s.Audio.ok {
		audio = audioRow(s.Audio.v)
	}
	rows = append(rows, aboutRow{"réseau", network}, aboutRow{"audio", audio})

	// Without a database, only the base line says why; the others show "—".
	dbOK := s.Database.ok
	base := reason(false, s.Database.reason)
	if dbOK {
		v := s.Database.v
		demo, update := "", ""
		if v.Demo {
			demo = "démo"
		}
		if !v.Current {
			update = "migrée au prochain usage"
		}
		// The path goes last: it is the part truncated on a narrow terminal.
		base = dot(frenchSize(v.Size), "schéma "+strconv.Itoa(v.Schema), demo, update, homePath(v.Path))
	}
	rows = append(rows, aboutRow{"base", base})
	dbRow := func(ok bool, why, value string) string {
		switch {
		case !dbOK:
			return "—"
		case !ok:
			return reason(false, why)
		}
		return value
	}

	var queue, inbox, serve, journal string
	if q := s.Queue.v; s.Queue.ok {
		queue = thousands(q.Pending) + " en attente · " + thousands(q.DLQ) + " en échec"
	}
	if in := s.Inbox.v; s.Inbox.ok {
		counts := ""
		if in.Total > 0 {
			counts = thousands(in.Total) + " · " + thousands(in.Unread) + " non lus"
		}
		if in.Enabled {
			inbox = dot(counts, "relève toutes les "+in.Interval)
			switch in.LiveWindow {
			case "":
			case "0":
				inbox = dot(inbox, "déclenchement toujours")
			default:
				inbox = dot(inbox, "fenêtre de déclenchement "+in.LiveWindow)
			}
		} else {
			inbox = dot(counts, "relève désactivée (bsms config set inbox.enabled true)")
		}
		if in.File != "" {
			inbox = dot(inbox, "fichier "+in.File)
		}
	}
	if sv := s.Serve.v; s.Serve.ok {
		since := ""
		if sv.Since != nil {
			since = "depuis " + ageText(now.Sub(*sv.Since))
		}
		if sv.Running {
			serve = dot("en marche", "127.0.0.1:"+strconv.Itoa(sv.Port), since)
		} else {
			serve = strings.TrimSpace("arrêté " + since)
		}
	}
	if j := s.Journal.v; s.Journal.ok {
		journal = "aucun événement"
		if j.Events > 0 {
			journal = thousands(j.Events) + map[bool]string{true: " événement", false: " événements"}[j.Events == 1]
			if j.LastEvent != "" {
				last := "dernier : " + eventLabel(j.LastEvent)
				if j.LastAt != nil {
					last += " il y a " + ageText(now.Sub(*j.LastAt))
				}
				journal = dot(journal, last)
			}
		}
		if j.File != "" {
			journal = dot(journal, "fichier "+j.File)
		}
		if j.FileError != "" {
			journal = dot(journal, "en échec : "+j.FileError)
		}
	}
	rows = append(rows,
		aboutRow{"file", dbRow(s.Queue.ok, s.Queue.reason, queue)},
		aboutRow{"reçus", dbRow(s.Inbox.ok, s.Inbox.reason, inbox)},
		aboutRow{"service", dbRow(s.Serve.ok, s.Serve.reason, serve)},
		aboutRow{"journal", dbRow(s.Journal.ok, s.Journal.reason, journal)},
		aboutRow{"licence", licenseNote},
		aboutRow{"liens", strings.TrimPrefix(b.Repository, "https://")},
		aboutRow{"", "brew install --cask " + b.Homebrew},
		aboutRow{"", "docker pull " + b.Docker},
	)
	return rows
}

// dot joins the non-empty parts of a line with " · ".
func dot(parts ...string) string {
	var kept []string
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, " · ")
}

// audioRow is the « audio » line of about: the server, its session manager
// and whether the hands-free profile is left to bsms.
func audioRow(a audioStack) string {
	if a.Server == "" && a.Manager == "" {
		return "aucun serveur audio"
	}
	hf := map[string]string{handsfreeFree: "mains-libres libre", handsfreeReserved: "mains-libres réservé"}[a.Handsfree]
	return dot(strings.TrimSpace(a.Server+" "+a.ServerVersion), strings.TrimSpace(a.Manager+" "+a.ManagerVersion), hf)
}

// networkRow is the « réseau » line of about (contracts/cli.md); the operator
// is not masked: it says nothing of the owner.
func networkRow(n networkInfo, now time.Time) string {
	switch {
	case !n.Enabled:
		return "relevé désactivé (bsms config set network.enabled true)"
	case n.Reason != "":
		return "indisponible : " + networkCauseText(n.Reason)
	case n.networkState == nil:
		return "lance bsms serve pour relever le réseau"
	}
	st := n.networkState
	age := "il y a " + ageText(now.Sub(st.At.Time))
	if n.Stale {
		age = "ancien : " + age
	}
	if !st.Service {
		return dot("pas de réseau", age)
	}
	roaming := ""
	if st.Roaming {
		roaming = "itinérance"
	}
	return dot(st.Operator, signalText(st.Signal), roaming, age)
}

var (
	batteryLow = lipgloss.Color("#FF5F5F")
	batteryMid = lipgloss.Color("#FFB000")
)

// batteryGauge draws a phone battery: five cells of 20 %, then its tip, in
// green, yellow under 50 % and red under 20 %.
func batteryGauge(pct int, paint func(lipgloss.Style, string) string) string {
	pct = min(max(pct, 0), 100)
	n := (pct + 10) / 20
	if pct > 0 {
		n = max(n, 1)
	}
	level := animGreen
	switch {
	case pct < 20:
		level = batteryLow
	case pct < 50:
		level = batteryMid
	}
	cells := paint(lipgloss.NewStyle().Foreground(level), strings.Repeat("█", n)) +
		paint(lipgloss.NewStyle().Foreground(animGrey), strings.Repeat("░", 5-n))
	return "▕" + cells + "▏╸"
}

// frenchSize formats a size in bytes the French way: "512 o", "2,1 Mo".
func frenchSize(n int64) string {
	if n < 1024 {
		return strconv.FormatInt(n, 10) + " o"
	}
	f, unit := float64(n)/1024, "Ko"
	for _, u := range []string{"Mo", "Go", "To"} {
		if f < 1024 {
			break
		}
		f, unit = f/1024, u
	}
	return strings.Replace(strconv.FormatFloat(f, 'f', 1, 64), ".", ",", 1) + " " + unit
}

// thousands groups digits by three, the French way: "2 149".
func thousands(n int) string {
	s := strconv.Itoa(n)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var sb strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			sb.WriteByte(' ')
		}
		sb.WriteRune(r)
	}
	if neg {
		return "-" + sb.String()
	}
	return sb.String()
}
