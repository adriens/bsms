package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"
)

const (
	tuiTick      = 500 * time.Millisecond // change detection (research R2)
	tuiLimit     = 500                    // rows loaded in the history and the DLQ (R3)
	tuiMinWidth  = 80
	tuiMinHeight = 24
	tuiChrome    = 8 // lines around the rows: header (3), tabs, separators, column titles, status

	tuiNeedsTerminal = "bsms console demande un terminal interactif : utilise bsms queue list, bsms queue history ou bsms queue dlq"
)

// Views of the address book (research.md R1), next to those of the queue.
const (
	viewContacts = "contacts"
	viewGroups   = "groups"
)

var (
	tuiViewTitles = map[string]string{viewQueue: "file", viewHistory: "historique", viewDLQ: "DLQ",
		viewContacts: "contacts", viewGroups: "groupes", viewInbox: "reçus", viewEvents: "journal"}
	tuiViewOrder = []string{viewQueue, viewHistory, viewDLQ, viewContacts, viewGroups, viewInbox, viewEvents}
)

func newTUICmd(a *app) *cobra.Command {
	var demo bool
	cmd := &cobra.Command{
		Use:     "console",
		Aliases: []string{"tui"},
		Short:   "Console plein écran pour suivre et gérer la file (façon k9s)",
		Long: "Ouvre une console plein écran sur la file de la base (BSMS_DB) : la file en attente,\n" +
			"l'historique et la DLQ, mis à jour seuls dès qu'un SMS change.\n\n" +
			"Vues : 1 ou :file, 2 ou :history, 3 ou :dlq, 4 ou :contacts, 5 ou :groups, 6 ou :inbox\n" +
			"(SMS reçus, en lecture seule : Entrée les affiche et les marque lus), 7 ou :events\n" +
			"(journal d'événements, en lecture seule : Entrée ouvre le SMS concerné).\n" +
			"Navigation : ↑/↓ (k/j), PgUp/PgDn, g/G, Entrée (détail), Échap (retour), / (filtre), ? (aide).\n" +
			"File, avec confirmation : c annuler, o priorité, r rejouer (DLQ), Suppr (ou Ctrl-D)\n" +
			"effacer définitivement, p lancer une passe, m masquer ou démasquer les contacts\n" +
			"(comme --mask), n couper ou rétablir les notifications de bureau. q ou Ctrl-C\n" +
			"quittent.\n" +
			"Carnet (4) : a ajouter, e modifier (formulaire, Ctrl-S enregistre), x refus des SMS,\n" +
			"Suppr supprimer. Groupes (5) : a créer, e renommer, Suppr supprimer, Entrée membres\n" +
			"(Espace coche ou décoche). Voir aussi bsms contact console.\n\n" +
			"Notifications de bureau (terminaux façon kitty, Ghostty, WezTerm, iTerm2), seulement\n" +
			"quand la console n'est pas au premier plan : SMS reçu, demande STOP, SMS en échec,\n" +
			"téléphone déconnecté ou de retour ; jamais le texte des SMS. Réglage console.notify.\n\n" +
			"Après un rejeu, si aucun bsms serve n'envoie la file, la console lance une passe.\n" +
			"--timeout borne chaque étape de ces passes, pas la durée de la console.\n" +
			"Demande un terminal ; hors terminal, utilise bsms queue list, history ou dlq.\n" +
			"--demo ouvre la base de bsms demo : bandeau SIMULATION, passes simulées.",
		Example:     "  bsms console\n  BSMS_DB=/srv/bsms/bsms.db bsms console --timeout 1m\n  bsms console --demo",
		Args:        usageArgs(cobra.NoArgs),
		Annotations: map[string]string{stepTimeout: "true"},
		RunE: func(cmd *cobra.Command, _ []string) error {
			switch {
			case a.opts.verbose:
				return usagef("--verbose n'est pas disponible avec bsms console : la trace brouillerait l'écran")
			case a.opts.json || !tuiTerminal(a.stdin, a.stdout):
				return usagef(tuiNeedsTerminal)
			}
			return a.consoleStore(demo, func(st *store) error { return a.runTUI(cmd.Context(), st, viewQueue) })
		},
	}
	cmd.Flags().BoolVar(&demo, "demo", false, "ouvre la base de démo (bsms demo) au lieu de BSMS_DB")
	return cmd
}

