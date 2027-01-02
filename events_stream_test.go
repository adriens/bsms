package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// sseClient opens /events/stream on srv and returns its messages, one map
// per block ("id", "event", "data", or ":" for a comment).
func sseClient(t *testing.T, at *apiTest, srv *httptest.Server, query string, header map[string]string) (<-chan map[string]string, *http.Response) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/events/stream"+query, nil)
	req.SetBasicAuth("bsms", "motdepasse-de-test")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	out := make(chan map[string]string, 16)
	go func() {
		defer close(out)
		sc := bufio.NewScanner(resp.Body)
		msg := map[string]string{}
		for sc.Scan() {
			line := sc.Text()
			if line == "" {
				if len(msg) > 0 {
					out <- msg
				}
				msg = map[string]string{}
				continue
			}
			if strings.HasPrefix(line, ":") {
				msg[":"] = strings.TrimSpace(line[1:])
				continue
			}
			k, v, _ := strings.Cut(line, ": ")
			msg[k] = v
		}
	}()
	return out, resp
}

func nextEvent(t *testing.T, msgs <-chan map[string]string) map[string]string {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case m, ok := <-msgs:
			if !ok {
				t.Fatal("flux fermé")
			}
			if m["data"] != "" || m["event"] != "" {
				return m
			}
		case <-timeout:
			t.Fatal("aucun événement")
		}
	}
}

func streamServer(t *testing.T) (*apiTest, *httptest.Server) {
	at := newAPITest(t)
	at.api.closing = make(chan struct{})
	srv := httptest.NewUnstartedServer(at.api.handler())
	srv.Config.WriteTimeout = time.Second // the stream must outlive it
	srv.Start()
	t.Cleanup(srv.Close)
	at.api.port, _ = strconv.Atoi(srv.URL[strings.LastIndex(srv.URL, ":")+1:])
	return at, srv
}

// #80: the journal as Server-Sent Events, live, resumable, filtered.
func TestEventsStream(t *testing.T) {
	at, srv := streamServer(t)
	old, err := at.st.record(event{Event: "phone_back"})
	if err != nil {
		t.Fatal(err)
	}
	msgs, resp := sseClient(t, at, srv, "", nil)
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("%d %v", resp.StatusCode, resp.Header)
	}
	// Only the new events, after the WriteTimeout of the server.
	time.Sleep(1200 * time.Millisecond)
	e, _ := at.st.record(event{Event: "connect_failed", Cause: "hors de portée", RetryIn: "30s"})
	m := nextEvent(t, msgs)
	var got event
	if err := json.Unmarshal([]byte(m["data"]), &got); err != nil || m["id"] != strconv.FormatInt(e.Seq, 10) ||
		got.Event != "connect_failed" || got.RetryIn != "30s" {
		t.Fatalf("%v %v %+v", err, m, got)
	}

	// Resumed after Last-Event-ID, filtered by level.
	at.st.record(event{Event: "phone_back"})
	resumed, _ := sseClient(t, at, srv, "?level=warn", map[string]string{"Last-Event-ID": strconv.FormatInt(old.Seq, 10)})
	if m := nextEvent(t, resumed); m["id"] != strconv.FormatInt(e.Seq, 10) {
		t.Errorf("reprise : %v", m)
	}

	// serve stops: the stream ends.
	close(at.api.closing)
	select {
	case _, ok := <-msgs:
		for ok {
			_, ok = <-msgs
		}
	case <-time.After(5 * time.Second):
		t.Error("flux non fermé à l'arrêt")
	}
}

func TestEventsStreamErrors(t *testing.T) {
	at, srv := streamServer(t)
	req, _ := http.NewRequest("GET", srv.URL+"/events/stream", nil)
	if resp, err := srv.Client().Do(req); err != nil || resp.StatusCode != 401 {
		t.Errorf("sans mot de passe : %v %v", err, resp)
	}
	for _, q := range []string{"?after=-1", "?after=x", "?level=bavard"} {
		req, _ := http.NewRequest("GET", srv.URL+"/events/stream"+q, nil)
		req.SetBasicAuth("bsms", "motdepasse-de-test")
		if resp, err := srv.Client().Do(req); err != nil || resp.StatusCode != 400 {
			t.Errorf("%s : %v %v", q, err, resp)
		}
	}
	// A client older than the purge is told so.
	at.st.record(event{Event: "phone_back"})
	at.st.record(event{Event: "phone_back"})
	at.st.db.Exec(`DELETE FROM event WHERE seq = (SELECT min(seq) FROM event)`)
	msgs, _ := sseClient(t, at, srv, "?after=0", nil)
	if m := nextEvent(t, msgs); m["event"] != "missed" {
		t.Errorf("purge non signalée : %v", m)
	}
}
