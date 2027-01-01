package main

import (
	"bufio"
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"mime/quotedprintable"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// vcard is the part of a vCard (2.1, 3.0, 4.0) used by the import.
type vcard struct {
	FN, N, Nickname string
	First, Last     string // components of N
	Email           string // preferred EMAIL, else the first
	Org, Title      string
	Bday            string // as written; normalized by vcardBirthday
	Tels            []vcardTel
	emailPref       bool
}

type vcardTel struct {
	Number string
	Types  []string // lowercase: cell, home, voice…
}

// label names a card in the import report.
func (c vcard) label() string {
	if c.FN != "" {
		return c.FN
	}
	return c.N
}

// parseVCards reads the cards of a vCard file (R4): line unfolding, property
// groups (item1.TEL), bare and TYPE= parameters, quoted-printable, escapes.
func parseVCards(r io.Reader) ([]vcard, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("lecture du fichier : %w", err)
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	var (
		cards   []vcard
		cur     *vcard
		lines   = unfold(string(data))
		started bool
	)
	for _, line := range lines {
		name, params, value, ok := splitProperty(line)
		if !ok {
			continue
		}
		switch {
		case name == "BEGIN" && strings.EqualFold(value, "VCARD"):
			cur, started = &vcard{}, true
			continue
		case name == "END" && strings.EqualFold(value, "VCARD"):
			if cur != nil {
				cards = append(cards, *cur)
			}
			cur = nil
			continue
		case cur == nil:
			continue
		}
		value, err = decodeValue(params, value)
		if err != nil {
			continue
		}
		switch name {
		case "FN":
			cur.FN = strings.TrimSpace(unescape(value))
		case "N":
			cur.N = structuredName(value)
			cur.Last, cur.First = namePart(value, 0), namePart(value, 1)
		case "EMAIL":
			email := strings.TrimSpace(unescape(value))
			email = strings.TrimPrefix(email, "mailto:")
			if pref := isPref(params); email != "" && (cur.Email == "" || pref && !cur.emailPref) {
				cur.Email, cur.emailPref = email, pref
			}
		case "ORG":
			cur.Org = namePart(value, 0)
		case "TITLE":
			cur.Title = strings.TrimSpace(unescape(value))
		case "BDAY":
			cur.Bday = strings.TrimSpace(unescape(value))
		case "NICKNAME":
			if cur.Nickname == "" {
				cur.Nickname = strings.TrimSpace(unescape(splitUnescaped(value, ',')[0]))
			}
		case "TEL":
			number := strings.TrimSpace(unescape(value))
			number = strings.TrimPrefix(number, "tel:")
			if i := strings.IndexByte(number, ';'); i >= 0 { // tel: URI parameters
				number = number[:i]
			}
			if number != "" {
				cur.Tels = append(cur.Tels, vcardTel{number, telTypes(params)})
			}
		}
	}
	if !started || len(cards) == 0 {
		return nil, errors.New("fichier vCard sans fiche (BEGIN:VCARD … END:VCARD)")
	}
	return cards, nil
}

// unfold joins the folded lines (RFC 6350: CRLF followed by a space or a
// tab) and the quoted-printable soft line breaks of vCard 2.1 ("=" at the end).
func unfold(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	var lines []string
	sc := bufio.NewScanner(strings.NewReader(s))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		n := len(lines)
		switch {
		case n > 0 && isQP(lines[n-1]) && strings.HasSuffix(lines[n-1], "="):
			lines[n-1] += "\n" + line
		case n > 0 && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")):
			lines[n-1] += line[1:]
		default:
			lines = append(lines, line)
		}
	}
	return lines
}

func isQP(line string) bool {
	i := strings.IndexByte(line, ':')
	return i > 0 && strings.Contains(strings.ToUpper(line[:i]), "QUOTED-PRINTABLE")
}

// splitProperty splits "group.NAME;PARAM=x:value"; the name is uppercased
// and the group dropped.
func splitProperty(line string) (name string, params []string, value string, ok bool) {
	inQuotes := false
	for i, r := range line {
		switch {
		case r == '"':
			inQuotes = !inQuotes
		case r == ':' && !inQuotes:
			head := splitQuoted(line[:i], ';')
			name = strings.ToUpper(head[0])
			if j := strings.LastIndexByte(name, '.'); j >= 0 {
				name = name[j+1:]
			}
			return name, head[1:], line[i+1:], true
		}
	}
	return "", nil, "", false
}