// consoleStore opens the database of a console: the demo one with --demo.
func (a *app) consoleStore(demo bool, fn func(*store) error) error {
	if demo {
		return a.withDemoStore(fn)
	}
	return a.withStore(fn)
}

// runTUI runs the console on the start view until q, Ctrl-C or the end of ctx
// (SIGTERM).
func (a *app) runTUI(ctx context.Context, st *store, start string) error {
	if st.demo {
		a.simulate(filepath.Dir(st.path))
	}
	// The background is asked through the program, so that waiting for the
	// terminal's reply cannot swallow keys.
	m, err := newTUIModel(a, st, ctx, newStyles(true), start)
	if err != nil {
		return err
	}
	p := tea.NewProgram(m, tea.WithContext(ctx), tea.WithInput(a.stdin), tea.WithOutput(a.stdout))
	m.send = p.Send
	m.status = a.consoleNote
	_, err = p.Run()
	m.stopPass()
	if err != nil && ctx.Err() == nil {
		return fmt.Errorf("terminal : %w", err)
	}
	return nil
}

// tuiView is one list of the console (data-model.md, tuiView).
type tuiView struct {
	kind     string
	rows     []queuedSMS
	contacts []contact // address book views (data-model.md, tuiView.contacts)
	groups   []group
	received []receivedSMS // received SMS view (013), with their senders
	events   []event       // journal view (015), newest first
	senders  []sender
	headers  []string   // column titles, without the columns empty in every row
	cells    [][]string // rendered rows, sanitized
	widths   []int      // widest cell of each column, 0 for an empty column
	total    int
	filter   string
	cursor   int
	offset   int
}

// tuiHeader is what the banner shows besides the view (data-model.md, tuiHeader).
type tuiHeader struct {
	serve   serveState
	serveOK bool
	counts  map[string]int
}

// tuiAction is an action waiting for its confirmation (data-model.md, tuiAction).
type tuiAction struct {
	kind       string // cancel, priority, replay, delete, contact-optout, contact-delete, group-delete
	sms        queuedSMS
	contact    contact
	group      group
	name       *string // contact name, while the contact still has this number
	priority   priority
	reinforced bool
	input      string
}

// tuiPass is the pass run by the console (data-model.md, tuiPass).
type tuiPass struct {
	running bool
	cancel  context.CancelFunc
	done    chan struct{}
	status  liveStatus
}

type tuiOverlay int

const (
	overlayNone tuiOverlay = iota
	overlayFilter
	overlayCommand
	overlayHelp
	overlayPriority
	overlayConfirm
	overlayQuit
)

type (
	tuiTickMsg    struct{}
	passStatusMsg liveStatus
	passEventMsg  event
	passDoneMsg   struct {
		sum passSummary
		err error
	}
)

type tuiModel struct {
	a      *app
	st     *store
	ctx    context.Context
	send   func(tea.Msg) // delivers the pass messages to the program
	styles styles
	show   display // masked display, toggled with m (014)

	views map[string]*tuiView
	cur   string

	detail     *queuedSMS // detail screen of this SMS, nil for the list
	detailMsg  *string
	detailName *string

	card    *contact    // contact card (Enter in the contacts view)
	cardOf  int64       // id of the card's contact, which reloads replace
	form    *tuiForm    // contact or group form
	members *tuiMembers // members of a group
	book    tuiCounts

	received     *receivedSMS // received SMS shown (Enter in the reçus view)
	receivedFrom sender
	inboxUnread  int // unread received SMS, in the tab's title

	header  tuiHeader
	version int64

	width, height int
	overlay       tuiOverlay
	input         string
	status        string
	action        *tuiAction
	pass          tuiPass
	quitting      bool

	notify    bool  // desktop notifications (#107): console.notify, toggled with n
	notifySeq int64 // last event of the journal looked at for them
	phoneDown bool  // a disconnection was notified, its retries are not
}

