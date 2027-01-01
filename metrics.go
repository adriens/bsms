package main

import "time"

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
	a := activity{Period: period, From: bs[0].Start, To: now, RetainedSince: now.Add(-st.retention),
		Finished: map[string]int{}, Buckets: bs}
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
