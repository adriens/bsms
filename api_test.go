package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// apiTest is an apiServer on the test database, called without network.
type apiTest struct {
	t     *testing.T
	e     *testEnv
	st    *store
	api   *apiServer
	woken int
	logs  []string
}

func newAPITest(t *testing.T) *apiTest {
	e := newTestEnv(t)
	addressBook(e)
	at := &apiTest{t: t, e: e, st: e.open()}
	at.api = &apiServer{st: at.st, user: "bsms", password: "motdepasse-de-test", port: 8080, poll: true,
		wake: func() { at.woken++ },
		logRequest: func(method, route string, status int, _ time.Duration) {
			at.logs = append(at.logs, method+" "+route+" "+http.StatusText(status))
		}}
	return at
}

// do sends a request; body is JSON unless it is a string.
func (at *apiTest) do(method, target string, body any, mod ...func(*http.Request)) (int, map[string]any, *httptest.ResponseRecorder) {
	at.t.Helper()
	var r *http.Request
	switch b := body.(type) {
	case nil:
		r = httptest.NewRequest(method, target, nil)
	case string:
		r = httptest.NewRequest(method, target, strings.NewReader(b))
	default:
		data, _ := json.Marshal(b)
		r = httptest.NewRequest(method, target, strings.NewReader(string(data)))
	}
	r.Host = "127.0.0.1:8080"
	r.SetBasicAuth("bsms", "motdepasse-de-test")
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	for _, m := range mod {
		m(r)
	}
	w := httptest.NewRecorder()
	at.api.handler().ServeHTTP(w, r)
	var doc map[string]any
	json.Unmarshal(w.Body.Bytes(), &doc)
	return w.Code, doc, w
}

func countSMS(st *store) (n int, err error) {
	err = st.db.QueryRow(`SELECT count(*) FROM sms`).Scan(&n)
	return n, err
}

func send(text string, numbers ...string) map[string]any {
	return map[string]any{"textMessage": map[string]any{"text": text}, "phoneNumbers": numbers}
}

func TestAPISecurity(t *testing.T) {
	at := newAPITest(t)
	for _, c := range []struct {
		name   string
		mod    func(*http.Request)
		body   any
		status int
	}{
		{"sans authentification", func(r *http.Request) { r.Header.Del("Authorization") }, send("x", "+687000001"), 401},
		{"mauvais mot de passe", func(r *http.Request) { r.SetBasicAuth("bsms", "faux") }, send("x", "+687000001"), 401},
		{"mauvais utilisateur", func(r *http.Request) { r.SetBasicAuth("autre", "motdepasse-de-test") }, send("x", "+687000001"), 401},
		{"hôte étranger", func(r *http.Request) { r.Host = "evil.example:8080" }, send("x", "+687000001"), 421},
		{"mauvais port", func(r *http.Request) { r.Host = "localhost:9999" }, send("x", "+687000001"), 421},
		{"type de contenu", func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, send("x", "+687000001"), 415},
		{"corps trop gros", nil, `{"textMessage":{"text":"` + strings.Repeat("a", maxAPIBody) + `"}}`, 413},
		{"JSON invalide", nil, `{`, 400},
		{"deux documents", nil, `{} {}`, 400},
	} {
		mods := []func(*http.Request){}
		if c.mod != nil {
			mods = append(mods, c.mod)
		}
		code, doc, w := at.do("POST", "/messages", c.body, mods...)
		if code != c.status || doc["code"] != float64(c.status) || doc["message"] == "" {
			t.Errorf("%s : %d %v", c.name, code, doc)
		}
		if code == 401 && !strings.HasPrefix(w.Header().Get("WWW-Authenticate"), `Basic realm="bsms"`) {
			t.Errorf("%s : WWW-Authenticate %q", c.name, w.Header().Get("WWW-Authenticate"))
		}
	}
	for _, host := range []string{"localhost:8080", "[::1]:8080", "LOCALHOST:8080"} {
		if code, _, _ := at.do("GET", "/messages", nil, func(r *http.Request) { r.Host = host }); code != 200 {
			t.Errorf("hôte %s : %d", host, code)
		}
	}
	// Health and documentation need no credentials.
	for _, path := range []string{"/health", "/openapi.json", "/docs/", "/docs/redoc.standalone.js", "/docs/init.js", "/docs/try/", "/docs/try/swagger-ui.css", "/docs/try/init.js"} {
		code, _, w := at.do("GET", path, nil, func(r *http.Request) { r.Header.Del("Authorization") })
		if code != 200 {
			t.Errorf("%s : %d", path, code)
		}
		// The documentation may not reach any other origin.
		if csp := w.Header().Get("Content-Security-Policy"); strings.HasPrefix(path, "/docs/") && !strings.Contains(csp, "connect-src 'self'") {
			t.Errorf("%s : CSP %q", path, csp)
		}
	}
	if _, _, w := at.do("GET", "/docs/", nil); !strings.Contains(w.Body.String(), "redoc.standalone.js") || !strings.Contains(w.Body.String(), `href="try/"`) {
		t.Errorf("/docs/ : %s", w.Body)
	}
	if code, _, w := at.do("GET", "/docs", nil); code != 301 || w.Header().Get("Location") != "/docs/" {
		t.Errorf("/docs : %d %v", code, w.Header())
	}
	if n, err := countSMS(at.st); err != nil || n != 0 {
		t.Errorf("file : %d SMS, %v", n, err)
	}
}

