package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// viewEvents is the event journal (015): read only (contracts/console-web.md).
const viewEvents = "events"

// tuiEventLimit is the number of events loaded, the newest first.
const tuiEventLimit = 200

var eventHeaders = []string{"DATE", "NIVEAU", "ORIGINE", "ÉVÉNEMENT", "SMS", "DÉTAIL"}

// reloadEvents reads the latest events, filtered on name, label, origin,
// level or SMS number.
func (m *tuiModel) reloadEvents(v *tuiView) error {
	list, err := m.st.events(eventFilter{Limit: tuiEventLimit})
	if err != nil {
		return err
	}
	if v.total, err = m.st.countEvents(eventFilter{}); err != nil {
		return err
	}
	v.events = list
	if v.filter != "" {
		v.events = nil
		for _, e := range list {
			if eventMatches(e, v.filter) {
				v.events = append(v.events, e)
			}
		}
		v.total = len(v.events)
	}
	return nil
}

// eventMatches tells whether e matches the filter: an SMS number (12 or #12)
// matches the SMS concerned or linked, any other text the name, label,
// origin or level.
func eventMatches(e event, filter string) bool {
	if n, err := strconv.ParseInt(strings.TrimPrefix(filter, "#"), 10, 64); err == nil {
		return e.ID == n || e.Ref == n
	}
	text := strings.Join([]string{e.Event, eventLabel(e.Event), e.Source, sourceLabel(e.Source),
		eventLevelName(e.Event), eventSubject(e)}, "\n")
	return strings.Contains(strings.ToLower(text), strings.ToLower(filter))
}

func (m *tuiModel) renderEventCells(v *tuiView) {
	today := m.st.now().Local().Format(time.DateOnly)
	cells := make([][]string, len(v.events))
	for i, e := range v.events {
		l := e.Time.Local()
		when := l.Format("02/01 15:04:05")
		if l.Format(time.DateOnly) == today {
			when = l.Format("15:04:05")
		}
		level := eventLevel(e.Event)
		var detail []string
		if e.Cause != "" {
			detail = append(detail, e.Cause)
		}
		if e.RetryIn != "" {
			detail = append(detail, "nouvel essai dans "+e.RetryIn)
		}
		cells[i] = []string{when, levelColors[level].Render(strings.TrimSpace(levelNames[level])),
			sourceLabel(e.Source), eventSymbol(e.Event) + " " + eventLabel(e.Event),
			eventSubject(e), cleanText(strings.Join(detail, " · "), false)}
	}
	v.setCells(eventHeaders, cells)
}

// openEvent shows the SMS of the event in the tab where it is now: queue,
// history or DLQ by its state, reçus for a received SMS.
func (m *tuiModel) openEvent(e event) {
	if e.ID == 0 {
		m.status = "cet événement ne concerne pas un SMS"
		return
	}
	kind := viewInbox
	if holdsInboxID(e.Event) {
		if _, err := m.st.getReceived(e.ID); err != nil {
			m.status = fmt.Sprintf("le SMS reçu #%d n'existe plus", e.ID)
			return
		}
	} else {
		if e.Queue != m.st.queue {
			m.status = fmt.Sprintf("#%d appartient à la file %s", e.ID, e.Queue)
			return
		}
		s, err := m.st.get(e.ID)
		if err != nil {
			m.status = fmt.Sprintf("#%d n'existe plus", e.ID)
			return
		}
		switch {
		case s.State == statePending || s.State == stateSending:
			kind = viewQueue
		case isDLQState(s.State):
			kind = viewDLQ
		default:
			kind = viewHistory
		}
	}
	m.views[kind].filter = ""
	m.switchView(kind)
	m.view().selectID(e.ID, m.pageSize())
}

func isDLQState(state string) bool {
	for _, s := range dlqStates {
		if s == state {
			return true
		}
	}
	return false
}

// eventsKey runs the keys of the journal; it reports whether the key was used.
func (m *tuiModel) eventsKey(key string) bool {
	switch key {
	case "c", "o", "r", "a", "e", "x", "delete", "ctrl+d":
		m.status = "sans effet dans le journal (lecture seule)"
		return true
	}
	return false
}
