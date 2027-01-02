package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html/template"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// uiTemplates are the page sets: each page is the layout plus its own files.
var uiTemplates = map[string]*template.Template{
	"index":     parsePage("index.html"),
	"dashboard": parsePage("dashboard.html", "live.html"),
	"notfound":  parsePage("notfound.html"),
}

func parsePage(files ...string) *template.Template {
	return template.Must(template.New("layout.html").Funcs(template.FuncMap{
		"signed": func(n int) string {
			if n > 0 {
				return fmt.Sprintf("+%d", n)
			}
			return fmt.Sprint(n)
		},
	}).ParseFS(uiFS, append([]string{"layout.html"}, files...)...))
}

// securityHeaders forbid everything the pages do not need: no other origin,
// no inline script nor style, no frame (research R10).
func securityHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
}

// docsHeaders lock the API documentation (Redoc, Swagger UI) to bsms
// itself: both inject styles and Redoc searches in a blob worker, but nothing
// may reach another origin.
func docsHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; worker-src 'self' blob:; connect-src 'self'; font-src 'self' data:; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
}

// pageData is what the layout needs, around the data of the page.
type pageData struct {
	Title      string
	Version    string
	Repo       string
	Simulation bool // bsms demo: banner and "[démo]" title (011)
	Masked     bool // masked display: badge in the header (014)
	Data       any
}

// pageMode is how the pages are shown: simulation (bsms demo), masked.
type pageMode struct{ simulation, masked bool }

func renderPage(w http.ResponseWriter, status int, page, title string, mode pageMode, data any) {
	var buf bytes.Buffer
	err := uiTemplates[page].Execute(&buf, pageData{title, displayVersion(version), repoURL, mode.simulation, mode.masked, data})
	if err != nil {
		apiError(w, http.StatusInternalServerError, "page illisible", nil)
		return
	}
	securityHeaders(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(buf.Bytes())
}

// fingerprint identifies the content of a fragment (research R3).
func fingerprint(html []byte) string {
	sum := sha256.Sum256(html)
	return hex.EncodeToString(sum[:8])
}

// pollZone is a zone that reloads itself every 2 s, with the fingerprint of
// its content in its URL, so that the server answers 204 when nothing changed.
type pollZone struct {
	ID, URL string
	Body    template.HTML
}

// zone renders the body of a zone and wraps it; v is its fingerprint.
func zone(page, body, id, path string, query url.Values, data any) (pollZone, string, error) {
	var buf bytes.Buffer
	if err := uiTemplates[page].ExecuteTemplate(&buf, body, data); err != nil {
		return pollZone{}, "", err
	}
	v := fingerprint(buf.Bytes())
	if query == nil {
		query = url.Values{}
	}
	query.Set("v", v)
	return pollZone{id, path + "?" + query.Encode(), template.HTML(buf.String())}, v, nil
}

// serveFragment answers a poll: 204 without body when the client already
// has the content, the zone otherwise.
func serveFragment(w http.ResponseWriter, r *http.Request, page string, z pollZone, v string) {
	securityHeaders(w)
	if r.URL.Query().Get("v") == v {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var buf bytes.Buffer
	if err := uiTemplates[page].ExecuteTemplate(&buf, "zone", z); err != nil {
		apiError(w, http.StatusInternalServerError, "fragment illisible", nil)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(buf.Bytes())
}

func (s *apiServer) location() *time.Location {
	if s.loc != nil {
		return s.loc
	}
	return time.Local
}

// homeData is all the home page shows: the same as /health (FR-002).
type homeData struct {
	State   serviceState
	Label   string
	Pending int
	Status  pollZone
}

func (s *apiServer) home(w http.ResponseWriter, r *http.Request) {
	state := s.serviceState()
	d := homeData{State: state, Label: state.Label(time.Now())}
	var err error
	if d.Pending, _, err = s.st.countActive(); err != nil {
		apiError(w, http.StatusServiceUnavailable, "base illisible", nil)
		return
	}
	z, v, err := zone("index", "status", "status", "/", url.Values{"part": {"status"}}, d)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "page illisible", nil)
		return
	}
	if r.URL.Query().Get("part") == "status" {
		serveFragment(w, r, "index", z, v)
		return
	}
	d.Status = z
	renderPage(w, http.StatusOK, "index", "bsms", s.mode(), d)
}

// htmlNotFound serves a page with a way back to the home page to the browsers,
// for the addresses that match no route; the API keeps its answers.
func htmlNotFound(mux *http.ServeMux, mode pageMode) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := mux.Handler(r); pattern != "" || !strings.Contains(r.Header.Get("Accept"), "text/html") {
			mux.ServeHTTP(w, r)
			return
		}
		mux.ServeHTTP(&notFoundWriter{ResponseWriter: w, mode: mode}, r)
	})
}

