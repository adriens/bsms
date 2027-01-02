package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

func requestLevel(status int) slog.Level {
	switch {
	case status >= 500:
		return slog.LevelError
	case status >= 400:
		return slog.LevelWarn
	}
	return slog.LevelInfo
}

var (
	levelNames  = map[slog.Level]string{slog.LevelInfo: "INFO ", slog.LevelWarn: "WARN ", slog.LevelError: "ERROR"}
	levelColors = map[slog.Level]lipgloss.Style{
		slog.LevelInfo:  lipgloss.NewStyle().Foreground(animGreen),
		slog.LevelWarn:  lipgloss.NewStyle().Foreground(lipgloss.Color("#FFAF00")),
		slog.LevelError: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FF5F5F")),
	}
)

// logSink writes the log of serve and queue poll --watch, one line per entry
// with a level: short, aligned and coloured lines on a terminal (pretty),
// logfmt otherwise, for journald, containers and grep. It is safe for
// concurrent use.
type logSink struct {
	mu     sync.Mutex
	w      io.Writer
	out    *colorprofile.Writer // w, with colours downsampled for the terminal
	pretty bool
	st     styles
	text   slog.Handler
	prefix string     // starts every line: "démo · " in bsms demo
	self   string     // origin of the writer: the others are named on each line
	width  func() int // columns of the terminal, read at each line; nil: unknown
	day    string     // day of the last pretty line, for the day separator
}

// logNarrow is the width below which the pretty lines drop their columns.
const logNarrow = 80

// cols is the width of the terminal, 0 when unknown.
func (l *logSink) cols() int {
	if l.width == nil {
		return 0
	}
	return l.width()
}

// narrow tells a terminal too narrow for aligned columns.
func (l *logSink) narrow() bool {
	w := l.cols()
	return w > 0 && w < logNarrow
}

func newLogSink(w io.Writer, pretty bool) *logSink {
	l := &logSink{w: w, out: colorprofile.NewWriter(w, os.Environ()), pretty: pretty, st: humanStyles(w)}
	l.text = slog.NewTextHandler(w, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == slog.TimeKey {
			return slog.String(a.Key, a.Value.Time().Format(time.RFC3339))
		}
		return a
	}})
	return l
}

// colorsFrom takes styles and colour profile from term, the terminal behind
// w when w wraps it (a lockedWriter hides the terminal from detection).
func (l *logSink) colorsFrom(term io.Writer) {
	l.st = humanStyles(term)
	l.out.Profile = colorprofile.Detect(term, os.Environ())
	l.width = func() int { return termWidth(term) }
}

var (
	frenchDays   = []string{"dimanche", "lundi", "mardi", "mercredi", "jeudi", "vendredi", "samedi"}
	frenchMonths = []string{"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août",
		"septembre", "octobre", "novembre", "décembre"}
)

// frenchDate is « vendredi 2 janvier 2027 ».
func frenchDate(t time.Time) string {
	return fmt.Sprintf("%s %d %s %d", frenchDays[t.Weekday()], t.Day(), frenchMonths[t.Month()-1], t.Year())
}

// log writes one entry: msg and attrs in logfmt, or pretty in a terminal.
func (l *logSink) log(at time.Time, level slog.Level, pretty, msg string, attrs ...slog.Attr) {
	l.mu.Lock()
	defer l.mu.Unlock()
	at = at.Local() // the journal's times come back from the database in UTC
	if !l.pretty {
		io.WriteString(l.w, l.prefix)
		r := slog.NewRecord(at, level, msg, 0)
		r.AddAttrs(attrs...)
		l.text.Handle(context.Background(), r)
		return
	}
	// The time only, the date on a separator line at each new day; INFO is
	// left out, the colour of the symbol tells it.
	if day := at.Format(time.DateOnly); day != l.day {
		l.day = day
		fmt.Fprintln(l.out, l.prefix+l.st.disconnected.Render("── "+frenchDate(at)+" ──"))
	}
	head := l.prefix + l.st.disconnected.Render(at.Format(time.TimeOnly)) + "  "
	if level != slog.LevelInfo {
		pretty = levelColors[level].Render(strings.TrimSpace(levelNames[level])) + " " + pretty
	}
	// A line wider than the terminal goes on under the label, instead of
	// being wrapped by the terminal at the first column.
	indent := ansi.StringWidth(head)
	if w := l.cols(); w > 0 && w-indent >= 20 && indent+ansi.StringWidth(pretty) > w {
		rows := strings.Split(ansi.Wrap(pretty, w-indent, " "), "\n")
		for i := 1; i < len(rows); i++ {
			rows[i] = strings.Repeat(" ", indent) + strings.TrimLeft(rows[i], " ")
		}
		pretty = strings.Join(rows, "\n")
	}
	fmt.Fprintln(l.out, head+pretty)
}

