package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestLogSink(t *testing.T) {
	var buf bytes.Buffer
	plain := newLogSink(&buf, false)
	plain.request("GET", "-", 404, 2*time.Millisecond)
	plain.request("POST", "/messages", 500, 0)
	// The journal's times come back in UTC: the log shows them in local time.
	at := time.Date(2026, 12, 31, 9, 30, 0, 0, time.UTC)
	plain.event(event{Time: instant{at}, Event: "unknown", ID: 7,
		Queue: "default", Priority: "high", Cause: "délai dépassé"})
	for _, want := range []string{
		"level=WARN msg=requête method=GET route=- status=404 duration_ms=2",
		"level=ERROR msg=requête method=POST route=/messages status=500",
		"time=" + at.Local().Format(time.RFC3339) + ` level=ERROR msg="résultat inconnu" event=unknown queue=default id=7 priority=high cause="délai dépassé"`,
	} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("logfmt sans %q :\n%s", want, buf.String())
		}
	}

	buf.Reset()
	pretty := newLogSink(&buf, true)
	pretty.request("GET", "/health", 200, time.Millisecond)
	pretty.event(event{Time: instant{at}, Event: "phone_back"})
	pretty.request("GET", "-", 404, time.Millisecond)
	got := squeeze(stripANSI(buf.String()))
	// The time only, the day on a separator line; INFO left out.
	for _, want := range []string{"── " + frenchDate(time.Now()) + " ──", time.Now().Format("15:") + "",
		"GET /health 200 1ms", "── " + frenchDate(at.Local()) + " ──", at.Local().Format(time.TimeOnly) + " ↻ Téléphone de retour",
		"WARN GET - 404"} {
		if !strings.Contains(got, want) {
			t.Errorf("sortie sans %q :\n%s", want, got)
		}
	}
	if strings.Contains(got, "INFO") || strings.Contains(got, time.Now().Format(time.DateOnly)) {
		t.Errorf("INFO ou date ISO :\n%s", got)
	}
}

func TestFrenchDate(t *testing.T) {
	if got := frenchDate(time.Date(2027, 1, 2, 11, 0, 0, 0, time.UTC)); got != "samedi 2 janvier 2027" {
		t.Error(got)
	}
}

// #126: in a narrow terminal, no line of serve is wider than the terminal:
// the banner changes layout, the logo is drawn whole or not at all, and a
// long line goes on under its label.
func TestLogSinkNarrow(t *testing.T) {
	at := time.Date(2026, 12, 31, 9, 30, 0, 0, time.UTC)
	long := event{Time: instant{at}, Event: "connect_failed", Queue: "default",
		Cause: "le téléphone ne répond pas, hors de portée ou Bluetooth coupé", RetryIn: "5m0s", Source: "queue"}
	for _, width := range []int{120, 80, 60, 50, 40} {
		var buf bytes.Buffer
		l := newLogSink(&buf, true)
		l.width = func() int { return width }
		l.serveBanner([]string{"http://127.0.0.1:8080", "http://[::1]:8080"}, "bsms", "default", true)
		banner := stripANSI(buf.String())
		l.event(long)
		l.event(event{Time: instant{at}, Event: "sms_received", ID: 3})
		l.request("POST", "/messages", 202, 3*time.Millisecond)
		out := stripANSI(buf.String())
		for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
			if w := ansi.StringWidth(line); w > width {
				t.Errorf("%d colonnes : ligne de %d : %q", width, w, line)
			}
		}
		logoWhole := strings.Contains(banner, logo[0]) && strings.Contains(banner, logo[1])
		logoPart := strings.Contains(banner, "█▄▄") || strings.Contains(banner, "▄█")
		if logoPart && !logoWhole {
			t.Errorf("%d colonnes : logo coupé :\n%s", width, banner)
		}
		for _, want := range []string{"http://127.0.0.1:8080", "http://[::1]:8080", "bsms config get", "api.password", at.Local().Format(time.TimeOnly)} {
			if !strings.Contains(out, want) {
				t.Errorf("%d colonnes : sans %q :\n%s", width, want, out)
			}
		}
		switch {
		case width >= logNarrow && !strings.Contains(out, "SMS reçu"+strings.Repeat(" ", 4)):
			t.Errorf("%d colonnes : libellés non alignés :\n%s", width, out)
		case width < logNarrow && !strings.Contains(out, "SMS reçu · reçu #3"):
			t.Errorf("%d colonnes : détails sans « · » :\n%s", width, out)
		}
		if width == 120 && !strings.Contains(banner, "http://127.0.0.1:8080 · http://[::1]:8080") {
			t.Errorf("120 colonnes : bannière changée :\n%s", banner)
		}
		if width < 60 && (logoPart || !strings.Contains(banner, "bsms · API locale")) {
			t.Errorf("%d colonnes : mot compact attendu :\n%s", width, banner)
		}
	}
}

// The logo of bsms about is drawn whole, and no line is wider than the
// terminal.
func TestAboutNarrow(t *testing.T) {
	for _, width := range []int{120, 80, 60, 40} {
		out := stripANSI(renderAbout(snapshot{}, width, display{}, styles{}, false, time.Now()))
		for _, line := range strings.Split(out, "\n") {
			if w := ansi.StringWidth(line); w > width {
				t.Errorf("%d colonnes : ligne de %d : %q", width, w, line)
			}
		}
	}
}

// A mesh event shows its mesh message, channel and SMS, never a queue.
func TestMeshEventText(t *testing.T) {
	for _, c := range []struct {
		e    event
		want string
	}{
		{event{Event: "mesh_enqueued", Ref: 7, Channel: "famille", Count: 3, ID: 40, Queue: "default"}, "mesh #7 · canal famille · 3 messages · reçu #40"},
		{event{Event: "mesh_truncated", Ref: 7, Channel: "pub", Count: 39, Queue: "default"}, "mesh #7 · canal pub"},
		{event{Event: "mesh_rights_changed", State: "deny", Channel: "pub", Count: 1}, "deny · canal pub"},
	} {
		got := eventText(c.e, styles{}, "")
		if !strings.Contains(got, c.want) || strings.Contains(got, "file default") || strings.Contains(got, "SMS") {
			t.Errorf("%s : %q", c.e.Event, got)
		}
	}
}

// serve clears the screen of a terminal only, keeping the scrollback.
func TestClearScreen(t *testing.T) {
	for _, pretty := range []bool{true, false} {
		var buf bytes.Buffer
		newLogSink(&buf, pretty).clearScreen()
		if want := map[bool]string{true: "\x1b[H\x1b[2J"}[pretty]; buf.String() != want {
			t.Errorf("pretty=%v : %q", pretty, buf.String())
		}
	}
}
