package main

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// tuiInput is a one-line text being typed (data-model.md, tuiInput).
type tuiInput struct {
	runes []rune
	pos   int
}

func newInput(s string) tuiInput {
	r := []rune(s)
	return tuiInput{runes: r, pos: len(r)}
}

func (in *tuiInput) value() string { return string(in.runes) }

// insert types s at the cursor; control characters and line breaks become
// spaces, so that the screen cannot be changed by the text.
func (in *tuiInput) insert(s string) {
	r := []rune(cleanText(s, false))
	in.runes = append(in.runes[:in.pos], append(r, in.runes[in.pos:]...)...)
	in.pos += len(r)
}

// key edits the text; it reports whether the key was used.
func (in *tuiInput) key(k tea.KeyPressMsg) bool {
	switch k.String() {
	case "left":
		in.pos = max(in.pos-1, 0)
	case "right":
		in.pos = min(in.pos+1, len(in.runes))
	case "home", "ctrl+a":
		in.pos = 0
	case "end", "ctrl+e":
		in.pos = len(in.runes)
	case "backspace":
		if in.pos > 0 {
			in.runes = append(in.runes[:in.pos-1], in.runes[in.pos:]...)
			in.pos--
		}
	case "delete":
		if in.pos < len(in.runes) {
			in.runes = append(in.runes[:in.pos], in.runes[in.pos+1:]...)
		}
	case "ctrl+u":
		in.runes, in.pos = nil, 0
	default:
		if k.Text == "" {
			return false
		}
		in.insert(k.Text)
	}
	return true
}

// render shows the text, with the cursor when focused.
func (in *tuiInput) render(focused bool) string {
	if !focused {
		return string(in.runes)
	}
	return string(in.runes[:in.pos]) + "▏" + string(in.runes[in.pos:])
}

// formField is one field of a form (data-model.md, formField).
type formField struct {
	key, label string
	input      tuiInput
	initial    string
	required   bool
	check      bool // a checkbox, toggled by Space
	checked    bool
	checkedAt  bool // initial state of the checkbox
	section    string
	err, hint  string
}

func (f *formField) changed() bool {
	if f.check {
		return f.checked != f.checkedAt
	}
	return f.input.value() != f.initial
}

// tuiForm is the contact or group form (data-model.md, tuiForm).
type tuiForm struct {
	kind     string // contact-add, contact-edit, group-create, group-rename
	title    string
	target   string // alias or name being edited
	targetID int64
	country  string
	fields   []*formField
	focus    int
	confirm  string // "", "esc" (abandon?) or "quit" (abandon and quit?)
}

const noteBreak = "⏎"

// contactTextKeys are the form keys of contactInput.texts(), in its order.
var contactTextKeys = []string{"display_name", "first_name", "last_name", "client_id", "email", "organization",
	"title", "birthday", "language", "note"}

func (f *tuiForm) field(key string) *formField {
	for _, fl := range f.fields {
		if fl.key == key {
			return fl
		}
	}
	return nil
}

func (f *tuiForm) value(key string) string { return strings.TrimSpace(f.field(key).input.value()) }

func (f *tuiForm) changed() bool {
	for _, fl := range f.fields {
		if fl.changed() {
			return true
		}
	}
	return false
}

// newContactForm builds the add form (c nil) or the edit form of c, in the
// order of contracts/cli.md.
func (m *tuiModel) newContactForm(c *contact) *tuiForm {
	f := &tuiForm{kind: "contact-add", title: "nouveau contact"}
	f.country, _ = getSetting(m.st.db, "country")
	var cur contact
	if c != nil {
		cur = *c
		f.kind, f.title, f.target, f.targetID = "contact-edit", "modifier "+cleanText(c.Alias, false), c.Alias, c.ID
	}
	add := func(key, label string, value *string) *formField {
		v := strings.ReplaceAll(strings.ReplaceAll(deref(value), "\r\n", "\n"), "\n", noteBreak)
		fl := &formField{key: key, label: label, input: newInput(v), initial: v}
		f.fields = append(f.fields, fl)
		return fl
	}
	add("alias", "Alias", &cur.Alias).required = true
	add("number", "Numéro", &cur.Number).required = true
	add("first_name", "Prénom", cur.FirstName)
	add("last_name", "Nom", cur.LastName)
	add("display_name", "Nom affiché", cur.DisplayName)
	add("email", "E-mail", cur.Email)
	add("client_id", "Identifiant client", cur.ClientID)
	add("organization", "Organisation", cur.Organization).section = "Autres champs"
	add("title", "Fonction", cur.Title)
	add("birthday", "Anniversaire", cur.Birthday)
	add("language", "Langue", cur.Language)
	f.fields = append(f.fields, &formField{key: "opt_out", label: "refuse les SMS", check: true,
		checked: cur.SMSOptOut, checkedAt: cur.SMSOptOut})
	add("note", "Note", cur.Note)
	m.validateAll(f, false)
	return f
}