func TestAPIPost(t *testing.T) {
	at := newAPITest(t)
	code, doc, _ := at.do("POST", "/messages", map[string]any{
		"id": "rappel-42", "textMessage": map[string]any{"text": "Rendez-vous"},
		"phoneNumbers": []string{"michele", "famille", "+687000005"}, "priority": 100,
		"withDeliveryReport": true, "simNumber": 1, "inconnu": "ignoré"})
	if code != 202 || doc["id"] != "rappel-42" || doc["state"] != "Pending" || at.woken != 1 {
		t.Fatalf("%d %v (réveils %d)", code, doc, at.woken)
	}
	var numbers []string
	for _, r := range doc["recipients"].([]any) {
		numbers = append(numbers, r.(map[string]any)["phoneNumber"].(string))
	}
	// michele, then famille without michele again.
	if strings.Join(numbers, " ") != "+687000001 +687000004 +687000002 +687000003 +687000005" {
		t.Errorf("destinataires %v", numbers)
	}
	b := doc["bsms"].(map[string]any)
	sms := b["sms"].([]any)
	first, second := sms[0].(map[string]any), sms[1].(map[string]any)
	if b["priority"] != "urgent" || first["alias"] != "michele" || first["group"] != nil ||
		second["group"] != "famille" || first["state"] != "pending" {
		t.Errorf("extension %v", b)
	}
	if code, doc, _ := at.do("POST", "/message", send("encore", "+687000001")); code != 202 || len(doc["id"].(string)) != 21 {
		t.Errorf("ancienne route : %d %v", code, doc)
	}
	if code, doc, _ := at.do("POST", "/messages", map[string]any{"message": "ancien champ", "phoneNumbers": []string{"+687000001"}}); code != 202 {
		t.Errorf("champ message : %d %v", code, doc)
	}
	if code, _, _ := at.do("POST", "/messages", map[string]any{"id": "rappel-42",
		"textMessage": map[string]any{"text": "x"}, "phoneNumbers": []string{"+687000009"}}); code != 409 {
		t.Errorf("id en double : %d", code)
	}
	if n, _ := countSMS(at.st); n != 7 {
		t.Errorf("%d SMS en file", n)
	}
}

func TestAPIPostDeadlineAndPriority(t *testing.T) {
	at := newAPITest(t)
	now := at.st.now()
	for _, c := range []struct {
		extra    map[string]any
		priority string
		deadline time.Time
	}{
		{nil, "low", now.Add(24 * time.Hour)},
		{map[string]any{"priority": 1, "ttl": 60}, "high", now.Add(time.Minute)},
		{map[string]any{"priority": -128}, "low", now.Add(24 * time.Hour)},
		{map[string]any{"priority": "urgent", "validUntil": "2026-12-31T18:00:00+11:00"}, "urgent",
			time.Date(2026, 12, 31, 7, 0, 0, 0, time.UTC)},
	} {
		body := send("x", "+687000001")
		for k, v := range c.extra {
			body[k] = v
		}
		code, doc, _ := at.do("POST", "/messages", body)
		if code != 202 {
			t.Fatalf("%v : %d %v", c.extra, code, doc)
		}
		msg, _ := at.st.getMessage(doc["id"].(string))
		if m := msg.SMS[0]; m.Priority.String() != c.priority || !m.Deadline.Equal(c.deadline) {
			t.Errorf("%v : %s %v", c.extra, m.Priority, m.Deadline)
		}
	}
}

