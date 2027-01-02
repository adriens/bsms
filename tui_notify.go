package main

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Desktop notifications of the console (#107): a received SMS, a failed SMS,
// the phone lost or back, an unsubscribe request. Never the text of an SMS.

// consoleNotifyS turns the notifications on or off (on by default).
const consoleNotifyS = "console.notify"

// notifyEvents are the journal events that may notify.
var notifyEvents = []string{"sms_received", "rejected", "unknown", "expired", "connect_failed", "phone_back"}

// notifyBatch bounds one read of the journal; notifyShown bounds the senders
// or SMS listed in one notification.
const (
	notifyBatch = 500
	notifyShown = 3
)

func parseConsoleNotify(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "on":
		return true, nil
	case "off":
		return false, nil
	}
	b, err := strconv.ParseBool(s)
	if err != nil {
		return false, usagef("notifications invalides : %q (on ou off)", s)
	}
	return b, nil
}

// consoleNotify reads the setting console.notify.
func (st *store) consoleNotify() (bool, error) {
	v, err := getSetting(st.db, consoleNotifyS)
	if err != nil {
		return false, err
	}
	return parseConsoleNotify(v)
}

// toggleNotify switches the notifications for this session only (key n).
func (m *tuiModel) toggleNotify() {
	m.notify = !m.notify
	m.status = "notifications coupées"
	if m.notify {
		m.status = "notifications activées"
		// Only what happens from now on: no flood of what was missed.
		if seq, err := m.st.lastSeq(); err == nil {
			m.notifySeq = seq
		}
	}
}

// notifyNew reads the journal after the last event seen and returns the
// notifications of the new events, grouped: nil when there is none.
func (m *tuiModel) notifyNew() tea.Cmd {
	if !m.notify {
		return nil
	}
	var list []event
	for range 20 {
		p, err := m.st.eventsAfter(m.notifySeq, notifyBatch, eventFilter{Names: notifyEvents})
		if err != nil {
			return nil
		}
		list = append(list, p.Events...)
		m.notifySeq = max(m.notifySeq, p.LastSeq)
		if !p.More {
			break
		}
	}
	m.notifier.masked = m.show.masked
	var cmds []tea.Cmd
	for _, n := range m.notifier.notifications(list) {
		n.OnlyWhenUnfocused = true
		cmds = append(cmds, tea.SendNotification(n))
	}
	return tea.Batch(cmds...)
}

// notifier turns journal events into desktop notifications, for the console
// and for bsms serve in a terminal.
type notifier struct {
	st        *store
	masked    bool // senders shown masked, never as an alias
	phoneDown bool // a disconnection was notified, its retries are not
}

// notifications turns new events, oldest first, into at most one
// notification per kind: received SMS, unsubscribe requests, failures and
// the phone's state.
func (m *notifier) notifications(list []event) []tea.Notification {
	var received, stops, failed []string
	var phone *tea.Notification
	for _, e := range list {
		switch e.Event {
		case "sms_received":
			from, stop := m.notifySender(e.ID)
			if stop {
				stops = append(stops, from)
			} else {
				received = append(received, from)
			}
		case "rejected", "unknown", "expired":
			failed = append(failed, fmt.Sprintf("#%d %s", e.ID, eventLabel(e.Event)))
		case "connect_failed":
			if m.phoneDown {
				continue // the retries of the same outage
			}
			m.phoneDown = true
			body := "connexion Bluetooth impossible"
			if e.Cause != "" {
				body = scrubNumbers(cleanText(e.Cause, false))
			}
			if e.RetryIn != "" {
				body += " · nouvel essai dans " + e.RetryIn
			}
			phone = &tea.Notification{Title: m.notifyTitle("Téléphone déconnecté"), Body: body, Urgency: tea.UrgencyHigh}
		case "phone_back":
			m.phoneDown = false
			phone = &tea.Notification{Title: m.notifyTitle("Téléphone de retour"), Body: "connexion Bluetooth rétablie"}
		}
	}
	var out []tea.Notification
	if len(received) > 0 {
		title := "SMS reçu"
		if len(received) > 1 {
			title = fmt.Sprintf("%d SMS reçus", len(received))
		}
		out = append(out, tea.Notification{Title: m.notifyTitle(title), Body: "de " + shortList(received)})
	}
	if len(stops) > 0 {
		title := "Demande STOP reçue"
		if len(stops) > 1 {
			title = fmt.Sprintf("%d demandes STOP reçues", len(stops))
		}
		out = append(out, tea.Notification{Title: m.notifyTitle(title),
			Body: "de " + shortList(stops) + " · bsms inbox stop <id> pour l'appliquer"})
	}
	if len(failed) > 0 {
		title := "SMS en échec (DLQ)"
		if len(failed) > 1 {
			title = fmt.Sprintf("%d SMS en échec (DLQ)", len(failed))
		}
		out = append(out, tea.Notification{Title: m.notifyTitle(title), Body: shortList(failed), Urgency: tea.UrgencyHigh})
	}
	if phone != nil {
		out = append(out, *phone)
	}
	return out
}

func (m *notifier) notifyTitle(s string) string {
	if m.st.demo {
		return "bsms (simulation) — " + s
	}
	return "bsms — " + s
}

// notifySender is who sent the received SMS id, as a notification may show
// it: the contact's alias or the masked number; with --mask (or m), the
// masked number only. stop tells whether the SMS asks to unsubscribe.
func (m *notifier) notifySender(id int64) (from string, stop bool) {
	r, err := m.st.getReceived(id)
	if err != nil {
		return "expéditeur inconnu", false
	}
	s, err := resolveSender(m.st.db, r)
	switch {
	case err == nil && s.Contact != nil && !m.masked:
		from = s.Contact.Alias
	case s.Number != nil:
		from = maskNumber(*s.Number)
	default:
		from = scrubNumbers(r.Sender)
	}
	return cleanText(from, false), r.StopRequest
}

// shortList joins the first items: "a, b, c et 2 autres".
func shortList(items []string) string {
	if len(items) <= notifyShown {
		return strings.Join(items, ", ")
	}
	return fmt.Sprintf("%s et %d autres", strings.Join(items[:notifyShown], ", "), len(items)-notifyShown)
}
