package main

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"sync"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
)

// livePhase is the step shown by the animated status line.
type livePhase string

const (
	phaseConnecting livePhase = "connecting"
	phaseSending    livePhase = "sending"
	phaseWaiting    livePhase = "waiting"
	phaseRetrying   livePhase = "retrying"
	phasePausing    livePhase = "pausing"
	phaseStopping   livePhase = "stopping"
)

// liveStatus is what a pass publishes for the animated line. It never holds
// a number, an alias, a name nor a text (constitution II).
type liveStatus struct {
	Phase    livePhase
	ID       int64
	Priority string
	Done     int // SMS already handled in the pass
	Total    int // Done + SMS still active
	Since    time.Time
	RetryAt  time.Time
}

const (
	liveInterval = 100 * time.Millisecond
	ansiClear    = "\r\x1b[2K"
	cursorHide   = "\x1b[?25l"
	cursorShow   = "\x1b[?25h"
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// isTTY and termWidth are replaced by the tests.
var (
	isTTY     = func(w io.Writer) bool { return isTerminal(w) }
	termWidth = func(w io.Writer) int {
		if f, ok := w.(*os.File); ok {
			if cols, _, err := term.GetSize(f.Fd()); err == nil && cols > 0 {
				return cols
			}
		}
		return 80
	}
)

// tuiTerminal tells whether bsms console can run: stdin and stdout are both
// terminals. Replaced by the tests.
var tuiTerminal = func(stdin io.Reader, stdout io.Writer) bool { return isTerminal(stdin) && isTerminal(stdout) }

// liveEnabled tells whether queue poll animates its progress on stderr.
func liveEnabled(stderr io.Writer, jsonMode, plain bool) bool {
	return !jsonMode && !plain && os.Getenv("TERM") != "dumb" && isTTY(stderr)
}

// liveDisplay redraws one status line on w and prints the definitive lines
// above it. The pass only stores its latest status: it never waits for the
// rendering.
type liveDisplay struct {
	mu      sync.Mutex
	w       io.Writer
	now     func() time.Time
	st      styles
	status  liveStatus
	frame   int
	shown   bool
	stopped bool
	partial []byte // --verbose output not yet ended by a newline
	stop    chan struct{}
	done    chan struct{}
}

// newLiveDisplay hides the cursor and, if interval > 0, redraws the line at
// that rate until Stop.
func newLiveDisplay(w io.Writer, interval time.Duration) *liveDisplay {
	d := &liveDisplay{w: w, now: time.Now, st: humanStyles(w), stop: make(chan struct{}), done: make(chan struct{})}
	fmt.Fprint(w, cursorHide)
	if interval <= 0 {
		close(d.done)
		return d
	}
	go func() {
		defer close(d.done)
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-d.stop:
				return
			case <-t.C:
				d.tick()
			}
		}
	}()
	return d
}

// Set records the status shown at the next redraw.
func (d *liveDisplay) Set(s liveStatus) {
	d.mu.Lock()
	d.status = s
	d.mu.Unlock()
}

func (d *liveDisplay) tick() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped {
		return
	}
	d.frame = (d.frame + 1) % len(spinnerFrames)
	d.draw()
}

// draw writes the status line in place; the caller holds the lock.
func (d *liveDisplay) draw() {
	text := d.line()
	if text == "" {
		return
	}
	text = ansi.Truncate(text, max(termWidth(d.w)-1, 1), "…")
	fmt.Fprint(d.w, ansiClear)
	lipgloss.Fprint(d.w, text)
	d.shown = true
}

// line renders the status line, without the control sequences.
func (d *liveDisplay) line() string {
	text := statusText(d.status, d.now())
	if text == "" {
		return ""
	}
	return d.st.key.Render(spinnerFrames[d.frame]) + " " + text
}

