package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// metric is one measure of bsms, named after the OpenTelemetry conventions so
// that a future export publishes it as is (contracts/metrics.md). Its
// attributes never hold a number, a name, a text nor a client id.
type metric struct {
	Name        string
	Kind        string // "counter" or "gauge"
	Unit        string
	Description string
	Attributes  []string
}

const (
	attrQueue    = "bsms.queue"
	attrState    = "bsms.sms.state"
	attrPriority = "bsms.sms.priority"

	metricFinished = "bsms.sms.finished"
	metricQueued   = "bsms.sms.queued"
	metricDLQ      = "bsms.sms.dlq"
	metricRetryIn  = "bsms.sender.retry_in"
	metricReceived = "bsms.inbox.received"

	metricBackupLast  = "bsms.backup.last_timestamp"
	metricBackupFiles = "bsms.backup.files"
	metricBackupKeep  = "bsms.backup.keep"
	metricBackupSize  = "bsms.backup.size"
	metricDBSize      = "bsms.db.size"
)

// metrics is the single list of the measures of bsms.
var metrics = []metric{
	{metricFinished, "counter", "{sms}", "SMS terminés (envoyés, rejetés, inconnus, expirés), datés de leur fin",
		[]string{attrQueue, attrState, attrPriority}},
	{metricQueued, "gauge", "{sms}", "SMS actifs maintenant (en attente, en cours d'envoi)",
		[]string{attrQueue, attrState, attrPriority}},
	{metricDLQ, "gauge", "{sms}", "SMS en DLQ maintenant (rejetés, inconnus, expirés)",
		[]string{attrQueue, attrState}},
	{metricRetryIn, "gauge", "s", "délai avant le prochain essai de connexion au téléphone, 0 sinon",
		[]string{attrQueue}},
	{metricReceived, "counter", "{sms}", "SMS reçus enregistrés dans la boîte de réception", nil},
	{metricBackupLast, "gauge", "s", "date Unix de la dernière sauvegarde du dossier des sauvegardes, 0 sans sauvegarde", nil},
	{metricBackupFiles, "gauge", "{file}", "sauvegardes de la base dans le dossier des sauvegardes", nil},
	{metricBackupKeep, "gauge", "{file}", "sauvegardes gardées par la rotation (backup.keep), 0 = toutes", nil},
	{metricBackupSize, "gauge", "By", "taille totale des sauvegardes du dossier des sauvegardes", nil},
	{metricDBSize, "gauge", "By", "taille de la base, journal WAL compris", nil},
}

// metricsMigration keeps the totals of the counters in the database: a
// trigger adds one at each end of an SMS or reception, whatever the process,
// and the purges leave the totals alone, so that /metrics never goes down.
const metricsMigration = `
CREATE TABLE metric_total (
	metric   TEXT NOT NULL,
	queue    TEXT NOT NULL DEFAULT '',
	state    TEXT NOT NULL DEFAULT '',
	priority TEXT NOT NULL DEFAULT '',
	value    INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (metric, queue, state, priority)
) WITHOUT ROWID;
INSERT INTO metric_total (metric, queue, state, priority, value)
SELECT 'bsms.sms.finished', queue, state, CASE priority WHEN 0 THEN 'low' WHEN 1 THEN 'high' ELSE 'urgent' END, count(*)
FROM sms WHERE state IN ('sent', 'rejected', 'unknown', 'expired') GROUP BY 1, 2, 3, 4;
INSERT INTO metric_total (metric, value) SELECT 'bsms.inbox.received', count(*) FROM inbox;
CREATE TRIGGER sms_finished_total AFTER UPDATE OF state ON sms
	WHEN NEW.state IN ('sent', 'rejected', 'unknown', 'expired') AND NEW.state IS NOT OLD.state
BEGIN
	INSERT OR IGNORE INTO metric_total (metric, queue, state, priority) VALUES ('bsms.sms.finished', NEW.queue, NEW.state,
		CASE NEW.priority WHEN 0 THEN 'low' WHEN 1 THEN 'high' ELSE 'urgent' END);
	UPDATE metric_total SET value = value + 1 WHERE metric = 'bsms.sms.finished' AND queue = NEW.queue
		AND state = NEW.state AND priority = CASE NEW.priority WHEN 0 THEN 'low' WHEN 1 THEN 'high' ELSE 'urgent' END;
END;
CREATE TRIGGER sms_finished_total_insert AFTER INSERT ON sms
	WHEN NEW.state IN ('sent', 'rejected', 'unknown', 'expired')
BEGIN
	INSERT OR IGNORE INTO metric_total (metric, queue, state, priority) VALUES ('bsms.sms.finished', NEW.queue, NEW.state,
		CASE NEW.priority WHEN 0 THEN 'low' WHEN 1 THEN 'high' ELSE 'urgent' END);
	UPDATE metric_total SET value = value + 1 WHERE metric = 'bsms.sms.finished' AND queue = NEW.queue
		AND state = NEW.state AND priority = CASE NEW.priority WHEN 0 THEN 'low' WHEN 1 THEN 'high' ELSE 'urgent' END;
END;
CREATE TRIGGER inbox_received_total AFTER INSERT ON inbox
BEGIN
	INSERT OR IGNORE INTO metric_total (metric) VALUES ('bsms.inbox.received');
	UPDATE metric_total SET value = value + 1 WHERE metric = 'bsms.inbox.received' AND queue = '';
END;
`

