package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

func htmlAccept(r *http.Request) { r.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8") }
func hxRequest(r *http.Request)  { r.Header.Set("HX-Request", "true") }
func noAuth(r *http.Request)     { r.Header.Del("Authorization") }

func newWebTest(t *testing.T) *apiTest {
	at := newAPITest(t)
	at.api.tracker, at.api.loc = &statusTracker{}, time.UTC
	return at
}

var zoneURL = regexp.MustCompile(`hx-get="([^"]+v=[0-9a-f]{16}[^"]*)"`)

// pollURL returns the self-refreshing URL found in a page or a fragment.
func pollURL(t *testing.T, body string) string {
	t.Helper()
	m := zoneURL.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("pas de zone rafraîchie dans :\n%s", body)
	}
	return strings.ReplaceAll(m[1], "&amp;", "&")
}

func TestWebSecurityAndAssets(t *testing.T) {
	at := newWebTest(t)
	code, _, w := at.do("GET", "/", nil, noAuth)
	if code != 200 {
		t.Fatalf("/ → %d", code)
	}
	h := w.Header()
	if !strings.Contains(h.Get("Content-Security-Policy"), "script-src 'self'") || h.Get("X-Content-Type-Options") != "nosniff" ||
		h.Get("Referrer-Policy") != "no-referrer" || h.Get("Cache-Control") != "no-store" {
		t.Errorf("en-têtes : %v", h)
	}
	for _, f := range []string{"htmx.min.js", "style.css", "app.js", "logo.svg", "favicon.svg", "htmx-LICENSE", "VERSION"} {
		code, _, w := at.do("GET", "/ui/"+f, nil, noAuth)
		if code != 200 || w.Header().Get("Cache-Control") != "public, max-age=3600" {
			t.Errorf("/ui/%s → %d %q", f, code, w.Header().Get("Cache-Control"))
		}
	}
	for _, f := range []string{"absent", "", "layout.html"} {
		if code, _, _ := at.do("GET", "/ui/"+f, nil, noAuth); code != 404 {
			t.Errorf("/ui/%s → %d", f, code)
		}
	}
}

func TestWebHome(t *testing.T) {
	at := newWebTest(t)
	at.api.poll = false
	code, _, w := at.do("GET", "/", nil, noAuth, htmlAccept)
	body := w.Body.String()
	for _, want := range []string{displayVersion(version), "envoi désactivé", "<strong>0</strong> SMS en attente",
		`href="/docs/"`, `href="/openapi.json"`, `href="/health"`, `href="/dashboard"`, `href="` + repoURL + `"`} {
		if !strings.Contains(body, want) {
			t.Errorf("accueil sans %q", want)
		}
	}
	if code != 200 {
		t.Fatalf("/ → %d", code)
	}
	for _, link := range []string{"/docs/", "/openapi.json", "/health"} {
		if code, _, _ := at.do("GET", link, nil, noAuth); code >= 400 {
			t.Errorf("%s → %d", link, code)
		}
	}

	poll := pollURL(t, body)
	if code, _, w := at.do("GET", poll, nil, noAuth, hxRequest); code != 204 || w.Body.Len() != 0 {
		t.Errorf("sondage inchangé → %d %q", code, w.Body.String())
	}
	at.st.enqueue("+687000001", "bonjour", "gsm7", 1, low, at.st.now().Add(time.Hour))
	code, _, w = at.do("GET", poll, nil, noAuth, hxRequest)
	if code != 200 || !strings.Contains(w.Body.String(), "<strong>1</strong> SMS en attente") ||
		strings.Contains(w.Body.String(), "<html") || pollURL(t, w.Body.String()) == poll {
		t.Errorf("sondage après mise en file → %d\n%s", code, w.Body.String())
	}
	for _, l := range at.logs {
		if strings.HasPrefix(l, "GET / ") && strings.Contains(l, "No Content") {
			t.Errorf("sondage journalisé : %q", l)
		}
	}
	if len(at.logs) == 0 || at.logs[0] != "GET / OK" {
		t.Errorf("journal : %v", at.logs)
	}
}