// newGroupForm builds the creation form (g nil) or the rename form of g.
func (m *tuiModel) newGroupForm(g *group) *tuiForm {
	if g == nil {
		f := &tuiForm{kind: "group-create", title: "nouveau groupe"}
		f.fields = []*formField{{key: "name", label: "Nom", required: true}, {key: "description", label: "Description"}}
		return f
	}
	name := g.Name
	return &tuiForm{kind: "group-rename", title: "renommer " + cleanText(name, false), target: name, targetID: g.ID,
		fields: []*formField{{key: "name", label: "Nom", required: true, input: newInput(name), initial: name}}}
}

// validate checks a field with the validators of the CLI (research.md R5);
// leaving also checks that the alias or client id is free.
func (m *tuiModel) validate(f *tuiForm, fl *formField, leaving bool) {
	fl.err, fl.hint = "", ""
	if fl.check {
		return
	}
	v := strings.TrimSpace(fl.input.value())
	if v == "" {
		if fl.required && (leaving || fl.changed()) {
			fl.err = strings.ToLower(fl.label[:1]) + fl.label[1:] + " obligatoire"
		}
		if fl.key == "display_name" && f.kind != "group-create" {
			fl.hint = "→ " + cleanText(m.formLabel(f), false)
		}
		return
	}
	self := ""
	if f.target != "" {
		self = aliasKey(f.target)
	}
	var err error
	switch fl.key {
	case "alias":
		if err = validAlias(v, "alias"); err == nil && leaving {
			err = checkFree(m.st.db, v, self)
		}
	case "name":
		if err = validAlias(v, "nom de groupe"); err == nil && leaving {
			err = checkFree(m.st.db, v, self)
		}
	case "description":
		err = validDescription(v)
	case "number":
		var n, warning string
		if n, warning, err = normalizeContactNumber(v, f.country); err == nil {
			fl.hint = "→ " + n
			if warning != "" {
				fl.hint += " (" + warning + ")"
			}
		}
	default:
		i := indexOf(contactTextKeys, fl.key)
		if i < 0 {
			return
		}
		if fl.key == "note" {
			v = strings.ReplaceAll(v, noteBreak, "\n")
		}
		if _, err = fieldRules(m.st.now())[i](v); err == nil && leaving && fl.key == "client_id" {
			err = checkClientIDFree(m.st.db, &v, f.targetID)
		}
	}
	if err != nil {
		fl.err = err.Error()
	}
}

func indexOf(list []string, s string) int {
	for i, v := range list {
		if v == s {
			return i
		}
	}
	return -1
}

func (m *tuiModel) validateAll(f *tuiForm, leaving bool) {
	for _, fl := range f.fields {
		m.validate(f, fl, leaving)
	}
}

// formLabel is the name the contact will show, as contact.label() computes it.
func (m *tuiModel) formLabel(f *tuiForm) string {
	c := contact{Alias: f.value("alias")}
	if v := f.value("first_name"); v != "" {
		c.FirstName = &v
	}
	if v := f.value("last_name"); v != "" {
		c.LastName = &v
	}
	return c.label()
}

// formKey handles the keys while the form is open (research.md R8).
func (m *tuiModel) formKey(k tea.KeyPressMsg) tea.Cmd {
	f := m.form
	key := k.String()
	if f.confirm != "" {
		quit := f.confirm == "quit"
		f.confirm = ""
		if key != "o" {
			return nil
		}
		m.form, m.status = nil, "abandonné"
		if quit {
			return m.quit()
		}
		return nil
	}
	fl := f.fields[f.focus]
	switch key {
	case "esc":
		if f.changed() {
			f.confirm = "esc"
			return nil
		}
		m.form = nil
	case "ctrl+c":
		if f.changed() {
			f.confirm = "quit"
			return nil
		}
		m.form = nil
		return m.quit()
	case "f1":
		m.overlay = overlayHelp
	case "ctrl+s":
		m.saveForm()
	case "tab", "down", "enter":
		m.moveFocus(f, 1)
	case "shift+tab", "up":
		m.moveFocus(f, -1)
	case "space":
		if fl.check {
			fl.checked = !fl.checked
			return nil
		}
		fallthrough
	default:
		if !fl.check && fl.input.key(k) {
			m.validate(f, fl, false)
			if d := f.field("display_name"); d != nil && d != fl {
				m.validate(f, d, false)
			}
		}
	}
	return nil
}

func (m *tuiModel) moveFocus(f *tuiForm, step int) {
	m.validate(f, f.fields[f.focus], true)
	f.focus = (f.focus + step + len(f.fields)) % len(f.fields)
}