func newTUIModel(a *app, st *store, ctx context.Context, s styles, start string) (*tuiModel, error) {
	st = st.with(sourceConsole)
	m := &tuiModel{a: a, st: st, ctx: ctx, styles: s, show: a.show(), send: func(tea.Msg) {}, cur: start,
		views: map[string]*tuiView{}}
	for kind := range tuiViewTitles {
		m.views[kind] = &tuiView{kind: kind}
	}
	var err error
	if m.version, err = st.dataVersion(); err != nil {
		return nil, err
	}
	m.header.serve, m.header.serveOK = readServeState(st.path)
	if m.notify, err = st.consoleNotify(); err != nil {
		return nil, err
	}
	if m.notifySeq, err = st.lastSeq(); err != nil {
		return nil, err
	}
	return m, m.reload()
}

func (m *tuiModel) view() *tuiView { return m.views[m.cur] }

func (m *tuiModel) pageSize() int { return max(m.height-tuiChrome, 1) }

// isBook tells whether the current view is the address book or the groups.
func (m *tuiModel) isBook() bool { return m.cur == viewContacts || m.cur == viewGroups }

// len is the number of rows of the view, whatever their kind.
func (v *tuiView) len() int {
	switch v.kind {
	case viewContacts:
		return len(v.contacts)
	case viewGroups:
		return len(v.groups)
	case viewInbox:
		return len(v.received)
	case viewEvents:
		return len(v.events)
	}
	return len(v.rows)
}

// id identifies the row i, so that the selection follows it across reloads.
func (v *tuiView) id(i int) int64 {
	if i < 0 || i >= v.len() {
		return 0
	}
	switch v.kind {
	case viewContacts:
		return v.contacts[i].ID
	case viewGroups:
		return v.groups[i].ID
	case viewInbox:
		return v.received[i].ID
	case viewEvents:
		return v.events[i].Seq
	}
	return v.rows[i].ID
}

// selectID moves the selection on the row id, if shown.
func (v *tuiView) selectID(id int64, page int) {
	for i := range v.len() {
		if v.id(i) == id {
			v.cursor = i
		}
	}
	v.scroll(page)
}

// reload reads the current view, the counters and the detail again; the
// selection follows its SMS.
func (m *tuiModel) reload() error {
	v := m.view()
	selected := v.id(v.cursor)
	var err error
	switch v.kind {
	case viewContacts, viewGroups:
		err = m.reloadBook(v)
	case viewInbox:
		err = m.reloadInbox(v)
	case viewEvents:
		err = m.reloadEvents(v)
	default:
		v.rows, v.total, err = m.st.queueView(v.kind, v.filter, tuiLimit)
	}
	if err != nil {
		return err
	}
	m.renderCells(v)
	for i := range v.len() {
		if v.id(i) == selected {
			v.cursor = i
		}
	}
	v.cursor = max(min(v.cursor, v.len()-1), 0)
	v.scroll(m.pageSize())
	if m.header.counts, err = m.st.stateCounts(); err != nil {
		return err
	}
	if m.inboxUnread, err = m.st.unreadReceived(); err != nil {
		return err
	}
	if m.detail != nil {
		return m.loadDetail(m.detail.ID)
	}
	return nil
}

func (m *tuiModel) reloadOrReport() {
	if err := m.reload(); err != nil {
		m.status = "lecture de la base : " + err.Error()
	}
}

func (m *tuiModel) loadDetail(id int64) error {
	d, err := m.st.get(id)
	if err != nil {
		m.detail = nil
		m.status = fmt.Sprintf("#%d n'existe plus", id)
		return nil
	}
	m.detail = &d
	if m.detailMsg, err = m.st.messageIDOf(id); err != nil {
		return err
	}
	m.detailName = m.contactName(d)
	return nil
}

// contactName is the name of the SMS's contact, if it still has this number.
func (m *tuiModel) contactName(s queuedSMS) *string {
	if s.Alias == nil {
		return nil
	}
	if c, err := m.st.getContact(*s.Alias); err == nil && c.Number == s.Number {
		return contactRecipient(c).Name
	}
	return nil
}

// scroll keeps the selection visible (data-model.md, tuiView.offset).
func (v *tuiView) scroll(page int) {
	if v.cursor < v.offset {
		v.offset = v.cursor
	}
	if v.cursor >= v.offset+page {
		v.offset = v.cursor - page + 1
	}
	v.offset = max(min(v.offset, v.len()-page), 0)
}