// splitQuoted splits on sep outside double quotes.
func splitQuoted(s string, sep rune) []string {
	var (
		parts    []string
		start    int
		inQuotes bool
	)
	for i, r := range s {
		switch {
		case r == '"':
			inQuotes = !inQuotes
		case r == sep && !inQuotes:
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}
	return append(parts, s[start:])
}

// param returns the value of a parameter (case ignored).
func param(params []string, name string) string {
	for _, p := range params {
		if k, v, ok := strings.Cut(p, "="); ok && strings.EqualFold(k, name) {
			return strings.Trim(v, `"`)
		}
	}
	return ""
}

func telTypes(params []string) []string {
	var types []string
	for _, p := range params {
		k, v, ok := strings.Cut(p, "=")
		switch {
		case !ok: // vCard 2.1 bare type: TEL;CELL:…
			types = append(types, strings.ToLower(k))
		case strings.EqualFold(k, "TYPE"):
			for _, t := range strings.Split(strings.Trim(v, `"`), ",") {
				types = append(types, strings.ToLower(strings.TrimSpace(t)))
			}
		}
	}
	return types
}

// decodeValue applies the quoted-printable encoding and the charset.
func decodeValue(params []string, value string) (string, error) {
	if strings.EqualFold(param(params, "ENCODING"), "QUOTED-PRINTABLE") || hasBare(params, "QUOTED-PRINTABLE") {
		b, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(strings.ReplaceAll(value, "\n", "\r\n"))))
		if err != nil {
			return "", err
		}
		value = string(b)
	}
	if cs := strings.ToUpper(param(params, "CHARSET")); (cs == "ISO-8859-1" || cs == "LATIN1" || cs == "WINDOWS-1252") &&
		!utf8.ValidString(value) {
		runes := make([]rune, 0, len(value))
		for i := 0; i < len(value); i++ {
			runes = append(runes, rune(value[i]))
		}
		value = string(runes)
	}
	return value, nil
}

func hasBare(params []string, name string) bool {
	for _, p := range params {
		if strings.EqualFold(p, name) {
			return true
		}
	}
	return false
}

// unescape decodes the vCard escapes \, \; \n \\.
func unescape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			switch s[i] {
			case 'n', 'N':
				b.WriteByte(' ')
			default:
				b.WriteByte(s[i])
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// splitUnescaped splits on sep not preceded by a backslash.
func splitUnescaped(s string, sep byte) []string {
	var parts []string
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case sep:
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}
	return append(parts, s[start:])
}

// structuredName turns "Family;Given;Middle;Prefix;Suffix" into "Given Family".
func structuredName(value string) string {
	parts := splitUnescaped(value, ';')
	for i := range parts {
		parts[i] = strings.TrimSpace(unescape(parts[i]))
	}
	var words []string
	if len(parts) > 1 && parts[1] != "" {
		words = append(words, parts[1])
	}
	if parts[0] != "" {
		words = append(words, parts[0])
	}
	return strings.Join(words, " ")
}

// namePart returns the i-th component of a structured value (N, ORG).
func namePart(value string, i int) string {
	parts := splitUnescaped(value, ';')
	if i >= len(parts) {
		return ""
	}
	return strings.TrimSpace(unescape(parts[i]))
}

// isPref tells a preferred value: PREF=1 (4.0), TYPE=pref (3.0), bare PREF (2.1).
func isPref(params []string) bool {
	return param(params, "PREF") == "1" || slices.Contains(telTypes(params), "pref")
}

// vcardBirthday turns a BDAY into the stored form (AAAA-MM-JJ or --MM-JJ):
// AAAAMMJJ and --MMJJ get their dashes, a time part is dropped.
func vcardBirthday(s string) string {
	if i := strings.IndexByte(s, 'T'); i >= 0 {
		s = s[:i]
	}
	switch {
	case len(s) == 8 && !strings.Contains(s, "-"):
		return s[:4] + "-" + s[4:6] + "-" + s[6:]
	case len(s) == 6 && strings.HasPrefix(s, "--"):
		return s[:4] + "-" + s[4:]
	}
	return s
}

