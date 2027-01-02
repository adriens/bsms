package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const tuiHints = "?:aide  :vue  /:filtre  q:quitter"

var reverse = lipgloss.NewStyle().Reverse(true)

// priorityStyles colour the priority column of the queue view, so that the
// send order (rank, then priority) reads at a glance.
var priorityStyles = map[priority]lipgloss.Style{
	urgent: lipgloss.NewStyle().Bold(true).Foreground(animPink),
	high:   lipgloss.NewStyle().Foreground(animPurple),
	low:    lipgloss.NewStyle().Foreground(animGrey),
}

// renderCells formats the rows of v once per load (data-model.md,
// tuiView.cells, tuiView.widths), so that drawing a frame costs only the
// visible rows.
func (m *tuiModel) renderCells(v *tuiView) {
	r := renderer{m.styles, m.st.now().Local().Format("2006-01-02"), m.show}
	var headers []string
	var row func(queuedSMS) []string
	switch v.kind {
	case viewContacts, viewGroups:
		m.renderBookCells(v)
		return
	case viewInbox:
		m.renderInboxCells(v)
		return
	case viewEvents:
		m.renderEventCells(v)
		return
	case viewQueue:
		headers, row = pendingHeaders, r.pendingRow
	case viewHistory:
		headers, row = historyHeaders, r.historyRow
	default:
		headers, row = dlqHeaders, r.dlqRow
	}
	cells := make([][]string, len(v.rows))
	for i, s := range v.rows {
		cells[i] = row(displaySMS(s, false))
		if v.kind == viewQueue {
			cells[i][1] = priorityStyles[s.Priority].Render(cells[i][1])
			cells[i] = append([]string{fmt.Sprint(i + 1)}, cells[i]...)
		}
	}
	if v.kind == viewQueue {
		headers = append([]string{"RANG"}, headers...)
	}
	v.setCells(headers, cells)
}

// setCells keeps the non-empty columns and measures them.
func (v *tuiView) setCells(headers []string, cells [][]string) {
	if len(cells) > 0 {
		headers, cells = dropEmptyColumns(headers, cells)
	}
	v.headers, v.cells = headers, cells
	v.widths = make([]int, len(headers))
	for col, h := range headers {
		v.widths[col] = ansi.StringWidth(h)
		for _, c := range cells {
			v.widths[col] = max(v.widths[col], ansi.StringWidth(c[col]))
		}
	}
}

func (v *tuiView) line(cells []string) string {
	var b strings.Builder
	for col, c := range cells {
		if col > 0 {
			b.WriteString("  ")
		}
		b.WriteString(c)
		if col < len(cells)-1 {
			b.WriteString(strings.Repeat(" ", max(v.widths[col]-ansi.StringWidth(c), 0)))
		}
	}
	return b.String()
}

func (m *tuiModel) View() tea.View {
	v := tea.NewView(m.screen())
	v.AltScreen = true
	v.WindowTitle = "bsms console"
	v.ReportFocus = true // notifications only when the console is not in front
	return v
}

// screen draws the whole frame, each line cut to the terminal width.
func (m *tuiModel) screen() string {
	if m.width == 0 {
		return ""
	}
	if m.width < tuiMinWidth || m.height < tuiMinHeight {
		return "agrandis le terminal (80×24 minimum)"
	}
	page := m.pageSize()
	lines := append(m.headerLines(), m.separator(m.titleLeft(), m.titleRight()))
	var body []string
	list := false
	switch {
	case m.overlay == overlayHelp:
		body = m.helpLines()
	case m.overlay == overlayPriority || m.overlay == overlayConfirm:
		body = m.confirmLines()
	case m.overlay == overlayQuit:
		body = []string{"Une passe est en cours : quitter l'interrompt.", "", "o : oui · autre touche : non"}
	case m.form != nil:
		body = m.formLines(page)
	case m.detail != nil:
		body = m.detailLines()
	case m.received != nil:
		body = m.receivedLines()
	case m.card != nil:
		body = m.cardLines()
	case m.members != nil:
		body = m.membersLines(page)
	default:
		body, list = m.listLines(page), true
	}
	if list {
		lines = append(lines, "  "+m.styles.header.Render(m.view().line(m.view().headers)))
	} else {
		lines = append(lines, "")
	}
	body = body[:min(len(body), page)]
	lines = append(lines, body...)
	for len(lines) < page+tuiChrome-2 {
		lines = append(lines, "")
	}
	lines = append(lines, m.separator("", ""), m.statusLine())
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, m.width, "…")
	}
	return strings.Join(lines, "\n")
}