// refresh reloads when another process changed the database or when serve
// started or stopped, and returns the notifications of the new events.
func (m *tuiModel) refresh() tea.Cmd {
	version, err := m.st.dataVersion()
	if err != nil {
		m.status = "lecture de la base : " + err.Error()
		return nil
	}
	s, ok := readServeState(m.st.path)
	if version == m.version && s == m.header.serve && ok == m.header.serveOK {
		return nil
	}
	changed := version != m.version
	m.version, m.header.serve, m.header.serveOK = version, s, ok
	m.reloadOrReport()
	if !changed {
		return nil
	}
	return m.notifyNew()
}

func (m *tuiModel) tick() tea.Cmd {
	return tea.Tick(tuiTick, func(time.Time) tea.Msg { return tuiTickMsg{} })
}

func (m *tuiModel) Init() tea.Cmd { return tea.Batch(m.tick(), tea.RequestBackgroundColor) }

func (m *tuiModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.view().scroll(m.pageSize())
	case tea.BackgroundColorMsg:
		m.styles = newStyles(msg.IsDark())
		m.reloadOrReport()
	case tuiTickMsg:
		return m, tea.Batch(m.tick(), m.refresh())
	case passStatusMsg:
		// The pass writes through the console's own connection, which
		// data_version does not see: claims and connection failures show here.
		m.pass.status = liveStatus(msg)
		m.reloadOrReport()
	case passEventMsg:
		m.reloadOrReport()
		return m, m.notifyNew()
	case passDoneMsg:
		return m, m.passDone(msg)
	case tea.KeyPressMsg:
		return m, m.key(msg)
	case tea.PasteMsg:
		m.paste(msg.Content)
	}
	return m, nil
}

func (m *tuiModel) key(k tea.KeyPressMsg) tea.Cmd {
	key := k.String()
	switch m.overlay {
	case overlayFilter, overlayCommand:
		return m.inputKey(k)
	case overlayHelp:
		m.overlay = overlayNone
		if (key == "q" || key == "ctrl+c") && m.form == nil {
			return m.quit()
		}
		return nil
	case overlayPriority:
		if key == "ctrl+c" {
			m.abandon()
			return m.quit()
		}
		m.priorityKey(key)
		return nil
	case overlayConfirm:
		if key == "ctrl+c" {
			m.abandon()
			return m.quit()
		}
		return m.confirmKey(k)
	case overlayQuit:
		m.overlay = overlayNone
		if key == "o" || key == "ctrl+c" {
			if !m.pass.running {
				return tea.Quit
			}
			m.quitting = true
			m.pass.cancel()
			m.status = "arrêt de la passe…"
		} else {
			m.status = "la passe continue"
		}
		return nil
	}
	if m.form != nil {
		return m.formKey(k)
	}
	switch key {
	case "q", "ctrl+c":
		return m.quit()
	case ":":
		m.overlay, m.input = overlayCommand, ""
		return nil
	case "?":
		m.overlay = overlayHelp
		return nil
	case "p":
		m.startPass(false)
		return nil
	case "m":
		m.toggleMask()
		return nil
	case "n":
		m.toggleNotify()
		return nil
	}
	switch {
	case m.cur == viewInbox:
		if m.inboxKey(key) {
			return nil
		}
	case m.cur == viewEvents:
		if m.eventsKey(key) {
			return nil
		}
	case m.isBook():
		if m.bookKey(key) {
			return nil
		}
	default:
		switch key {
		case "c":
			m.ask("cancel")
			return nil
		case "o":
			m.ask("priority")
			return nil
		case "r":
			m.ask("replay")
			return nil
		case "delete", "ctrl+d":
			m.ask("delete")
			return nil
		}
	}
	if m.detail != nil || m.card != nil {
		if key == "esc" {
			m.detail, m.card = nil, nil
		}
		return nil
	}
	if m.members != nil {
		m.membersKey(key)
		return nil
	}
	v := m.view()
	if i := slices.Index([]string{"1", "2", "3", "4", "5", "6", "7"}, key); i >= 0 {
		m.switchView(tuiViewOrder[i])
		return nil
	}
	switch key {
	case "j", "down":
		v.cursor++
	case "k", "up":
		v.cursor--
	case "pgdown":
		v.cursor += m.pageSize()
	case "pgup":
		v.cursor -= m.pageSize()
	case "g", "home":
		v.cursor = 0
	case "G", "end":
		v.cursor = v.len() - 1
	case "enter":
		switch {
		case v.len() == 0:
		case m.isBook():
			m.openBook(v)
		case m.cur == viewInbox:
			m.openReceived(v.received[v.cursor].ID)
		case m.cur == viewEvents:
			m.openEvent(v.events[v.cursor])
			return nil
		default:
			if err := m.loadDetail(v.rows[v.cursor].ID); err != nil {
				m.status = "lecture de la base : " + err.Error()
			}
		}
	case "esc":
		if v.filter != "" {
			m.setFilter("")
		}
	case "/":
		m.overlay, m.input = overlayFilter, v.filter
	}
	v.cursor = max(min(v.cursor, v.len()-1), 0)
	v.scroll(m.pageSize())
	return nil
}

