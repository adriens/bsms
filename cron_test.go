package main

import (
	"testing"
	"time"
)

func TestParseSchedule(t *testing.T) {
	for _, s := range []string{"", "0 */3 * * *", "0 2 * * *", "30 1 * * 1-5", "*/15 * * * *", "0,30 8-18/2 1,15 */2 7",
		"@hourly", "@DAILY", "@weekly", "off", "OFF", " 5 4 * * * "} {
		if _, err := parseSchedule(s); err != nil {
			t.Errorf("%q : %v", s, err)
		}
	}
	for _, s := range []string{"toutes les 3h", "0 */3 * *", "0 */3 * * * *", "60 * * * *", "0 24 * * *", "0 0 0 * *",
		"0 0 * 13 *", "0 0 * * 8", "0 */0 * * *", "5-1 * * * *", "a * * * *", "1- * * * *", "*/ * * * *", "@yearly", ",1 * * * *"} {
		if _, err := parseSchedule(s); err == nil {
			t.Errorf("%q accepté", s)
		}
	}
}

func TestSchedulePrev(t *testing.T) {
	noumea := time.FixedZone("NCT", 11*3600)
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Skip(err)
	}
	at := func(loc *time.Location, s string) time.Time {
		t.Helper()
		v, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct {
		expr     string
		loc      *time.Location
		now, res string
	}{
		{"", noumea, "2027-01-02 20:14", "2027-01-02 18:00"},
		{"", noumea, "2027-01-02 21:00", "2027-01-02 21:00"},
		{"", noumea, "2027-01-01 01:59", "2027-01-01 00:00"},
		{"", noumea, "2026-12-31 23:59", "2026-12-31 21:00"},
		{"0 2 * * *", noumea, "2027-01-02 01:00", "2027-01-01 02:00"},
		{"30 1 * * 1-5", noumea, "2027-01-03 12:00", "2027-01-01 01:30"}, // Sunday → Friday
		{"0 0 * * 7", noumea, "2027-01-02 12:00", "2026-12-27 00:00"},    // 7 = Sunday
		{"0 0 31 * *", noumea, "2027-03-15 00:00", "2027-01-31 00:00"},   // no 31 in February
		{"0 0 29 2 *", noumea, "2027-06-01 00:00", "2024-02-29 00:00"},   // leap year
		{"0 0 13 * 5", noumea, "2027-01-10 00:00", "2027-01-08 00:00"},   // 13th or Friday
		{"@weekly", noumea, "2027-01-02 12:00", "2026-12-27 00:00"},
		{"0 2 * * *", paris, "2027-03-28 12:00", "2027-03-27 02:00"},  // 2 h does not exist that day
		{"30 2 * * *", paris, "2027-10-31 04:00", "2027-10-31 02:30"}, // 2 h 30 twice that day
		{"0 */3 * * *", paris, "2027-03-28 04:10", "2027-03-28 03:00"},
	} {
		sc, err := parseSchedule(c.expr)
		if err != nil {
			t.Fatal(err)
		}
		got, ok := sc.prev(at(c.loc, c.now))
		if !ok || got.Format("2006-01-02 15:04") != c.res || got.Location() != c.loc {
			t.Errorf("%q à %s : %v, %v ; attendu %s", c.expr, c.now, got, ok, c.res)
		}
	}
	sc, _ := parseSchedule("0 0 30 2 *") // never
	if _, ok := sc.prev(at(noumea, "2027-01-02 00:00")); ok {
		t.Error("30 février trouvé")
	}
	sc, _ = parseSchedule("off")
	if _, ok := sc.prev(at(noumea, "2027-01-02 00:00")); ok {
		t.Error("off planifie")
	}
}
