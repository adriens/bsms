package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// demoLogPrefix starts every line of the demo log (research R10).
const demoLogPrefix = "démo · "

// demoOptions are the settings of a.serve under bsms demo.
type demoOptions struct {
	pace     string
	interval time.Duration // between two generated messages; 0: no traffic
	rnd      *rand.Rand
	quiet    bool // bsms demo --console: no log, it would break the screen
}

// paceLabel describes the traffic of the demo for its banner.
func (d *demoOptions) paceLabel() string {
	if d.interval <= 0 {
		return "aucun (--no-traffic)"
	}
	return fmt.Sprintf("%s (≈ %d SMS/min)", d.pace, int(time.Minute/d.interval))
}

// simulated adds "simulation": true to a JSON line of the demo log.
func simulated(v any) any {
	data, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var m map[string]any
	if json.Unmarshal(data, &m) != nil {
		return v
	}
	m["simulation"] = true
	return m
}

// homePath shows path with ~ for the home folder.
func homePath(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	if rel, err := filepath.Rel(home, path); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.Join("~", rel)
	}
	return path
}

// demoBanner says first that nothing is sent, then where the demo listens
// (contracts/cli.md).
func (l *logSink) demoBanner(db string, urls []string, user, password string, d *demoOptions) {
	home := urls[0] + "/"
	if len(urls) > 1 {
		home += "  (et " + urls[1] + "/)"
	}
	lines := []string{
		"base : " + homePath(db),
		"accueil : " + home,
		"tableau de bord : " + urls[0] + "/dashboard",
		"identifiants : " + user + " / " + password,
		"trafic : " + d.paceLabel() + " ; Ctrl-C pour arrêter",
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	head := "SIMULATION : aucun SMS ne sera envoyé"
	if l.pretty {
		head = l.st.warning.Bold(true).Render(head)
	}
	fmt.Fprintln(l.out, head)
	for _, s := range lines {
		fmt.Fprintln(l.out, l.prefix+s)
	}
}

// trafficCause describes why a generated message was refused, without the
// recipient (principle II).
func trafficCause(err error) string {
	if strings.Contains(err.Error(), "refus des SMS") {
		return "destinataire en refus des SMS"
	}
	return "requête refusée"
}

// doc is the JSON line of a generated message.
func (ev trafficEvent) doc() map[string]any {
	doc := map[string]any{"time": instant{time.Now()}}
	if ev.Err != nil {
		doc["event"], doc["cause"] = "demo_refused", trafficCause(ev.Err)
		return doc
	}
	doc["event"], doc["sms"], doc["priority"] = "demo_message", ev.SMS, ev.Priority
	return doc
}

// traffic logs a generated message.
func (l *logSink) traffic(ev trafficEvent) {
	if ev.Err != nil {
		cause := trafficCause(ev.Err)
		l.warn("message fictif refusé à la mise en file : "+cause, slog.String("event", "demo_refused"),
			slog.String("cause", cause))
		return
	}
	text := fmt.Sprintf("message fictif mis en file  %d SMS %s", ev.SMS, ev.Priority)
	l.log(time.Now(), slog.LevelInfo, text, "message fictif mis en file", slog.String("event", "demo_message"),
		slog.Int("sms", ev.SMS), slog.String("priority", ev.Priority.String()))
}