// notFoundWriter replaces a 404 by the HTML page, and lets the rest through
// (redirects, 405).
type notFoundWriter struct {
	http.ResponseWriter
	replaced bool
	mode     pageMode
}

func (w *notFoundWriter) WriteHeader(code int) {
	if code != http.StatusNotFound {
		w.ResponseWriter.WriteHeader(code)
		return
	}
	w.replaced = true
	h := w.Header()
	h.Del("Content-Type")
	h.Del("Content-Length")
	h.Del("X-Content-Type-Options")
	renderPage(w.ResponseWriter, http.StatusNotFound, "notfound", "Page introuvable", w.mode, nil)
}

func (w *notFoundWriter) Write(b []byte) (int, error) {
	if w.replaced {
		return len(b), nil
	}
	return w.ResponseWriter.Write(b)
}

// serveUI serves the static files of the pages, not their templates.
func serveUI(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/ui/")
	if name == "" || strings.Contains(name, "/") || strings.HasSuffix(name, ".html") {
		apiError(w, http.StatusNotFound, "fichier introuvable", nil)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.StripPrefix("/ui/", http.FileServerFS(uiFS)).ServeHTTP(w, r)
}

// prefersJSON tells whether the first type accepted is JSON.
func prefersJSON(r *http.Request) bool {
	first, _, _ := strings.Cut(r.Header.Get("Accept"), ",")
	t, _, err := mime.ParseMediaType(strings.TrimSpace(first))
	return err == nil && t == "application/json"
}

// Shown rows of the dashboard.
const maxQueueRows = 100

// queueRow is an active SMS as the dashboard shows it: no number, no text.
type queueRow struct {
	Rank     int
	ID       int64
	Priority string
	State    string
	Age      string
	Deadline string
}

// feedItem is an event as the dashboard shows it.
// feedSize is the number of events of the activity feed.
const feedSize = 50

type feedItem struct {
	Time, Level, Symbol, Label, SMS, Cause, Source string
}

// card is one of the figures of the dashboard; Text replaces Value.
type card struct {
	Label, Class string
	Value        int
	Delta        int
	HasDelta     bool
	Text         string
}

// bar is one bar of the histogram, in SVG units.
type bar struct {
	X, W                             float64
	SentY, SentH, FailY, FailH       float64
	ExpY, ExpH                       float64
	Title, Tick                      string
	Sent, Failed, Expired, TickShown int
}

type dashboardData struct {
	Period    string
	Periods   []periodLink
	State     serviceState
	Label     string
	Cards     []card
	Retention string // set when the previous period is past the retention
	Rows      []queueRow
	Total     int
	Bars      []bar
	Empty     bool // no activity in the period
	Feed      []feedItem
	Live      pollZone
}

// receivedCard counts the SMS received in the period, never who sent them
// nor what (FR-012b).
func receivedCard(a activity) card {
	c := card{Label: "SMS reçus", Class: "received", Value: a.Received}
	switch {
	case !a.InboxEnabled:
		c.Text = "réception désactivée"
	case a.ReceivedDelta != nil:
		c.Delta, c.HasDelta = *a.ReceivedDelta, true
	}
	return c
}

type periodLink struct {
	Value, Label string
	Current      bool
}

const (
	chartW, chartH = 720.0, 160.0
)

func (s *apiServer) dashboardData(period string, now time.Time) (dashboardData, activity, error) {
	loc := s.location()
	a, err := s.st.activity(period, now, loc)
	if err != nil {
		return dashboardData{}, a, err
	}
	d := dashboardData{Period: a.Period.Name, State: s.serviceState()}
	d.Label = d.State.Label(time.Now())
	for _, p := range []periodLink{{period24h, "24 heures", false}, {period7d, "7 jours", false}} {
		p.Current = p.Value == a.Period.Name
		d.Periods = append(d.Periods, p)
	}
	finished := func(label, class, state string) card {
		return card{label, class, a.Finished[state], a.Delta[state], a.Delta != nil, ""}
	}
	d.Cards = []card{
		finished("Envoyés", "sent", stateSent),
		finished("Rejetés", "failed", stateRejected),
		finished("Résultat inconnu", "failed", stateUnknown),
		finished("Expirés", "expired", stateExpired),
		{Label: "En file", Class: "queued", Value: a.Pending + a.Sending},
		{Label: "En DLQ", Class: "dlq", Value: a.DLQ},
		receivedCard(a),
	}
	if a.Delta == nil {
		d.Retention = a.RetainedSince.In(loc).Format("02/01/2006 15:04")
	}

	sms, total, err := s.st.queueView(viewQueue, "", 0)
	if err != nil {
		return d, a, err
	}
	d.Total = total
	for i, m := range sms[:min(len(sms), maxQueueRows)] {
		d.Rows = append(d.Rows, queueRow{i + 1, m.ID, m.Priority.String(), stateLabels[m.State],
			ageText(now.Sub(m.EnqueuedAt.Time)), m.Deadline.In(loc).Format("02/01 15:04")})
	}

	d.Bars, d.Empty = bars(a, loc)
	feed, err := s.st.events(eventFilter{Limit: feedSize})
	if err != nil {
		return d, a, err
	}
	for _, e := range feed {
		f := feedItem{Level: eventLevelName(e.Event), Symbol: eventSymbol(e.Event), Label: eventTitle(e.Event),
			Cause: e.Cause}
		if s.masked {
			f.Cause = scrubNumbers(f.Cause)
		}
		if e.Source != sourceServe {
			f.Source = sourceLabel(e.Source)
		}
		f.Time = e.Time.In(loc).Format("15:04:05")
		if y, m, dd := e.Time.In(loc).Date(); time.Date(y, m, dd, 0, 0, 0, 0, loc) != startOfDay(now.In(loc)) {
			f.Time = e.Time.In(loc).Format("02/01 15:04")
		}
		f.SMS = eventSubject(e)
		if e.RetryIn != "" {
			f.Cause = strings.TrimSpace(f.Cause + " (nouvel essai dans " + e.RetryIn + ")")
		}
		d.Feed = append(d.Feed, f)
	}
	return d, a, nil
}

func startOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// ageText is a rounded age: minutes, hours or days.
func ageText(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "< 1 min"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h", int(d.Hours()))
	}
	return fmt.Sprintf("%d j", int(d.Hours()/24))
}