func TestAPIPostRejects(t *testing.T) {
	at := newAPITest(t)
	for _, c := range []struct {
		name  string
		edit  func(map[string]any)
		entry string // data.phoneNumber expected
	}{
		{"sans texte", func(b map[string]any) { delete(b, "textMessage") }, ""},
		{"texte vide", func(b map[string]any) { b["textMessage"] = map[string]any{"text": " "} }, ""},
		{"texte trop long", func(b map[string]any) { b["textMessage"] = map[string]any{"text": strings.Repeat("a", 1600)} }, ""},
		{"sans destinataire", func(b map[string]any) { b["phoneNumbers"] = []string{} }, ""},
		{"trop de destinataires", func(b map[string]any) { b["phoneNumbers"] = slices.Repeat([]string{"+687000001"}, 101) }, ""},
		{"numéro invalide", func(b map[string]any) { b["phoneNumbers"] = []string{"+687000001", "12ab"} }, "12ab"},
		{"alias inconnu", func(b map[string]any) { b["phoneNumbers"] = []string{"personne"} }, "personne"},
		{"groupe vide", func(b map[string]any) { b["phoneNumbers"] = []string{"vide"} }, "vide"},
		{"destinataire vide", func(b map[string]any) { b["phoneNumbers"] = []string{""} }, ""},
		{"id invalide", func(b map[string]any) { b["id"] = "a b" }, ""},
		{"id trop long", func(b map[string]any) { b["id"] = strings.Repeat("a", 37) }, ""},
		{"priorité hors limites", func(b map[string]any) { b["priority"] = 128 }, ""},
		{"priorité inconnue", func(b map[string]any) { b["priority"] = "max" }, ""},
		{"ttl nul", func(b map[string]any) { b["ttl"] = 0 }, ""},
		{"ttl et validUntil", func(b map[string]any) { b["ttl"] = 60; b["validUntil"] = "2027-01-01T00:00:00Z" }, ""},
		{"validUntil passé", func(b map[string]any) { b["validUntil"] = "2026-12-30T00:00:00Z" }, ""},
		{"validUntil invalide", func(b map[string]any) { b["validUntil"] = "demain" }, ""},
		{"données", func(b map[string]any) { b["dataMessage"] = map[string]any{"data": "AA==", "port": 53739} }, ""},
		{"MMS", func(b map[string]any) { b["mmsMessage"] = map[string]any{} }, ""},
		{"chiffré", func(b map[string]any) { b["isEncrypted"] = true }, ""},
		{"programmé", func(b map[string]any) { b["scheduleAt"] = "2027-01-01T00:00:00Z" }, ""},
	} {
		body := send("Bonjour", "+687000001")
		c.edit(body)
		code, doc, _ := at.do("POST", "/messages", body)
		if code != 400 || doc["message"] == "" {
			t.Errorf("%s : %d %v", c.name, code, doc)
			continue
		}
		data, _ := doc["data"].(map[string]any)
		if c.entry != "" && (data == nil || data["phoneNumber"] != c.entry) {
			t.Errorf("%s : data %v", c.name, doc)
		}
	}
	if n, _ := countSMS(at.st); n != 0 || at.woken != 0 {
		t.Errorf("%d SMS en file, %d réveils", n, at.woken)
	}
}

func TestAPIStates(t *testing.T) {
	text := func(s string) *string { return &s }
	for _, c := range []struct {
		states []string
		want   string
	}{
		{[]string{stateSent, statePending}, "Pending"},
		{[]string{stateSent, stateSending}, "Pending"},
		{[]string{stateSent, stateRejected}, "Failed"},
		{[]string{stateExpired, stateCancelled}, "Failed"},
		{[]string{stateCancelled, stateCancelled}, "Cancelled"},
		{[]string{stateSent, stateCancelled}, "Processed"},
		{[]string{stateUnknown}, "Processed"},
	} {
		var msg apiMessageRow
		for _, s := range c.states {
			msg.SMS = append(msg.SMS, queuedSMS{State: s, LastError: text("refusé")})
		}
		if d := messageDoc(msg); d.State != c.want {
			t.Errorf("%v : %s", c.states, d.State)
		}
	}
	d := messageDoc(apiMessageRow{SMS: []queuedSMS{{State: stateUnknown}, {State: stateExpired}, {State: stateRejected}}})
	if *d.Recipients[0].Error != unknownResult || d.Recipients[0].State != "Processed" ||
		*d.Recipients[1].Error != "expiré" || d.Recipients[2].Error == nil {
		t.Errorf("%+v", d.Recipients)
	}
}

