package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// tuiCounts are the address book counters of tabs 4 and 5 (data-model.md,
// tuiCounts), over the whole address book.
type tuiCounts struct {
	contacts, optedOut, groups int
}

// tuiMembers is the members screen of a group (data-model.md, tuiMembers).
type tuiMembers struct {
	group    group
	contacts []contact
	member   map[string]bool // by alias key
	cursor   int
	offset   int
	filter   string
}

var (
	contactHeaders = []string{"NOM", "ALIAS", "NUMÉRO", "CLIENT", "GROUPES", "REFUS"}
	groupHeaders   = []string{"GROUPE", "MEMBRES", "DESCRIPTION"}
)

// reloadBook reads the address book and the groups once: the view, the
// counters, the card and the members screen (research.md R7).
func (m *tuiModel) reloadBook(v *tuiView) error {
	all, err := m.st.listContacts("")
	if err != nil {
		return err
	}
	groups, err := m.st.listGroups()
	if err != nil {
		return err
	}
	m.book = tuiCounts{contacts: len(all), groups: len(groups)}
	for _, c := range all {
		if c.SMSOptOut {
			m.book.optedOut++
		}
	}
	frag := strings.ToLower(v.filter)
	switch v.kind {
	case viewContacts:
		v.contacts = filterContacts(all, frag)
		v.total = len(v.contacts)
	case viewGroups:
		v.groups = v.groups[:0]
		for _, g := range groups {
			if frag == "" || strings.Contains(strings.ToLower(g.Name+"\n"+deref(g.Description)), frag) {
				v.groups = append(v.groups, g)
			}
		}
		v.total = len(v.groups)
	}
	if m.card != nil {
		m.card = nil
		for i := range all {
			if all[i].ID == m.cardOf {
				m.card = &all[i]
			}
		}
		if m.card == nil {
			m.status = "le contact n'existe plus"
		}
	}
	if m.members != nil {
		m.reloadMembers(all, groups)
	}
	return nil
}

func filterContacts(all []contact, frag string) []contact {
	if frag == "" {
		return all
	}
	list := []contact{}
	for _, c := range all {
		if c.matches(frag) {
			list = append(list, c)
		}
	}
	return list
}

func (m *tuiModel) reloadMembers(all []contact, groups []group) {
	ms := m.members
	found := false
	for _, g := range groups {
		if g.ID == ms.group.ID {
			ms.group, found = g, true
		}
	}
	if !found {
		m.members, m.status = nil, "le groupe n'existe plus"
		return
	}
	ms.member = map[string]bool{}
	for _, a := range ms.group.Members {
		ms.member[aliasKey(a)] = true
	}
	ms.contacts = filterContacts(all, strings.ToLower(ms.filter))
	ms.cursor = max(min(ms.cursor, len(ms.contacts)-1), 0)
}

// renderBookCells formats the rows of the contacts or groups view.
func (m *tuiModel) renderBookCells(v *tuiView) {
	var cells [][]string
	headers := groupHeaders
	if v.kind == viewContacts {
		headers = contactHeaders
		for _, c := range v.contacts {
			refusal := ""
			if c.SMSOptOut {
				refusal = m.styles.warning.Render("refus")
			}
			cells = append(cells, []string{cleanText(m.show.label(c.label(), c.Alias), false), cleanText(c.Alias, false),
				cleanText(m.show.number(c.Number), false), cleanText(m.show.secret(deref(c.ClientID)), false),
				cleanText(strings.Join(c.Groups, ", "), false), refusal})
		}
	} else {
		for _, g := range v.groups {
			cells = append(cells, []string{cleanText(g.Name, false), fmt.Sprint(len(g.Members)),
				cleanText(deref(g.Description), false)})
		}
	}
	v.setCells(headers, cells)
}