// headerLines draws the k9s-like header: context on the left, the bsms logo
// and version on the right, then the view tabs.
func (m *tuiModel) headerLines() []string {
	logoCol := m.width - logoWidth - 2
	label := func(s string) string { return m.styles.border.Render(fmt.Sprintf("%-10s : ", s)) }
	path := shortPath(m.st.path)
	masked := ""
	if m.show.masked {
		masked = " · ● masqué"
	}
	if room := logoCol - 2 - 13 - ansi.StringWidth(" · file default"+masked); ansi.StringWidth(path) > room {
		path = "…" + ansi.TruncateLeft(path, ansi.StringWidth(path)-max(room-1, 1), "")
	}
	base := label("base") + path + " · file default"
	if m.st.demo {
		base = label("base") + m.styles.warning.Bold(true).Render("SIMULATION") + " · " + path
	}
	if masked != "" {
		base += " · " + m.styles.warning.Bold(true).Render("● masqué")
	}
	left := []string{
		base,
		label("traitement") + m.processing(),
		label("compteurs") + m.countsLine(),
	}
	logo := gradientLogo()
	right := []string{logo[0], logo[1], m.styles.key.Bold(true).Render(versionLabel(displayVersion(version)))}
	lines := make([]string, len(left))
	for i := range left {
		l := ansi.Truncate(left[i], logoCol-2, "…")
		lines[i] = l + strings.Repeat(" ", max(logoCol-ansi.StringWidth(l), 1)) + right[i]
	}
	return append(lines, m.tabsLine())
}

// tabsLine shows the views, the current one highlighted, and the filter;
// the tabs lose their gaps when they do not fit.
func (m *tuiModel) tabsLine() string {
	active := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(animPurple)
	tabs := make([]string, len(tuiViewOrder))
	for i, kind := range tuiViewOrder {
		title := tuiViewTitles[kind]
		if kind == viewInbox && m.inboxUnread > 0 {
			title += fmt.Sprintf(" (%d)", m.inboxUnread)
		}
		tab := fmt.Sprintf(" %d %s ", i+1, title)
		if kind == m.cur {
			tab = active.Render(tab)
		} else {
			tab = m.styles.border.Render(tab)
		}
		tabs[i] = tab
	}
	line := strings.Join(tabs, " ") + " "
	if ansi.StringWidth(line) > m.width {
		line = strings.Join(tabs, "")
	}
	f := m.view().filter
	if m.members != nil {
		f = m.members.filter
	}
	if f != "" {
		return spread(line, "filtre : "+cleanText(f, false), m.width)
	}
	return line
}

// processing tells who sends the queue (data-model.md, tuiHeader.serve).
func (m *tuiModel) processing() string {
	switch {
	case m.pass.running:
		s := "passe de la console"
		if t := statusText(m.pass.status, time.Now()); t != "" {
			s += " : " + t
		}
		return m.styles.connected.Render(s)
	case m.header.serveOK && m.header.serve.Poll:
		return m.styles.connected.Render("serve (envoi)")
	case m.header.serveOK:
		return "serve (sans envoi)"
	}
	return m.styles.disconnected.Render("aucun")
}

func shortPath(p string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if rel, err := filepath.Rel(home, p); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.Join("~", rel)
		}
	}
	return p
}

// countsLine shows the counters of every state (data-model.md,
// tuiHeader.compteurs).
func (m *tuiModel) countsLine() string {
	if m.cur == viewInbox {
		return fmt.Sprintf("%s · %s", plural(m.view().total, "reçu"), plural(m.inboxUnread, "non lu"))
	}
	if m.cur == viewEvents {
		return plural(m.view().total, "événement") + " · lecture seule"
	}
	if m.isBook() {
		b := m.book
		return fmt.Sprintf("%s · %d refus · %s", plural(b.contacts, "contact"), b.optedOut, plural(b.groups, "groupe"))
	}
	c := m.header.counts
	dlq := 0
	for _, s := range dlqStates {
		dlq += c[s]
	}
	return fmt.Sprintf("en attente %d · en cours %d · envoyés %d · DLQ %d",
		c[statePending], c[stateSending], c[stateSent], dlq)
}

