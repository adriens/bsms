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

// eventLevels gives the level of the events that are not INFO.
var eventLevels = map[string]slog.Level{
	"rejected":       slog.LevelWarn,
	"expired":        slog.LevelWarn,
	"connect_failed": slog.LevelWarn,
	"unknown":        slog.LevelError,
	"inbox_failed":   slog.LevelWarn,
}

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
	day    string
	prefix string // starts every line: "démo · " in bsms demo
}

func newLogSink(w io.Writer, pretty bool) *logSink {
	l := &logSink{w: w, out: colorprofile.NewWriter(w, os.Environ()), pretty: pretty, st: humanStyles(w),
		day: time.Now().Format(time.DateOnly)}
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
	if !l.pretty {
		io.WriteString(l.w, l.prefix)
		r := slog.NewRecord(at, level, msg, 0)
		r.AddAttrs(attrs...)
		l.text.Handle(context.Background(), r)
		return
	}
	at = at.Local()
	if day := at.Format(time.DateOnly); day != l.day {
		l.day = day
		fmt.Fprintln(l.out, l.prefix+l.st.border.Render("── "+day+" ──"))
	}
	fmt.Fprintln(l.out, l.prefix+l.st.disconnected.Render(at.Format(time.TimeOnly))+"  "+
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
	level, ok := eventLevels[e.Event]
	if !ok {
		level = slog.LevelInfo
	}
	attrs := []slog.Attr{slog.String("event", e.Event), slog.String("queue", e.Queue)}
	if e.ID != 0 {
		attrs = append(attrs, slog.Int64("id", e.ID))
	}
	if e.Priority != "" {
		attrs = append(attrs, slog.String("priority", e.Priority))
	}
	if e.Count != 0 {
		attrs = append(attrs, slog.Int("count", e.Count))
	}
	if e.Cause != "" {
		attrs = append(attrs, slog.String("cause", e.Cause))
	}
	if e.RetryIn != "" {
		attrs = append(attrs, slog.String("retry_in", e.RetryIn))
	}
	l.log(e.Time.Time, level, eventText(e, l.st), eventLabels[e.Event], attrs...)
}

// eventText is an event without its time: symbol and label, padded so that
// the details line up, then SMS, cause and next try.
func eventText(e event, st styles) string {
	label := eventSymbols[e.Event] + " " + eventLabels[e.Event]
	label += strings.Repeat(" ", max(eventLabelWidth-ansi.StringWidth(label), 0))
	switch e.Event {
	case "sent", "phone_back":
		label = st.success.Render(label)
	case "rejected", "unknown", "connect_failed", "inbox_failed":
		label = st.warning.Render(label)
	}
	parts := []string{label}
	switch {
	case e.ID != 0 && e.Priority != "":
		parts = append(parts, fmt.Sprintf("#%d %s", e.ID, e.Priority))
	case e.ID != 0:
		parts = append(parts, fmt.Sprintf("#%d", e.ID))
	case e.Count != 0:
		parts = append(parts, fmt.Sprintf("%d SMS", e.Count))
	case !isInboxEvent(e.Event):
		parts = append(parts, "file "+e.Queue)
	}
	if e.Cause != "" {
		parts = append(parts, e.Cause)
	}
	if e.RetryIn != "" {
		parts = append(parts, "nouvel essai dans "+e.RetryIn)
	}
	return strings.Join(parts, "  ")
}

// isInboxEvent tells the events of the reception, which have no queue.
func isInboxEvent(name string) bool {
	return name == "sms_received" || strings.HasPrefix(name, "inbox_")
}

var eventLabelWidth = func() int {
	w := 0
	for k, label := range eventLabels {
		w = max(w, ansi.StringWidth(eventSymbols[k]+" "+label))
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
