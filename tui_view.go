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

// renderCells formats the rows of v once per load (data-model.md,
// tuiView.cells, tuiView.widths), so that drawing a frame costs only the
// visible rows.
func (m *tuiModel) renderCells(v *tuiView) {
	r := renderer{m.styles, m.st.now().Local().Format("2006-01-02")}
	var headers []string
	var row func(queuedSMS) []string
	switch v.kind {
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
	}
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
	v.WindowTitle = "bsms tui"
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
	lines := []string{m.headerLine(), m.countsLine(), m.separator(m.titleLeft(), m.titleRight())}
	var body []string
	switch {
	case m.overlay == overlayHelp:
		body = m.helpLines()
	case m.overlay == overlayPriority || m.overlay == overlayConfirm:
		body = m.confirmLines()
	case m.overlay == overlayQuit:
		body = []string{"Une passe est en cours : quitter l'interrompt.", "", "o : oui · autre touche : non"}
	case m.detail != nil:
		body = m.detailLines()
	default:
		body = m.listLines(page)
	}
	if m.detail == nil && m.overlay != overlayHelp && m.overlay != overlayQuit &&
		m.overlay != overlayPriority && m.overlay != overlayConfirm {
		lines = append(lines, "  "+m.styles.header.Render(m.view().line(m.view().headers)))
	} else {
		lines = append(lines, "")
	}
	body = body[:min(len(body), page)]
	lines = append(lines, body...)
	for len(lines) < page+4 {
		lines = append(lines, "")
	}
	lines = append(lines, m.separator("", ""), m.statusLine())
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, m.width, "…")
	}
	return strings.Join(lines, "\n")
}