// deriveAlias chooses the alias of a card: a valid nickname, otherwise the
// name turned into an alias ("Jean Dupont" → "jean-dupont").
func deriveAlias(c vcard) string {
	if c.Nickname != "" && aliasRe.MatchString(c.Nickname) {
		return c.Nickname
	}
	for _, name := range []string{c.FN, c.N, c.Nickname} {
		if a := slugAlias(name); a != "" {
			return a
		}
	}
	return ""
}

func slugAlias(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsNumber(r) || r == '.' || r == '_':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	runes := []rune(strings.TrimRight(b.String(), "-"))
	if len(runes) > 32 {
		runes = []rune(strings.TrimRight(string(runes[:32]), "-"))
	}
	if !aliasRe.MatchString(string(runes)) {
		return ""
	}
	return string(runes)
}

// chooseTel returns the mobile number, otherwise the first one, and a note
// when the card has several numbers.
func chooseTel(c vcard) (string, string) {
	if len(c.Tels) == 0 {
		return "", ""
	}
	chosen, which := c.Tels[0].Number, "premier"
	for _, t := range c.Tels {
		if containsFold(t.Types, "cell") {
			chosen, which = t.Number, "mobile"
			break
		}
	}
	if len(c.Tels) == 1 {
		return chosen, ""
	}
	return chosen, fmt.Sprintf("%d numéros : %s retenu", len(c.Tels), which)
}

func containsFold(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}

const (
	actionAdded    = "added"
	actionReplaced = "replaced"
	actionSkipped  = "skipped"
)

// importEntry is the outcome of one card.
type importEntry struct {
	Alias  string       `json:"alias,omitempty"`
	Card   string       `json:"card,omitempty"`
	Number string       `json:"number,omitempty"`
	Action string       `json:"action"`
	Cause  string       `json:"cause,omitempty"`
	Note   string       `json:"note,omitempty"`
	fields contactInput // vCard fields to record
}