func TestWebNotFound(t *testing.T) {
	at := newWebTest(t)
	code, _, w := at.do("GET", "/nimporte", nil, noAuth, htmlAccept)
	if code != 404 || !strings.Contains(w.Body.String(), `href="/"`) || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Errorf("404 navigateur → %d %q", code, w.Body.String())
	}
	if code, _, w := at.do("GET", "/nimporte", nil, noAuth); code != 404 || strings.Contains(w.Body.String(), "<html") {
		t.Errorf("404 sans HTML → %d", code)
	}
	if code, _, _ := at.do("PUT", "/health", nil, htmlAccept); code != 405 {
		t.Errorf("méthode refusée → %d", code)
	}
	if code, doc, _ := at.do("GET", "/messages/inconnu", nil, htmlAccept); code != 404 || doc["message"] == nil {
		t.Errorf("message inconnu → %d %v", code, doc)
	}
	if code, _, _ := at.do("GET", "/", nil, noAuth, func(r *http.Request) { r.Host = "evil.example:8080" }); code != 421 {
		t.Errorf("hôte étranger → %d", code)
	}
}

func TestWebDashboard(t *testing.T) {
	at := newWebTest(t)
	if code, _, w := at.do("GET", "/dashboard", nil, noAuth, htmlAccept); code != 401 || w.Header().Get("WWW-Authenticate") == "" {
		t.Fatalf("sans identifiants → %d", code)
	}
	now := at.st.now()
	at.st.enqueue("+687000002", "texte-secret-a", "gsm7", 1, low, now.Add(time.Hour))
	at.e.clock.add(time.Second)
	at.st.enqueue("+687000003", "texte-secret-b", "gsm7", 1, urgent, now.Add(time.Hour))
	at.e.clock.add(time.Second)
	at.st.enqueue("+687000004", "texte-secret-c", "gsm7", 1, high, now.Add(time.Hour))
	rej := finishedAt(t, at.st, stateRejected, high, now.Add(-time.Hour))
	finishedAt(t, at.st, stateSent, low, now.Add(-2*time.Hour))
	at.st.record(event{Event: "rejected", ID: rej, Priority: "high", Cause: "refusé"})
	at.api.tracker.set(liveStatus{Phase: phaseWaiting})

	code, _, w := at.do("GET", "/dashboard", nil, htmlAccept)
	body := w.Body.String()
	if code != 200 || w.Header().Get("Vary") != "Accept" {
		t.Fatalf("/dashboard → %d", code)
	}
	for _, want := range []string{"Envoyés · 24 h", "Rejetés · 24 h", "Résultat inconnu · 24 h", "Expirés · 24 h", "File en attente", "DLQ",
		"en attente de SMS", "3 au total", `<title>`, "envoyés 0, échecs 1, expirés 0", `class="warn"`, "refusé"} {
		if !strings.Contains(body, want) {
			t.Errorf("tableau de bord sans %q", want)
		}
	}
	order := regexp.MustCompile(`<td>(\d)</td><td>#\d+</td><td class="prio (\w+)">`).FindAllStringSubmatch(body, -1)
	if len(order) != 3 || order[0][2] != "urgent" || order[1][2] != "high" || order[2][2] != "low" || order[2][1] != "3" {
		t.Errorf("ordre de la file : %v", order)
	}
	for _, secret := range []string{"+687000002", "+687000003", "+687000004", "texte-secret", "+687000001", "Alice"} {
		if strings.Contains(body, secret) {
			t.Errorf("donnée personnelle dans la page : %q", secret)
		}
	}

	poll := pollURL(t, body)
	if code, _, _ := at.do("GET", poll, nil, hxRequest); code != 204 {
		t.Errorf("fragment inchangé → %d", code)
	}
	if code, _, _ := at.do("GET", poll, nil, hxRequest, noAuth); code != 401 {
		t.Errorf("fragment sans identifiants → %d", code)
	}
	at.st.record(event{Event: "connect_failed", RetryIn: "2s"})
	code, _, w = at.do("GET", poll, nil, hxRequest)
	if code != 200 || !strings.Contains(w.Body.String(), "Connexion impossible") {
		t.Errorf("fragment après événement → %d", code)
	}
	for _, l := range at.logs {
		if strings.Contains(l, "/dashboard/live") && !strings.Contains(l, "Unauthorized") {
			t.Errorf("sondage réussi journalisé : %q", l)
		}
	}

	code, _, w = at.do("GET", "/dashboard?period=7d", nil, func(r *http.Request) { r.Header.Set("Accept", "application/json") })
	var doc map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil || code != 200 {
		t.Fatalf("JSON → %d %v", code, err)
	}
	for _, k := range []string{"version", "queue", "period", "from", "to", "sender", "queued", "dlq", "finished", "delta", "retained_since"} {
		if _, ok := doc[k]; !ok {
			t.Errorf("JSON sans %q", k)
		}
	}
	if doc["period"] != "7d" || doc["dlq"] != 1.0 || doc["finished"].(map[string]any)["sent"] != 1.0 ||
		doc["sender"].(map[string]any)["phase"] != "waiting" || doc["queued"].(map[string]any)["pending"] != 3.0 {
		t.Errorf("JSON : %s", w.Body.String())
	}
	if strings.Contains(w.Body.String(), "+6870") {
		t.Error("numéro dans le JSON")
	}
}

