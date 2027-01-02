package main

import (
	"strconv"
	"strings"
	"time"
)

// backup.schedule: when bsms serve copies the database (029 research R1).
const (
	backupScheduleS       = "backup.schedule"
	defaultBackupSchedule = "0 */3 * * *"
)

// schedule is a 5-field cron expression: each field is the set of its
// allowed values, as bits. off schedules nothing.
type schedule struct {
	off                          bool
	minute, hour, dom, month     uint64
	dow                          uint64 // 0 = Sunday
	domRestricted, dowRestricted bool
}

var scheduleShortcuts = map[string]string{
	"@hourly": "0 * * * *",
	"@daily":  "0 0 * * *",
	"@weekly": "0 0 * * 0",
}

// parseSchedule reads backup.schedule: 5 cron fields (*, n, a-b, */n,
// a-b/n, lists), @hourly, @daily, @weekly or off; empty is the default.
func parseSchedule(s string) (schedule, error) {
	expr := strings.TrimSpace(s)
	switch {
	case expr == "":
		expr = defaultBackupSchedule
	case strings.EqualFold(expr, "off"):
		return schedule{off: true}, nil
	}
	if e, ok := scheduleShortcuts[strings.ToLower(expr)]; ok {
		expr = e
	}
	invalid := func() (schedule, error) {
		return schedule{}, usagef("calendrier de sauvegarde invalide : %q (5 champs cron : minute heure jour mois "+
			"jour-semaine, ou @hourly, @daily, @weekly, off ; ex. \"0 */3 * * *\" toutes les 3 h, "+
			"\"0 2 * * *\" chaque jour à 2 h)", s)
	}
	f := strings.Fields(expr)
	if len(f) != 5 {
		return invalid()
	}
	var sc schedule
	var ok bool
	if sc.minute, ok = cronField(f[0], 0, 59); !ok {
		return invalid()
	}
	if sc.hour, ok = cronField(f[1], 0, 23); !ok {
		return invalid()
	}
	if sc.dom, ok = cronField(f[2], 1, 31); !ok {
		return invalid()
	}
	if sc.month, ok = cronField(f[3], 1, 12); !ok {
		return invalid()
	}
	if sc.dow, ok = cronField(f[4], 0, 7); !ok {
		return invalid()
	}
	if sc.dow&(1<<7) != 0 { // 7 is Sunday too
		sc.dow |= 1
	}
	sc.domRestricted, sc.dowRestricted = f[2] != "*", f[4] != "*"
	return sc, nil
}

// cronField reads one field: a comma list of *, n, a-b, optionally /step.
func cronField(s string, lo, hi int) (uint64, bool) {
	var bits uint64
	for _, part := range strings.Split(s, ",") {
		rng, stepS, hasStep := strings.Cut(part, "/")
		step := 1
		if hasStep {
			n, err := strconv.Atoi(stepS)
			if err != nil || n < 1 || n > hi-lo+1 {
				return 0, false
			}
			step = n
		}
		a, b := lo, hi
		if rng != "*" {
			from, to, isRange := strings.Cut(rng, "-")
			var err error
			if a, err = strconv.Atoi(from); err != nil {
				return 0, false
			}
			b = a
			if isRange {
				if b, err = strconv.Atoi(to); err != nil {
					return 0, false
				}
			} else if hasStep {
				b = hi // n/step: from n to the end, as Vixie cron
			}
		}
		if a < lo || b > hi || a > b {
			return 0, false
		}
		for v := a; v <= b; v += step {
			bits |= 1 << v
		}
	}
	return bits, true
}

func (sc schedule) dayMatches(t time.Time) bool {
	dom, dow := sc.dom&(1<<t.Day()) != 0, sc.dow&(1<<int(t.Weekday())) != 0
	if sc.domRestricted && sc.dowRestricted {
		return dom || dow // cron: either day matches
	}
	return dom && dow
}

// prev is the latest slot at or before t, in the location of t; false if
// there is none in the last 5 years (or the schedule is off).
func (sc schedule) prev(t time.Time) (time.Time, bool) {
	if sc.off {
		return time.Time{}, false
	}
	limit := t.AddDate(-5, 0, 0)
	loc := t.Location()
	t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, loc)
	for !t.Before(limit) {
		var next time.Time
		switch {
		case sc.month&(1<<int(t.Month())) == 0:
			next = time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, loc).Add(-time.Minute)
		case !sc.dayMatches(t):
			next = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc).Add(-time.Minute)
		case sc.hour&(1<<t.Hour()) == 0:
			next = time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, loc).Add(-time.Minute)
		case sc.minute&(1<<t.Minute()) == 0:
			next = t.Add(-time.Minute)
		default:
			return t, true
		}
		if !next.Before(t) { // changes of time: always go back
			next = t.Add(-time.Minute)
		}
		t = next
	}
	return time.Time{}, false
}