// info and warn log a message of serve itself (start, settings).
func (l *logSink) info(msg string, attrs ...slog.Attr) {
	l.log(time.Now(), slog.LevelInfo, msg, msg, attrs...)
}

func (l *logSink) warn(msg string, attrs ...slog.Attr) {
	l.log(time.Now(), slog.LevelWarn, l.st.warning.Render(msg), msg, attrs...)
}

// request logs an API request: never its path, which may hold an id, only
// the route pattern ("-" when no route matched).
func (l *logSink) request(method, route string, status int, d time.Duration) {
	cols, gap := fmt.Sprintf("%-6s %-16s ", method, route), "  "
	if l.narrow() {
		cols, gap = method+" "+route+" ", " "
	}
	pretty := cols + requestLevelStyle(status).Render(strconv.Itoa(status)) +
		gap + l.st.disconnected.Render(fmt.Sprintf("%dms", d.Milliseconds()))
	l.log(time.Now(), requestLevel(status), pretty, "requête", slog.String("method", method), slog.String("route", route),
		slog.Int("status", status), slog.Int64("duration_ms", d.Milliseconds()))
}

func requestLevelStyle(status int) lipgloss.Style {
	if status < 400 {
		return lipgloss.NewStyle().Foreground(animGreen)
	}
	return levelColors[requestLevel(status)]
}

// event logs an event of the queue processing: never a number nor a text.
func (l *logSink) event(e event) {
	attrs := []slog.Attr{slog.String("event", e.Event), slog.String("queue", e.Queue)}
	if e.ID != 0 {
		attrs = append(attrs, slog.Int64("id", e.ID))
	}
	if e.Ref != 0 {
		attrs = append(attrs, slog.Int64("ref", e.Ref))
	}
	if e.Priority != "" {
		attrs = append(attrs, slog.String("priority", e.Priority))
	}
	if e.Count != 0 {
		attrs = append(attrs, slog.Int("count", e.Count))
	}
	if e.Events != 0 {
		attrs = append(attrs, slog.Int("events", e.Events))
	}
	if e.Cause != "" {
		attrs = append(attrs, slog.String("cause", e.Cause))
	}
	if e.Network != nil {
		attrs = append(attrs, slog.String("network", e.Network.summary()))
	}
	if e.RetryIn != "" {
		attrs = append(attrs, slog.String("retry_in", e.RetryIn))
	}
	if e.Source != "" && e.Source != l.self {
		attrs = append(attrs, slog.String("source", e.Source))
	}
	if e.Seq != 0 {
		attrs = append(attrs, slog.Int64("seq", e.Seq))
	}
	l.log(e.Time.Time, eventLevel(e.Event), eventLine(e, l.st, l.self, !l.narrow()), eventLabel(e.Event), attrs...)
}

// eventText is an event without its time: symbol and label, padded so that
// the details line up, then SMS, cause and next try; then its origin, when
// it is not self.
func eventText(e event, st styles, self string) string { return eventLine(e, st, self, true) }