func (m *tuiModel) headerLine() string {
	rest := fmt.Sprintf(" · file default · traitement : %s", m.processing())
	path := shortPath(m.st.path)
	if room := m.width - ansi.StringWidth("bsms · base "+rest); ansi.StringWidth(path) > room {
		path = "…" + ansi.TruncateLeft(path, ansi.StringWidth(path)-max(room-1, 1), "")
	}
	return m.styles.header.Render("bsms") + " · base " + path + rest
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
// tuiHeader.compteurs) and the filter of the view.
func (m *tuiModel) countsLine() string {
	c := m.header.counts
	dlq := 0
	for _, s := range dlqStates {
		dlq += c[s]
	}
	left := fmt.Sprintf("en attente %d · en cours %d · envoyés %d · DLQ %d",
		c[statePending], c[stateSending], c[stateSent], dlq)
	if f := m.view().filter; f != "" {
		return spread(left, "filtre : "+cleanText(f, false), m.width)
	}
	return left
}

func (m *tuiModel) titleLeft() string {
	if m.detail != nil {
		return fmt.Sprintf("%s › #%d", tuiViewTitles[m.cur], m.detail.ID)
	}
	return tuiViewTitles[m.cur]
}

// titleRight is "selection/count", with "(500 sur N)" when the view is cut.
func (m *tuiModel) titleRight() string {
	v := m.view()
	if m.detail != nil {
		return ""
	}
	s := fmt.Sprintf("%d/%d", min(v.cursor+1, len(v.rows)), len(v.rows))
	if v.total > len(v.rows) {
		s += fmt.Sprintf(" (%d sur %d)", len(v.rows), v.total)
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
	return m.styles.border.Render(line + strings.Repeat("─", fill) + tail)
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
		return ":" + m.input + "▏  (:file, :history, :dlq, :q)"
	}
	return spread(cleanText(m.status, false), m.styles.key.Render(tuiHints), m.width)
}

func (m *tuiModel) listLines(page int) []string {
	v := m.view()
	if len(v.rows) == 0 {
		if v.filter != "" {
			return []string{"  aucun SMS ne correspond au filtre (Échap : l'effacer)"}
		}
		return []string{"  aucun SMS"}
	}
	end := min(v.offset+page, len(v.rows))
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
	r := renderer{m.styles, m.st.now().Local().Format("2006-01-02")}
	var lines []string
	add := func(label, value string) {
		if value != "" {
			lines = append(lines, m.styles.header.Render(pad(label, 14))+value)
		}
	}
	add("numéro", s.Number)
	if m.detailName != nil {
		add("contact", cleanText(*m.detailName, false))
	}
	add("alias", deref(s.Alias))
	add("groupe", deref(s.Group))
	add("priorité", s.Priority.String())
	add("état", r.state(s))
	add("tentatives", fmt.Sprint(s.Attempts))
	add("erreur", deref(s.LastError))
	add("appareil", deref(s.Device))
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
	for _, l := range strings.Split(ansi.Wrap(s.Text, m.width-2, ""), "\n") {
		lines = append(lines, "  "+l)
	}
	lines = append(lines, "", m.styles.disconnected.Render(m.detailKeys(s)))
	return lines
}

func (m *tuiModel) detailKeys(s queuedSMS) string {
	keys := "Échap : retour"
	switch {
	case s.State == statePending:
		keys += " · c : annuler · o : priorité"
	case s.State == stateSending:
	default:
		for _, st := range dlqStates {
			if s.State == st {
				keys += " · r : rejouer"
			}
		}
		keys += " · Ctrl-D : effacer"
	}
	return keys
}

// recipientLine is "alias — Name (number)", or the number alone.
func recipientLine(s queuedSMS, name *string) string {
	s = displaySMS(s, false)
	if s.Alias == nil {
		return s.Number
	}
	who := *s.Alias
	if s.Group != nil {
		who = *s.Group + "/" + who
	}
	if name != nil {
		who += " — " + cleanText(*name, false)
	}
	return who + " (" + s.Number + ")"
}

// confirmLines asks for the confirmation of the pending action
// (data-model.md, tuiAction).
func (m *tuiModel) confirmLines() []string {
	act := m.action
	s := act.sms
	if act.reinforced {
		return []string{
			m.styles.warning.Render(fmt.Sprintf("Rejouer #%d ?  ⚠ résultat inconnu : le téléphone l'a peut-être déjà envoyé.", s.ID)),
			fmt.Sprintf("Le rejouer peut envoyer un doublon à %s.", cleanText(s.Number, false)),
			"Tape « oui » puis Entrée pour confirmer, Échap pour abandonner : " + act.input + "▏",
		}
	}
	question := map[string]string{"cancel": "Annuler", "replay": "Rejouer", "delete": "Effacer définitivement"}[act.kind]
	if act.kind == "priority" {
		question = "Priorité de"
	}
	lines := []string{
		m.styles.header.Render(fmt.Sprintf("%s #%d ?", question, s.ID)),
		"  destinataire : " + recipientLine(s, act.name),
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

// helpLines lists the keys of the current view (FR-016).
func (m *tuiModel) helpLines() []string {
	lines := []string{
		m.styles.header.Render("Aide — " + tuiViewTitles[m.cur]),
		"  1 2 3, :file :history :dlq    changer de vue",
		"  ↑/k ↓/j  PgUp/PgDn  g/G       se déplacer",
		"  Entrée / Échap                 détail / retour (Échap efface aussi le filtre)",
		"  /                              filtrer sur numéro, alias ou groupe",
	}
	switch m.cur {
	case viewQueue:
		lines = append(lines, "  c                              annuler le SMS sélectionné",
			"  o                              changer sa priorité (l, h, u)")
	case viewHistory:
		lines = append(lines, "  Ctrl-D                         effacer définitivement le SMS sélectionné")
	case viewDLQ:
		lines = append(lines, "  r                              rejouer le SMS sélectionné (lance une passe si serve n'envoie pas)",
			"  Ctrl-D                         effacer définitivement le SMS sélectionné")
	}
	return append(lines,
		"  p                              lancer une passe d'envoi",
		"  q, Ctrl-C, :q                  quitter",
		"",
		m.styles.disconnected.Render("une touche pour fermer l'aide"))
}