// planImport decides the action of each card against the database and the
// cards before it (R5).
func planImport(q querier, cards []vcard, replace bool, now time.Time) ([]importEntry, error) {
	country, err := getSetting(q, "country")
	if err != nil {
		return nil, err
	}
	numberOwner := map[string]string{} // number → alias, database then file
	emailOwner := map[string]string{}  // lowercased e-mail → alias (026)
	rows, err := q.Query(`SELECT number, alias, email FROM contact`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var number, alias string
		var email sql.NullString
		if err := rows.Scan(&number, &alias, &email); err != nil {
			rows.Close()
			return nil, err
		}
		numberOwner[number] = alias
		if email.Valid {
			emailOwner[strings.ToLower(email.String)] = alias
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	plan := make([]importEntry, 0, len(cards))
	for i, c := range cards {
		e := importEntry{Action: actionSkipped}
		var notes []string
		skip := func(cause string) {
			e.Cause = cause
			if e.Alias == "" {
				e.Card = c.label()
				if e.Card == "" {
					e.Card = fmt.Sprintf("fiche %d", i+1)
				}
			}
		}
		raw, telNote := chooseTel(c)
		e.Alias = deriveAlias(c)
		switch {
		case e.Alias == "":
			skip("alias impossible à déduire du nom")
		case raw == "":
			skip("aucun numéro")
		default:
			key := aliasKey(e.Alias)
			number, warning, err := normalizeContactNumber(raw, country)
			if err != nil {
				skip("numéro invalide : " + raw)
				break
			}
			e.Number = number
			kind, err := keyKind(q, key)
			if err != nil {
				return nil, err
			}
			owner, taken := numberOwner[number]
			fields, fieldNotes := cardFields(c, now)
			email := ""
			if fields.Email != nil {
				email = strings.ToLower(*fields.Email)
			}
			mailOwner, mailTaken := emailOwner[email]
			switch {
			case seen[key]:
				skip("alias en double dans le fichier")
			case kind == "groupe":
				skip("alias déjà utilisé (groupe)")
			case kind == "contact" && !replace:
				skip("alias déjà utilisé (contact)")
			case taken && aliasKey(owner) != key:
				skip("numéro déjà présent : " + owner)
			case email != "" && mailTaken && aliasKey(mailOwner) != key:
				skip("e-mail déjà présent : " + mailOwner)
			default:
				e.Action = actionAdded
				if kind == "contact" {
					e.Action = actionReplaced
				}
				e.fields = fields
				notes = append(notes, fieldNotes...)
				if telNote != "" {
					notes = append(notes, telNote)
				}
				if warning != "" {
					notes = append(notes, "numéro local conservé tel quel")
				}
				seen[key] = true
				numberOwner[number] = e.Alias
				if email != "" {
					emailOwner[email] = e.Alias
				}
			}
		}
		if e.Action == actionSkipped {
			e.Number = ""
		}
		e.Note = strings.Join(notes, " ; ")
		plan = append(plan, e)
	}
	return plan, nil
}

// importContacts plans the import and, unless dryRun, applies it in one
// transaction.
func (st *store) importContacts(cards []vcard, replace, dryRun bool) ([]importEntry, error) {
	var plan []importEntry
	err := st.inTx(func(tx *sql.Tx) error {
		var err error
		if plan, err = planImport(tx, cards, replace, st.now()); err != nil || dryRun {
			return err
		}
		now := ts(st.now())
		for _, e := range plan {
			switch e.Action {
			case actionAdded:
				_, err = tx.Exec(`INSERT INTO contact (alias, key, number, `+vcardColumns+`, created_at, updated_at)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
					append(append([]any{e.Alias, aliasKey(e.Alias), e.Number}, e.fields.vcardValues()...), now, now)...)
			case actionReplaced:
				// Only the vCard fields change: client id, language, opt-out,
				// note and groups never come from a phone (research.md R9).
				_, err = tx.Exec(`UPDATE contact SET number = ?, display_name = ?, first_name = ?, last_name = ?,
					email = ?, organization = ?, title = ?, birthday = ?, updated_at = ? WHERE key = ?`,
					append(append([]any{e.Number}, e.fields.vcardValues()...), now, aliasKey(e.Alias))...)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	return plan, err
}

// vcardColumns are the contact columns an import fills, in vcardValues order.
const vcardColumns = `display_name, first_name, last_name, email, organization, title, birthday`

func (in contactInput) vcardValues() []any {
	var v []any
	for _, p := range []*string{in.DisplayName, in.FirstName, in.LastName, in.Email, in.Organization, in.Title, in.Birthday} {
		v = append(v, optional(p))
	}
	return v
}

// cardFields validates the fields of a card with the rules of contact add: an
// invalid field is dropped with a note, never the card (FR-014). The display
// name keeps FN only when it differs from « Prénom Nom ».
func cardFields(c vcard, now time.Time) (contactInput, []string) {
	var (
		in    contactInput
		notes []string
	)
	keep := func(value string, rule func(string) (string, error), dst **string, note string) {
		if value == "" {
			return
		}
		v, err := rule(value)
		if err != nil {
			notes = append(notes, note)
			return
		}
		*dst = &v
	}
	keep(c.First, oneLine("prénom", 100), &in.FirstName, "prénom invalide ignoré")
	keep(c.Last, oneLine("nom de famille", 100), &in.LastName, "nom de famille invalide ignoré")
	keep(c.Email, normEmail, &in.Email, "e-mail invalide ignoré")
	keep(c.Org, oneLine("organisation", 100), &in.Organization, "organisation invalide ignorée")
	keep(c.Title, oneLine("fonction", 100), &in.Title, "fonction invalide ignorée")
	keep(vcardBirthday(c.Bday), func(s string) (string, error) { return normBirthday(s, now) },
		&in.Birthday, "anniversaire illisible ignoré")
	name := strings.TrimSpace(c.FN)
	if name == "" && in.FirstName == nil && in.LastName == nil {
		name = c.N // N whose parts were dropped
	}
	if utf8.RuneCountInString(name) > 100 {
		name = string([]rune(name)[:100])
		notes = append(notes, "nom tronqué à 100 caractères")
	}
	computed := contact{FirstName: in.FirstName, LastName: in.LastName}.fullName()
	if name != "" && name != computed {
		if validName(name) == nil {
			in.DisplayName = &name
		} else {
			notes = append(notes, "nom invalide ignoré")
		}
	}
	return in, notes
}