// quit leaves at once, or asks first while a pass runs.
func (m *tuiModel) quit() tea.Cmd {
	if !m.pass.running {
		return tea.Quit
	}
	m.overlay = overlayQuit
	return nil
}

func (m *tuiModel) inputKey(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "esc":
		m.overlay = overlayNone
	case "ctrl+c":
		m.overlay = overlayNone
		return m.quit()
	case "enter":
		text := strings.TrimSpace(m.input)
		filter := m.overlay == overlayFilter
		m.overlay = overlayNone
		if filter {
			m.setFilter(text)
			return nil
		}
		return m.command(text)
	case "backspace":
		if r := []rune(m.input); len(r) > 0 {
			m.input = string(r[:len(r)-1])
		}
	case "ctrl+u":
		m.input = ""
	default:
		m.input += cleanText(k.Text, false)
	}
	return nil
}

func (m *tuiModel) command(text string) tea.Cmd {
	switch text {
	case "":
	case "file", "queue":
		m.switchView(viewQueue)
	case "history", "hist":
		m.switchView(viewHistory)
	case "dlq":
		m.switchView(viewDLQ)
	case "contacts", "contact":
		m.switchView(viewContacts)
	case "groups", "group":
		m.switchView(viewGroups)
	case "inbox", "reçus", "recus":
		m.switchView(viewInbox)
	case "events", "journal":
		m.switchView(viewEvents)
	case "q", "quit":
		return m.quit()
	default:
		m.status = fmt.Sprintf("commande inconnue : :%s (%s)", text, tuiCommands)
	}
	return nil
}

const tuiCommands = ":file, :history, :dlq, :contacts, :groups, :inbox, :events, :q"

func (m *tuiModel) switchView(kind string) {
	m.cur, m.detail, m.card, m.members, m.received = kind, nil, nil, nil, nil
	m.reloadOrReport()
}

// setFilter filters the current view (data-model.md, tuiView.filter); each
// view keeps its own.
func (m *tuiModel) setFilter(filter string) {
	if m.members != nil {
		m.members.filter, m.members.cursor, m.members.offset = filter, 0, 0
		m.reloadOrReport()
		return
	}
	v := m.view()
	v.filter, v.cursor, v.offset = filter, 0, 0
	m.reloadOrReport()
}

// selected is the SMS the actions apply to: the detail, or the list's selection.
func (m *tuiModel) selected() (queuedSMS, bool) {
	if m.detail != nil {
		return *m.detail, true
	}
	v := m.view()
	if len(v.rows) == 0 {
		return queuedSMS{}, false
	}
	return v.rows[v.cursor], true
}

var actionNames = map[string]string{"cancel": "annuler", "priority": "priorité", "replay": "rejouer", "delete": "effacer"}

// refusal explains why an action is not available here, from the shown
// state; the store judges the real state when the action runs.
func (m *tuiModel) refusal(kind string, s queuedSMS) string {
	inList := m.detail == nil
	switch kind {
	case "cancel", "priority":
		if inList && m.cur != viewQueue {
			return actionNames[kind] + " : seulement depuis la file (1)"
		}
		if s.State != statePending {
			return fmt.Sprintf("#%d n'est pas en attente (état : %s)", s.ID, stateLabels[s.State])
		}
	case "replay":
		if inList && m.cur != viewDLQ {
			return "rejouer : seulement depuis la DLQ (3)"
		}
		if !slices.Contains(dlqStates, s.State) {
			return fmt.Sprintf("#%d n'est pas dans la DLQ (état : %s)", s.ID, stateLabels[s.State])
		}
	case "delete":
		if s.State == stateSending {
			return fmt.Sprintf("#%d en cours d'envoi : attends la fin de l'envoi", s.ID)
		}
	}
	return ""
}

