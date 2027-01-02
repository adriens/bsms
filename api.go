package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// apiServer serves the local HTTP API of bsms serve, compatible with SMS
// Gateway for Android (research R2).
type apiServer struct {
	st             *store
	user, password string
	port           int  // for the Host check (research R3)
	poll           bool // false with serve --no-poll
	wake           func()
	// logRequest receives one line per request; never a body nor an id.
	logRequest func(method, route string, status int, d time.Duration)
	tracker    *statusTracker // last status of the sending pass, may be nil
	loc        *time.Location // time zone of the dashboard, time.Local if nil
	simulation bool           // bsms demo: nothing is really sent (011)
	masked     bool           // masked pages (014); the API is never masked
	inbox      *inboxLoop     // fetches of serve, for /health; may be nil
	network    *networkLoop   // readings of the network, for /health; may be nil
	closing    chan struct{}  // closed when serve stops, ending the streams; may be nil
}

func (s *apiServer) mode() pageMode { return pageMode{s.simulation, s.masked} }

const maxAPIBody = 64 << 10

// apiRoute is one route of the API; doc tells whether openapi.json
// describes it.
type apiRoute struct {
	method, path string
	auth, doc    bool
	handle       func(*apiServer, http.ResponseWriter, *http.Request)
}

var apiRoutes = []apiRoute{
	{"POST", "/messages", true, true, (*apiServer).postMessage},
	{"POST", "/message", true, true, (*apiServer).postMessage},
	{"GET", "/messages", true, true, (*apiServer).listMessages},
	{"GET", "/messages/{id}", true, true, (*apiServer).getMessage},
	{"GET", "/message/{id}", true, true, (*apiServer).getMessage},
	{"DELETE", "/messages/{id}", true, true, (*apiServer).deleteMessage},
	{"GET", "/inbox", true, true, (*apiServer).listInbox},
	{"GET", "/inbox/{id}", true, true, (*apiServer).getInbox},
	{"GET", "/events", true, true, (*apiServer).listEvents},
	{"GET", "/events/stream", true, true, (*apiServer).eventsStream},
	{"GET", "/mesh", true, true, (*apiServer).getMesh},
	{"GET", "/mesh/channels", true, true, (*apiServer).getMeshChannels},
	{"GET", "/mesh/rights", true, true, (*apiServer).getMeshRights},
	{"GET", "/mesh/messages", true, true, (*apiServer).getMeshMessages},
	{"GET", "/mesh/trusted", true, true, (*apiServer).getMeshTrusted},
	{"GET", "/mesh/replies", true, true, (*apiServer).getMeshReplies},
	{"GET", "/health", false, true, (*apiServer).health},
	{"GET", "/metrics", false, true, (*apiServer).metrics},
	{"GET", "/openapi.json", false, false, (*apiServer).openAPI},
	{"GET", "/docs", false, false, func(_ *apiServer, w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/docs/", http.StatusMovedPermanently)
	}},
	{"GET", "/docs/", false, false, func(_ *apiServer, w http.ResponseWriter, r *http.Request) {
		docsHeaders(w)
		http.StripPrefix("/docs/", http.FileServerFS(docsFS)).ServeHTTP(w, r)
	}},
	{"GET", "/{$}", false, false, (*apiServer).home},
	{"GET", "/dashboard", true, false, (*apiServer).dashboard},
	{"GET", "/dashboard/live", true, false, (*apiServer).dashboardLive},
	{"GET", "/ui/", false, false, func(_ *apiServer, w http.ResponseWriter, r *http.Request) { serveUI(w, r) }},
}

func (s *apiServer) handler() http.Handler {
	mux := http.NewServeMux()
	for _, rt := range apiRoutes {
		handle := rt.handle
		h := func(w http.ResponseWriter, r *http.Request) { handle(s, w, r) }
		if rt.auth {
			h = s.authenticated(h)
		}
		mux.HandleFunc(rt.method+" "+rt.path, h)
	}
	return s.logged(s.localHostOnly(htmlNotFound(mux, s.mode())))
}

// statusWriter records the status of a response for the request log.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController flush a stream.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// logged writes one line per request: method, route pattern (never the
// path, which may hold an id), status, duration (research R13).
func (s *apiServer) logged(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		if s.logRequest == nil {
			return
		}
		route := "-"
		if _, path, ok := strings.Cut(r.Pattern, " "); ok {
			route = path
		}
		if route == "/{$}" {
			route = "/"
		}
		if sw.status == 0 {
			sw.status = http.StatusOK
		}
		if quietPoll(r, route, sw.status) {
			return
		}
		s.logRequest(r.Method, route, sw.status, time.Since(start))
	})
}