func TestAPIGetListCancel(t *testing.T) {
	at := newAPITest(t)
	var ids []string
	for i := range 3 {
		body := send("x", "+687000001", "+687000002")
		body["id"] = "m" + string(rune('a'+i))
		at.do("POST", "/messages", body)
		ids = append(ids, body["id"].(string))
		at.e.clock.add(time.Second)
	}
	m, _, err := at.st.claimNext("AA:BB") // the oldest SMS of ma starts sending
	if err != nil {
		t.Fatal(err)
	}
	if _, err := at.st.finish(m.ID, stateSent, ""); err != nil {
		t.Fatal(err)
	}

	code, doc, _ := at.do("GET", "/messages/ma", nil)
	if code != 200 || doc["state"] != "Pending" || doc["recipients"].([]any)[0].(map[string]any)["state"] != "Processed" {
		t.Errorf("GET : %d %v", code, doc)
	}
	if code, _, _ := at.do("GET", "/message/ma", nil); code != 200 {
		t.Errorf("ancienne route : %d", code)
	}
	if code, doc, _ := at.do("GET", "/messages/inconnu", nil); code != 404 || doc["code"] != float64(404) {
		t.Errorf("inconnu : %d %v", code, doc)
	}

	code, doc, _ = at.do("DELETE", "/messages/ma", nil)
	if code != 200 || doc["state"] != "Processed" {
		t.Errorf("DELETE partiel : %d %v", code, doc)
	}
	if code, doc, _ := at.do("DELETE", "/messages/mb", nil); code != 200 || doc["state"] != "Cancelled" {
		t.Errorf("DELETE : %d %v", code, doc)
	}
	if code, doc, _ := at.do("DELETE", "/messages/mb", nil); code != 200 || doc["state"] != "Cancelled" {
		t.Errorf("DELETE répété : %d %v", code, doc)
	}
	if code, _, _ := at.do("DELETE", "/messages/inconnu", nil); code != 404 {
		t.Errorf("DELETE inconnu : %d", code)
	}

	list := func(query string) (int, []string, string) {
		r := httptest.NewRequest("GET", "/messages"+query, nil)
		r.Host = "127.0.0.1:8080"
		r.SetBasicAuth("bsms", "motdepasse-de-test")
		w := httptest.NewRecorder()
		at.api.handler().ServeHTTP(w, r)
		var docs []apiMessageDoc
		json.Unmarshal(w.Body.Bytes(), &docs)
		var got []string
		for _, d := range docs {
			got = append(got, d.ID)
		}
		return w.Code, got, w.Header().Get("X-Total-Count")
	}
	for query, want := range map[string]string{
		"":                            "mc mb ma",
		"?state=Pending":              "mc",
		"?state=Cancelled":            "mb",
		"?limit=1&offset=1":           "mb",
		"?offset=5":                   "",
		"?offset=9223372036854775807": "",
	} {
		if code, got, _ := list(query); code != 200 || strings.Join(got, " ") != want {
			t.Errorf("GET /messages%s : %d %v", query, code, got)
		}
	}
	if _, _, total := list("?limit=1"); total != "3" {
		t.Errorf("X-Total-Count %q", total)
	}
	for _, query := range []string{"?state=pending", "?limit=0", "?limit=101", "?offset=-1", "?limit=x"} {
		if code, _, _ := list(query); code != 400 {
			t.Errorf("GET /messages%s : %d", query, code)
		}
	}
}