// ask opens the confirmation of an action on the selected SMS.
func (m *tuiModel) ask(kind string) {
	s, ok := m.selected()
	if !ok {
		m.status = actionNames[kind] + " : aucun SMS sélectionné"
		return
	}
	if reason := m.refusal(kind, s); reason != "" {
		m.status = reason
		return
	}
	m.action = &tuiAction{kind: kind, sms: s, name: m.contactName(s),
		reinforced: kind == "replay" && s.State == stateUnknown}
	m.overlay = overlayConfirm
	if kind == "priority" {
		m.overlay = overlayPriority
	}
}

func (m *tuiModel) abandon() {
	m.overlay, m.action, m.status = overlayNone, nil, "abandonné"
}

func (m *tuiModel) priorityKey(key string) {
	p, ok := map[string]priority{"l": low, "h": high, "u": urgent}[key]
	if !ok {
		m.abandon()
		return
	}
	m.action.priority = p
	m.overlay = overlayConfirm
}

// confirmKey: o confirms, any other key abandons; a reinforced confirmation
// needs "oui" then Enter (data-model.md, tuiAction.reinforced, tuiAction.input).
func (m *tuiModel) confirmKey(k tea.KeyPressMsg) tea.Cmd {
	act := m.action
	if !act.reinforced {
		if k.String() == "o" {
			return m.execute()
		}
		m.abandon()
		return nil
	}
	switch k.String() {
	case "esc":
		m.abandon()
	case "enter":
		if act.input == "oui" {
			return m.execute()
		}
		act.input = ""
		m.status = "tape « oui » puis Entrée pour confirmer, Échap pour abandonner"
	case "backspace":
		if r := []rune(act.input); len(r) > 0 {
			act.input = string(r[:len(r)-1])
		}
	default:
		act.input += cleanText(k.Text, false)
	}
	return nil
}

// execute runs the confirmed action through the store, whose conditional
// writes refuse a state that changed meanwhile (research R4).
func (m *tuiModel) execute() tea.Cmd {
	act := m.action
	m.overlay, m.action = overlayNone, nil
	if m.executeBook(act) {
		m.reloadOrReport()
		return nil
	}
	id := act.sms.ID
	switch act.kind {
	case "cancel":
		m.status = fmt.Sprintf("#%d annulé", id)
		if _, err := m.st.cancel(id); err != nil {
			m.status = err.Error()
		}
	case "priority":
		m.status = fmt.Sprintf("#%d : priorité %s", id, act.priority)
		if _, err := m.st.setPriority(id, act.priority); err != nil {
			m.status = err.Error()
		}
	case "replay":
		deadline, _ := parseTTL("", m.st.now())
		n, err := m.st.replay(id, nil, deadline)
		if err != nil {
			m.status = err.Error()
			break
		}
		m.status = fmt.Sprintf("#%d rejoué en #%d (priorité %s, échéance %s)", id, n.ID, n.Priority,
			n.Deadline.Local().Format("2006-01-02 15:04"))
		m.passAfterReplay()
	case "delete":
		rep, err := m.st.deleteSMS([]int64{id})
		switch {
		case err != nil:
			m.status = err.Error()
		case len(rep.Failed) > 0:
			m.status = rep.Failed[0].Error
		default:
			m.status = fmt.Sprintf("#%d effacé", id)
			if m.detail != nil && m.detail.ID == id {
				m.detail = nil
			}
		}
	}
	m.reloadOrReport()
	return nil
}

// serveSends tells whether a bsms serve sends this database's queue.
func (m *tuiModel) serveSends() bool {
	s, ok := readServeState(m.st.path)
	return ok && s.Poll
}