// bookKey runs the keys of the contacts and groups views; it reports whether
// the key was used.
func (m *tuiModel) bookKey(key string) bool {
	where := tuiViewTitles[m.cur]
	if m.members != nil {
		return false
	}
	switch key {
	case "c", "o", "r":
		if m.detail == nil {
			m.status = "sans effet dans l'onglet " + where
		}
	case "a":
		if m.cur == viewContacts {
			if !m.maskBlocked() {
				m.form = m.newContactForm(nil)
			}
		} else {
			m.form = m.newGroupForm(nil)
		}
	case "e":
		if m.cur == viewContacts {
			if c, ok := m.selectedContact(); ok && !m.maskBlocked() {
				m.form = m.newContactForm(&c)
			}
		} else if g, ok := m.selectedGroup(); ok {
			m.form = m.newGroupForm(&g)
		}
	case "x":
		if m.cur != viewContacts {
			m.status = "sans effet dans l'onglet " + where
		} else if c, ok := m.selectedContact(); ok && !m.maskBlocked() {
			m.action, m.overlay = &tuiAction{kind: "contact-optout", contact: c}, overlayConfirm
		}
	case "delete", "ctrl+d":
		if m.cur == viewContacts {
			if c, ok := m.selectedContact(); ok && !m.maskBlocked() {
				m.action, m.overlay = &tuiAction{kind: "contact-delete", contact: c}, overlayConfirm
			}
		} else if g, ok := m.selectedGroup(); ok {
			m.action, m.overlay = &tuiAction{kind: "group-delete", group: g}, overlayConfirm
		}
	default:
		return false
	}
	return true
}

func (m *tuiModel) selectedContact() (contact, bool) {
	if m.card != nil {
		return *m.card, true
	}
	v := m.view()
	if len(v.contacts) == 0 {
		m.status = "aucun contact sélectionné"
		return contact{}, false
	}
	return v.contacts[v.cursor], true
}

func (m *tuiModel) selectedGroup() (group, bool) {
	v := m.view()
	if len(v.groups) == 0 {
		m.status = "aucun groupe sélectionné"
		return group{}, false
	}
	return v.groups[v.cursor], true
}

// openBook opens the card of the selected contact or the members of the
// selected group.
func (m *tuiModel) openBook(v *tuiView) {
	if v.kind == viewContacts {
		c := v.contacts[v.cursor]
		m.card, m.cardOf = &c, c.ID
		return
	}
	m.members = &tuiMembers{group: v.groups[v.cursor]}
	m.reloadOrReport()
}

// cardLines shows the filled fields of the contact (FR-004).
func (m *tuiModel) cardLines() []string {
	c := *m.card
	var lines []string
	for _, f := range contactFields(c, m.show) {
		if f[1] == "" {
			continue
		}
		for i, l := range strings.Split(cleanText(f[1], true), "\n") {
			label := pad(f[0], formLabelWidth)
			if i > 0 {
				label = pad("", formLabelWidth)
			}
			lines = append(lines, m.styles.header.Render(label)+l)
		}
	}
	lines = append(lines,
		m.styles.header.Render(pad("créé", formLabelWidth))+c.CreatedAt.Local().Format("2006-01-02 15:04"),
		m.styles.header.Render(pad("modifié", formLabelWidth))+c.UpdatedAt.Local().Format("2006-01-02 15:04"),
		"", m.styles.disconnected.Render("Échap : retour · e : modifier · x : refus des SMS · Suppr : supprimer"))
	return lines
}

func (m *tuiModel) membersKey(key string) {
	ms := m.members
	switch key {
	case "esc":
		if ms.filter != "" {
			m.setFilter("")
			return
		}
		m.members = nil
		m.reloadOrReport()
		return
	case "/":
		m.overlay, m.input = overlayFilter, ms.filter
	case "space":
		if len(ms.contacts) == 0 {
			return
		}
		c := ms.contacts[ms.cursor]
		add := !ms.member[aliasKey(c.Alias)]
		if _, _, err := m.st.changeMembers(ms.group.Name, []string{c.Alias}, add); err != nil {
			m.status = err.Error()
		} else if add {
			m.status = c.Alias + " ajouté à " + ms.group.Name
		} else {
			m.status = c.Alias + " retiré de " + ms.group.Name
		}
		m.reloadOrReport()
	case "j", "down":
		ms.cursor++
	case "k", "up":
		ms.cursor--
	case "pgdown":
		ms.cursor += m.pageSize()
	case "pgup":
		ms.cursor -= m.pageSize()
	case "g", "home":
		ms.cursor = 0
	case "G", "end":
		ms.cursor = len(ms.contacts) - 1
	}
	ms.cursor = max(min(ms.cursor, len(ms.contacts)-1), 0)
}