func TestWebDashboardPeriods(t *testing.T) {
	at := newWebTest(t)
	_, _, w := at.do("GET", "/dashboard?period=7d", nil, htmlAccept)
	body := w.Body.String()
	if !strings.Contains(pollURL(t, body), "period=7d") || !strings.Contains(body, `aria-current="page" class="current">7 j<`) ||
		!strings.Contains(body, "Aucune activité sur la période") || !strings.Contains(body, "File vide") {
		t.Errorf("vue 7 jours :\n%s", body)
	}
	_, _, w = at.do("GET", "/dashboard?period=abc", nil, htmlAccept)
	if !strings.Contains(pollURL(t, w.Body.String()), "period=24h") {
		t.Error("période inconnue non ramenée à 24h")
	}
	if n := strings.Count(w.Body.String(), `class="hit"`); n != 24 {
		t.Errorf("%d intervalles en 24h", n)
	}
}

func TestWebQueueLimit(t *testing.T) {
	at := newWebTest(t)
	for range 120 {
		at.st.enqueue("+687000001", "x", "gsm7", 1, low, at.st.now().Add(time.Hour))
	}
	_, _, w := at.do("GET", "/dashboard", nil, htmlAccept)
	body := w.Body.String()
	if n := strings.Count(body, `<td class="prio`); n != maxQueueRows || !strings.Contains(body, "120 au total") {
		t.Errorf("%d lignes", n)
	}
}

// The pages work offline and keep the CSP: no external resource, no inline
// script nor style (SC-006).
func TestWebSelfContained(t *testing.T) {
	at := newWebTest(t)
	finishedAt(t, at.st, stateSent, low, at.st.now().Add(-time.Hour))
	inline := regexp.MustCompile(`(?i)<script(?:\s[^>]*)?>\s*[^<\s]|\sstyle=|\son[a-z]+=|<style`)
	_, _, first := at.do("GET", "/", nil, htmlAccept)
	csp := first.Header().Get("Content-Security-Policy")
	for _, target := range []string{"/", "/dashboard", "/dashboard?period=7d", "/dashboard?period=5m&refresh=off",
		"/dashboard?refresh=live", "/dashboard/live?period=5m", "/nimporte"} {
		_, _, w := at.do("GET", target, nil, htmlAccept)
		body := strings.ReplaceAll(w.Body.String(), repoURL, "")
		if strings.Contains(body, "http://") || strings.Contains(body, "https://") {
			t.Errorf("%s : adresse externe", target)
		}
		if m := inline.FindString(body); m != "" {
			t.Errorf("%s : contenu en ligne %q", target, m)
		}
		if got := w.Header().Get("Content-Security-Policy"); got != csp {
			t.Errorf("%s : CSP %q", target, got)
		}
	}
}