// paste inserts pasted text in the focused field or in the input line.
func (m *tuiModel) paste(s string) {
	switch {
	case m.form != nil && m.form.confirm == "":
		fl := m.form.fields[m.form.focus]
		if !fl.check {
			fl.input.insert(strings.ReplaceAll(strings.ReplaceAll(s, "\r", ""), "\n", " "))
			m.validate(m.form, fl, false)
		}
	case m.overlay == overlayFilter || m.overlay == overlayCommand:
		m.input += cleanText(s, false)
	}
}

// saveForm writes the form through the store, only the changed fields of an
// edit (research.md R6); the form stays open on an error.
func (m *tuiModel) saveForm() {
	f := m.form
	m.validateAll(f, true)
	for i, fl := range f.fields {
		if fl.err != "" {
			f.focus = i
			m.status = "corrige les champs signalés"
			return
		}
	}
	var (
		id     int64
		status string
		err    error
	)
	switch f.kind {
	case "contact-add", "contact-edit":
		id, status, err = m.saveContact(f)
	case "group-create":
		var g group
		g, err = m.st.createGroup(f.value("name"), f.value("description"), nil)
		id, status = g.ID, "groupe "+g.Name+" créé"
	case "group-rename":
		var g group
		if f.value("name") == f.target {
			m.form = nil
			return
		}
		g, err = m.st.renameGroup(f.target, f.value("name"))
		id, status = g.ID, "groupe "+f.target+" renommé en "+g.Name
	}
	if err != nil {
		m.status = err.Error()
		return
	}
	m.form, m.status = nil, status
	m.reloadOrReport()
	m.view().selectID(id, m.pageSize())
}

func (m *tuiModel) saveContact(f *tuiForm) (int64, string, error) {
	var in contactInput
	edit := f.kind == "contact-edit"
	take := func(key string) *string {
		fl := f.field(key)
		if edit && !fl.changed() {
			return nil
		}
		v := strings.TrimSpace(fl.input.value())
		if !edit && v == "" {
			return nil
		}
		if key == "note" {
			v = strings.ReplaceAll(v, noteBreak, "\n")
		}
		return &v
	}
	in.Alias, in.Number = take("alias"), take("number")
	for i, p := range in.texts() {
		*p = take(contactTextKeys[i])
	}
	if opt := f.field("opt_out"); opt.changed() {
		in.OptOut = &opt.checked
	}
	if !edit {
		c, warning, err := m.st.addContact(in, nil)
		status := fmt.Sprintf("%s ajouté (%s)", c.Alias, c.Number)
		if warning != "" {
			status += " · " + warning
		}
		return c.ID, status, err
	}
	if !f.changed() {
		return f.targetID, "aucune modification", nil
	}
	c, warning, err := m.st.updateContact(f.target, in)
	status := c.Alias + " modifié"
	if warning != "" {
		status += " · " + warning
	}
	return c.ID, status, err
}

const formLabelWidth = 20

// formLines draws the form, scrolled so that the focused field shows
// (research.md R4).
func (m *tuiModel) formLines(page int) []string {
	f := m.form
	var lines []string
	focusLine := 0
	valueWidth := 24
	for _, fl := range f.fields {
		valueWidth = max(valueWidth, ansi.StringWidth(fl.input.value())+2)
	}
	valueWidth = min(valueWidth, max(m.width-formLabelWidth-30, 10))
	for i, fl := range f.fields {
		if fl.section != "" {
			lines = append(lines, "  "+m.styles.border.Render("── "+fl.section+" ──"))
		}
		if i == f.focus {
			focusLine = len(lines)
		}
		label := pad(fl.label, formLabelWidth)
		var value string
		if fl.check {
			box := "[ ] "
			if fl.checked {
				box = "[x] "
			}
			label, value = pad("", formLabelWidth), box+fl.label
		} else {
			value = fl.input.render(i == f.focus)
		}
		value = ansi.Truncate(value, valueWidth, "…")
		value += strings.Repeat(" ", max(valueWidth-ansi.StringWidth(value), 0))
		note := ""
		switch {
		case fl.err != "":
			note = m.styles.warning.Render(strings.ReplaceAll(fl.err, "\n", " · "))
		case fl.hint != "":
			note = m.styles.disconnected.Render(fl.hint)
		}
		line := "  " + m.styles.header.Render(label) + value + " " + note
		if i == f.focus {
			line = reverse.Render("> "+label+value) + " " + note
		}
		lines = append(lines, line)
	}
	var top []string
	switch f.confirm {
	case "esc":
		top = []string{m.styles.warning.Render("Abandonner la saisie ?") + "  o : oui · autre touche : non", ""}
	case "quit":
		top = []string{m.styles.warning.Render("Abandonner la saisie et quitter ?") + "  o : oui · autre touche : non", ""}
	}
	room := max(page-len(top), 1)
	offset := max(min(focusLine-room/2, len(lines)-room), 0)
	lines = lines[offset:min(offset+room, len(lines))]
	return append(top, lines...)
}
