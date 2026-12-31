package main

import (
	"bufio"
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"mime/quotedprintable"
	"strings"
	"unicode"
	"unicode/utf8"
)

// vcard is the part of a vCard (2.1, 3.0, 4.0) used by the import.
type vcard struct {
	FN, N, Nickname string
	Tels            []vcardTel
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
	Alias  string  `json:"alias,omitempty"`
	Card   string  `json:"card,omitempty"`
	Number string  `json:"number,omitempty"`
	Action string  `json:"action"`
	Cause  string  `json:"cause,omitempty"`
	Note   string  `json:"note,omitempty"`
	name   *string // name to record
}

// planImport decides the action of each card against the database and the
// cards before it (R5).
func planImport(q querier, cards []vcard, replace bool) ([]importEntry, error) {
	country, err := getSetting(q, "country")
	if err != nil {
		return nil, err
	}
	numberOwner := map[string]string{} // number → alias key, database then file
	rows, err := q.Query(`SELECT number, alias FROM contact`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var number, alias string
		if err := rows.Scan(&number, &alias); err != nil {
			rows.Close()
			return nil, err
		}
		if _, ok := numberOwner[number]; !ok {
			numberOwner[number] = alias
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
			switch {
			case seen[key]:
				skip("alias en double dans le fichier")
			case kind == "groupe":
				skip("alias déjà utilisé (groupe)")
			case kind == "contact" && !replace:
				skip("alias déjà utilisé (contact)")
			case taken && aliasKey(owner) != key:
				skip("numéro déjà présent : " + owner)
			default:
				e.Action = actionAdded
				if kind == "contact" {
					e.Action = actionReplaced
				}
				name := strings.TrimSpace(c.label())
				if utf8.RuneCountInString(name) > 100 {
					name = string([]rune(name)[:100])
					notes = append(notes, "nom tronqué à 100 caractères")
				}
				if name != "" {
					e.name = &name
				}
				if telNote != "" {
					notes = append(notes, telNote)
				}
				if warning != "" {
					notes = append(notes, "numéro local conservé tel quel")
				}
				seen[key] = true
				numberOwner[number] = e.Alias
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
		if plan, err = planImport(tx, cards, replace); err != nil || dryRun {
			return err
		}
		now := ts(st.now())
		for _, e := range plan {
			switch e.Action {
			case actionAdded:
				_, err = tx.Exec(`INSERT INTO contact (alias, key, name, number, created_at, updated_at)
					VALUES (?, ?, ?, ?, ?, ?)`, e.Alias, aliasKey(e.Alias), optional(e.name), e.Number, now, now)
			case actionReplaced:
				_, err = tx.Exec(`UPDATE contact SET name = ?, number = ?, updated_at = ? WHERE key = ?`,
					optional(e.name), e.Number, now, aliasKey(e.Alias))
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	return plan, err
}