func (m *tuiModel) titleLeft() string {
	switch {
	case m.form != nil:
		return m.form.title
	case m.card != nil:
		return "contacts › " + cleanText(m.card.Alias, false)
	case m.members != nil:
		return "groupes › " + cleanText(m.members.group.Name, false) + " · membres"
	}
	if m.detail != nil {
		return fmt.Sprintf("%s › #%d", tuiViewTitles[m.cur], m.detail.ID)
	}
	if m.received != nil {
		return fmt.Sprintf("%s › #%d", tuiViewTitles[m.cur], m.received.ID)
	}
	if m.cur == viewQueue {
		return tuiViewTitles[m.cur] + " · ordre d'envoi"
	}
	return tuiViewTitles[m.cur]
}

// titleRight is "selection/count", with "(500 sur N)" when the view is cut.
func (m *tuiModel) titleRight() string {
	v := m.view()
	switch {
	case m.form != nil:
		return "Tab/Maj-Tab : champ · Ctrl-S : enregistrer · Échap : annuler"
	case m.detail != nil, m.card != nil, m.received != nil:
		return ""
	case m.members != nil:
		ms := m.members
		return fmt.Sprintf("%d/%d · %s", min(ms.cursor+1, len(ms.contacts)), len(ms.contacts),
			plural(len(ms.group.Members), "membre"))
	}
	s := fmt.Sprintf("%d/%d", min(v.cursor+1, v.len()), v.len())
	if v.total > v.len() {
		s += fmt.Sprintf(" (%d sur %d)", v.len(), v.total)
	}
	return s
}

func (m *tuiModel) separator(left, right string) string {
	line := "─"
	if left != "" {
		line += " " + left + " "
	}
	tail := "─"
	if right != "" {
		tail = " " + right + " ─"
	}
	fill := max(m.width-ansi.StringWidth(line)-ansi.StringWidth(tail), 0)
	if left == "" {
		return m.styles.border.Render(line + strings.Repeat("─", fill) + tail)
	}
	return m.styles.border.Render("─ ") + lipgloss.NewStyle().Bold(true).Foreground(animPink).Render(left) +
		m.styles.border.Render(" "+strings.Repeat("─", fill)+tail)
}

// spread puts right at the end of a line of the given width.
func spread(left, right string, width int) string {
	gap := max(width-ansi.StringWidth(left)-ansi.StringWidth(right), 2)
	return left + strings.Repeat(" ", gap) + right
}

func (m *tuiModel) statusLine() string {
	switch m.overlay {
	case overlayFilter:
		return "/" + m.input + "▏  (Entrée : filtrer · Échap : annuler)"
	case overlayCommand:
		return ":" + m.input + "▏  (" + tuiCommands + ")"
	}
	return spread(cleanText(m.show.scrub(m.status), false), m.styles.key.Render(tuiHints), m.width)
}

func (m *tuiModel) listLines(page int) []string {
	v := m.view()
	if v.len() == 0 {
		what := map[string]string{viewContacts: "aucun contact", viewGroups: "aucun groupe", viewInbox: "aucun SMS reçu", viewEvents: "aucun événement"}[v.kind]
		if what == "" {
			what = "aucun SMS"
		}
		switch {
		case v.filter != "":
			return []string{"  " + what + " ne correspond au filtre (Échap : l'effacer)"}
		case v.kind == viewContacts:
			return []string{"  carnet vide : a ajoute un contact, ou bsms contact import <fichier.vcf>"}
		case v.kind == viewGroups:
			return []string{"  aucun groupe : a en crée un"}
		case v.kind == viewInbox:
			return m.inboxEmpty()
		}
		return []string{"  " + what}
	}
	end := min(v.offset+page, v.len())
	lines := make([]string, 0, end-v.offset)
	for i := v.offset; i < end; i++ {
		l := v.line(v.cells[i])
		if i == v.cursor {
			lines = append(lines, reverse.Render("> "+ansi.Strip(l)))
			continue
		}
		lines = append(lines, "  "+l)
	}
	return lines
}

