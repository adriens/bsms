package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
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
	pretty.day = "2026-12-30"
	pretty.request("GET", "/health", 200, time.Millisecond)
	pretty.warn("écoute sur [::1] impossible")
	got := squeeze(stripANSI(buf.String()))
	for _, want := range []string{"── " + time.Now().Format(time.DateOnly) + " ──", "INFO GET /health 200 1ms",
		"WARN écoute sur [::1] impossible"} {
		if !strings.Contains(got, want) {
			t.Errorf("sortie sans %q :\n%s", want, got)
		}
	}
	if strings.Count(got, "──") != 2 {
		t.Errorf("date répétée :\n%s", got)
	}
}