func TestAPIHealth(t *testing.T) {
	at := newAPITest(t)
	at.do("POST", "/messages", send("x", "+687000001"))
	code, doc, w := at.do("GET", "/health", nil)
	checks := doc["checks"].(map[string]any)
	if code != 200 || doc["status"] != "pass" || w.Header().Get("Content-Type") != "application/health+json" ||
		checks["queue:pending"].(map[string]any)["observedValue"] != float64(1) {
		t.Errorf("%d %v", code, doc)
	}
	if _, ok := doc["simulation"]; ok {
		t.Errorf("simulation hors démo : %v", doc)
	}
	at.api.poll = false
	if _, doc, _ := at.do("GET", "/health", nil); doc["status"] != "warn" {
		t.Errorf("--no-poll : %v", doc)
	}
	at.st.Close()
	if code, doc, _ := at.do("GET", "/health", nil); code != 503 || doc["status"] != "fail" {
		t.Errorf("base fermée : %d %v", code, doc)
	}
}

// The request log holds the route pattern, never an id nor a number.
func TestAPIRequestLog(t *testing.T) {
	at := newAPITest(t)
	body := send("secret", "+687000001")
	body["id"] = "identifiant-prive"
	at.do("POST", "/messages", body)
	at.do("GET", "/messages/identifiant-prive", nil)
	at.do("GET", "/nulle-part", nil)
	got := strings.Join(at.logs, "\n")
	if got != "POST /messages Accepted\nGET /messages/{id} OK\nGET - Not Found" {
		t.Errorf("journal %q", got)
	}
}

// openapi.json documents exactly the API routes (research R12).
func TestOpenAPIRoutes(t *testing.T) {
	var doc struct {
		OpenAPI string                    `json:"openapi"`
		Paths   map[string]map[string]any `json:"paths"`
	}
	if err := json.Unmarshal(openapiJSON, &doc); err != nil || !strings.HasPrefix(doc.OpenAPI, "3.1") {
		t.Fatalf("openapi.json : %v %q", err, doc.OpenAPI)
	}
	var documented, served []string
	for path, ops := range doc.Paths {
		for method := range ops {
			documented = append(documented, strings.ToUpper(method)+" "+path)
		}
	}
	for _, rt := range apiRoutes {
		if rt.doc {
			served = append(served, rt.method+" "+rt.path)
		}
	}
	slices.Sort(documented)
	slices.Sort(served)
	if !slices.Equal(documented, served) {
		t.Errorf("documentées %v\nservies %v", documented, served)
	}
	if strings.Contains(string(openapiJSON), "http://") && strings.Contains(string(openapiJSON), "cdn") {
		t.Error("openapi.json pointe vers un CDN")
	}
}

// US2: an opted-out recipient is a 400 unless ignoreOptOut; a group just
// leaves it out.
func TestAPIOptOut(t *testing.T) {
	at := newAPITest(t)
	at.e.mustRun(&fakePhone{}, nil, "contact", "edit", "michele", "--sms-opt-out")
	for _, entry := range []string{"michele", "+687000001"} {
		code, doc, _ := at.do("POST", "/messages", send("Bonjour", entry))
		data, _ := doc["data"].(map[string]any)
		if code != 400 || !strings.Contains(doc["message"].(string), "refus des SMS") || data["phoneNumber"] != entry {
			t.Errorf("%s : %d %v", entry, code, doc)
		}
	}
	if n, _ := countSMS(at.st); n != 0 {
		t.Fatalf("%d SMS en file", n)
	}
	code, doc, _ := at.do("POST", "/messages", send("Bonjour", "famille"))
	if code != 202 || len(doc["recipients"].([]any)) != 3 {
		t.Errorf("groupe : %d %v", code, doc)
	}
	body := send("Bonjour", "michele")
	body["ignoreOptOut"] = true
	code, doc, _ = at.do("POST", "/messages", body)
	sms := doc["bsms"].(map[string]any)["sms"].([]any)
	if m, err := at.st.get(int64(sms[0].(map[string]any)["id"].(float64))); code != 202 || err != nil || !m.IgnoreOptOut {
		t.Errorf("ignoreOptOut : %d %v %+v", code, doc, m)
	}
	// Refused after being queued: cancelled before the transfer, with its cause.
	_, doc, _ = at.do("POST", "/messages", send("Bonjour", "zoe"))
	at.e.mustRun(&fakePhone{}, nil, "contact", "edit", "zoe", "--sms-opt-out")
	if _, err := at.st.cancelOptedOut(); err != nil {
		t.Fatal(err)
	}
	if code, got, _ := at.do("GET", "/messages/"+doc["id"].(string), nil); code != 200 ||
		!strings.Contains(fmt.Sprint(got), causeOptOut) {
		t.Errorf("annulé : %d %v", code, got)
	}
}

