package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// streamPing is the interval of the comments that keep an idle stream open
// through proxies and tell a gone client.
var streamPing = 15 * time.Second

// eventsStream serves the journal as Server-Sent Events (#80): one message
// per event, its seq as id, the same JSON and filters as GET /events. It
// starts after Last-Event-ID or ?after=, else with the next event; it ends
// when the client leaves or serve stops.
func (s *apiServer) eventsStream(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f, err := eventQueryFilter(q)
	if err != nil {
		writeError(w, err)
		return
	}
	from := strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	if from == "" {
		from = q.Get("after")
	}
	var after int64
	if from != "" {
		if after, err = strconv.ParseInt(from, 10, 64); err != nil || after < 0 {
			apiError(w, http.StatusBadRequest, "Last-Event-ID ou after invalide : seq entier positif ou nul", nil)
			return
		}
	} else if after, err = s.st.lastSeq(); err != nil {
		writeError(w, err)
		return
	}
	var minSeq int64
	if err := s.st.db.QueryRow(`SELECT coalesce(min(seq), 0) FROM event`).Scan(&minSeq); err != nil {
		writeError(w, err)
		return
	}

	rc := http.NewResponseController(w)
	rc.SetWriteDeadline(time.Time{}) // a stream outlives serve's WriteTimeout
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "retry: 3000\n\n")
	if minSeq > 0 && after < minSeq-1 {
		// Events were purged since the client's last one.
		fmt.Fprintf(w, "event: missed\ndata: {\"after\":%d,\"first_seq\":%d}\n\n", after, minSeq)
	}
	if rc.Flush() != nil {
		return
	}

	ctx := r.Context()
	fl := s.st.follow(ctx, after, f)
	defer fl.Close()
	type batch struct {
		evs []event
		err error
	}
	next := make(chan batch)
	go func() {
		defer close(next)
		for {
			evs, err := fl.next(ctx)
			select {
			case next <- batch{evs, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	ping := time.NewTicker(streamPing)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.closing:
			return
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
		case b, ok := <-next:
			if !ok || b.err != nil {
				return
			}
			for _, e := range b.evs {
				data, err := json.Marshal(e)
				if err != nil {
					return
				}
				fmt.Fprintf(w, "id: %d\ndata: %s\n\n", e.Seq, data)
			}
		}
		if rc.Flush() != nil {
			return
		}
	}
}