// quietPoll tells whether a request is a successful poll of a page, which
// would otherwise fill the log every 2 s.
func quietPoll(r *http.Request, route string, status int) bool {
	if r.Header.Get("HX-Request") != "true" || status < 200 || status > 299 {
		return false
	}
	return route == "/dashboard/live" || route == "/" && r.URL.Query().Get("part") == "status"
}

// localHostOnly refuses the requests whose Host is not the loopback address
// and port of bsms serve, against DNS rebinding (research R3).
func (s *apiServer) localHostOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.localHost(r.Host) {
			apiError(w, http.StatusMisdirectedRequest, "hôte refusé : utilise 127.0.0.1, [::1] ou localhost", nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *apiServer) localHost(hostport string) bool {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		host, port = strings.Trim(hostport, "[]"), "80"
	}
	if port != strconv.Itoa(s.port) {
		return false
	}
	switch strings.ToLower(host) {
	case "127.0.0.1", "::1", "localhost":
		return true
	}
	return false
}

// authenticated checks the Basic credentials in constant time.
func (s *apiServer) authenticated(next http.HandlerFunc) http.HandlerFunc {
	wantUser, wantPass := sha256.Sum256([]byte(s.user)), sha256.Sum256([]byte(s.password))
	return func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		gotUser, gotPass := sha256.Sum256([]byte(user)), sha256.Sum256([]byte(pass))
		if subtle.ConstantTimeCompare(gotUser[:], wantUser[:])&subtle.ConstantTimeCompare(gotPass[:], wantPass[:]) != 1 || !ok {
			w.Header().Set("WWW-Authenticate", `Basic realm="bsms", charset="UTF-8"`)
			apiError(w, http.StatusUnauthorized, "authentification requise (utilisateur et mot de passe : bsms config get)", nil)
			return
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	printJSONLine(w, v)
}

// apiErrorDoc is the ErrorResponse of SMS Gateway.
type apiErrorDoc struct {
	Code    int            `json:"code"`
	Message string         `json:"message"`
	Data    map[string]any `json:"data,omitempty"`
}

func apiError(w http.ResponseWriter, status int, message string, data map[string]any) {
	writeJSON(w, status, apiErrorDoc{status, message, data})
}

// badRequest is a validation error of a request: 400 unless status is set.
type badRequest struct {
	status  int
	message string
	data    map[string]any
}

func (e badRequest) Error() string { return e.message }

func badRequestf(format string, a ...any) badRequest {
	return badRequest{message: fmt.Sprintf(format, a...)}
}

// writeError answers a badRequest with its status, anything else with 500.
func writeError(w http.ResponseWriter, err error) {
	var br badRequest
	if errors.As(err, &br) {
		status := br.status
		if status == 0 {
			status = http.StatusBadRequest
		}
		apiError(w, status, br.message, br.data)
		return
	}
	apiError(w, http.StatusInternalServerError, "erreur interne : "+err.Error(), nil)
}

// apiRequest is the body of POST /messages. withDeliveryReport, simNumber,
// deviceId and the unknown fields are ignored.
type apiRequest struct {
	ID          string `json:"id"`
	TextMessage *struct {
		Text *string `json:"text"`
	} `json:"textMessage"`
	Message      *string         `json:"message"` // deprecated form of textMessage.text
	DataMessage  json.RawMessage `json:"dataMessage"`
	MMSMessage   json.RawMessage `json:"mmsMessage"`
	PhoneNumbers []string        `json:"phoneNumbers"`
	Priority     json.RawMessage `json:"priority"`
	TTL          *int64          `json:"ttl"`
	ValidUntil   *string         `json:"validUntil"`
	IsEncrypted  bool            `json:"isEncrypted"`
	ScheduleAt   json.RawMessage `json:"scheduleAt"`
	// IgnoreOptOut overrides the recipients' refusal of SMS (bsms extension).
	IgnoreOptOut bool `json:"ignoreOptOut"`
}

func present(raw json.RawMessage) bool { return len(raw) > 0 && string(raw) != "null" }

var messageIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,36}$`)

const maxAPIRecipients = 100

// decodeRequest reads a JSON body of at most maxAPIBody bytes.
func decodeRequest(w http.ResponseWriter, r *http.Request, v any) error {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		return badRequest{status: http.StatusUnsupportedMediaType, message: "Content-Type: application/json requis"}
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAPIBody))
	err := dec.Decode(v)
	if err == nil {
		if err = dec.Decode(&struct{}{}); err == io.EOF {
			return nil
		} else if err == nil {
			err = errors.New("plusieurs documents")
		}
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return badRequest{status: http.StatusRequestEntityTooLarge, message: fmt.Sprintf("corps trop gros (%d Kio maximum)", maxAPIBody>>10)}
	}
	return badRequestf("corps JSON invalide : %v", err)
}

// apiPriority maps the SMS Gateway priority, an integer from -128 to 127,
// or one of the names of bsms (research R9).
func apiPriority(raw json.RawMessage) (priority, error) {
	if !present(raw) {
		return low, nil
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err == nil {
		switch {
		case n < -128 || n > 127:
			return 0, badRequestf("priority hors limites : %d (-128 à 127)", n)
		case n >= 100:
			return urgent, nil
		case n >= 1:
			return high, nil
		}
		return low, nil
	}
	var name string
	if err := json.Unmarshal(raw, &name); err == nil {
		if p, err := parsePriority(name); err == nil {
			return p, nil
		}
	}
	return 0, badRequestf("priority invalide : entier de -128 à 127, ou low, high, urgent")
}

// apiDeadline is now + ttl seconds, validUntil, or now + 24 h (research R9).
func apiDeadline(req apiRequest, now time.Time) (time.Time, error) {
	switch {
	case req.TTL != nil && req.ValidUntil != nil:
		return time.Time{}, badRequestf("ttl et validUntil sont incompatibles")
	case req.TTL != nil:
		if *req.TTL <= 0 || *req.TTL > math.MaxInt64/int64(time.Second) {
			return time.Time{}, badRequestf("ttl invalide : %d (nombre de secondes positif)", *req.TTL)
		}
		return now.Add(time.Duration(*req.TTL) * time.Second).UTC(), nil
	case req.ValidUntil != nil:
		t, err := time.Parse(time.RFC3339, *req.ValidUntil)
		if err != nil {
			return time.Time{}, badRequestf("validUntil invalide : date RFC 3339 attendue (ex. 2026-12-31T18:00:00+11:00)")
		}
		if !t.After(now) {
			return time.Time{}, badRequestf("validUntil doit désigner un instant futur")
		}
		return t.UTC(), nil
	}
	return now.Add(24 * time.Hour).UTC(), nil
}

// apiRecipients resolves each phoneNumbers entry like bsms send, keeping
// the first SMS of each number. The first invalid entry fails the request
// (research R11).
func apiRecipients(st *store, entries []string, ignoreOptOut bool) ([]queuedRecipient, error) {
	if len(entries) == 0 || len(entries) > maxAPIRecipients {
		return nil, badRequestf("phoneNumbers : de 1 à %d destinataires", maxAPIRecipients)
	}
	var rows []queuedRecipient
	seen := map[string]bool{}
	for _, entry := range entries {
		fail := func(msg string) error {
			return badRequest{message: msg, data: map[string]any{"phoneNumber": entry}}
		}
		if strings.TrimSpace(entry) == "" {
			return nil, fail("destinataire vide")
		}
		list, group, _, err := prepareRecipients(st, entry, ignoreOptOut)
		var ue usageError
		var nf notFoundError
		var oo optOutError
		switch {
		case errors.As(err, &oo):
			return nil, fail("destinataire en refus des SMS : " + entry)
		case errors.As(err, &ue) || errors.As(err, &nf) || errors.Is(err, errAllOptedOut):
			return nil, fail(err.Error())
		case err != nil:
			return nil, err
		}
		for _, r := range list {
			if !seen[r.Number] {
				seen[r.Number] = true
				rows = append(rows, queuedRecipient{r, group})
			}
		}
	}
	return rows, nil
}

func (s *apiServer) postMessage(w http.ResponseWriter, r *http.Request) {
	msg, err := s.enqueue(w, r)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.wake != nil {
		s.wake()
	}
	writeJSON(w, http.StatusAccepted, messageDoc(msg))
}

func (s *apiServer) enqueue(w http.ResponseWriter, r *http.Request) (apiMessageRow, error) {
	var req apiRequest
	if err := decodeRequest(w, r, &req); err != nil {
		return apiMessageRow{}, err
	}
	switch {
	case present(req.DataMessage) || present(req.MMSMessage):
		return apiMessageRow{}, badRequestf("seuls les messages texte sont pris en charge (textMessage)")
	case req.IsEncrypted:
		return apiMessageRow{}, badRequestf("messages chiffrés non pris en charge (isEncrypted)")
	case present(req.ScheduleAt):
		return apiMessageRow{}, badRequestf("envoi programmé non pris en charge (scheduleAt) : les SMS partent dès que possible")
	}
	var text *string
	if req.TextMessage != nil {
		text = req.TextMessage.Text
	}
	if text == nil {
		text = req.Message
	}
	if text == nil {
		return apiMessageRow{}, badRequestf("texte manquant : textMessage.text")
	}
	normalized, enc, n, err := prepareText(*text)
	if err != nil {
		return apiMessageRow{}, badRequestf("%v", err)
	}
	id := req.ID
	if id == "" {
		id = randomBase62(21)
	} else if !messageIDRe.MatchString(id) {
		return apiMessageRow{}, badRequestf("id invalide : 1 à 36 caractères parmi A-Z, a-z, 0-9, « _ » et « - »")
	}
	p, err := apiPriority(req.Priority)
	if err != nil {
		return apiMessageRow{}, err
	}
	deadline, err := apiDeadline(req, s.st.now())
	if err != nil {
		return apiMessageRow{}, err
	}
	rows, err := apiRecipients(s.st, req.PhoneNumbers, req.IgnoreOptOut)
	if err != nil {
		return apiMessageRow{}, err
	}
	msg, err := s.st.enqueueMessage(id, rows, normalized, enc, n, p, deadline)
	if errors.Is(err, errMessageExists) {
		return msg, badRequest{status: http.StatusConflict, message: "un message porte déjà cet id : rien n'a été mis en file"}
	}
	return msg, err
}

func (s *apiServer) getMessage(w http.ResponseWriter, r *http.Request) {
	msg, err := s.st.getMessage(r.PathValue("id"))
	s.writeMessage(w, msg, err)
}

func (s *apiServer) deleteMessage(w http.ResponseWriter, r *http.Request) {
	msg, err := s.st.cancelMessage(r.PathValue("id"))
	s.writeMessage(w, msg, err)
}

func (s *apiServer) writeMessage(w http.ResponseWriter, msg apiMessageRow, err error) {
	switch {
	case errors.Is(err, errMessageNotFound):
		apiError(w, http.StatusNotFound, "message introuvable", nil)
	case err != nil:
		writeError(w, err)
	default:
		writeJSON(w, http.StatusOK, messageDoc(msg))
	}
}

var apiStates = []string{"Pending", "Processed", "Failed", "Cancelled"}

func (s *apiServer) listMessages(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	state := q.Get("state")
	if state != "" && !containsString(apiStates, state) {
		apiError(w, http.StatusBadRequest, "state invalide : "+strings.Join(apiStates, ", "), nil)
		return
	}
	limit, offset := 50, 0
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			apiError(w, http.StatusBadRequest, "limit invalide : de 1 à 100", nil)
			return
		}
		limit = n
	}
	if v := q.Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			apiError(w, http.StatusBadRequest, "offset invalide : entier positif ou nul", nil)
			return
		}
		offset = n
	}
	all, err := s.st.listMessages()
	if err != nil {
		writeError(w, err)
		return
	}
	docs := []apiMessageDoc{}
	for _, m := range all {
		if d := messageDoc(m); state == "" || d.State == state {
			docs = append(docs, d)
		}
	}
	w.Header().Set("X-Total-Count", strconv.Itoa(len(docs)))
	start := min(offset, len(docs))
	docs = docs[start : start+min(limit, len(docs)-start)]
	writeJSON(w, http.StatusOK, docs)
}

// listInbox lists the received SMS (contracts/api.md); it never marks them
// read.
func (s *apiServer) listInbox(w http.ResponseWriter, r *http.Request) {
	f, err := s.inboxFilter(r.URL.Query())
	if err != nil {
		writeError(w, err)
		return
	}
	list, total, unread, err := s.st.listReceived(f)
	if err != nil {
		writeError(w, err)
		return
	}
	items, _, err := s.st.receivedWithSenders(list)
	if err != nil {
		writeError(w, err)
		return
	}
	doc := map[string]any{"sms": items, "total": total, "unread": unread}
	if s.simulation {
		doc["simulation"] = true
	}
	writeJSON(w, http.StatusOK, doc)
}

// listEvents reads the journal after a cursor (contracts/api.md): without
// after, the last limit events; always oldest first.
func (s *apiServer) listEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	after, limit := int64(-1), 100
	if v := q.Get("after"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			apiError(w, http.StatusBadRequest, "after invalide : seq entier positif ou nul", nil)
			return
		}
		after = n
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 1000 {
			apiError(w, http.StatusBadRequest, "limit invalide : de 1 à 1000", nil)
			return
		}
		limit = n
	}
	f, err := eventQueryFilter(q)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := s.st.eventsAfter(after, limit, f)
	if err != nil {
		writeError(w, err)
		return
	}
	p.Simulation = s.simulation
	writeJSON(w, http.StatusOK, p)
}

// eventQueryFilter reads the filters of GET /events.
func eventQueryFilter(q url.Values) (eventFilter, error) {
	var f eventFilter
	for name, dst := range map[string]*time.Time{"since": &f.Since, "until": &f.Until} {
		if v := q.Get(name); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				return f, badRequestf("%s invalide : date RFC 3339 attendue", name)
			}
			*dst = t
		}
	}
	for name, dst := range map[string]*int64{"sms": &f.SMS, "received": &f.Received} {
		if v := q.Get(name); v != "" {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n < 1 {
				return f, badRequestf("%s invalide : identifiant entier positif", name)
			}
			*dst = n
		}
	}
	if f.Level = q.Get("level"); f.Level != "" {
		if _, ok := levelRanks[f.Level]; !ok {
			return f, badRequestf("level invalide : info, warn ou error")
		}
	}
	names, bad := expandEventNames(q["name"])
	if bad != "" {
		return f, badRequestf("name inconnu : %q", bad)
	}
	for _, src := range q["source"] {
		if !slices.Contains(eventSources, src) {
			return f, badRequestf("source invalide : %s", strings.Join(eventSources, ", "))
		}
	}
	f.Names, f.Sources = names, q["source"]
	return f, nil
}

func (s *apiServer) inboxFilter(q url.Values) (inboxFilter, error) {
	f := inboxFilter{Limit: 50}
	for _, name := range []string{"since", "until"} {
		v := q.Get(name)
		if v == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return f, badRequestf("%s invalide : date RFC 3339 attendue", name)
		}
		if name == "since" {
			f.Since = t
		} else {
			f.Until = t
		}
	}
	for name, dst := range map[string]*bool{"unread": &f.Unread, "stop": &f.Stop} {
		if v := q.Get(name); v != "" {
			b, err := strconv.ParseBool(v)
			if err != nil {
				return f, badRequestf("%s invalide : true ou false", name)
			}
			*dst = b
		}
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			return f, badRequestf("limit invalide : de 1 à 100")
		}
		f.Limit = n
	}
	if v := q.Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return f, badRequestf("offset invalide : entier positif ou nul")
		}
		f.Offset = n
	}
	if from := q["from"]; len(from) > 0 {
		f.HasFrom = true
		var err error
		if f.Numbers, f.Senders, err = s.st.fromFilter(from); err != nil {
			return f, badRequestf("from invalide : %v", err)
		}
	}
	return f, nil
}

func (s *apiServer) getInbox(w http.ResponseWriter, r *http.Request) {
	var m receivedSMS
	err := errReceivedNotFound
	if id, perr := strconv.ParseInt(r.PathValue("id"), 10, 64); perr == nil {
		m, err = s.st.getReceived(id)
	}
	switch {
	case errors.Is(err, errReceivedNotFound):
		apiError(w, http.StatusNotFound, errReceivedNotFound.Error(), nil)
		return
	case err != nil:
		writeError(w, err)
		return
	}
	sd, err := resolveSender(s.st.db, m)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, newReceivedJSON(m, sd))
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// apiMessageDoc is the GetMessageResponse of SMS Gateway, plus the bsms
// extension with the exact state of each SMS.
type apiMessageDoc struct {
	ID          string            `json:"id"`
	DeviceID    string            `json:"deviceId"`
	State       string            `json:"state"`
	IsHashed    bool              `json:"isHashed"`
	IsEncrypted bool              `json:"isEncrypted"`
	Recipients  []apiRecipientDoc `json:"recipients"`
	States      map[string]string `json:"states"`
	BSMS        apiExtension      `json:"bsms"`
}

type apiRecipientDoc struct {
	PhoneNumber string  `json:"phoneNumber"`
	State       string  `json:"state"`
	Error       *string `json:"error,omitempty"`
}

type apiExtension struct {
	Priority   priority    `json:"priority"`
	ValidUntil instant     `json:"validUntil"`
	SMS        []apiSMSDoc `json:"sms"`
}

type apiSMSDoc struct {
	ID          int64   `json:"id"`
	PhoneNumber string  `json:"phoneNumber"`
	State       string  `json:"state"`
	Alias       *string `json:"alias"`
	Group       *string `json:"group"`
}

const unknownResult = "résultat inconnu : le SMS a peut-être été envoyé, ne pas renvoyer"

// recipientState maps a queue state to the API (research R8).
func recipientState(m queuedSMS) (string, *string) {
	text := func(s string) *string { return &s }
	switch m.State {
	case statePending, stateSending:
		return "Pending", nil
	case stateSent:
		return "Processed", nil
	case stateRejected:
		if m.LastError != nil {
			return "Failed", text(*m.LastError)
		}
		return "Failed", text("rejeté par le téléphone")
	case stateExpired:
		return "Failed", text("expiré")
	case stateUnknown:
		return "Processed", text(unknownResult)
	}
	// A user cancel has no cause; a cancel for opt-out has one.
	return "Cancelled", m.LastError
}

// messageDoc derives the state of a message from its SMS: Pending if one is
// pending, otherwise Failed if one failed, Cancelled if all are cancelled,
// Processed otherwise (research R8).
func messageDoc(msg apiMessageRow) apiMessageDoc {
	d := apiMessageDoc{ID: msg.ID, Recipients: []apiRecipientDoc{}, States: map[string]string{},
		BSMS: apiExtension{SMS: []apiSMSDoc{}}}
	count := map[string]int{}
	for _, m := range msg.SMS {
		state, errText := recipientState(m)
		count[state]++
		d.Recipients = append(d.Recipients, apiRecipientDoc{m.Number, state, errText})
		d.BSMS.SMS = append(d.BSMS.SMS, apiSMSDoc{m.ID, m.Number, m.State, m.Alias, m.Group})
		d.BSMS.Priority, d.BSMS.ValidUntil = m.Priority, m.Deadline
	}
	switch {
	case count["Pending"] > 0:
		d.State = "Pending"
	case count["Failed"] > 0:
		d.State = "Failed"
	case count["Cancelled"] == len(msg.SMS):
		d.State = "Cancelled"
	default:
		d.State = "Processed"
	}
	return d
}

type healthCheck struct {
	Status        string `json:"status"`
	ObservedValue *int   `json:"observedValue,omitempty"`
	Description   string `json:"description,omitempty"`
	Output        string `json:"output,omitempty"`
}

func (s *apiServer) health(w http.ResponseWriter, _ *http.Request) {
	v := version
	if v == "" {
		v = "dev"
	}
	poll := healthCheck{Status: "pass", Description: "envoi actif"}
	switch {
	case !s.poll:
		poll = healthCheck{Status: "warn", Description: "envoi désactivé (serve --no-poll) : les messages restent en file"}
	case s.simulation:
		poll.Description = "envoi simulé : aucun SMS réel"
	}
	doc := map[string]any{"status": poll.Status, "version": v}
	if s.simulation {
		doc["simulation"] = true
	}
	status := http.StatusOK
	pending, _, err := s.st.countActive()
	queue := healthCheck{Status: "pass", ObservedValue: &pending}
	if err != nil {
		queue = healthCheck{Status: "fail", Output: "base illisible"}
		doc["status"], status = "fail", http.StatusServiceUnavailable
	}
	doc["checks"] = map[string]healthCheck{"queue:pending": queue, "poll": poll}
	if seq, err := s.st.lastSeq(); err == nil {
		ev := map[string]any{"last_seq": seq}
		if f, err := s.st.eventsFileStatus(s.st.db); err == nil {
			ev["file"] = f.Path != ""
			if f.Error != "" {
				ev["file_error"] = f.Error
			}
		}
		doc["events"] = ev
	}
	if s.inbox != nil {
		doc["inbox"] = s.inbox.health()
	} else if c, err := s.st.inboxConfig(); err == nil {
		doc["inbox"] = inboxHealth{Enabled: c.Enabled}
	}
	if s.network != nil {
		doc["network"] = s.network.health()
	}
	w.Header().Set("Content-Type", "application/health+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	printJSONLine(w, doc)
}

func (s *apiServer) openAPI(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Write(openapiJSON)
}