func TestAPIInbox(t *testing.T) {
	at := newAPITest(t)
	now := at.st.now()
	for i, m := range [][2]string{{"+687000001", "Bonjour"}, {"INFO", "Votre forfait"}, {"+687000003", "STOP"}} {
		if _, _, err := at.st.insertReceived(onePhone[0].Address, fmt.Sprint(i), m[0], now.Add(time.Duration(i-3)*time.Hour), m[1]); err != nil {
			t.Fatal(err)
		}
	}
	code, doc, _ := at.do("GET", "/inbox", nil)
	list, _ := doc["sms"].([]any)
	if code != 200 || doc["total"] != 3.0 || doc["unread"] != 3.0 || len(list) != 3 || doc["simulation"] != nil {
		t.Fatalf("%d %v", code, doc)
	}
	first := list[0].(map[string]any)
	if first["text"] != "STOP" || first["stop_request"] != true || first["read"] != false {
		t.Errorf("%v", first)
	}
	for query, want := range map[string]float64{
		"?from=michele": 1, "?from=INFO&from=zoe": 2, "?stop=true": 1, "?unread=true&limit=1": 3,
		"?since=" + url.QueryEscape(now.Add(-150*time.Minute).Format(time.RFC3339)): 2,
		"?until=" + url.QueryEscape(now.Add(-150*time.Minute).Format(time.RFC3339)): 1,
	} {
		if code, doc, _ := at.do("GET", "/inbox"+query, nil); code != 200 || doc["total"] != want {
			t.Errorf("%s : %d %v", query, code, doc)
		}
	}
	if _, doc, _ := at.do("GET", "/inbox?limit=1&offset=1", nil); len(doc["sms"].([]any)) != 1 ||
		doc["sms"].([]any)[0].(map[string]any)["text"] != "Votre forfait" {
		t.Errorf("pagination %v", doc)
	}
	for _, q := range []string{"limit=0", "limit=101", "offset=-1", "since=hier", "unread=peut-être", "from=inconnu"} {
		if code, doc, _ := at.do("GET", "/inbox?"+q, nil); code != 400 || doc["code"] != 400.0 {
			t.Errorf("%s : %d %v", q, code, doc)
		}
	}
	id := fmt.Sprint(first["id"])
	code, doc, _ = at.do("GET", "/inbox/"+id, nil)
	if c := doc["from"].(map[string]any)["contact"].(map[string]any); code != 200 || c["alias"] != "zoe" {
		t.Errorf("%d %v", code, doc)
	}
	// The API never marks read.
	if _, doc, _ := at.do("GET", "/inbox", nil); doc["unread"] != 3.0 {
		t.Errorf("lu par l'API : %v", doc["unread"])
	}
	for _, bad := range []string{"99", "abc", "0"} {
		if code, doc, _ := at.do("GET", "/inbox/"+bad, nil); code != 404 || doc["message"] != "SMS reçu introuvable" {
			t.Errorf("%s : %d %v", bad, code, doc)
		}
	}
	if code, _, _ := at.do("GET", "/inbox", nil, func(r *http.Request) { r.Header.Del("Authorization") }); code != 401 {
		t.Errorf("sans authentification : %d", code)
	}
	at.api.simulation = true
	if _, doc, _ := at.do("GET", "/inbox", nil); doc["simulation"] != true {
		t.Errorf("démo %v", doc)
	}
}

// eventsPage decodes a page of GET /events.
func eventsPage(t *testing.T, w *httptest.ResponseRecorder) eventPage {
	t.Helper()
	var p eventPage
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatalf("%v : %s", err, w.Body.String())
	}
	return p
}

