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
	attrPhase    = "bsms.sender.phase"

	metricFinished  = "bsms.sms.finished"
	metricQueued    = "bsms.sms.queued"
	metricDLQ       = "bsms.sms.dlq"
	metricRetryIn   = "bsms.sender.retry_in"
	metricReceived  = "bsms.inbox.received"
	metricPhoneSent = "bsms.phone.sent"
	metricSender    = "bsms.sender.state"
	metricSignal    = "bsms.phone.signal"
	metricBattery   = "bsms.phone.battery"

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
	{metricSender, "gauge", "{state}", "état de l'envoi : 1 pour la phase actuelle (active, paused, waiting, unreachable, off), 0 sinon",
		[]string{attrQueue, attrPhase}},
	{metricSignal, "gauge", "{bar}", "force du signal mobile lue sur le téléphone, de 0 à 5 ; absente tant qu'elle n'est pas lue", nil},
	{metricBattery, "gauge", "%", "charge de la batterie du téléphone ; absente tant qu'elle n'est pas lue", nil},
	{metricReceived, "counter", "{sms}", "SMS reçus enregistrés dans la boîte de réception", nil},
	{metricPhoneSent, "counter", "{sms}", "SMS envoyés depuis le téléphone lui-même, relevés par bsms", nil},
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
	for _, m := range []string{metricReceived, metricPhoneSent} {
		if !slices.ContainsFunc(points, func(p metricPoint) bool { return p.Metric == m }) {
			points = append(points, metricPoint{Metric: m})
		}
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
	case "%":
		n += "_percent"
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
	points = append(points, s.phonePoints()...)
	return append(points, s.st.storagePoints()...), nil
}

// Phases of the sender as /metrics and the Téléphone row name them.
var senderPhases = []string{"active", "paused", "waiting", "unreachable", "off"}

// senderPhase groups the phases of live.go in those of senderPhases.
func senderPhase(p livePhase) string {
	switch p {
	case phasePausing:
		return "paused"
	case phaseWaiting:
		return "waiting"
	case phaseRetrying:
		return "unreachable"
	case phaseDisabled, phaseStopping:
		return "off"
	}
	return "active"
}

// phoneReading is the last reading of the network, nil when unknown: no
// reader, reading disabled or nothing read yet. The operator is left out.
func (s *apiServer) phoneReading() *networkState {
	if s.network == nil {
		return nil
	}
	h := s.network.health()
	if !h.Enabled || h.State == nil {
		return nil
	}
	n := *h.State
	n.Operator = ""
	return &n
}

