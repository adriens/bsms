package main

import (
	"encoding/json"
	"fmt"
	"net/http"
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
	at.api.tracker, at.api.events, at.api.loc = &statusTracker{}, &eventRing{}, time.UTC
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
	at.api.events.add(event{Time: instant{now}, Event: "rejected", ID: rej, Queue: "default", Priority: "high", Cause: "refusé"})
	at.api.tracker.set(liveStatus{Phase: phaseWaiting})

	code, _, w := at.do("GET", "/dashboard", nil, htmlAccept)
	body := w.Body.String()
	if code != 200 || w.Header().Get("Vary") != "Accept" {
		t.Fatalf("/dashboard → %d", code)
	}
	for _, want := range []string{"Envoyés", "Rejetés", "Résultat inconnu", "Expirés", "En file", "En DLQ",
		"en attente de SMS", "3 au total", `<title>`, "envoyés, 1 en échec", `class="warn"`, "refusé"} {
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
	at.api.events.add(event{Time: instant{now}, Event: "connect_failed", Queue: "default", RetryIn: "2s"})
	code, _, w = at.do("GET", poll, nil, hxRequest)
	if code != 200 || !strings.Contains(w.Body.String(), "connexion impossible") {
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
	if !strings.Contains(pollURL(t, body), "period=7d") || !strings.Contains(body, `aria-current="page" class="current">7 jours`) ||
		!strings.Contains(body, "Aucune activité sur la période") || !strings.Contains(body, "File vide") {
		t.Errorf("vue 7 jours :\n%s", body)
	}
	_, _, w = at.do("GET", "/dashboard?period=abc", nil, htmlAccept)
	if !strings.Contains(pollURL(t, w.Body.String()), "period=24h") {
		t.Error("période inconnue non ramenée à 24h")
	}
	if n := strings.Count(w.Body.String(), `class="bar-sent"`); n != 24 {
		t.Errorf("%d barres en 24h", n)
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
	for _, target := range []string{"/", "/dashboard", "/dashboard?period=7d", "/nimporte"} {
		_, _, w := at.do("GET", target, nil, htmlAccept)
		body := strings.ReplaceAll(w.Body.String(), repoURL, "")
		if strings.Contains(body, "http://") || strings.Contains(body, "https://") {
			t.Errorf("%s : adresse externe", target)
		}
		if m := inline.FindString(body); m != "" {
			t.Errorf("%s : contenu en ligne %q", target, m)
		}
	}
}

// The dashboard counts the received SMS, never shows who sent them nor
// what (FR-012b).
func TestWebReceivedCard(t *testing.T) {
	at := newWebTest(t)
	card := regexp.MustCompile(`<div class="card received">.*?</div>`)
	_, _, w := at.do("GET", "/dashboard", nil, htmlAccept)
	if c := card.FindString(w.Body.String()); !strings.Contains(c, "SMS reçus") || !strings.Contains(c, "réception désactivée") {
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
	if c := card.FindString(w.Body.String()); !strings.Contains(c, "<strong>3</strong>") || !strings.Contains(c, "▲ &#43;2") {
		t.Errorf("carte : %q", c)
	}
	_, _, w = at.do("GET", "/dashboard", nil, func(r *http.Request) { r.Header.Set("Accept", "application/json") })
	var doc struct{ Received receivedJSONCount }
	if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil || !doc.Received.Enabled || doc.Received.Count != 3 ||
		doc.Received.Delta == nil || *doc.Received.Delta != 2 {
		t.Errorf("JSON %s", w.Body.String())
	}
}