// detailLines shows every field of the SMS, its text with its line breaks.
func (m *tuiModel) detailLines() []string {
	s := displaySMS(*m.detail, true)
	r := renderer{m.styles, m.st.now().Local().Format("2006-01-02"), m.show}
	var lines []string
	add := func(label, value string) {
		if value != "" {
			lines = append(lines, m.styles.header.Render(pad(label, 14))+value)
		}
	}
	add("numéro", m.show.number(s.Number))
	if m.detailName != nil {
		add("contact", cleanText(m.show.label(*m.detailName, deref(s.Alias)), false))
	}
	add("alias", deref(s.Alias))
	add("groupe", deref(s.Group))
	add("priorité", s.Priority.String())
	add("état", r.state(s))
	add("tentatives", fmt.Sprint(s.Attempts))
	add("erreur", m.show.scrub(deref(s.LastError)))
	add("appareil", m.show.mac(deref(s.Device)))
	add("soumis", r.when(s.EnqueuedAt))
	add("échéance", r.when(s.Deadline))
	add("fin", r.finishedAt(s))
	if m.detailMsg != nil {
		add("message API", cleanText(*m.detailMsg, false))
	}
	if s.ReplayOf != nil {
		add("rejeu de", fmt.Sprintf("#%d", *s.ReplayOf))
	}
	if s.ReplayedAs != nil {
		add("rejoué en", fmt.Sprintf("#%d", *s.ReplayedAs))
	}
	lines = append(lines, "", m.styles.header.Render(fmt.Sprintf("texte (%d segment(s), %s)", s.Segments, s.Encoding)))
	for _, l := range strings.Split(ansi.Wrap(m.show.text(s.Text), m.width-2, ""), "\n") {
		lines = append(lines, "  "+l)
	}
	lines = append(lines, "", m.styles.disconnected.Render(m.detailKeys(s)))
	return lines
}

func (m *tuiModel) detailKeys(s queuedSMS) string {
	keys := "Échap : retour"
	switch {
	case s.State == statePending:
		keys += " · c : annuler · o : priorité · Suppr : effacer"
	case s.State == stateSending:
	default:
		for _, st := range dlqStates {
			if s.State == st {
				keys += " · r : rejouer"
			}
		}
		keys += " · Suppr : effacer"
	}
	return keys
}

// recipientLine is "alias — Name (number)", or the number alone.
func recipientLine(s queuedSMS, name *string, d display) string {
	s = displaySMS(s, false)
	s.Number = d.number(s.Number)
	if s.Alias == nil {
		return s.Number
	}
	who := *s.Alias
	if s.Group != nil {
		who = *s.Group + "/" + who
	}
	if name != nil {
		who += " — " + cleanText(d.label(*name, deref(s.Alias)), false)
	}
	return who + " (" + s.Number + ")"
}

// confirmLines asks for the confirmation of the pending action
// (data-model.md, tuiAction).
func (m *tuiModel) confirmLines() []string {
	act := m.action
	if lines := m.bookConfirmLines(act); lines != nil {
		return lines
	}
	s := act.sms
	if act.reinforced {
		return []string{
			m.styles.warning.Render(fmt.Sprintf("Rejouer #%d ?  ⚠ résultat inconnu : le téléphone l'a peut-être déjà envoyé.", s.ID)),
			fmt.Sprintf("Le rejouer peut envoyer un doublon à %s.", cleanText(m.show.number(s.Number), false)),
			"Tape « oui » puis Entrée pour confirmer, Échap pour abandonner : " + act.input + "▏",
		}
	}
	question := map[string]string{"cancel": "Annuler", "replay": "Rejouer", "delete": "Effacer définitivement"}[act.kind]
	if act.kind == "priority" {
		question = "Priorité de"
	}
	lines := []string{
		m.styles.header.Render(fmt.Sprintf("%s #%d ?", question, s.ID)),
		"  destinataire : " + recipientLine(s, act.name, m.show),
		"  texte : " + preview(cleanText(s.Text, false)),
		"",
	}
	if m.overlay == overlayPriority {
		return append(lines, fmt.Sprintf("priorité actuelle : %s · l : low · h : high · u : urgent · autre touche : abandonner", s.Priority))
	}
	if act.kind == "priority" {
		lines[0] = m.styles.header.Render(fmt.Sprintf("Passer #%d en priorité %s ?", s.ID, act.priority))
	}
	return append(lines, "o : oui · autre touche : non")
}