// eventLine is eventText, or without padding and with the details after
// « · » when aligned is false, for a narrow terminal.
func eventLine(e event, st styles, self string, aligned bool) string {
	label := eventSymbol(e.Event) + " " + eventTitle(e.Event)
	sep := " · "
	if aligned {
		label += strings.Repeat(" ", max(eventLabelWidth-ansi.StringWidth(label), 0))
		sep = "  "
	}
	switch e.Event {
	case "sent", "phone_back", "network_back":
		label = st.success.Render(label)
	case "rejected", "unknown", "connect_failed", "inbox_failed", "network_lost", "battery_low", "signal_low", "network_unavailable",
		"contacts_merged":
		label = st.warning.Render(label)
	}
	parts := []string{label}
	if s := eventSubject(e); s != "" {
		parts = append(parts, s)
	} else if e.Network != nil {
		parts = append(parts, e.Network.summary())
	} else if !isInboxEvent(e.Event) && !isNetworkEvent(e.Event) && !strings.HasPrefix(e.Event, "mesh_") {
		parts = append(parts, "file "+e.Queue)
	}
	if e.Event == "network_unavailable" {
		parts = append(parts, networkCauseText(e.Cause))
	} else if e.Cause != "" {
		parts = append(parts, e.Cause)
	}
	if e.RetryIn != "" {
		parts = append(parts, "nouvel essai dans "+e.RetryIn)
	}
	if e.Source != "" && e.Source != self {
		parts = append(parts, "("+sourceLabel(e.Source)+")")
	}
	return strings.Join(parts, sep)
}

// eventSubject is what an event is about: the SMS (« reçu #id » for a
// received one, « #id → #ref » for a replay) or the counts.
func eventSubject(e event) string {
	if strings.HasPrefix(e.Event, "mesh_") {
		return meshSubject(e)
	}
	switch {
	case e.Event == "backup_done" || e.Event == "restore_done":
		return humanSize(int64(e.Count))
	case e.Event == "contacts_merged":
		return fmt.Sprintf("%d contacts supprimés, %d e-mails retirés", e.Count, e.Events)
	case e.ID != 0 && holdsInboxID(e.Event):
		return fmt.Sprintf("reçu #%d", e.ID)
	case e.ID != 0 && e.Ref != 0:
		return fmt.Sprintf("#%d → #%d", e.ID, e.Ref)
	case e.ID != 0 && e.Priority != "":
		return fmt.Sprintf("#%d %s", e.ID, e.Priority)
	case e.ID != 0:
		return fmt.Sprintf("#%d", e.ID)
	case e.Events != 0:
		return fmt.Sprintf("%d SMS, %d événements", e.Count, e.Events)
	case e.Count != 0:
		return fmt.Sprintf("%d SMS", e.Count)
	}
	return ""
}

// meshSubject is what a mesh event is about: the mesh message, its channel,
// the number of messages and the received SMS it came from.
func meshSubject(e event) string {
	var parts []string
	if e.Node != "" {
		parts = append(parts, "nœud "+e.Node)
	}
	if e.Ref != 0 {
		if strings.HasPrefix(e.Event, "mesh_rx_") || e.Event == "mesh_ack_sent" {
			parts = append(parts, fmt.Sprintf("réponse #%d", e.Ref))
		} else {
			parts = append(parts, fmt.Sprintf("mesh #%d", e.Ref))
		}
	}
	if e.Event == "mesh_rights_changed" && e.State != "" {
		parts = append(parts, e.State)
	}
	if e.Channel != "" {
		parts = append(parts, "canal "+e.Channel)
	}
	if e.Count > 1 && e.Event != "mesh_truncated" && e.Event != "mesh_rights_changed" {
		parts = append(parts, fmt.Sprintf("%d messages", e.Count))
	}
	if e.SMSID != 0 {
		parts = append(parts, fmt.Sprintf("SMS #%d", e.SMSID))
	}
	if e.ID != 0 {
		parts = append(parts, fmt.Sprintf("reçu #%d", e.ID))
	}
	return strings.Join(parts, " · ")
}

// isNetworkEvent tells the events of the phone state, which have no queue.
func isNetworkEvent(name string) bool {
	return strings.HasPrefix(name, "network_") || name == "battery_low" || name == "signal_low"
}

// isInboxEvent tells the events of the reception, which have no queue.
func isInboxEvent(name string) bool {
	return name == "sms_received" || strings.HasPrefix(name, "inbox_")
}

var eventLabelWidth = func() int {
	w := 0
	for name := range eventKinds {
		w = max(w, ansi.StringWidth(eventSymbol(name)+" "+eventTitle(name)))
	}
	return w
}()