var weekdays = []string{"dim.", "lun.", "mar.", "mer.", "jeu.", "ven.", "sam."}

// bars lays the histogram out: stacked bars scaled on the highest one.
func bars(a activity, loc *time.Location) ([]bar, bool) {
	top := 0
	for _, b := range a.Buckets {
		top = max(top, b.Sent+b.Failed()+b.Expired)
	}
	w := chartW / float64(len(a.Buckets))
	scale := 0.0
	if top > 0 {
		scale = (chartH - 20) / float64(top)
	}
	bs := make([]bar, len(a.Buckets))
	for i, b := range a.Buckets {
		start := b.Start.In(loc)
		x := bar{X: float64(i)*w + 1, W: w - 2, Sent: b.Sent, Failed: b.Failed(), Expired: b.Expired}
		y := chartH - 20
		x.SentH = float64(b.Sent) * scale
		x.SentY = y - x.SentH
		x.FailH = float64(b.Failed()) * scale
		x.FailY = x.SentY - x.FailH
		x.ExpH = float64(b.Expired) * scale
		x.ExpY = x.FailY - x.ExpH
		end := start.Add(a.Period.Step)
		switch {
		case a.Period.Step >= 6*time.Hour:
			x.Tick = weekdays[start.Weekday()] + " " + start.Format("02")
			x.Title = start.Format("02/01 15h") + "–" + end.Format("15h")
			if start.Hour() < 6 {
				x.TickShown = 1
			}
		case a.Period.Step == time.Hour:
			x.Tick = start.Format("15") + "h"
			x.Title = start.Format("02/01 15h") + "–" + end.Format("15h")
			if start.Hour()%6 == 0 {
				x.TickShown = 1
			}
		default:
			x.Tick = start.Format("15:04")
			x.Title = start.Format("02/01 15:04") + "–" + end.Format("15:04")
			if i%(a.Period.Count/5) == 0 {
				x.TickShown = 1
			}
		}
		x.Title += fmt.Sprintf(" : %d envoyés, %d en échec, %d expirés", b.Sent, b.Failed(), b.Expired)
		bs[i] = x
	}
	return bs, top == 0
}

