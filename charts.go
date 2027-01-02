package main

import (
	"math"
	"strconv"
	"strings"
)

// Geometry of the charts of the dashboard, in SVG units (research R1): pure
// functions whose results the templates draw, without HTML built by hand.

// Size of the time series and of the sparklines of the panels.
const (
	seriesW, seriesH = 720.0, 180.0
	seriesAxis       = 20.0 // room for the ticks under the plot
	sparkW, sparkH   = 120.0, 28.0
)

// series is one curve: Line is the points of its polyline, Area the path
// of the fill under it.
type series struct {
	Name, Class string
	Points      []int
	Line, Area  string
}

// tick is a graduation of the time axis.
type tick struct {
	X     float64
	Label string
}

// hit is the hover and focus zone of an interval, titled with its values.
type hit struct {
	X, W  float64
	Title string
}

// timeSeries is the chart of a period: curves on the same scale.
type timeSeries struct {
	Series []series
	Ticks  []tick
	Hits   []hit
	Max    int // highest value, the top of the scale; 0 = nothing to show
}

// Empty tells whether the period has no value at all.
func (t timeSeries) Empty() bool { return t.Max == 0 }

// newTimeSeries lays out the curves of n intervals; labels[i] is the tick of
// interval i ("" for none) and titles[i] its hover title.
func newTimeSeries(curves []series, labels, titles []string) timeSeries {
	t := timeSeries{Series: curves}
	n := len(labels)
	for _, s := range curves {
		for _, v := range s.Points {
			t.Max = max(t.Max, v)
		}
	}
	plot := seriesH - seriesAxis
	x := func(i int) float64 {
		if n < 2 {
			return seriesW / 2
		}
		return float64(i) * seriesW / float64(n-1)
	}
	for i := range t.Series {
		t.Series[i].Line, t.Series[i].Area = curve(t.Series[i].Points, x, plot, max(t.Max, 1))
	}
	w := seriesW / float64(max(n, 1))
	for i, l := range labels {
		if l != "" {
			t.Ticks = append(t.Ticks, tick{round1(x(i)), l})
		}
		t.Hits = append(t.Hits, hit{round1(max(x(i)-w/2, 0)), round1(w), titles[i]})
	}
	return t
}

// sparkline is the polyline of a panel's values, scaled on their highest.
func sparkline(values []int) string {
	if len(values) == 0 {
		return ""
	}
	top := 1
	for _, v := range values {
		top = max(top, v)
	}
	x := func(i int) float64 {
		if len(values) < 2 {
			return sparkW / 2
		}
		return float64(i) * sparkW / float64(len(values)-1)
	}
	line, _ := curve(values, x, sparkH-2, top)
	return line
}

// curve returns the polyline points of values and the closed path under
// them, over a plot of height h whose top is the value top.
func curve(values []int, x func(int) float64, h float64, top int) (line, area string) {
	if len(values) == 0 {
		return "", ""
	}
	var l, a strings.Builder
	for i, v := range values {
		px, py := num(x(i)), num(h+1-float64(v)*h/float64(top))
		if i > 0 {
			l.WriteByte(' ')
		}
		l.WriteString(px + "," + py)
		if i == 0 {
			a.WriteString("M" + px + "," + num(h+1))
		}
		a.WriteString(" L" + px + "," + py)
	}
	a.WriteString(" L" + num(x(len(values)-1)) + "," + num(h+1) + " Z")
	return l.String(), a.String()
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }

// num writes a coordinate rounded to one decimal.
func num(f float64) string { return strconv.FormatFloat(round1(f), 'f', -1, 64) }