// statusText describes the progress of a pass; "" before it starts.
func statusText(s liveStatus, now time.Time) string {
	switch s.Phase {
	case phaseConnecting:
		return "connexion au téléphone…  " + elapsed(now.Sub(s.Since))
	case phaseSending:
		return fmt.Sprintf("envoi #%d (%s)  %d/%d  %s", s.ID, s.Priority, s.Done+1, max(s.Total, s.Done+1), elapsed(now.Sub(s.Since)))
	case phaseWaiting:
		return "en attente de SMS  depuis " + elapsed(now.Sub(s.Since))
	case phaseRetrying:
		left := int(math.Ceil(s.RetryAt.Sub(now).Seconds()))
		return fmt.Sprintf("téléphone injoignable, nouvel essai dans %d s", max(left, 0))
	case phasePausing:
		left := int(math.Ceil(s.RetryAt.Sub(now).Seconds()))
		return fmt.Sprintf("pause  %d/%d traités, suivant dans %d s", s.Done, s.Total, max(left, 0))
	case phaseStopping:
		return "arrêt…"
	}
	return ""
}

// Println prints a definitive line above the status line.
func (d *liveDisplay) Println(line string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.println(line)
}

func (d *liveDisplay) println(line string) {
	if d.shown {
		fmt.Fprint(d.w, ansiClear)
	}
	lipgloss.Fprintln(d.w, line)
	if d.shown && !d.stopped {
		d.draw()
	}
}

// Write lets the --verbose steps go through Println, one line at a time.
func (d *liveDisplay) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.partial = append(d.partial, p...)
	for {
		i := bytes.IndexByte(d.partial, '\n')
		if i < 0 {
			break
		}
		d.println(string(d.partial[:i]))
		d.partial = d.partial[i+1:]
	}
	return len(p), nil
}

// Stop clears the status line and shows the cursor again. It can be called
// several times.
func (d *liveDisplay) Stop() {
	d.mu.Lock()
	if d.stopped {
		d.mu.Unlock()
		return
	}
	d.stopped = true
	d.mu.Unlock()
	close(d.stop)
	<-d.done
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.partial) > 0 {
		d.println(string(d.partial))
		d.partial = nil
	}
	if d.shown {
		fmt.Fprint(d.w, ansiClear)
		d.shown = false
	}
	fmt.Fprint(d.w, cursorShow)
}

var eventSymbols = map[string]string{
	"started":        "▶",
	"sent":           "✓",
	"rejected":       "✗",
	"unknown":        "?",
	"expired":        "⌛",
	"connect_failed": "⚠",
	"phone_back":     "↻",
	"stopped":        "■",
}

// liveEventLine formats an event as a definitive line: same content as the
// plain log, with a short time and a symbol.
func liveEventLine(e event, st styles) string {
	label := eventSymbols[e.Event] + " " + eventLabels[e.Event]
	switch e.Event {
	case "sent", "phone_back":
		label = st.success.Render(label)
	case "rejected", "unknown", "connect_failed":
		label = st.warning.Render(label)
	}
	parts := []string{st.disconnected.Render(e.Time.Local().Format("15:04:05")), label}
	if e.ID != 0 {
		parts = append(parts, fmt.Sprintf("#%d %s", e.ID, e.Priority))
	} else {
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

// elapsed formats a duration in French: "0,8 s", "1 min 12 s", "2 h 05 min".
func elapsed(d time.Duration) string {
	d = max(d, 0).Round(100 * time.Millisecond)
	switch {
	case d < time.Minute:
		return strings.Replace(fmt.Sprintf("%.1f s", d.Seconds()), ".", ",", 1)
	case d < time.Hour:
		return fmt.Sprintf("%d min %d s", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%d h %02d min", int(d.Hours()), int(d.Minutes())%60)
}

// liveSummary is the recap shown when the animated display is active.
type liveSummary struct {
	Queue                                     string
	Sent, Rejected, Unknown, Expired, Pending int
	Duration                                  time.Duration
}

func (s *liveSummary) count(e event) {
	switch e.Event {
	case "sent":
		s.Sent++
	case "rejected":
		s.Rejected++
	case "unknown":
		s.Unknown++
	case "expired":
		s.Expired++
	}
}

func writeLiveSummary(w io.Writer, s liveSummary) {
	writeTable(w, []string{"RÉSULTAT", "NOMBRE"}, [][]string{
		{"envoyés", fmt.Sprint(s.Sent)},
		{"rejetés", fmt.Sprint(s.Rejected)},
		{"résultat inconnu", fmt.Sprint(s.Unknown)},
		{"expirés", fmt.Sprint(s.Expired)},
		{"en attente", fmt.Sprint(s.Pending)},
	})
	printHuman(w, fmt.Sprintf("file %s traitée en %s", s.Queue, elapsed(s.Duration)))
}
