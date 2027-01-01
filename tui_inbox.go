package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// viewInbox is the received SMS (013): read only, besides marking read.
const viewInbox = "inbox"

// reloadInbox reads the received SMS, filtered on the sender (alias, name,
// number or sender name), the most recent first.
func (m *tuiModel) reloadInbox(v *tuiView) error {
	list, total, _, err := m.st.listReceived(inboxFilter{Limit: tuiLimit})
	if err != nil {
		return err
	}
	_, senders, err := m.st.receivedWithSenders(list)
	if err != nil {
		return err
	}
	v.received, v.senders, v.total = list, senders, total
	if frag := strings.ToLower(v.filter); frag != "" {
		v.received, v.senders = nil, nil
		for i, s := range senders {
			if s.matches(frag) {
				v.received, v.senders = append(v.received, list[i]), append(v.senders, s)
			}
		}
		v.total = len(v.received)
	}
	if m.received != nil {
		r, err := m.st.getReceived(m.received.ID)
		if err != nil {
			m.received, m.status = nil, fmt.Sprintf("le SMS reçu #%d n'existe plus", m.received.ID)
			return nil
		}
		s, err := resolveSender(m.st.db, r)
		if err != nil {
			return err
		}
		m.received, m.receivedFrom = &r, s
	}
	return nil
}

// matches tells whether the sender's alias, name, number or raw name
// contains frag (lower case).
func (s sender) matches(frag string) bool {
	text := []string{s.Raw, deref(s.Number)}
	text = append(text, s.Ambiguous...)
	if c := s.Contact; c != nil {
		text = append(text, c.Alias, c.label())
	}
	return strings.Contains(strings.ToLower(strings.Join(text, "\n")), frag)
}

func (m *tuiModel) renderInboxCells(v *tuiView) {
	r := renderer{m.styles, m.st.now().Local().Format("2006-01-02"), m.show}
	cells := make([][]string, len(v.received))
	for i, s := range v.received {
		cells[i] = r.receivedRow(s, v.senders[i])
		cells[i][3] = cleanText(cells[i][3], false)
	}
	v.setCells(receivedHeaders, cells)
}

// openReceived shows a received SMS and marks it read (contracts/console-web.md).
func (m *tuiModel) openReceived(id int64) {
	if err := m.st.markReceivedRead(id); err != nil {
		m.status = "lecture de la base : " + err.Error()
		return
	}
	m.received = &receivedSMS{ID: id}
	m.reloadOrReport()
}

// inboxKey runs the keys of the received SMS view; it reports whether the
// key was used.
func (m *tuiModel) inboxKey(key string) bool {
	switch key {
	case "c", "o", "r", "a", "e", "x", "delete", "ctrl+d":
		m.status = "sans effet dans l'onglet reçus (lecture seule ; désinscription : bsms inbox stop <id>)"
		return true
	case "esc":
		if m.received != nil {
			m.received = nil
			return true
		}
	}
	return m.received != nil
}

// receivedLines shows a received SMS in full.
func (m *tuiModel) receivedLines() []string {
	s, from := *m.received, m.receivedFrom
	var lines []string
	add := func(label, value string) {
		if value != "" {
			lines = append(lines, m.styles.header.Render(pad(label, 20))+value)
		}
	}
	who := s.Sender
	if from.Number != nil && (from.Contact != nil || len(from.Ambiguous) > 0) {
		who = from.label(m.show) + " (" + m.show.number(*from.Number) + ")"
	} else {
		who = from.label(m.show)
	}
	add("reçu le", s.ReceivedAt.Local().Format("2006-01-02 15:04"))
	add("de", cleanText(who, false))
	if from.Contact != nil {
		add("identifiant client", cleanText(m.show.secret(deref(from.Contact.ClientID)), false))
	}
	switch {
	case s.StopAppliedAt != nil:
		add("désinscription", "appliquée le "+s.StopAppliedAt.Local().Format("2006-01-02 15:04"))
	case s.StopRequest:
		add("désinscription", m.styles.warning.Render(fmt.Sprintf("demandée — bsms inbox stop %d pour l'appliquer", s.ID)))
	}
	lines = append(lines, "", m.styles.header.Render("texte"))
	for _, l := range strings.Split(ansi.Wrap(cleanText(m.show.text(s.Text), true), m.width-2, ""), "\n") {
		lines = append(lines, "  "+l)
	}
	return append(lines, "", m.styles.disconnected.Render("Échap : retour"))
}

// inboxEmpty is the empty received SMS view, with the command enabling the
// reception when it is disabled.
func (m *tuiModel) inboxEmpty() []string {
	if c, err := m.st.inboxConfig(); err == nil && !c.Enabled {
		return []string{"  aucun SMS reçu", "  " + m.styles.warning.Render(inboxDisabledHint)}
	}
	return []string{"  aucun SMS reçu : bsms serve les relève"}
}
