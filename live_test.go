package main

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func testDisplay(t *testing.T, width int) (*liveDisplay, *bytes.Buffer, *time.Time) {
	t.Helper()
	var buf bytes.Buffer
	now := time.Date(2026, 12, 31, 11, 52, 0, 0, time.UTC)
	d := newLiveDisplay(&buf, 0)
	d.now = func() time.Time { return now }
	w := termWidth
	termWidth = func(io.Writer) int { return width }
	t.Cleanup(func() { termWidth = w })
	return d, &buf, &now
}

func TestLiveLine(t *testing.T) {
	d, _, now := testDisplay(t, 80)
	for _, tt := range []struct {
		s    liveStatus
		want string
	}{
		{liveStatus{Phase: phaseConnecting, Since: now.Add(-800 * time.Millisecond)}, "connexion au téléphone…  0,8 s"},
		{liveStatus{Phase: phaseSending, ID: 12, Priority: "urgent", Done: 1, Total: 5, Since: now.Add(-3100 * time.Millisecond)}, "envoi #12 (urgent)  2/5  3,1 s"},
		{liveStatus{Phase: phaseWaiting, Since: now.Add(-72 * time.Second)}, "en attente de SMS  depuis 1 min 12 s"},
		// SC-002: the countdown is rounded up, never early by a second.
		{liveStatus{Phase: phaseRetrying, RetryAt: now.Add(7200 * time.Millisecond)}, "nouvel essai dans 8 s"},
		{liveStatus{Phase: phaseRetrying, RetryAt: now.Add(8 * time.Second)}, "nouvel essai dans 8 s"},
		{liveStatus{Phase: phaseRetrying, RetryAt: now.Add(-time.Second)}, "nouvel essai dans 0 s"},
		{liveStatus{Phase: phasePausing, Done: 2, Total: 5, RetryAt: now.Add(1200 * time.Millisecond)}, "pause  2/5 traités, suivant dans 2 s"},
		{liveStatus{Phase: phaseStopping}, "arrêt…"},
		{liveStatus{Phase: phaseStep, Label: "Lecture du réseau du téléphone…", Since: now.Add(-2 * time.Second)}, "Lecture du réseau du téléphone…  2,0 s"},
	} {
		d.Set(tt.s)
		if got := d.line(); !strings.HasSuffix(got, tt.want) {
			t.Errorf("%v : %q, attendu …%q", tt.s.Phase, got, tt.want)
		}
	}
	d.Set(liveStatus{})
	if got := d.line(); got != "" {
		t.Errorf("sans état : %q", got)
	}
}

func TestLiveTruncates(t *testing.T) {
	d, buf, now := testDisplay(t, 20)
	d.Set(liveStatus{Phase: phaseWaiting, Since: *now})
	d.tick()
	last := buf.String()[strings.LastIndex(buf.String(), "\r"):]
	if !strings.HasSuffix(last, "…") || len([]rune(strings.TrimPrefix(last, ansiClear))) > 19 {
		t.Errorf("ligne non tronquée : %q", last)
	}
	if strings.Contains(buf.String(), "\x1b[38") {
		t.Errorf("couleur hors terminal : %q", buf.String())
	}
}

func TestLivePrintlnAndStop(t *testing.T) {
	d, buf, now := testDisplay(t, 80)
	d.Println("avant affichage")
	if strings.Contains(buf.String(), ansiClear) {
		t.Errorf("ligne effacée sans ligne animée : %q", buf.String())
	}
	d.Set(liveStatus{Phase: phaseConnecting, Since: *now})
	d.tick()
	buf.Reset()
	d.Println("11:52:03  ✓ envoyé  #1 low")
	out := buf.String()
	if !strings.HasPrefix(out, ansiClear+"11:52:03  ✓ envoyé  #1 low\n"+ansiClear) || !strings.Contains(out, "connexion") {
		t.Errorf("ligne définitive mal placée : %q", out)
	}
	buf.Reset()
	io.WriteString(d, "bsms: étape 1\nbsms: étape")
	io.WriteString(d, " 2\nbsms: partielle")
	if !strings.Contains(buf.String(), "bsms: étape 1\n") || !strings.Contains(buf.String(), "bsms: étape 2\n") {
		t.Errorf("--verbose : %q", buf.String())
	}
	buf.Reset()
	d.Stop()
	d.Stop()
	out = buf.String()
	if !strings.Contains(out, "bsms: partielle\n") || !strings.HasSuffix(out, ansiClear+cursorShow) {
		t.Errorf("arrêt : %q", out)
	}
	d.tick()
	if strings.Count(buf.String(), cursorShow) != 1 || !strings.HasSuffix(buf.String(), cursorShow) {
		t.Errorf("redessin après arrêt : %q", buf.String())
	}
}

func TestLiveEventLine(t *testing.T) {
	at := time.Date(2026, 12, 31, 11, 52, 9, 0, time.Local)
	got := liveEventLine(event{Time: instant{at}, Event: "connect_failed", ID: 14, Priority: "low",
		Cause: "téléphone injoignable (délai dépassé)", RetryIn: "4s"}, newStyles(true))
	want := "11:52:09  WARN   ▲ Connexion impossible  #14 low  téléphone injoignable (délai dépassé)  nouvel essai dans 4s"
	if stripANSI(got) != want {
		t.Errorf("%q\nattendu %q", stripANSI(got), want)
	}
	if got := stripANSI(liveEventLine(event{Time: instant{at}, Event: "phone_back", Queue: "default"}, newStyles(true))); got != "11:52:09  INFO   ↻ Téléphone de retour   file default" {
		t.Errorf("%q", got)
	}
}

func TestElapsed(t *testing.T) {
	for d, want := range map[time.Duration]string{
		-time.Second:                          "0,0 s",
		6200 * time.Millisecond:               "6,2 s",
		72 * time.Second:                      "1 min 12 s",
		2*time.Hour + 5*time.Minute:           "2 h 05 min",
		59*time.Second + 990*time.Millisecond: "1 min 0 s",
	} {
		if got := elapsed(d); got != want {
			t.Errorf("%v : %q, attendu %q", d, got, want)
		}
	}
}

func TestLiveEnabled(t *testing.T) {
	defer func(f func(io.Writer) bool) { isTTY = f }(isTTY)
	isTTY = func(io.Writer) bool { return true }
	t.Setenv("TERM", "xterm-256color")
	if !liveEnabled(io.Discard, false, false) {
		t.Error("terminal : animation attendue")
	}
	for _, c := range []struct{ json, plain bool }{{true, false}, {false, true}} {
		if liveEnabled(io.Discard, c.json, c.plain) {
			t.Errorf("%+v : animation inattendue", c)
		}
	}
	t.Setenv("TERM", "dumb")
	if liveEnabled(io.Discard, false, false) {
		t.Error("TERM=dumb : animation inattendue")
	}
	isTTY = func(io.Writer) bool { return false }
	t.Setenv("TERM", "xterm")
	if liveEnabled(io.Discard, false, false) {
		t.Error("hors terminal : animation inattendue")
	}
}

func stripANSI(s string) string { return ansi.Strip(s) }