func (m *tuiModel) membersLines(page int) []string {
	ms := m.members
	if len(ms.contacts) == 0 {
		if ms.filter != "" {
			return []string{"  aucun contact ne correspond au filtre (Échap : l'effacer)"}
		}
		return []string{"  carnet vide : ajoute d'abord des contacts (onglet 4)"}
	}
	page = max(page-2, 1)
	if ms.cursor < ms.offset {
		ms.offset = ms.cursor
	}
	if ms.cursor >= ms.offset+page {
		ms.offset = ms.cursor - page + 1
	}
	width, aliasWidth := 0, 0
	for _, c := range ms.contacts {
		width = max(width, ansi.StringWidth(cleanText(m.show.label(c.label(), c.Alias), false)))
		aliasWidth = max(aliasWidth, ansi.StringWidth(cleanText(c.Alias, false)))
	}
	var lines []string
	for i := ms.offset; i < min(ms.offset+page, len(ms.contacts)); i++ {
		c := ms.contacts[i]
		box := "[ ] "
		if ms.member[aliasKey(c.Alias)] {
			box = "[x] "
		}
		name, alias := cleanText(m.show.label(c.label(), c.Alias), false), cleanText(c.Alias, false)
		l := box + name + strings.Repeat(" ", width-ansi.StringWidth(name)) + "  " +
			alias + strings.Repeat(" ", aliasWidth-ansi.StringWidth(alias)) + "  " + cleanText(m.show.number(c.Number), false)
		if i == ms.cursor {
			lines = append(lines, reverse.Render("> "+l))
		} else {
			lines = append(lines, "  "+l)
		}
	}
	return append(lines, "", m.styles.disconnected.Render("Espace : cocher ou décocher (enregistré aussitôt) · / : filtre · Échap : retour"))
}

// bookConfirmLines asks for the confirmation of an address book action, nil
// for an action on an SMS (contracts/cli.md, Confirmations).
func (m *tuiModel) bookConfirmLines(act *tuiAction) []string {
	c := act.contact
	who := cleanText(c.label(), false)
	var lines []string
	switch act.kind {
	case "contact-delete":
		details := []string{c.Alias, c.Number}
		if c.ClientID != nil {
			details = append(details, "client "+*c.ClientID)
		}
		lines = []string{m.styles.header.Render(fmt.Sprintf("Supprimer %s (%s) ?", who, cleanText(strings.Join(details, ", "), false)))}
		if len(c.Groups) > 0 {
			lines = append(lines, "Il sera retiré des groupes : "+cleanText(strings.Join(c.Groups, ", "), false)+".")
		}
	case "contact-optout":
		if c.SMSOptOut {
			lines = []string{m.styles.header.Render(fmt.Sprintf("%s (%s) acceptera de nouveau les SMS.", who, cleanText(c.Number, false)))}
		} else {
			lines = []string{m.styles.header.Render(fmt.Sprintf("%s (%s) refusera les SMS.", who, cleanText(c.Number, false))),
				"Les SMS en attente vers ce numéro seront annulés au prochain envoi."}
		}
	case "group-delete":
		g := act.group
		kept := "Il est vide."
		switch n := len(g.Members); {
		case n == 1:
			kept = "Son contact est conservé."
		case n > 1:
			kept = fmt.Sprintf("Ses %d contacts sont conservés.", n)
		}
		lines = []string{m.styles.header.Render(fmt.Sprintf("Supprimer le groupe %s ? %s", cleanText(g.Name, false), kept))}
	default:
		return nil
	}
	return append(lines, "", "o : oui · autre touche : non")
}

// executeBook runs a confirmed address book action; it reports whether act
// was one.
func (m *tuiModel) executeBook(act *tuiAction) bool {
	c := act.contact
	switch act.kind {
	case "contact-optout":
		want := !c.SMSOptOut
		if _, _, err := m.st.updateContact(c.Alias, contactInput{OptOut: &want}); err != nil {
			m.status = err.Error()
		} else if want {
			m.status = c.Alias + " refuse les SMS"
		} else {
			m.status = c.Alias + " accepte de nouveau les SMS"
		}
	case "contact-delete":
		if _, err := m.st.removeContact(c.Alias); err != nil {
			m.status = err.Error()
		} else {
			m.status = c.Alias + " supprimé"
			if m.card != nil && m.card.ID == c.ID {
				m.card = nil
			}
		}
	case "group-delete":
		if _, err := m.st.removeGroup(act.group.Name); err != nil {
			m.status = err.Error()
		} else {
			m.status = "groupe " + act.group.Name + " supprimé"
		}
	default:
		return false
	}
	return true
}