// clearScreen clears the visible screen of a terminal, as clear -x: the
// scrollback stays. Nothing happens off a terminal (journald, --json, a pipe).
func (l *logSink) clearScreen() {
	if l.pretty {
		fmt.Fprint(l.w, "\x1b[H\x1b[2J")
	}
}

// serveBanner shows where the API listens: a card with the logo on a
// terminal, logfmt entries otherwise.
func (l *logSink) serveBanner(urls []string, user, queue string, poll bool) {
	docs := urls[0] + "/docs/"
	if !l.pretty {
		l.info("API bsms", slog.String("url", strings.Join(urls, " ")), slog.String("docs", docs),
			slog.String("user", user), slog.String("password", "bsms config get api.password"))
		if poll {
			l.info("traitement de la file : actif", slog.String("queue", queue))
		} else {
			l.warn("traitement de la file : désactivé (les messages restent en file)", slog.String("queue", queue))
		}
		return
	}
	envoi := l.st.success.Render("actif")
	if !poll {
		envoi = l.st.warning.Render("désactivé (les messages restent en file)")
	}
	password := "bsms config get api.password"
	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintln(l.out, bannerLayout(l.cols(), l.st, func(wide bool) []bannerRow {
		if wide {
			return []bannerRow{{"adresse", []string{strings.Join(urls, " · ")}}, {"documentation", []string{docs}},
				{"identifiants", []string{user + " · mot de passe : " + password}}, {"file", []string{queue + " · envoi " + envoi}}}
		}
		return []bannerRow{{"adresse", urls}, {"documentation", []string{docs}},
			{"identifiants", []string{"utilisateur " + user, "mot de passe : " + password}},
			{"file", []string{queue, "envoi " + envoi}}}
	}))
}

// bannerRow is a line of the serve banner: a label and its values, one per
// line when the terminal is narrow.
type bannerRow struct {
	label  string
	values []string
}

// bannerLayout draws the serve banner in the first layout that fits width
// (0: unknown, the widest): the logo on the left of a card, then the logo
// above one value per line, then plain lines without card. The logo is only
// drawn whole, never cut or wrapped by the terminal.
func bannerLayout(width int, st styles, rows func(wide bool) []bannerRow) string {
	title := st.header.Render("API locale") + "   " + st.key.Bold(true).Render(versionLabel(displayVersion(version)))
	render := func(pad string, rs []bannerRow) []string {
		var out []string
		for _, r := range rs {
			for i, v := range r.values {
				label := ""
				if i == 0 {
					label = r.label
				}
				out = append(out, pad+st.border.Render(fmt.Sprintf("%-14s", label))+v)
			}
		}
		return out
	}
	card := func(lines []string) string {
		return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(animPurple).
			Padding(0, 2).Render(strings.Join(lines, "\n"))
	}
	fits := func(s string) bool {
		if width <= 0 {
			return true
		}
		for _, line := range strings.Split(s, "\n") {
			if ansi.StringWidth(line) > width {
				return false
			}
		}
		return true
	}
	lines := gradientLogo()
	lines[0] += "   " + st.header.Render("API locale")
	lines[1] += "   " + st.key.Bold(true).Render(versionLabel(displayVersion(version)))
	wide := card(append(append(lines, ""), render(strings.Repeat(" ", logoWidth+3), rows(true))...))
	if fits(wide) {
		return wide
	}
	medium := card(append(append(gradientLogo(), title, ""), render("", rows(false))...))
	if fits(medium) {
		return medium
	}
	// Plain lines: the compact word instead of the logo, and a value that
	// does not fit beside its label goes under it.
	out := []string{st.header.Bold(true).Render("bsms") + " · " + title}
	for _, r := range rows(false) {
		beside := true
		for _, v := range r.values {
			beside = beside && (width <= 0 || 14+ansi.StringWidth(v) <= width)
		}
		if beside {
			out = append(out, render("", []bannerRow{r})...)
			continue
		}
		out = append(out, st.border.Render(r.label))
		for _, v := range r.values {
			for _, line := range strings.Split(ansi.Wrap(v, max(width-2, 10), " "), "\n") {
				out = append(out, "  "+strings.TrimLeft(line, " "))
			}
		}
	}
	return strings.Join(out, "\n")
}
