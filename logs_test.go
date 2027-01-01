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
	pretty.request("GET", "/health", 200, time.Millisecond)
	pretty.event(event{Time: instant{at}, Event: "phone_back"})
	got := squeeze(stripANSI(buf.String()))
	// Every line carries its ISO date and time.
	for _, want := range []string{time.Now().Format(time.DateOnly) + " ", "INFO GET /health 200 1ms",
		at.Local().Format(time.DateTime) + " INFO"} {
		if !strings.Contains(got, want) {
			t.Errorf("sortie sans %q :\n%s", want, got)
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