func TestAPIEvents(t *testing.T) {
	at := newAPITest(t)
	at.api.st = at.st.with(sourceAPI)
	if code, _, _ := at.do("GET", "/events", nil, noAuth); code != 401 {
		t.Fatalf("sans identifiants → %d", code)
	}
	body := map[string]any{"textMessage": map[string]any{"text": "secret-api"}, "phoneNumbers": []string{"+687000005"}}
	if code, _, _ := at.do("POST", "/messages", body); code != 202 {
		t.Fatal(code)
	}
	for range 4 {
		at.st.record(event{Event: "started"})
	}
	_, _, w := at.do("GET", "/events?limit=2", nil)
	if p := eventsPage(t, w); len(p.Events) != 2 || p.Events[0].Seq != 4 || p.LastSeq != 5 || p.More || p.Missed {
		t.Errorf("derniers : %s", w.Body.String())
	}
	_, _, w = at.do("GET", "/events?after=0&source=api", nil)
	if p := eventsPage(t, w); journalNames(p.Events) != "enqueued/api" || p.LastSeq != 5 ||
		strings.Contains(w.Body.String(), "687000005") || strings.Contains(w.Body.String(), "secret-api") {
		t.Errorf("origine api : %s", w.Body.String())
	}
	if code, doc, _ := at.do("GET", "/health", nil); code != 200 || doc["events"].(map[string]any)["last_seq"] != 5.0 {
		t.Errorf("/health : %v", doc)
	}

	// SC-003: pages read while events are written, no gap nor duplicate.
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 300 {
			at.st.record(event{Event: "started"})
		}
	}()
	var seqs []int64
	after := int64(0)
	for finished := false; ; {
		select {
		case <-done:
			finished = true
		default:
		}
		_, _, w := at.do("GET", fmt.Sprintf("/events?after=%d&limit=7", after), nil)
		p := eventsPage(t, w)
		for _, ev := range p.Events {
			seqs = append(seqs, ev.Seq)
		}
		after = p.LastSeq
		if finished && !p.More {
			break
		}
	}
	for i, s := range seqs {
		if s != int64(i+1) {
			t.Fatalf("seq %d en position %d", s, i)
		}
	}
	if len(seqs) != 305 {
		t.Errorf("%d événements lus", len(seqs))
	}

	at.st.db.Exec(`DELETE FROM event WHERE seq <= 100`)
	_, _, w = at.do("GET", "/events?after=10&limit=1", nil)
	if p := eventsPage(t, w); !p.Missed || p.Events[0].Seq != 101 {
		t.Errorf("missed : %s", w.Body.String())
	}
	_, _, w = at.do("GET", "/events?after=0&level=warn&name=started", nil)
	// A filtered page still moves the cursor.
	if p := eventsPage(t, w); len(p.Events) != 0 || p.LastSeq != 200 || !p.More {
		t.Errorf("filtres : %s", w.Body.String())
	}
	at.st.record(event{Event: "mesh_node_lost", Channel: "pub"})
	_, _, w = at.do("GET", "/events?after=300&name=mesh_*", nil)
	if p := eventsPage(t, w); len(p.Events) != 1 || p.Events[0].Event != "mesh_node_lost" || p.Events[0].Channel != "pub" {
		t.Errorf("name=mesh_* : %s", w.Body.String())
	}
	at.st.record(event{Event: "mesh_rx_queued", Node: "!0000000b", Ref: 31, ID: 40, SMSID: 412})
	_, _, w = at.do("GET", "/events?after=301&name=mesh_rx_*", nil)
	if p := eventsPage(t, w); len(p.Events) != 1 || p.Events[0].Node != "!0000000b" || p.Events[0].ID != 40 ||
		p.Events[0].SMSID != 412 || !strings.Contains(w.Body.String(), `"node":"!0000000b"`) ||
		!strings.Contains(w.Body.String(), `"sms_id":412`) {
		t.Errorf("name=mesh_rx_* : %s", w.Body.String())
	}
	for _, q := range []string{"after=-1", "after=x", "limit=0", "limit=1001", "level=debug", "name=x", "name=zz*",
		"source=web", "sms=0", "since=hier"} {
		if code, doc, _ := at.do("GET", "/events?"+q, nil); code != 400 || doc["message"] == "" {
			t.Errorf("%s → %d %v", q, code, doc)
		}
	}
	at.api.simulation = true
	if _, _, w := at.do("GET", "/events?limit=1", nil); !eventsPage(t, w).Simulation {
		t.Error("simulation absente en démo")
	}
}

// openapi.json names exactly the events of the catalogue (FR-015).
func TestOpenAPIEventNames(t *testing.T) {
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Enum []string `json:"enum"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(openapiJSON, &doc); err != nil {
		t.Fatal(err)
	}
	if got := doc.Components.Schemas["EventName"].Enum; !slices.Equal(got, eventNames) {
		t.Errorf("EventName : %v", got)
	}
	if got := doc.Components.Schemas["EventSource"].Enum; !slices.Equal(got, eventSources) {
		t.Errorf("EventSource : %v", got)
	}
}