// The dashboard counts the received SMS, never shows who sent them nor
// what (FR-012b).
func TestWebReceivedCard(t *testing.T) {
	at := newWebTest(t)
	card := regexp.MustCompile(`(?s)<div class="panel \w+" data-panel="received">.*?\n</div>`)
	_, _, w := at.do("GET", "/dashboard", nil, htmlAccept)
	if c := card.FindString(w.Body.String()); !strings.Contains(c, "Reçus · 24 h") || !strings.Contains(c, "réception désactivée") || !strings.Contains(c, `class="panel off"`) {
		t.Errorf("carte désactivée : %q", c)
	}
	if err := at.st.setInboxEnabled("true"); err != nil {
		t.Fatal(err)
	}
	now := at.st.now()
	for i, ago := range []time.Duration{time.Hour, 2 * time.Hour, 30 * time.Hour} {
		if _, _, err := at.st.insertReceived(onePhone[0].Address, fmt.Sprint(i), "+687000001", now.Add(-ago), "texte-secret-reçu"); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := at.st.insertReceived(onePhone[0].Address, "9", "BANQUE-SECRETE", now.Add(-time.Hour), "code 1234"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/dashboard", "/", "/dashboard/live"} {
		_, _, w = at.do("GET", path, nil, htmlAccept)
		for _, secret := range []string{"+687000001", "Michèle", "michele", "texte-secret", "BANQUE", "code 1234"} {
			if strings.Contains(w.Body.String(), secret) {
				t.Errorf("%s contient %q", path, secret)
			}
		}
	}
	_, _, w = at.do("GET", "/dashboard", nil, htmlAccept)
	if c := card.FindString(w.Body.String()); !strings.Contains(c, `<strong class="value">3</strong>`) || !strings.Contains(c, "▲ &#43;2") || !strings.Contains(c, "<polyline") {
		t.Errorf("carte : %q", c)
	}
	_, _, w = at.do("GET", "/dashboard", nil, func(r *http.Request) { r.Header.Set("Accept", "application/json") })
	var doc struct{ Received receivedJSONCount }
	if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil || !doc.Received.Enabled || doc.Received.Count != 3 ||
		doc.Received.Delta == nil || *doc.Received.Delta != 2 {
		t.Errorf("JSON %s", w.Body.String())
	}
}

// panelIDs lists the panels of the rows of d, row by row.
func panelIDs(d dashboardData) []string {
	var ids []string
	for _, r := range d.Rows {
		ids = append(ids, r.ID+":")
		for _, p := range r.Panels {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

func findPanel(t *testing.T, d dashboardData, id string) panel {
	t.Helper()
	for _, r := range d.Rows {
		for _, p := range r.Panels {
			if p.ID == id {
				return p
			}
		}
	}
	t.Fatalf("pas de panneau %q", id)
	return panel{}
}

// The rows, their panels and their help, word for word from
// contracts/panels.md (FR-008, FR-009, FR-011).
func TestDashboardRows(t *testing.T) {
	doc, err := os.ReadFile("specs/028-dashboard-grafana/contracts/panels.md")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	for _, line := range strings.Split(string(doc), "\n") {
		if m := regexp.MustCompile("^\\| `([a-z-]+)` \\|.*\\| ([^|]+) \\|$").FindStringSubmatch(line); m != nil {
			want[m[1]] = strings.TrimSpace(m[2])
		}
	}
	if len(want) != 14 || !maps.Equal(want, panelHelp) {
		t.Errorf("infobulles différentes de contracts/panels.md :\n%v\n%v", want, panelHelp)
	}

	at := newWebTest(t)
	now := at.st.now()
	finishedAt(t, at.st, stateRejected, low, now.Add(-time.Hour))
	d, _, err := at.api.dashboardData("24h", "", now)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(panelIDs(d), " "); got != "envoi: sent rejected unknown expired file: queue dlq reception: received "+
		"telephone: sender signal battery roaming stockage: db backups backup-age" {
		t.Errorf("rangées : %s", got)
	}
	if p := findPanel(t, d, "rejected"); p.Level != levelOK || p.Title != "Rejetés · 24 h" || p.Value != "1" || len(p.Spark) != 24 {
		t.Errorf("rejetés neutres : %+v", p)
	}
	if p := findPanel(t, d, "dlq"); p.Level != levelAlert || p.Value != "1" || !p.Current {
		t.Errorf("DLQ en alerte dès 1 : %+v", p)
	}
	if p := findPanel(t, d, "unknown"); p.Level != levelOK {
		t.Errorf("inconnus à 0 : %+v", p)
	}
	finishedAt(t, at.st, stateUnknown, low, now.Add(-time.Minute))
	d, _, _ = at.api.dashboardData("1h", "", now)
	if p := findPanel(t, d, "unknown"); p.Level != levelAlert || p.Title != "Résultat inconnu · 1 h" {
		t.Errorf("inconnus en alerte dès 1 : %+v", p)
	}
	if p := findPanel(t, d, "received"); p.Level != levelOff || p.Value != "réception désactivée" {
		t.Errorf("réception coupée : %+v", p)
	}

	// The previous period is past the history: "—", never a false change.
	at.st.retention = time.Hour
	_, _, w := at.do("GET", "/dashboard?period=1h", nil, htmlAccept)
	if body := w.Body.String(); !strings.Contains(body, `<span class="delta" title="période précédente hors de l'historique">—</span>`) ||
		!strings.Contains(body, "Pas d'écart") {
		t.Errorf("écart inconnu :\n%s", body)
	}
}

// The Téléphone row: phases, signal, battery, roaming, and never the
// operator (FR-012, FR-002); /metrics says the same (research R13).
func TestDashboardPhone(t *testing.T) {
	at := newWebTest(t)
	now := at.st.now()
	for phase, want := range map[livePhase]string{phaseConnecting: "actif", phaseSending: "actif", phasePausing: "en pause",
		phaseWaiting: "en attente", phaseRetrying: "injoignable"} {
		at.api.tracker.set(liveStatus{Phase: phase, RetryAt: now.Add(2 * time.Minute)})
		p := findPanel(t, mustDashboard(t, at), "sender")
		if p.Value != want || (phase == phaseRetrying) != (p.Level == levelAlert) {
			t.Errorf("%s → %+v", phase, p)
		}
		if phase == phaseRetrying && p.Note != "nouvel essai dans 2m0s" {
			t.Errorf("note %q", p.Note)
		}
	}
	at.api.poll = false
	if p := findPanel(t, mustDashboard(t, at), "sender"); p.Value != "désactivé" || p.Level != levelOff {
		t.Errorf("désactivé : %+v", p)
	}
	d := mustDashboard(t, at)
	for _, id := range []string{"signal", "battery", "roaming"} {
		if p := findPanel(t, d, id); p.Value != unknownValue || p.Level != levelOff {
			t.Errorf("%s sans relevé : %+v", id, p)
		}
	}

	battery := 12
	at.api.network = &networkLoop{st: at.st, reader: &scriptReader{},
		state: &networkState{Service: true, Signal: 4, Roaming: true, Operator: "Démo Télécom", Battery: &battery, At: instant{now}}}
	d = mustDashboard(t, at)
	if p := findPanel(t, d, "signal"); p.Bars != 3 || p.Value != "3/4" || p.Note != "lu à 22:30" {
		t.Errorf("signal : %+v", p)
	}
	if p := findPanel(t, d, "battery"); p.Value != "12 %" || p.Level != levelAlert {
		t.Errorf("batterie sous le seuil : %+v", p)
	}
	if p := findPanel(t, d, "roaming"); p.Value != "oui" {
		t.Errorf("itinérance : %+v", p)
	}
	battery = 80
	if p := findPanel(t, mustDashboard(t, at), "battery"); p.Level != levelOK {
		t.Errorf("batterie chargée : %+v", p)
	}
	_, _, w := at.do("GET", "/dashboard", nil, htmlAccept)
	_, _, m := at.do("GET", "/metrics", nil)
	if strings.Contains(w.Body.String(), "Démo") || strings.Contains(w.Body.String(), "Télécom") {
		t.Error("opérateur dans la page")
	}
	for _, want := range []string{"bsms_phone_signal 4\n", "bsms_phone_battery_percent 80\n",
		`bsms_sender_state{bsms_queue="default",bsms_sender_phase="off"} 1`} {
		if !strings.Contains(m.Body.String(), want) {
			t.Errorf("/metrics sans %q", want)
		}
	}
}

func mustDashboard(t *testing.T, at *apiTest) dashboardData {
	t.Helper()
	d, _, err := at.api.dashboardData("24h", "", at.st.now())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// The Stockage row and its backup alert (FR-013).
func TestDashboardStorage(t *testing.T) {
	now := time.Date(2026, 12, 30, 22, 30, 0, 0, time.UTC)
	points := func(last time.Time) []metricPoint {
		p := []metricPoint{{metricDBSize, nil, 1536}, {metricBackupFiles, nil, 0}, {metricBackupSize, nil, 0}}
		if !last.IsZero() {
			p = append(p, metricPoint{metricBackupLast, nil, int(last.Unix())},
				metricPoint{metricBackupFiles, nil, 7}, metricPoint{metricBackupSize, nil, 3 << 20})
		}
		return p
	}
	r := storageRow(points(time.Time{}), now)
	if r.Panels[0].Value != "1,5 Kio" || r.Panels[2].Value != "aucune sauvegarde" || r.Panels[2].Level != levelAlert ||
		r.Panels[2].Note != "lancer bsms backup" {
		t.Errorf("sans sauvegarde : %+v", r.Panels)
	}
	r = storageRow(points(now.Add(-3*time.Hour)), now)
	if r.Panels[1].Value != "7 · 3,0 Mio" || r.Panels[2].Value != "il y a 3 h" || r.Panels[2].Level != levelOK {
		t.Errorf("sauvegarde récente : %+v", r.Panels)
	}
	if r = storageRow(points(now.Add(-49*time.Hour)), now); r.Panels[2].Level != levelAlert {
		t.Errorf("sauvegarde de 49 h : %+v", r.Panels[2])
	}
}

// Periods and refresh modes in the URL, triggers of #live (contracts/http.md).
func TestDashboardSelectors(t *testing.T) {
	at := newWebTest(t)
	finishedAt(t, at.st, stateSent, low, at.st.now().Add(-5*time.Minute))
	_, _, w := at.do("GET", "/dashboard?period=1h&refresh=off", nil, htmlAccept)
	body := w.Body.String()
	for _, p := range []string{"5m", "15m", "1h", "6h", "24h", "7d"} {
		if !strings.Contains(body, `href="/dashboard?period=`+p+`&amp;refresh=off"`) {
			t.Errorf("lien %s sans refresh", p)
		}
	}
	if !strings.Contains(body, `<a href="/dashboard?period=1h&amp;refresh=live">direct</a>`) ||
		strings.Contains(body, "hx-trigger=\"every") || !strings.Contains(body, `data-refresh="off"`) ||
		!strings.Contains(body, "22:25 — envoyés 1, échecs 0, expirés 0") || !strings.Contains(body, `<span class="text">arrêté</span>`) {
		t.Errorf("1 h arrêté :\n%s", body)
	}
	for refresh, trigger := range map[string]string{"": "bsms:refresh from:body, every 1s", "xyz": "bsms:refresh from:body, every 1s",
		"30s": "every 30s", "1m": "every 60s"} {
		_, _, w := at.do("GET", "/dashboard?refresh="+refresh, nil, htmlAccept)
		if !strings.Contains(w.Body.String(), `hx-trigger="`+trigger+`"`) {
			t.Errorf("refresh=%q : sans %q", refresh, trigger)
		}
	}
	_, _, w = at.do("GET", "/dashboard?period=5m", nil, htmlAccept)
	poll := pollURL(t, w.Body.String())
	if !strings.Contains(poll, "refresh=live") || !strings.Contains(poll, "period=5m") || strings.Count(w.Body.String(), `class="hit"`) != 300 {
		t.Errorf("5 min : %s", poll)
	}
	if code, _, _ := at.do("GET", poll, nil, hxRequest); code != 204 {
		t.Errorf("fragment 5 min inchangé → %d", code)
	}
	at.e.clock.add(time.Second)
	if code, _, _ := at.do("GET", poll, nil, hxRequest); code != 200 {
		t.Errorf("fragment 5 min une seconde plus tard → %d", code)
	}
	for _, p := range []string{"5m", "15m", "1h", "6h", "24h", "7d"} {
		_, doc, _ := at.do("GET", "/dashboard?period="+p, nil, func(r *http.Request) { r.Header.Set("Accept", "application/json") })
		if doc["period"] != p {
			t.Errorf("JSON %s : %v", p, doc["period"])
		}
	}
	_, _, w = at.do("GET", "/dashboard?period=5m", nil, htmlAccept)
	if !strings.Contains(w.Body.String(), "Aucune activité sur la période") {
		t.Error("5 min vide sans message")
	}
}

// Theme, notifications and scripts on every page (FR-005, FR-026, SC-007).
func TestDashboardThemeAndScripts(t *testing.T) {
	at := newWebTest(t)
	for _, path := range []string{"/", "/dashboard", "/nimporte"} {
		_, _, w := at.do("GET", path, nil, htmlAccept)
		body := w.Body.String()
		if !strings.Contains(body, `<html lang="fr" data-theme="dark">`) || !strings.Contains(body, `id="theme-toggle"`) ||
			!strings.Contains(body, `id="notify-toggle"`) ||
			strings.Index(body, `src="/ui/theme.js"></script>`) > strings.Index(body, "style.css") {
			t.Errorf("%s : thème ou bouton absent", path)
		}
	}
	for _, f := range []string{"theme.js", "app.js"} {
		code, _, w := at.do("GET", "/ui/"+f, nil, noAuth)
		js := w.Body.String()
		if code != 200 || strings.Contains(js, "eval(") || strings.Contains(js, "http://") || strings.Contains(js, "https://") ||
			strings.Contains(js, "innerHTML") {
			t.Errorf("/ui/%s → %d", f, code)
		}
	}
	_, _, w := at.do("GET", "/ui/app.js", nil, noAuth)
	for _, want := range []string{`new EventSource("/events/stream")`, "document.hidden", "requestPermission", "Téléphone de retour"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("app.js sans %q", want)
		}
	}
}

// No page, fragment, JSON nor /metrics shows a number, an alias, a name, a
// text, a client id, a Bluetooth address or the operator (SC-006).
func TestDashboardPrivacy(t *testing.T) {
	at := newWebTest(t)
	st, now := at.st, at.st.now()
	if res, err := st.db.Exec(`UPDATE contact SET client_id = 'CRM-0001' WHERE number = '+687000001'`); err != nil {
		t.Fatal(err)
	} else if n, _ := res.RowsAffected(); n != 1 {
		t.Fatal("contact fictif absent")
	}
	if c, err := st.getContact("michele"); err != nil || c.label() != "Michèle" {
		t.Fatal(err)
	}
	if err := st.setInboxEnabled("true"); err != nil {
		t.Fatal(err)
	}
	finishedAt(t, st, stateSent, low, now.Add(-time.Minute))
	finishedAt(t, st, stateRejected, low, now.Add(-time.Second))
	enqueue(t, st, "+687000001", high)
	if _, _, err := st.insertReceived(onePhone[0].Address, "1", "+687000001", now.Add(-time.Minute), "réponse-secrète"); err != nil {
		t.Fatal(err)
	}
	st.record(event{Event: "connect_failed"})
	battery := 50
	at.api.network = &networkLoop{st: st, reader: &scriptReader{},
		state: &networkState{Service: true, Signal: 2, Operator: "Démo Télécom", Battery: &battery, At: instant{now}}}
	jsonAccept := func(r *http.Request) { r.Header.Set("Accept", "application/json") }
	for _, p := range periods {
		for _, req := range []struct {
			path string
			opt  func(*http.Request)
		}{{"/", htmlAccept}, {"/dashboard?period=" + p.Name, htmlAccept}, {"/dashboard/live?period=" + p.Name, htmlAccept},
			{"/dashboard?period=" + p.Name, jsonAccept}, {"/metrics", nil}} {
			opts := []func(*http.Request){}
			if req.opt != nil {
				opts = append(opts, req.opt)
			}
			_, _, w := at.do("GET", req.path, nil, opts...)
			for _, secret := range []string{"687000001", "michele", "Michèle", "CRM-0001", "texte de test", "réponse-secrète",
				onePhone[0].Address, "Démo Télécom"} {
				if strings.Contains(w.Body.String(), secret) {
					t.Errorf("%s contient %q", req.path, secret)
				}
			}
		}
	}
}
