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
	prefix string // starts every line: "démo · " in bsms demo
	self   string // origin of the writer: the others are named on each line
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
	fmt.Fprintln(l.out, l.prefix+l.st.disconnected.Render(at.Format(time.DateTime))+"  "+
		levelColors[level].Render(levelNames[level])+"  "+pretty)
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
	pretty := fmt.Sprintf("%-6s %-16s ", method, route) + requestLevelStyle(status).Render(strconv.Itoa(status)) +
		"  " + l.st.disconnected.Render(fmt.Sprintf("%dms", d.Milliseconds()))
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
	l.log(e.Time.Time, eventLevel(e.Event), eventText(e, l.st, l.self), eventLabel(e.Event), attrs...)
}

// eventText is an event without its time: symbol and label, padded so that
// the details line up, then SMS, cause and next try; then its origin, when
// it is not self.
func eventText(e event, st styles, self string) string {
	label := eventSymbol(e.Event) + " " + eventTitle(e.Event)
	label += strings.Repeat(" ", max(eventLabelWidth-ansi.StringWidth(label), 0))
	switch e.Event {
	case "sent", "phone_back", "network_back":
		label = st.success.Render(label)
	case "rejected", "unknown", "connect_failed", "inbox_failed", "network_lost", "battery_low", "network_unavailable",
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
	return strings.Join(parts, "  ")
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
	return strings.HasPrefix(name, "network_") || name == "battery_low"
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
	lines := gradientLogo()
	lines[0] += "   " + l.st.header.Render("API locale")
	lines[1] += "   " + l.st.key.Bold(true).Render(versionLabel(displayVersion(version)))
	pad := strings.Repeat(" ", logoWidth+3)
	row := func(label, value string) string {
		return pad + l.st.border.Render(fmt.Sprintf("%-14s", label)) + value
	}
	envoi := l.st.success.Render("actif")
	if !poll {
		envoi = l.st.warning.Render("désactivé (les messages restent en file)")
	}
	lines = append(lines, "",
		row("adresse", strings.Join(urls, " · ")),
		row("documentation", docs),
		row("identifiants", user+" · mot de passe : bsms config get api.password"),
		row("file", queue+" · envoi "+envoi))
	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintln(l.out, lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(animPurple).
		Padding(0, 2).Render(strings.Join(lines, "\n")))
}