// totals returns the counters kept by metricsMigration; every state and
// priority of the queue is there, at 0 if need be, so that a rate starts
// from the first SMS.
func (st *store) totals() ([]metricPoint, error) {
	seen := map[[3]string]bool{}
	var points []metricPoint
	rows, err := st.db.Query(`SELECT metric, queue, state, priority, value FROM metric_total ORDER BY 1, 2, 3, 4`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name, queue, state, prio string
		var n int
		if err := rows.Scan(&name, &queue, &state, &prio, &n); err != nil {
			return nil, err
		}
		p := metricPoint{Metric: name, Value: n}
		if name == metricFinished {
			p.Attributes = map[string]string{attrQueue: queue, attrState: state, attrPriority: prio}
			seen[[3]string{queue, state, prio}] = true
		}
		points = append(points, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(points, func(p metricPoint) bool { return p.Metric == metricReceived }) {
		points = append(points, metricPoint{Metric: metricReceived})
	}
	for _, s := range countedStates {
		for _, p := range []priority{low, high, urgent} {
			if !seen[[3]string{st.queue, s, p.String()}] {
				points = append(points, metricPoint{metricFinished,
					map[string]string{attrQueue: st.queue, attrState: s, attrPriority: p.String()}, 0})
			}
		}
	}
	return points, nil
}

// promName is the Prometheus name of a measure, as the OpenTelemetry
// exporters write it: dots to underscores, the unit in seconds, _total for a
// counter.
func promName(m metric) string {
	n := strings.ReplaceAll(m.Name, ".", "_")
	switch m.Unit {
	case "s":
		n += "_seconds"
	case "By":
		n += "_bytes"
	}
	if m.Kind == "counter" {
		n += "_total"
	}
	return n
}

// writePrometheus writes the points in the Prometheus text format, measure
// by measure in the order of metrics, labels sorted.
func writePrometheus(w io.Writer, points []metricPoint) {
	help := strings.NewReplacer(`\`, `\\`, "\n", `\n`)
	value := strings.NewReplacer(`\`, `\\`, "\n", `\n`, `"`, `\"`)
	for _, m := range metrics {
		name := promName(m)
		var lines []string
		for _, p := range points {
			if p.Metric != m.Name {
				continue
			}
			keys := make([]string, 0, len(p.Attributes))
			for k := range p.Attributes {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			labels := make([]string, len(keys))
			for i, k := range keys {
				labels[i] = fmt.Sprintf(`%s="%s"`, strings.ReplaceAll(k, ".", "_"), value.Replace(p.Attributes[k]))
			}
			l := name
			if len(labels) > 0 {
				l += "{" + strings.Join(labels, ",") + "}"
			}
			lines = append(lines, fmt.Sprintf("%s %d", l, p.Value))
		}
		if len(lines) == 0 {
			continue
		}
		slices.Sort(lines)
		fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s %s\n", name, help.Replace(m.Description), name, m.Kind)
		for _, l := range lines {
			fmt.Fprintln(w, l)
		}
	}
}

// metricPoints reads every measure now: the totals, the active SMS, the DLQ
// and the delay before the next connection try.
func (s *apiServer) metricPoints(now time.Time) ([]metricPoint, error) {
	points, err := s.st.totals()
	if err != nil {
		return nil, err
	}
	queued, err := s.st.queuedCounts()
	if err != nil {
		return nil, err
	}
	for _, st := range []string{statePending, stateSending} {
		for _, p := range []priority{low, high, urgent} {
			a := map[string]string{attrQueue: s.st.queue, attrState: st, attrPriority: p.String()}
			if sumPoints(queued, metricQueued, a) == 0 {
				queued = append(queued, metricPoint{metricQueued, a, 0})
			}
		}
	}
	points = append(points, queued...)
	dlq, err := s.st.dlqTotals()
	if err != nil {
		return nil, err
	}
	for _, st := range []string{stateRejected, stateUnknown, stateExpired} {
		points = append(points, metricPoint{metricDLQ, map[string]string{attrQueue: s.st.queue, attrState: st}, dlq[st]})
	}
	retry := 0
	if at := s.serviceState().RetryAt; at != nil && at.After(now) {
		retry = int(at.Sub(now).Round(time.Second) / time.Second)
	}
	points = append(points, metricPoint{metricRetryIn, map[string]string{attrQueue: s.st.queue}, retry})
	return append(points, s.st.storagePoints()...), nil
}

// storagePoints measures the database and the backup folder. A file that
// cannot be read counts for nothing: /metrics still answers.
func (st *store) storagePoints() []metricPoint {
	var db int64
	for _, suffix := range []string{"", "-wal"} {
		if fi, err := os.Stat(st.path + suffix); err == nil {
			db += fi.Size()
		}
	}
	var last, size int64
	var names []string
	dir, err := backupDir()
	if err == nil {
		names, _ = listBackups(dir, st.path)
	}
	for _, name := range names {
		if fi, err := os.Stat(filepath.Join(dir, name)); err == nil {
			size += fi.Size()
			last = max(last, fi.ModTime().Unix())
		}
	}
	v, _ := getSetting(st.db, backupKeepS)
	keep, err := parseBackupKeep(v)
	if err != nil {
		keep = defaultBackupKeep
	}
	return []metricPoint{
		{metricBackupLast, nil, int(last)},
		{metricBackupFiles, nil, len(names)},
		{metricBackupKeep, nil, keep},
		{metricBackupSize, nil, int(size)},
		{metricDBSize, nil, int(db)},
	}
}

func (s *apiServer) metrics(w http.ResponseWriter, _ *http.Request) {
	points, err := s.metricPoints(s.st.now())
	if err != nil {
		apiError(w, http.StatusServiceUnavailable, "base illisible", nil)
		return
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	writePrometheus(w, points)
}

// metricPoint is one value of a measure for a set of attributes.
type metricPoint struct {
	Metric     string
	Attributes map[string]string
	Value      int
}

// sumPoints adds the values of a measure whose attributes match all of want.
func sumPoints(points []metricPoint, name string, want map[string]string) int {
	n := 0
next:
	for _, p := range points {
		if p.Metric != name {
			continue
		}
		for k, v := range want {
			if p.Attributes[k] != v {
				continue next
			}
		}
		n += p.Value
	}
	return n
}

// Periods of the dashboard.
const (
	period24h = "24h"
	period7d  = "7d"
)

func parsePeriod(s string) string {
	if s == period7d {
		return period7d
	}
	return period24h
}

// countedStates are the final states shown by the dashboard; cancelled is not.
var countedStates = []string{stateSent, stateRejected, stateUnknown, stateExpired}

// bucket is one bar of the histogram: an hour or a day, in local time.
type bucket struct {
	Start                 time.Time
	Sent, Failed, Expired int
}

// activity is what the dashboard shows for a period (data-model.md).
type activity struct {
	Period        string
	From, To      time.Time
	Finished      map[string]int
	Previous      map[string]int // nil when older than the retention
	Delta         map[string]int // nil when Previous is
	Pending       int
	Sending       int
	DLQ           int
	Buckets       []bucket
	RetainedSince time.Time
	Points        []metricPoint // finished in the period, queued and DLQ now
	// Received SMS in the period (013), when the reception is enabled;
	// ReceivedDelta is nil when the previous period is past inbox.retention.
	InboxEnabled  bool
	Received      int
	ReceivedDelta *int
}

// activity computes the dashboard of a period from the database, so that it
// counts like bsms queue does; loc is the time zone of the bars.
func (st *store) activity(period string, now time.Time, loc *time.Location) (activity, error) {
	period = parsePeriod(period)
	// The figures cover the same time as the bars: from the start of the
	// first one to now; the previous period has the same length.
	bs := buckets(period, now.In(loc))
	a := activity{Period: period, From: bs[0].Start, To: now, Finished: map[string]int{}, Buckets: bs}
	if st.retention > 0 {
		a.RetainedSince = now.Add(-st.retention)
	}
	prevFrom := a.From.Add(-a.To.Sub(a.From))
	if !prevFrom.Before(a.RetainedSince) {
		a.Previous = map[string]int{}
	}
	if err := st.finishedSince(prevFrom, func(state string, p priority, at time.Time) {
		if at.After(a.To) {
			return
		}
		if at.Before(a.From) {
			if a.Previous != nil && !at.Before(prevFrom) {
				a.Previous[state]++
			}
			return
		}
		a.Points = append(a.Points, metricPoint{metricFinished,
			map[string]string{attrQueue: st.queue, attrState: state, attrPriority: p.String()}, 1})
		for i := len(a.Buckets) - 1; i >= 0; i-- {
			if b := &a.Buckets[i]; !at.Before(b.Start) {
				switch state {
				case stateSent:
					b.Sent++
				case stateExpired:
					b.Expired++
				default:
					b.Failed++
				}
				break
			}
		}
	}); err != nil {
		return a, err
	}
	queued, err := st.queuedCounts()
	if err != nil {
		return a, err
	}
	a.Points = append(a.Points, queued...)
	dlq, err := st.dlqTotals()
	if err != nil {
		return a, err
	}
	for _, s := range []string{stateRejected, stateUnknown, stateExpired} {
		a.Points = append(a.Points, metricPoint{metricDLQ, map[string]string{attrQueue: st.queue, attrState: s}, dlq[s]})
	}

	for _, s := range countedStates {
		a.Finished[s] = sumPoints(a.Points, metricFinished, map[string]string{attrState: s})
	}
	a.Pending = sumPoints(a.Points, metricQueued, map[string]string{attrState: statePending})
	a.Sending = sumPoints(a.Points, metricQueued, map[string]string{attrState: stateSending})
	a.DLQ = sumPoints(a.Points, metricDLQ, nil)
	if err := st.receivedActivity(&a, prevFrom); err != nil {
		return a, err
	}
	if a.Previous != nil {
		a.Delta = map[string]int{}
		for _, s := range countedStates {
			a.Delta[s] = a.Finished[s] - a.Previous[s]
		}
	}
	return a, nil
}

func (st *store) receivedActivity(a *activity, prevFrom time.Time) error {
	c, err := st.inboxConfig()
	if err != nil || !c.Enabled {
		return err
	}
	a.InboxEnabled = true
	if a.Received, err = st.countReceived(a.From, a.To); err != nil {
		return err
	}
	if c.Retention != 0 && prevFrom.Before(a.To.Add(-c.Retention)) {
		return nil
	}
	prev, err := st.countReceived(prevFrom, a.From)
	if err != nil {
		return err
	}
	delta := a.Received - prev
	a.ReceivedDelta = &delta
	return nil
}

// buckets returns the empty bars of a period, oldest first: the 24 hours up
// to the current one, or the 7 days up to today.
func buckets(period string, now time.Time) []bucket {
	y, m, d := now.Date()
	if period == period7d {
		bs := make([]bucket, 7)
		for i := range bs {
			bs[i].Start = time.Date(y, m, d-6+i, 0, 0, 0, 0, now.Location())
		}
		return bs
	}
	hour := time.Date(y, m, d, now.Hour(), 0, 0, 0, now.Location())
	bs := make([]bucket, 24)
	for i := range bs {
		bs[i].Start = hour.Add(time.Duration(i-23) * time.Hour)
	}
	return bs
}

// finishedSince calls fn for each SMS of the queue finished since from, in a
// counted state.
func (st *store) finishedSince(from time.Time, fn func(state string, p priority, at time.Time)) error {
	rows, err := st.db.Query(`SELECT state, priority, finished_at FROM sms WHERE queue = ?
		AND state IN ('sent', 'rejected', 'unknown', 'expired') AND finished_at >= ?`, st.queue, ts(from))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var state, at string
		var p priority
		if err := rows.Scan(&state, &p, &at); err != nil {
			return err
		}
		t, err := parseTS(at)
		if err != nil {
			return err
		}
		fn(state, p, t.Time)
	}
	return rows.Err()
}

// queuedCounts returns the active SMS of the queue by state and priority.
func (st *store) queuedCounts() ([]metricPoint, error) {
	rows, err := st.db.Query(`SELECT state, priority, count(*) FROM sms WHERE queue = ?
		AND state IN ('pending', 'sending') GROUP BY state, priority`, st.queue)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var points []metricPoint
	for rows.Next() {
		var state string
		var p priority
		var n int
		if err := rows.Scan(&state, &p, &n); err != nil {
			return nil, err
		}
		points = append(points, metricPoint{metricQueued,
			map[string]string{attrQueue: st.queue, attrState: state, attrPriority: p.String()}, n})
	}
	return points, rows.Err()
}