// helpLines lists the keys of the current view (FR-016), of the form when
// open, then the global keys.
func (m *tuiModel) helpLines() []string {
	lines := []string{m.styles.header.Render("Aide — " + tuiViewTitles[m.cur])}
	switch {
	case m.form != nil:
		return append(lines,
			"  Tab, ↓, Entrée / Maj-Tab, ↑     champ suivant / précédent",
			"  ←/→  Début/Fin  Ctrl-A/Ctrl-E    se déplacer dans le champ",
			"  Retour arrière, Suppr, Ctrl-U   effacer un caractère, le champ",
			"  Espace                          cocher la case « refuse les SMS »",
			"  Ctrl-S                          enregistrer (refusé tant qu'un champ est signalé)",
			"  Échap, Ctrl-C                   abandonner (confirmation si modifié), quitter",
			"  F1                              cette aide",
			"",
			m.styles.disconnected.Render("une touche pour fermer l'aide"))
	case m.members != nil:
		lines = append(lines,
			"  Espace                         cocher ou décocher le contact (enregistré aussitôt)",
			"  /                              filtrer les contacts",
			"  Échap                          retour aux groupes")
	case m.cur == viewContacts:
		lines = append(lines,
			"  Entrée / Échap                 fiche du contact / retour",
			"  /                              filtrer sur alias, nom, organisation, numéro, client",
			"  a                              ajouter un contact (formulaire)",
			"  e                              modifier le contact sélectionné",
			"  x                              marquer ou lever le refus des SMS",
			"  Suppr, Ctrl-D                  supprimer le contact sélectionné")
	case m.cur == viewInbox:
		lines = append(lines,
			"  Entrée / Échap                 SMS en entier (le marque lu) / retour",
			"  /                              filtrer sur alias, nom ou numéro de l'expéditeur",
			"  ●  non lu · ⚑ demande de désinscription (bsms inbox stop <id> pour l'appliquer)",
			"  lecture seule : rien n'est modifié sur le téléphone")
	case m.cur == viewEvents:
		lines = append(lines,
			"  Entrée                         ouvrir le SMS concerné dans son onglet",
			"  /                              filtrer : événement, origine, niveau, #12",
			"  Échap                          effacer le filtre",
			"  les 200 derniers, lecture seule ; bsms events lit tout")
	case m.cur == viewGroups:
		lines = append(lines,
			"  Entrée                         membres du groupe (Espace coche ou décoche)",
			"  /                              filtrer sur nom ou description",
			"  a                              créer un groupe",
			"  e                              renommer le groupe sélectionné",
			"  Suppr, Ctrl-D                  supprimer le groupe (ses contacts sont conservés)")
	default:
		lines = append(lines,
			"  Entrée / Échap                 détail / retour (Échap efface aussi le filtre)",
			"  /                              filtrer sur numéro, alias ou groupe")
		switch m.cur {
		case viewQueue:
			lines = append(lines, "  c                              annuler le SMS sélectionné (trace gardée)",
				"  o                              changer sa priorité (l, h, u)")
		case viewDLQ:
			lines = append(lines, "  r                              rejouer le SMS sélectionné (lance une passe si serve n'envoie pas)")
		}
		lines = append(lines, "  Suppr, Ctrl-D                  effacer définitivement le SMS sélectionné")
	}
	return append(lines,
		"  1 à 7, :file :history :dlq :contacts :groups :inbox :events   changer de vue",
		"  ↑/k ↓/j  PgUp/PgDn  g/G       se déplacer",
		"  p                              lancer une passe d'envoi",
		"  m                              masquer ou démasquer noms et numéros (démos)",
		"  n                              couper ou rétablir les notifications de bureau",
		"  q, Ctrl-C, :q                  quitter",
		"",
		m.styles.disconnected.Render("une touche pour fermer l'aide"))
}