// phonePoints are the state of the sender and the last reading of the phone
// (research R13), the same as the Téléphone row of the dashboard.
func (s *apiServer) phonePoints() []metricPoint {
	current := senderPhase(s.serviceState().Phase)
	var points []metricPoint
	for _, p := range senderPhases {
		v := 0
		if p == current {
			v = 1
		}
		points = append(points, metricPoint{metricSender, map[string]string{attrQueue: s.st.queue, attrPhase: p}, v})
	}
	if n := s.phoneReading(); n != nil {
		points = append(points, metricPoint{metricSignal, nil, n.Signal})
		if n.Battery != nil {
			points = append(points, metricPoint{metricBattery, nil, *n.Battery})
		}
	}
	return points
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

// period is a span of the dashboard, cut in Count intervals of Step, the
// last one holding now (research R4).
type period struct {
	Name  string
	Step  time.Duration
	Count int
	Label string
}

const (
	period24h = "24h"
	period7d  = "7d"
)

// periods are the spans of the dashboard selector, shortest first.
var periods = []period{
	{"5m", time.Second, 300, "5 min"},
	{"15m", time.Minute, 15, "15 min"},
	{"1h", time.Minute, 60, "1 h"},
	{"6h", 10 * time.Minute, 36, "6 h"},
	{period24h, time.Hour, 24, "24 h"},
	{period7d, 6 * time.Hour, 28, "7 j"},
}

// parsePeriod returns the period named s, 24h when unknown.
func parsePeriod(s string) period {
	for _, p := range periods {
		if p.Name == s {
			return p
		}
	}
	return parsePeriod(period24h)
}

// starts returns the start of each interval, oldest first, aligned on the
// wall clock of now's location: on the second, the minute, a multiple of 10
// minutes, the hour, or 0, 6, 12 and 18 h whatever the daylight saving time.
func (p period) starts(now time.Time) []time.Time {
	y, m, d := now.Date()
	out := make([]time.Time, p.Count)
	if p.Step >= 6*time.Hour {
		h := now.Hour() - now.Hour()%6
		for i := range out {
			out[i] = time.Date(y, m, d, h-(p.Count-1-i)*6, 0, 0, 0, now.Location())
		}
		return out
	}
	last := time.Date(y, m, d, now.Hour(), 0, 0, 0, now.Location())
	switch {
	case p.Step < time.Minute:
		last = now.Truncate(p.Step)
	case p.Step < time.Hour:
		step := int(p.Step / time.Minute)
		last = time.Date(y, m, d, now.Hour(), now.Minute()-now.Minute()%step, 0, 0, now.Location())
	}
	for i := range out {
		out[i] = last.Add(-time.Duration(p.Count-1-i) * p.Step)
	}
	return out
}

// grain is the time unit of the counts of p: the second of fact_message for
// the live period, the minute of agg_message_minute otherwise (research R13).
func (p period) grain() time.Duration {
	if p.Step < time.Minute {
		return time.Second
	}
	return time.Minute
}

// previous returns the start of the previous period: as many whole grains
// before from as from to now, the current one included.
func previous(from, now time.Time, grain time.Duration) time.Time {
	return from.Add(-now.Truncate(grain).Add(grain).Sub(from))
}

// countedStates are the final states shown by the dashboard; cancelled is not.
var countedStates = []string{stateSent, stateRejected, stateUnknown, stateExpired}

// bucket is one interval of a period, in local time.
type bucket struct {
	Start                            time.Time
	Sent, Rejected, Unknown, Expired int
	Received                         int
	Queued                           int // SMS in the queue at the end of the interval, or now
}

// Failed is the series of the SMS the phone did not accept.
func (b bucket) Failed() int { return b.Rejected + b.Unknown }

// activity is what the dashboard shows for a period (data-model.md).
type activity struct {
	Period        period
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
func (st *store) activity(name string, now time.Time, loc *time.Location) (activity, error) {
	p := parsePeriod(name)
	// The figures cover the same time as the intervals: from the start of
	// the first one to now; the previous period has the same length.
	starts := p.starts(now.In(loc))
	bs := make([]bucket, len(starts))
	for i, t := range starts {
		bs[i].Start = t
	}
	a := activity{Period: p, From: bs[0].Start, To: now, Finished: map[string]int{}, Buckets: bs}
	if st.retention > 0 {
		a.RetainedSince = now.Add(-st.retention)
	}
	prevFrom := previous(a.From, now, p.grain())
	if !prevFrom.Before(a.RetainedSince) {
		a.Previous = map[string]int{}
	}
	finished := map[[2]string]int{}
	if err := st.counts(a.Period.grain(), prevFrom, now, func(m minuteCount) {
		if m.Direction != "out" {
			return
		}
		if m.At.Before(a.From) {
			if a.Previous != nil {
				a.Previous[m.State] += m.Messages
			}
			return
		}
		finished[[2]string{m.State, m.Priority}] += m.Messages
		b := a.bucket(m.At)
		switch m.State {
		case stateSent:
			b.Sent += m.Messages
		case stateRejected:
			b.Rejected += m.Messages
		case stateUnknown:
			b.Unknown += m.Messages
		case stateExpired:
			b.Expired += m.Messages
		}
	}); err != nil {
		return a, err
	}
	for k, n := range finished {
		a.Points = append(a.Points, metricPoint{metricFinished,
			map[string]string{attrQueue: st.queue, attrState: k[0], attrPriority: k[1]}, n})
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
	if err := st.receivedActivity(&a, prevFrom, now); err != nil {
		return a, err
	}
	if err := st.queueDepth(&a); err != nil {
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

// bucket returns the interval holding t (the first one if t is before it).
func (a *activity) bucket(t time.Time) *bucket { return &a.Buckets[a.index(t)] }

func (a *activity) index(t time.Time) int {
	for i := len(a.Buckets) - 1; i > 0; i-- {
		if !t.Before(a.Buckets[i].Start) {
			return i
		}
	}
	return 0
}

func (st *store) receivedActivity(a *activity, prevFrom, now time.Time) error {
	c, err := st.inboxConfig()
	if err != nil || !c.Enabled {
		return err
	}
	a.InboxEnabled = true
	keepPrev := c.Retention == 0 || !prevFrom.Before(a.To.Add(-c.Retention))
	prev := 0
	if err := st.counts(a.Period.grain(), prevFrom, now, func(m minuteCount) {
		switch {
		case m.Direction != "in":
		case m.At.Before(a.From):
			prev += m.Messages
		default:
			a.Received += m.Messages
			a.bucket(m.At).Received += m.Messages
		}
	}); err != nil {
		return err
	}
	if keepPrev {
		delta := a.Received - prev
		a.ReceivedDelta = &delta
	}
	return nil
}

// queueDepth fills Queued: each entry and exit of the period up to the end
// of each interval, from agg_queue_minute, the depth before the period being
// the current one (pending + sending) minus these moves (research R5). The live period reads the seconds of fact_message after the
// minute of its start: an SMS that entered or left since has at_utc there.
func (st *store) queueDepth(a *activity) error {
	const minute = "2006-01-02T15:04:00Z"
	since := a.From.UTC().Truncate(time.Minute)
	// The depth is walked back from the current one, so that only the rows
	// of the period are read (SC-004).
	var now int
	if err := st.db.QueryRow(`SELECT count(*) FROM sms WHERE queue = ? AND state IN ('pending', 'sending')`,
		st.queue).Scan(&now); err != nil {
		return err
	}
	base := 0
	moves := make([]int, len(a.Buckets))
	move := func(t time.Time, n int) {
		if t.Before(a.From) {
			base += n
			return
		}
		moves[a.index(t)] += n
	}
	if a.Period.grain() == time.Minute {
		rows, err := st.db.Query(`SELECT minute_utc, sum(enqueued - finished) FROM agg_queue_minute
			WHERE queue = ? AND minute_utc >= ? GROUP BY 1`, st.queue, since.Format(minute))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var at string
			var n int
			if err := rows.Scan(&at, &n); err != nil {
				return err
			}
			t, err := time.Parse(minute, at)
			if err != nil {
				return err
			}
			move(t, n)
		}
		if err := rows.Err(); err != nil {
			return err
		}
	} else {
		const second = "2006-01-02 15:04:05"
		rows, err := st.db.Query(`SELECT enqueued_utc, coalesce(finished_utc, '') FROM fact_message
			WHERE at_utc >= ? AND direction = 'out' AND queue = ?`, since.Format(second), st.queue)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var in, out string
			if err := rows.Scan(&in, &out); err != nil {
				return err
			}
			for i, at := range []string{in, out} {
				if at == "" {
					continue
				}
				t, err := time.Parse(second, at)
				if err != nil {
					return err
				}
				if !t.Before(since) {
					move(t, 1-2*i)
				}
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	moved := base
	for _, n := range moves {
		moved += n
	}
	base += now - moved
	for i := range a.Buckets {
		base += moves[i]
		a.Buckets[i].Queued = base
	}
	return nil
}

// minuteCount is a count of a grain, summed over queue and origin.
type minuteCount struct {
	At                         time.Time
	Direction, State, Priority string
	Messages                   int
}

// counts calls fn for each grain from from to now, SMS finished in a counted
// state of the queue or received: minutes of agg_message_minute (research
// R12), or seconds of fact_message for the live period (research R13).
func (st *store) counts(grain time.Duration, from, now time.Time, fn func(minuteCount)) error {
	q, layout := `SELECT minute_utc, direction, state, coalesce(priority, ''), sum(messages)
		FROM agg_message_minute
		WHERE minute_utc >= ? AND minute_utc <= ?`, "2006-01-02T15:04:00Z"
	if grain < time.Minute {
		q, layout = `SELECT at_utc, direction, state, coalesce(priority, ''), count(*)
		FROM fact_message
		WHERE at_utc >= ? AND at_utc <= ?`, "2006-01-02 15:04:05"
	}
	rows, err := st.db.Query(q+`
			AND (direction = 'in' OR (queue = ? AND state IN ('sent', 'rejected', 'unknown', 'expired')))
		GROUP BY 1, 2, 3, 4`, from.UTC().Format(layout), now.UTC().Format(layout), st.queue)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var m minuteCount
		var at string
		if err := rows.Scan(&at, &m.Direction, &m.State, &m.Priority, &m.Messages); err != nil {
			return err
		}
		if m.At, err = time.Parse(layout, at); err != nil {
			return err
		}
		fn(m)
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
