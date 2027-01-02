package main

import (
	"strings"
	"testing"
)

func TestTimeSeries(t *testing.T) {
	ts := newTimeSeries([]series{
		{Name: "envoyés", Class: "sent", Points: []int{0, 4, 2}},
		{Name: "échecs", Class: "failed", Points: []int{0, 0, 1}},
	}, []string{"10:00", "", "10:02"}, []string{"a", "b", "c"})
	if ts.Max != 4 || ts.Empty() {
		t.Fatalf("échelle %d", ts.Max)
	}
	// Plot of 160 (180 - 20 for the ticks), from y=161 (0) to y=1 (the top).
	if got := ts.Series[0].Line; got != "0,161 360,1 720,81" {
		t.Errorf("courbe %q", got)
	}
	if got := ts.Series[0].Area; got != "M0,161 L0,161 L360,1 L720,81 L720,161 Z" {
		t.Errorf("aire %q", got)
	}
	if got := ts.Series[1].Line; got != "0,161 360,161 720,121" {
		t.Errorf("même échelle pour toutes les courbes : %q", got)
	}
	if len(ts.Ticks) != 2 || ts.Ticks[1] != (tick{720, "10:02"}) {
		t.Errorf("graduations %+v", ts.Ticks)
	}
	if len(ts.Hits) != 3 || ts.Hits[0] != (hit{0, 240, "a"}) || ts.Hits[1] != (hit{240, 240, "b"}) {
		t.Errorf("zones %+v", ts.Hits)
	}

	empty := newTimeSeries([]series{{Points: []int{0, 0}}}, []string{"", ""}, []string{"", ""})
	if !empty.Empty() || empty.Series[0].Line != "0,161 720,161" {
		t.Errorf("vide : %+v", empty)
	}
	// 300 seconds: one decimal at most.
	pts := make([]int, 300)
	pts[1] = 3
	many := newTimeSeries([]series{{Points: pts}}, make([]string, 300), make([]string, 300))
	if !strings.HasPrefix(many.Series[0].Line, "0,161 2.4,1 4.8,161") {
		t.Errorf("300 points : %q", many.Series[0].Line[:40])
	}
}

func TestSparkline(t *testing.T) {
	if got := sparkline([]int{0, 2, 1}); got != "0,27 60,1 120,14" {
		t.Errorf("sparkline %q", got)
	}
	if got := sparkline([]int{0, 0}); got != "0,27 120,27" {
		t.Errorf("toute à 0 : %q", got)
	}
	if sparkline(nil) != "" {
		t.Error("sans valeur")
	}
}