// passAfterReplay sends the replayed SMS at once when nobody else will
// (research R6, FR-012).
func (m *tuiModel) passAfterReplay() {
	switch {
	case m.serveSends():
		m.status += " · bsms serve va l'envoyer"
	case m.pass.running:
		m.status += " · la passe en cours va l'envoyer"
	default:
		m.status += " · " + m.startPass(true)
	}
}

// startPass runs one pass in the background (data-model.md, tuiPass.running,
// tuiPass.cancel, tuiPass.status) and returns what the status line says.
func (m *tuiModel) startPass(afterReplay bool) string {
	switch {
	case m.pass.running:
		m.status = "une passe est déjà en cours"
		return m.status
	case m.serveSends():
		m.status = "bsms serve envoie déjà la file : pas de passe depuis la console"
		return m.status
	}
	ctx, cancel := context.WithCancel(m.ctx)
	done := make(chan struct{})
	m.pass = tuiPass{running: true, cancel: cancel, done: done}
	ps := m.a.newPass(m.st, m.a.opts.timeout)
	ps.verbose = nil
	send := m.send
	ps.status = func(s liveStatus) { send(passStatusMsg(s)) }
	ps.log = func(e event) { send(passEventMsg(e)) }
	go func() {
		defer close(done)
		sum, err := ps.run(ctx)
		send(passDoneMsg{sum, err})
	}()
	if !afterReplay {
		m.status = "passe lancée"
	}
	return "passe lancée"
}

func (m *tuiModel) passDone(msg passDoneMsg) tea.Cmd {
	m.pass.running = false
	m.pass.cancel()
	if m.overlay == overlayQuit {
		m.overlay = overlayNone
	}
	m.status = passResult(msg.sum, msg.err)
	m.reloadOrReport()
	if m.quitting {
		return tea.Quit
	}
	return nil
}

// stopPass interrupts the pass still running when the console closes, and
// waits for it.
func (m *tuiModel) stopPass() {
	if m.pass.done == nil {
		return
	}
	m.pass.cancel()
	<-m.pass.done
}

// passResult is the status line at the end of a pass (data-model.md,
// tuiPass.summary).
func passResult(sum passSummary, err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "passe interrompue"
	case err != nil:
		return "passe : " + err.Error()
	case sum.pickErr != nil:
		return "passe : " + sum.pickErr.Error()
	}
	s := fmt.Sprintf("passe terminée : envoyés %d · rejetés %d · inconnus %d · expirés %d · en attente %d",
		sum.Sent, sum.Rejected, sum.Unknown, sum.Expired, sum.Pending)
	switch {
	case sum.busy:
		s += " (" + errTransferBusy.Error() + ")"
	case sum.connectErr != nil:
		s += " (" + causeOf(sum.connectErr) + ")"
	}
	return s
}

// cleanText turns control characters into spaces so that a text cannot move
// the cursor nor change the terminal; keepNewlines keeps the line breaks.
func cleanText(s string, keepNewlines bool) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' && keepNewlines:
			return r
		case unicode.IsControl(r), unicode.Is(unicode.Bidi_Control, r), r == '\u2028', r == '\u2029':
			return ' '
		}
		return r
	}, s)
}

// displaySMS is s with its free texts cleaned for the screen.
func displaySMS(s queuedSMS, keepNewlines bool) queuedSMS {
	clean := func(p *string) *string {
		if p == nil {
			return nil
		}
		c := cleanText(*p, false)
		return &c
	}
	s.Text = cleanText(s.Text, keepNewlines)
	s.Number = cleanText(s.Number, false)
	s.Alias, s.Group, s.LastError, s.Device = clean(s.Alias), clean(s.Group), clean(s.LastError), clean(s.Device)
	return s
}

// toggleMask switches the masked display and redraws every view (014).
func (m *tuiModel) toggleMask() {
	m.show.masked = !m.show.masked
	for _, v := range m.views {
		m.renderCells(v)
	}
	m.status = "affichage démasqué"
	if m.show.masked {
		m.status = "affichage masqué"
	}
}

// maskBlocked refuses a contact form or change while the display is masked
// (FR-012).
func (m *tuiModel) maskBlocked() bool {
	if m.show.masked {
		m.status = maskBlockedHint
	}
	return m.show.masked
}

const maskBlockedHint = "Affichage masqué : appuie sur m pour l'enlever avant de modifier un contact."