// dashboardJSON is the summary of the dashboard for scripts (FR-017a).
type dashboardJSON struct {
	Version       string            `json:"version"`
	Queue         string            `json:"queue"`
	Period        string            `json:"period"`
	From          instant           `json:"from"`
	To            instant           `json:"to"`
	Sender        senderJSON        `json:"sender"`
	Queued        map[string]int    `json:"queued"`
	DLQ           int               `json:"dlq"`
	Finished      map[string]int    `json:"finished"`
	Delta         map[string]int    `json:"delta"`
	RetainedSince *instant          `json:"retained_since"` // null: nothing erased
	Received      receivedJSONCount `json:"received"`
}

// receivedJSONCount is the received SMS of the period (013): a count only.
type receivedJSONCount struct {
	Enabled bool `json:"enabled"`
	Count   int  `json:"count"`
	Delta   *int `json:"delta"`
}

type senderJSON struct {
	Phase   livePhase `json:"phase"`
	Poll    bool      `json:"poll"`
	RetryAt *instant  `json:"retry_at"`
}

func (s *apiServer) dashboard(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Vary", "Accept")
	now := s.st.now()
	d, a, err := s.dashboardData(r.URL.Query().Get("period"), now)
	if err != nil {
		apiError(w, http.StatusServiceUnavailable, "base illisible", nil)
		return
	}
	if prefersJSON(r) {
		doc := dashboardJSON{Version: d.State.Version, Queue: s.st.queue, Period: a.Period.Name,
			From: instant{a.From}, To: instant{a.To},
			Sender: senderJSON{Phase: d.State.Phase, Poll: d.State.Poll},
			Queued: map[string]int{statePending: a.Pending, stateSending: a.Sending},
			DLQ:    a.DLQ, Finished: a.Finished, Delta: a.Delta,
			Received: receivedJSONCount{a.InboxEnabled, a.Received, a.ReceivedDelta}}
		if !a.RetainedSince.IsZero() {
			doc.RetainedSince = &instant{a.RetainedSince}
		}
		if d.State.RetryAt != nil {
			doc.Sender.RetryAt = &instant{*d.State.RetryAt}
		}
		writeJSON(w, http.StatusOK, doc)
		return
	}
	if d.Live, _, err = s.liveZone(d); err != nil {
		apiError(w, http.StatusInternalServerError, "page illisible", nil)
		return
	}
	renderPage(w, http.StatusOK, "dashboard", "Tableau de bord · bsms", s.mode(), d)
}

func (s *apiServer) liveZone(d dashboardData) (pollZone, string, error) {
	return zone("dashboard", "live", "live", "/dashboard/live", url.Values{"period": {d.Period}}, d)
}

func (s *apiServer) dashboardLive(w http.ResponseWriter, r *http.Request) {
	d, _, err := s.dashboardData(r.URL.Query().Get("period"), s.st.now())
	if err != nil {
		apiError(w, http.StatusServiceUnavailable, "base illisible", nil)
		return
	}
	z, v, err := s.liveZone(d)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "fragment illisible", nil)
		return
	}
	serveFragment(w, r, "dashboard", z, v)
}
