package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Aliases and group names share one namespace and one rule (FR-003, FR-014).
var aliasRe = regexp.MustCompile(`^\p{L}[\p{L}\p{N}._-]{0,31}$`)

const aliasRule = "une lettre d'abord, puis lettres, chiffres, « - », « _ » ou « . », 32 caractères au plus"

// validAlias checks an alias or a group name; what names it in the message.
func validAlias(s, what string) error {
	if !aliasRe.MatchString(s) {
		return usagef("%s invalide : %q (%s)", what, s, aliasRule)
	}
	return nil
}

// aliasKey is the case-insensitive form of an alias, unique in the database.
func aliasKey(s string) string { return strings.ToLower(s) }

// isNumberLike reports whether a recipient is a phone number rather than a
// name: it starts with "+", a digit or "(" (FR-004).
func isNumberLike(s string) bool {
	s = strings.TrimSpace(s)
	return s != "" && (s[0] == '+' || s[0] == '(' || (s[0] >= '0' && s[0] <= '9'))
}

var countryRe = regexp.MustCompile(`^\+[1-9][0-9]{0,2}$`)

func validCountry(s string) error {
	if !countryRe.MatchString(s) {
		return usagef("indicatif invalide : %q (« + » suivi de 1 à 3 chiffres, ex. +687)", s)
	}
	return nil
}

const countryHint = "numéro local conservé tel quel : configure l'indicatif avec bsms config set country +687"

// normalizeContactNumber validates the number of a contact and converts a
// local number to the international format with the default country code.
// warning is set when a local number is kept as is.
func normalizeContactNumber(raw, country string) (number, warning string, err error) {
	n, err := normalizeNumber(raw)
	if err != nil {
		return "", "", usageError{err}
	}
	switch {
	case strings.HasPrefix(n, "+"):
	case strings.HasPrefix(n, "00"):
		if strings.HasPrefix(n, "000") {
			return "", "", usagef("numéro invalide : %q (« 00 » doit être suivi d'un indicatif)", raw)
		}
		n = "+" + n[2:]
	case country != "":
		n = country + strings.TrimPrefix(n, "0")
	default:
		return n, countryHint, nil
	}
	if !validPhone.MatchString(n) {
		return "", "", usagef("numéro invalide : %q", raw)
	}
	return n, "", nil
}

// validText checks an optional free text: at most max characters, on one
// line if oneLine.
func validText(s, what string, max int, oneLine bool) error {
	if utf8.RuneCountInString(s) > max {
		return usagef("%s trop long : %d caractères au plus", what, max)
	}
	if oneLine && strings.ContainsAny(s, "\r\n") {
		return usagef("%s sur une seule ligne", what)
	}
	return nil
}

func validName(s string) error        { return validText(s, "nom", 100, true) }
func validNote(s string) error        { return validText(s, "note", 500, false) }
func validDescription(s string) error { return validText(s, "description", 200, true) }

// oneLine validates a one-line field of at most max characters, without
// leading or trailing spaces (data-model.md, Contact.first_name).
func oneLine(what string, max int) func(string) (string, error) {
	return func(s string) (string, error) {
		s = strings.TrimSpace(s)
		if s == "" {
			return "", usagef("%s vide : « \"\" » efface le champ", what)
		}
		return s, validText(s, what, max, true)
	}
}

// normClientID validates a client id (data-model.md, Contact.client_id):
// case kept, no control character.
func normClientID(s string) (string, error) {
	s, err := oneLine("identifiant client", 64)(s)
	if err != nil {
		return "", err
	}
	if strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", usagef("identifiant client invalide : caractère de contrôle")
	}
	return s, nil
}

// normEmail validates an e-mail address local@domain.tld and lowercases its
// domain (data-model.md, Contact.email).
func normEmail(s string) (string, error) {
	s = strings.TrimSpace(s)
	bad := usagef("e-mail invalide : %q (ex. jeanne@example.nc)", s)
	local, domain, ok := strings.Cut(s, "@")
	if !ok || local == "" || strings.Contains(domain, "@") || strings.IndexFunc(s, unicode.IsSpace) >= 0 ||
		utf8.RuneCountInString(s) > 254 || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", bad
	}
	dot := strings.LastIndex(domain, ".")
	if dot <= 0 || dot == len(domain)-1 || strings.HasPrefix(domain, ".") {
		return "", bad
	}
	return local + "@" + strings.ToLower(domain), nil
}

var (
	fullDateRe    = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
	partialDateRe = regexp.MustCompile(`^--[0-9]{2}-[0-9]{2}$`)
)

// normBirthday validates a birthday YYYY-MM-DD (a real date, not in the
// future) or --MM-DD without the year (data-model.md, Contact.birthday).
func normBirthday(s string, now time.Time) (string, error) {
	s = strings.TrimSpace(s)
	bad := usagef("anniversaire invalide : %s (format AAAA-MM-JJ, ou --MM-JJ sans l'année, ex. 1990-12-31)", s)
	switch {
	case fullDateRe.MatchString(s):
		d, err := time.Parse(time.DateOnly, s)
		if err != nil {
			return "", bad
		}
		if d.After(now) {
			return "", usagef("anniversaire dans le futur : %s", s)
		}
	case partialDateRe.MatchString(s):
		if _, err := time.Parse(time.DateOnly, "2000"+s[1:]); err != nil {
			return "", bad
		}
	default:
		return "", bad
	}
	return s, nil
}

var languageRe = regexp.MustCompile(`^(?:[a-zA-Z]{2,3}(?:-[a-zA-Z]{2})?|[a-zA-Z]{2}-[0-9]{3})$`)

// normLanguage validates a language tag (fr, fra, fr-NC, es-419) and
// normalizes its case (data-model.md, Contact.language).
func normLanguage(s string) (string, error) {
	s = strings.TrimSpace(s)
	if !languageRe.MatchString(s) {
		return "", usagef("langue invalide : %q (ex. fr, en, fr-NC)", s)
	}
	lang, region, _ := strings.Cut(s, "-")
	if region == "" {
		return strings.ToLower(lang), nil
	}
	return strings.ToLower(lang) + "-" + strings.ToUpper(region), nil
}

// knownSettings lists the settings and their validation (FR-021).
var knownSettings = map[string]func(string) error{
	"country":      validCountry,
	"api.user":     validAPIUser,
	"api.password": validAPIPassword,
	"retention": func(s string) error {
		_, err := parseRetention("durée de conservation", s)
		return err
	},
	backupKeepS: func(s string) error {
		_, err := parseBackupKeep(s)
		return err
	},
	backupScheduleS: func(s string) error {
		_, err := parseSchedule(s)
		return err
	},
	"send.interval": func(s string) error {
		_, err := parseSendInterval(s)
		return err
	},
	phoneReconnectS: func(s string) error {
		_, err := parseReconnect(s)
		return err
	},
	"inbox.enabled": func(s string) error {
		if _, err := strconv.ParseBool(s); err != nil {
			return usagef("réception invalide : %q (true ou false)", s)
		}
		return nil
	},
	"inbox.interval": func(s string) error {
		_, err := parseInboxInterval(s)
		return err
	},
	"inbox.retention": func(s string) error {
		_, err := parseInboxRetention(s)
		return err
	},
	inboxLiveWindow: func(s string) error {
		_, err := parseInboxLiveWindow(s)
		return err
	},
	inboxFileS: func(s string) error {
		_, err := expandInboxFile(s)
		return err
	},
	eventsFileS: func(s string) error {
		_, err := expandEventsFile(s)
		return err
	},
	networkEnabledS: func(s string) error {
		_, err := parseNetworkEnabled(s)
		return err
	},
	networkIntervalS: func(s string) error {
		_, err := parseNetworkInterval(s)
		return err
	},
	networkBatteryLowS: func(s string) error {
		_, err := parseBatteryLow(s)
		return err
	},
	networkSignalLowS: func(s string) error {
		_, err := parseSignalLow(s)
		return err
	},
	consoleNotifyS: func(s string) error {
		_, err := parseConsoleNotify(s)
		return err
	},
	phoneNumberS: func(s string) error {
		_, _, err := normalizeContactNumber(s, "")
		return err
	},
	meshNodeS: func(s string) error {
		_, err := parseMeshNode(s)
		return err
	},
	meshChannelS: func(s string) error {
		if meshKey(s) == meshPublic {
			return usagef("le canal public n'est jamais choisi par défaut : précise --channel pub à l'envoi")
		}
		return validMeshChannel(s)
	},
	meshMaxPartsS: func(s string) error {
		_, err := parseMeshMaxParts(s)
		return err
	},
	meshRateS: func(s string) error {
		_, err := parseMeshRate(s)
		return err
	},
	meshSpacingS: func(s string) error {
		_, err := parseMeshSpacing(s)
		return err
	},
	meshTTLS: func(s string) error {
		_, err := parseMeshTTL(s)
		return err
	},
	meshReplyWindowS: func(s string) error {
		_, err := parseMeshReplyWindow(s)
		return err
	},
	meshReplyRateS: func(s string) error {
		_, err := parseMeshReplyRate(s)
		return err
	},
	meshReplyDailyS: func(s string) error {
		_, err := parseMeshReplyDaily(s)
		return err
	},
	meshEnabledS:      meshState,
	meshSinceS:        meshState,
	meshUntilS:        meshState,
	meshRepliesS:      meshRepliesState,
	meshRepliesCauseS: meshRepliesState,
	meshRepliesByS:    meshRepliesState,
	meshRepliesAtS:    meshRepliesState,
}

// phoneNumberS is the number of the sending phone, typed in bsms config or
// bsms setup: shown in the closing hint of setup, never in the journal nor
// the API.
const phoneNumberS = "phone.number"

// secretSettings are masked when all the settings are listed.
var secretSettings = map[string]bool{"api.password": true}

func checkSettingName(name string) error {
	if _, ok := knownSettings[name]; !ok {
		return usagef("réglage inconnu : %q (réglages : %s)", name, strings.Join(slices.Sorted(maps.Keys(knownSettings)), ", "))
	}
	return nil
}

func validAPIUser(s string) error {
	if n := utf8.RuneCountInString(s); n == 0 || n > 64 || strings.ContainsAny(s, ":\r\n") {
		return usagef("utilisateur de l'API invalide : 1 à 64 caractères, sans « : »")
	}
	return nil
}

const maxSendInterval = 10 * time.Minute

// parseSendInterval reads send.interval, the pause between two SMS of a pass:
// a duration such as 500ms or 2s, from 0 (no pause, the default) to 10m.
func parseSendInterval(s string) (time.Duration, error) {
	if s == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d < 0 || d > maxSendInterval {
		return 0, usagef("pause entre deux envois invalide : %q (une durée de 0 à 10m, ex. 500ms, 2s)", s)
	}
	return d, nil
}

const minAPIPassword = 12

func validAPIPassword(s string) error {
	if utf8.RuneCountInString(s) < minAPIPassword || strings.ContainsAny(s, "\r\n") {
		return usagef("mot de passe de l'API trop court : %d caractères minimum, sur une ligne", minAPIPassword)
	}
	return nil
}

const base62 = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// randomBase62 returns n random base62 characters (crypto/rand).
func randomBase62(n int) string {
	out := make([]byte, 0, n)
	buf := make([]byte, 2*n)
	for len(out) < n {
		rand.Read(buf) // never fails (crypto/rand)
		for _, c := range buf {
			// 248 = 4 × 62: rejecting the rest keeps the distribution uniform.
			if c < 248 && len(out) < n {
				out = append(out, base62[c%62])
			}
		}
	}
	return string(out)
}

// apiCredentials returns the API user (default bsms) and password, creating
// a random password if none is set (research R4).
func (st *store) apiCredentials() (user, password string, created bool, err error) {
	if user, err = getSetting(st.db, "api.user"); err != nil {
		return
	}
	if user == "" {
		user = "bsms"
	}
	if password, err = getSetting(st.db, "api.password"); err != nil || password != "" {
		return
	}
	password = randomBase62(20)
	_, err = st.db.Exec(`INSERT INTO setting (name, value) VALUES ('api.password', ?) ON CONFLICT (name) DO NOTHING`, password)
	if err != nil {
		return
	}
	// Another process may have set it first.
	stored, err := getSetting(st.db, "api.password")
	return user, stored, stored == password, err
}

type querier interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

func getSetting(q querier, name string) (string, error) {
	var v string
	err := q.QueryRow(`SELECT value FROM setting WHERE name = ?`, name).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// sendInterval returns the pause between two SMS (setting send.interval).
func (st *store) sendInterval() (time.Duration, error) {
	v, err := getSetting(st.db, "send.interval")
	if err != nil {
		return 0, err
	}
	return parseSendInterval(v)
}

func (st *store) setSetting(name, value string) error {
	if err := checkSettingName(name); err != nil {
		return err
	}
	if err := knownSettings[name](value); err != nil {
		return err
	}
	if name == inboxEnabled {
		return st.setInboxEnabled(value)
	}
	if name == inboxFileS || name == eventsFileS {
		var err error
		if value, err = expandEventsFileOrInbox(name, value); err != nil {
			return err
		}
		return st.setFileSetting(name, value)
	}
	if name == phoneNumberS {
		// Stored like a contact number: international with the country code.
		country, err := getSetting(st.db, "country")
		if err != nil {
			return err
		}
		if value, _, err = normalizeContactNumber(value, country); err != nil {
			return err
		}
	}
	_, err := st.db.Exec(`INSERT INTO setting (name, value) VALUES (?, ?)
		ON CONFLICT (name) DO UPDATE SET value = excluded.value`, name, value)
	return err
}

func (st *store) unsetSetting(name string) error {
	if err := checkSettingName(name); err != nil {
		return err
	}
	if isMeshState(name) {
		return knownSettings[name]("")
	}
	if name == eventsFileS {
		return st.setFileSetting(name, "")
	}
	_, err := st.db.Exec(`DELETE FROM setting WHERE name = ?`, name)
	return err
}

// settings returns the known settings, nil when not set.
func (st *store) settings() (map[string]*string, error) {
	all := map[string]*string{}
	for name := range knownSettings {
		v, err := getSetting(st.db, name)
		if err != nil {
			return nil, err
		}
		if v != "" {
			all[name] = &v
		} else {
			all[name] = nil
		}
	}
	return all, nil
}

// contact is an entry of the address book (data-model.md, Contact).
type contact struct {
	ID           int64    `json:"-"`
	Alias        string   `json:"alias"`
	DisplayName  *string  `json:"display_name"`
	FirstName    *string  `json:"first_name"`
	LastName     *string  `json:"last_name"`
	Number       string   `json:"number"`
	ClientID     *string  `json:"client_id"`
	Email        *string  `json:"email"`
	Organization *string  `json:"organization"`
	Title        *string  `json:"title"`
	Birthday     *string  `json:"birthday"`
	Language     *string  `json:"language"`
	SMSOptOut    bool     `json:"sms_opt_out"`
	SMSOptOutAt  *instant `json:"sms_opt_out_at"`
	Note         *string  `json:"note"`
	Groups       []string `json:"groups"`
	CreatedAt    instant  `json:"created_at"`
	UpdatedAt    instant  `json:"updated_at"`
}

// MarshalJSON adds name (former key of display_name, kept for the existing
// scripts) and label (the computed display name).
func (c contact) MarshalJSON() ([]byte, error) {
	type plain contact
	return json.Marshal(struct {
		plain
		Name  *string `json:"name"`
		Label string  `json:"label"`
	}{plain(c), c.DisplayName, c.label()})
}

// texts are the optional text fields, in the order of contactTextColumns.
func (c *contact) texts() []**string {
	return []**string{&c.DisplayName, &c.FirstName, &c.LastName, &c.ClientID, &c.Email, &c.Organization,
		&c.Title, &c.Birthday, &c.Language, &c.Note}
}

// fullName is "First Last", either alone, or "".
func (c contact) fullName() string {
	return strings.TrimSpace(deref(c.FirstName) + " " + deref(c.LastName))
}

// label is the name shown for the contact: its display name, else its first
// and last names, else its alias (data-model.md, « Nom affiché »).
func (c contact) label() string {
	if c.DisplayName != nil {
		return *c.DisplayName
	}
	if n := c.fullName(); n != "" {
		return n
	}
	return c.Alias
}

// group is a named list of contacts.
type group struct {
	ID          int64    `json:"-"`
	Name        string   `json:"name"`
	Description *string  `json:"description"`
	Members     []string `json:"members"`
	Size        int      `json:"size"`
	CreatedAt   instant  `json:"created_at"`
	UpdatedAt   instant  `json:"updated_at"`
}

// notFoundError is an unknown contact or group, with close names (FR-005).
type notFoundError struct {
	what, name  string
	suggestions []string
	hint        string
}

func (e notFoundError) Error() string {
	msg := e.message()
	if len(e.suggestions) > 0 {
		msg += "\nvouliez-vous dire : " + strings.Join(e.suggestions, ", ") + " ?"
	}
	if e.hint != "" {
		msg += "\n" + e.hint
	}
	return msg
}

func (e notFoundError) message() string { return e.what + " introuvable : " + e.name }

// kind of a key in the shared namespace: "contact", "groupe" or "".
func keyKind(q querier, key string) (string, error) {
	var kind string
	err := q.QueryRow(`SELECT 'contact' FROM contact WHERE key = ?1
		UNION ALL SELECT 'groupe' FROM contact_group WHERE key = ?1`, key).Scan(&kind)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return kind, err
}

// checkFree fails if the name is already used by a contact or a group, other
// than the key self (renaming keeps its own key).
func checkFree(q querier, name, self string) error {
	key := aliasKey(name)
	if key == self {
		return nil
	}
	kind, err := keyKind(q, key)
	if err != nil {
		return err
	}
	if kind != "" {
		return usagef("alias déjà utilisé : %s (%s)", name, kind)
	}
	return nil
}

// names returns the aliases of the contacts and/or the names of the groups.
func names(q querier, contacts, groups bool) ([]string, error) {
	var parts []string
	if contacts {
		parts = append(parts, `SELECT alias FROM contact`)
	}
	if groups {
		parts = append(parts, `SELECT name FROM contact_group`)
	}
	rows, err := q.Query(strings.Join(parts, " UNION ALL ") + ` ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		list = append(list, s)
	}
	return list, rows.Err()
}

// notFound builds the error for an unknown name, with suggestions among the
// contacts and/or groups.
func notFound(q querier, name string, contacts, groups bool) error {
	candidates, err := names(q, contacts, groups)
	if err != nil {
		return err
	}
	e := notFoundError{name: name, suggestions: suggest(name, candidates)}
	switch {
	case contacts && groups:
		e.what = "contact ou groupe"
		e.hint = "ajoute-le : bsms contact add " + name + " <numéro>"
	case contacts:
		e.what = "contact"
		e.hint = "ajoute-le : bsms contact add " + name + " <numéro>"
	default:
		e.what = "groupe"
		e.hint = "crée-le : bsms group create " + name
	}
	return usageError{e}
}

// suggest returns up to 3 candidates close to name: same prefix, containing
// it, then at most 2 edits away.
func suggest(name string, candidates []string) []string {
	key := aliasKey(name)
	type scored struct {
		s     string
		score int
	}
	var found []scored
	for _, c := range candidates {
		ck := aliasKey(c)
		switch {
		case ck == key:
			continue
		case strings.HasPrefix(ck, key) || strings.HasPrefix(key, ck):
			found = append(found, scored{c, 0})
		case strings.Contains(ck, key):
			found = append(found, scored{c, 1})
		default:
			if d := levenshtein(key, ck); d <= 2 {
				found = append(found, scored{c, 1 + d})
			}
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].score < found[j].score })
	var out []string
	for _, f := range found[:min(3, len(found))] {
		out = append(out, f.s)
	}
	return out
}

func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// contactTextColumns are the optional text columns, in the order of texts().
const contactTextColumns = `display_name, first_name, last_name, client_id, email, organization, title,
	birthday, language, note`

const contactColumns = `id, alias, number, ` + contactTextColumns + `, sms_opt_out, sms_opt_out_at, created_at, updated_at`

func scanContact(row scanner) (contact, error) {
	var (
		c      contact
		texts  [10]sql.NullString
		optAt  sql.NullString
		cr, up string
	)
	dest := []any{&c.ID, &c.Alias, &c.Number}
	for i := range texts {
		dest = append(dest, &texts[i])
	}
	dest = append(dest, &c.SMSOptOut, &optAt, &cr, &up)
	if err := row.Scan(dest...); err != nil {
		return c, err
	}
	for i, p := range c.texts() {
		if texts[i].Valid {
			*p = &texts[i].String
		}
	}
	var err error
	if optAt.Valid {
		t, err := parseTS(optAt.String)
		if err != nil {
			return c, err
		}
		c.SMSOptOutAt = &t
	}
	if c.CreatedAt, err = parseTS(cr); err != nil {
		return c, err
	}
	c.UpdatedAt, err = parseTS(up)
	c.Groups = []string{}
	return c, err
}

// groupsOf returns the group names of each contact id.
func groupsOf(q querier) (map[int64][]string, error) {
	rows, err := q.Query(`SELECT m.contact_id, g.name FROM group_member m
		JOIN contact_group g ON g.id = m.group_id ORDER BY g.key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byContact := map[int64][]string{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		byContact[id] = append(byContact[id], name)
	}
	return byContact, rows.Err()
}

// findContact returns the contact of an alias, or a not found error.
func findContact(q querier, alias string) (contact, error) {
	c, err := scanContact(q.QueryRow(`SELECT `+contactColumns+` FROM contact WHERE key = ?`, aliasKey(alias)))
	if errors.Is(err, sql.ErrNoRows) {
		return c, notFound(q, alias, true, false)
	}
	if err != nil {
		return c, err
	}
	return withGroups(q, c)
}

// findContactByClientID returns the contact of a client id (exact match).
func findContactByClientID(q querier, id string) (contact, error) {
	c, err := scanContact(q.QueryRow(`SELECT `+contactColumns+` FROM contact WHERE client_id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return c, fmt.Errorf("aucun contact avec l'identifiant client %s", id)
	}
	if err != nil {
		return c, err
	}
	return withGroups(q, c)
}

func (st *store) getContactByClientID(id string) (contact, error) {
	return findContactByClientID(st.db, id)
}

// withGroups fills the groups of a contact.
func withGroups(q querier, c contact) (contact, error) {
	groups, err := groupsOf(q)
	if err != nil {
		return c, err
	}
	if g := groups[c.ID]; g != nil {
		c.Groups = g
	}
	return c, nil
}

func (st *store) getContact(alias string) (contact, error) { return findContact(st.db, alias) }

// listContacts returns the contacts sorted by alias, filtered on a fragment
// of the alias, names, organization, number or client id (FR-015).
func (st *store) listContacts(fragment string) ([]contact, error) {
	rows, err := st.db.Query(`SELECT ` + contactColumns + ` FROM contact ORDER BY key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	frag := strings.ToLower(fragment)
	list := []contact{}
	for rows.Next() {
		c, err := scanContact(rows)
		if err != nil {
			return nil, err
		}
		if frag == "" || c.matches(frag) {
			list = append(list, c)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	groups, err := groupsOf(st.db)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if g := groups[list[i].ID]; g != nil {
			list[i].Groups = g
		}
	}
	return list, nil
}

// matches reports whether a lowercase fragment appears in the alias, names,
// organization, number or client id.
func (c contact) matches(frag string) bool {
	for _, s := range []*string{&c.Alias, &c.Number, c.DisplayName, c.FirstName, c.LastName, c.Organization, c.ClientID} {
		if s != nil && strings.Contains(strings.ToLower(*s), frag) {
			return true
		}
	}
	return false
}

// contactInput is a contact to add or the fields to change; nil fields are
// left unchanged, "" clears an optional field.
type contactInput struct {
	Alias, Number                                  *string
	DisplayName, FirstName, LastName, ClientID     *string
	Email, Organization, Title, Birthday, Language *string
	Note                                           *string
	// OptOut sets (true) or lifts (false) the refusal of SMS.
	OptOut *bool
}

// texts are the optional text fields, in the order of contactTextColumns.
func (in *contactInput) texts() []**string {
	return []**string{&in.DisplayName, &in.FirstName, &in.LastName, &in.ClientID, &in.Email, &in.Organization,
		&in.Title, &in.Birthday, &in.Language, &in.Note}
}

// fieldRules validate and normalize each optional text field, in the order
// of texts(); the input is never empty.
func fieldRules(now time.Time) []func(string) (string, error) {
	return []func(string) (string, error){
		func(s string) (string, error) { return s, validName(s) },
		oneLine("prénom", 100), oneLine("nom de famille", 100), normClientID, normEmail,
		oneLine("organisation", 100), oneLine("fonction", 100),
		func(s string) (string, error) { return normBirthday(s, now) }, normLanguage,
		func(s string) (string, error) { return s, validNote(s) },
	}
}

// prepare validates the fields set and normalizes the number and the other
// fields. It returns the warning of a local number kept as is.
func (in *contactInput) prepare(q querier, now time.Time) (string, error) {
	if in.Alias != nil {
		if err := validAlias(*in.Alias, "alias"); err != nil {
			return "", err
		}
	}
	rules := fieldRules(now)
	for i, p := range in.texts() {
		if *p == nil || **p == "" {
			continue
		}
		v, err := rules[i](**p)
		if err != nil {
			return "", err
		}
		*p = &v
	}
	if in.Number == nil {
		return "", nil
	}
	country, err := getSetting(q, "country")
	if err != nil {
		return "", err
	}
	n, warning, err := normalizeContactNumber(*in.Number, country)
	if err != nil {
		return "", err
	}
	in.Number = &n
	return warning, nil
}

func strPtr(s string) *string { return &s }

// findGroupIDs returns the ids of the named groups, or a not found error.
func findGroupIDs(q querier, names []string) ([]int64, error) {
	var ids []int64
	for _, name := range names {
		var id int64
		err := q.QueryRow(`SELECT id FROM contact_group WHERE key = ?`, aliasKey(name)).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, notFound(q, name, false, true)
		}
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// addContact records a new contact, member of the given groups.
func (st *store) addContact(in contactInput, groups []string) (contact, string, error) {
	var (
		c       contact
		warning string
	)
	err := st.inTx(func(tx *sql.Tx) error {
		var err error
		if warning, err = in.prepare(tx, st.now()); err != nil {
			return err
		}
		if err := checkFree(tx, *in.Alias, ""); err != nil {
			return err
		}
		if err := checkClientIDFree(tx, in.ClientID, 0); err != nil {
			return err
		}
		if err := checkTaken(tx, *in.Number, in.Email, 0); err != nil {
			return err
		}
		ids, err := findGroupIDs(tx, groups)
		if err != nil {
			return err
		}
		now := ts(st.now())
		optOut, optOutAt := optOutState(in.OptOut, false, nil, st.now())
		args := []any{*in.Alias, aliasKey(*in.Alias), *in.Number}
		for _, p := range in.texts() {
			args = append(args, optional(*p))
		}
		args = append(args, optOut, optAtValue(optOutAt), now, now)
		res, err := tx.Exec(`INSERT INTO contact (alias, key, number, `+contactTextColumns+`, sms_opt_out,
			sms_opt_out_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, args...)
		if err != nil {
			return takenOr(tx, err, *in.Number, in.Email, 0)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		for _, g := range ids {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO group_member (group_id, contact_id) VALUES (?, ?)`, g, id); err != nil {
				return err
			}
		}
		c, err = findContact(tx, *in.Alias)
		return err
	})
	return c, warning, err
}

// optOutState applies a requested change of the refusal of SMS: setting it
// again keeps its first date (data-model.md, « Transitions du refus »).
func optOutState(want *bool, cur bool, at *instant, now time.Time) (bool, *instant) {
	switch {
	case want == nil:
		return cur, at
	case !*want:
		return false, nil
	case cur:
		return true, at
	}
	return true, &instant{now.UTC()}
}

func optAtValue(at *instant) any {
	if at == nil {
		return nil
	}
	return ts(at.Time)
}

// checkClientIDFree fails if another contact than self already has the
// client id set in id (FR-002).
func checkClientIDFree(q querier, id *string, self int64) error {
	if id == nil || *id == "" {
		return nil
	}
	var alias string
	err := q.QueryRow(`SELECT alias FROM contact WHERE client_id = ? AND id != ?`, *id, self).Scan(&alias)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil
	case err != nil:
		return err
	}
	return fmt.Errorf("identifiant client déjà utilisé par %s : %s", alias, *id)
}

// takenError refuses a number or an e-mail that already belongs to another
// contact (026, FR-001, FR-002); exit code 2 through usageError.
type takenError struct {
	Field string // "number" or "email"
	Owner string // alias of the contact who has it
}

func (e takenError) Error() string {
	if e.Field == "email" {
		return fmt.Sprintf("e-mail déjà utilisé par %s : bsms contact edit %s --email …", e.Owner, e.Owner)
	}
	return fmt.Sprintf("numéro déjà utilisé par %s : modifie-le (bsms contact edit %s --number …) ou supprime-le (bsms contact rm %s)",
		e.Owner, e.Owner, e.Owner)
}

// checkTaken fails if another contact than self already has the number or,
// compared without case, the e-mail.
func checkTaken(q querier, number string, email *string, self int64) error {
	var alias string
	err := q.QueryRow(`SELECT alias FROM contact WHERE number = ? AND id != ?`, number, self).Scan(&alias)
	switch {
	case err == nil:
		return usageError{takenError{"number", alias}}
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	if email == nil || *email == "" {
		return nil
	}
	err = q.QueryRow(`SELECT alias FROM contact WHERE lower(email) = lower(?) AND id != ?`, *email, self).Scan(&alias)
	switch {
	case err == nil:
		return usageError{takenError{"email", alias}}
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	return nil
}

// takenOr turns a UNIQUE constraint failure on the number or the e-mail into
// a takenError naming the owner (research R6).
func takenOr(q querier, err error, number string, email *string, self int64) error {
	if !strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return err
	}
	if te := checkTaken(q, number, email, self); te != nil {
		return te
	}
	return err
}

// optional stores a nil or empty optional text as NULL.
func optional(s *string) any {
	if s == nil {
		return nil
	}
	return nullable(*s)
}

// updateContact changes the fields set in in.
func (st *store) updateContact(alias string, in contactInput) (contact, string, error) {
	var (
		c       contact
		warning string
	)
	err := st.inTx(func(tx *sql.Tx) error {
		old, err := findContact(tx, alias)
		if err != nil {
			return err
		}
		if warning, err = in.prepare(tx, st.now()); err != nil {
			return err
		}
		newAlias := old.Alias
		if in.Alias != nil {
			if err := checkFree(tx, *in.Alias, aliasKey(old.Alias)); err != nil {
				return err
			}
			newAlias = *in.Alias
		}
		if err := checkClientIDFree(tx, in.ClientID, old.ID); err != nil {
			return err
		}
		next := old
		if in.Number != nil {
			next.Number = *in.Number
		}
		cur := next.texts()
		for i, p := range in.texts() {
			if *p != nil {
				*cur[i] = *p
			}
		}
		if err := checkTaken(tx, next.Number, next.Email, old.ID); err != nil {
			return err
		}
		next.SMSOptOut, next.SMSOptOutAt = optOutState(in.OptOut, old.SMSOptOut, old.SMSOptOutAt, st.now())
		args := []any{newAlias, aliasKey(newAlias), next.Number}
		for _, p := range cur {
			args = append(args, optional(*p))
		}
		args = append(args, next.SMSOptOut, optAtValue(next.SMSOptOutAt), ts(st.now()), old.ID)
		if _, err := tx.Exec(`UPDATE contact SET alias = ?, key = ?, number = ?, display_name = ?, first_name = ?,
			last_name = ?, client_id = ?, email = ?, organization = ?, title = ?, birthday = ?, language = ?, note = ?,
			sms_opt_out = ?, sms_opt_out_at = ?, updated_at = ? WHERE id = ?`, args...); err != nil {
			return takenOr(tx, err, next.Number, next.Email, old.ID)
		}
		c, err = findContact(tx, newAlias)
		return err
	})
	return c, warning, err
}

// removeContact deletes a contact and returns the groups it left.
func (st *store) removeContact(alias string) (contact, error) {
	var c contact
	err := st.inTx(func(tx *sql.Tx) error {
		var err error
		if c, err = findContact(tx, alias); err != nil {
			return err
		}
		_, err = tx.Exec(`DELETE FROM contact WHERE id = ?`, c.ID)
		return err
	})
	return c, err
}

const groupColumns = `id, name, description, created_at, updated_at`

func scanGroup(row scanner) (group, error) {
	var (
		g      group
		desc   sql.NullString
		cr, up string
	)
	if err := row.Scan(&g.ID, &g.Name, &desc, &cr, &up); err != nil {
		return g, err
	}
	if desc.Valid {
		g.Description = &desc.String
	}
	var err error
	if g.CreatedAt, err = parseTS(cr); err != nil {
		return g, err
	}
	g.UpdatedAt, err = parseTS(up)
	g.Members = []string{}
	return g, err
}

// members returns the contacts of a group sorted by alias.
func members(q querier, groupID int64) ([]contact, error) {
	rows, err := q.Query(`SELECT `+contactColumns+`
		FROM contact c JOIN group_member m ON m.contact_id = c.id WHERE m.group_id = ? ORDER BY c.key`, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []contact
	for rows.Next() {
		c, err := scanContact(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

// findGroup returns a group with its members, or a not found error.
func findGroup(q querier, name string) (group, error) {
	g, err := scanGroup(q.QueryRow(`SELECT `+groupColumns+` FROM contact_group WHERE key = ?`, aliasKey(name)))
	if errors.Is(err, sql.ErrNoRows) {
		return g, notFound(q, name, false, true)
	}
	if err != nil {
		return g, err
	}
	list, err := members(q, g.ID)
	if err != nil {
		return g, err
	}
	for _, c := range list {
		g.Members = append(g.Members, c.Alias)
	}
	g.Size = len(g.Members)
	return g, nil
}

func (st *store) getGroup(name string) (group, error) { return findGroup(st.db, name) }

// listGroups returns the groups sorted by name, with their size.
func (st *store) listGroups() ([]group, error) {
	all, err := names(st.db, false, true)
	if err != nil {
		return nil, err
	}
	list := []group{}
	for _, name := range all {
		g, err := findGroup(st.db, name)
		if err != nil {
			return nil, err
		}
		list = append(list, g)
	}
	return list, nil
}

// contactIDs returns the ids of the given aliases, or a not found error.
func contactIDs(q querier, aliases []string) ([]int64, error) {
	var ids []int64
	for _, a := range aliases {
		c, err := findContact(q, a)
		if err != nil {
			return nil, err
		}
		ids = append(ids, c.ID)
	}
	return ids, nil
}

// createGroup records a group and its members; an unknown member (for
// instance deleted meanwhile) cancels everything.
func (st *store) createGroup(name, description string, aliases []string) (group, error) {
	if err := validAlias(name, "nom de groupe"); err != nil {
		return group{}, err
	}
	if err := validDescription(description); err != nil {
		return group{}, err
	}
	var g group
	err := st.inTx(func(tx *sql.Tx) error {
		if err := checkFree(tx, name, ""); err != nil {
			return err
		}
		ids, err := contactIDs(tx, aliases)
		if err != nil {
			return err
		}
		now := ts(st.now())
		res, err := tx.Exec(`INSERT INTO contact_group (name, key, description, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?)`, name, aliasKey(name), nullable(description), now, now)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		for _, c := range ids {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO group_member (group_id, contact_id) VALUES (?, ?)`, id, c); err != nil {
				return err
			}
		}
		g, err = findGroup(tx, name)
		return err
	})
	return g, err
}

// changeMembers adds (or removes) contacts to a group. It returns the group
// and the aliases that were already (or not) members.
func (st *store) changeMembers(name string, aliases []string, add bool) (group, []string, error) {
	var (
		g       group
		ignored []string
	)
	err := st.inTx(func(tx *sql.Tx) error {
		var err error
		if g, err = findGroup(tx, name); err != nil {
			return err
		}
		ids, err := contactIDs(tx, aliases)
		if err != nil {
			return err
		}
		for i, id := range ids {
			var res sql.Result
			if add {
				res, err = tx.Exec(`INSERT OR IGNORE INTO group_member (group_id, contact_id) VALUES (?, ?)`, g.ID, id)
			} else {
				res, err = tx.Exec(`DELETE FROM group_member WHERE group_id = ? AND contact_id = ?`, g.ID, id)
			}
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 && !slices.Contains(ignored, aliases[i]) {
				ignored = append(ignored, aliases[i])
			}
		}
		if _, err := tx.Exec(`UPDATE contact_group SET updated_at = ? WHERE id = ?`, ts(st.now()), g.ID); err != nil {
			return err
		}
		g, err = findGroup(tx, g.Name)
		return err
	})
	return g, ignored, err
}

func (st *store) renameGroup(name, newName string) (group, error) {
	if err := validAlias(newName, "nom de groupe"); err != nil {
		return group{}, err
	}
	var g group
	err := st.inTx(func(tx *sql.Tx) error {
		old, err := findGroup(tx, name)
		if err != nil {
			return err
		}
		if err := checkFree(tx, newName, aliasKey(old.Name)); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE contact_group SET name = ?, key = ?, updated_at = ? WHERE id = ?`,
			newName, aliasKey(newName), ts(st.now()), old.ID); err != nil {
			return err
		}
		g, err = findGroup(tx, newName)
		return err
	})
	return g, err
}

// removeGroup deletes a group, not its contacts.
func (st *store) removeGroup(name string) (group, error) {
	var g group
	err := st.inTx(func(tx *sql.Tx) error {
		var err error
		if g, err = findGroup(tx, name); err != nil {
			return err
		}
		_, err = tx.Exec(`DELETE FROM contact_group WHERE id = ?`, g.ID)
		return err
	})
	return g, err
}

// recipient is one destination of a send.
type recipient struct {
	Alias  string  `json:"alias,omitempty"`
	Name   *string `json:"name,omitempty"`
	Number string  `json:"number"`
	// IgnoreOptOut is recorded with the queued SMS (FR-009b).
	IgnoreOptOut bool `json:"-"`
}

// label shows the recipient as "Name (+number)", or the number alone.
func (r recipient) label() string {
	switch {
	case r.Name != nil:
		return *r.Name + " (" + r.Number + ")"
	case r.Alias != "":
		return r.Alias + " (" + r.Number + ")"
	}
	return r.Number
}

// contactRecipient is the recipient of a contact, named by its label unless
// it is its alias.
func contactRecipient(c contact) recipient {
	r := recipient{Alias: c.Alias, Number: c.Number}
	if l := c.label(); l != c.Alias {
		r.Name = &l
	}
	return r
}

// errAllOptedOut: every member of a group refuses SMS.
var errAllOptedOut = errors.New("aucun destinataire")

// optOutError is a send to a recipient who refuses SMS: exit code 1, HTTP 400.
type optOutError struct {
	who   recipient // shown as "Name (+number)", or the number
	alias string    // alias of the refusing contact, for the hint
	since time.Time
}

func (e optOutError) Error() string {
	return fmt.Sprintf("%s refuse les SMS depuis le %s ;\npour lever le refus : bsms contact edit %s --sms-opt-out=false\n"+
		"(ou --ignore-opt-out pour cet envoi seulement)", e.who.label(), e.since.Local().Format("2006-01-02"), e.alias)
}

// optedOutContact returns a contact of the number who refuses SMS, if any
// (data-model.md, « Numéro en refus »).
func optedOutContact(q querier, number string) (contact, bool, error) {
	c, err := scanContact(q.QueryRow(`SELECT `+contactColumns+` FROM contact
		WHERE number = ? AND sms_opt_out = 1 ORDER BY key LIMIT 1`, number))
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	return c, err == nil, err
}

// checkOptOut fails with optOutError if the number refuses SMS.
func checkOptOut(q querier, r recipient) error {
	c, found, err := optedOutContact(q, r.Number)
	if err != nil || !found {
		return err
	}
	e := optOutError{who: r, alias: c.Alias}
	if c.SMSOptOutAt != nil {
		e.since = c.SMSOptOutAt.Time
	}
	if r.Alias == "" {
		e.who = contactRecipient(c)
	}
	return e
}

// resolve turns a name into its recipients: a contact, or the members of a
// group (sorted by alias, one per distinct number). group is the group name.
// Unless ignoreOptOut, a contact who refuses SMS is an optOutError, and the
// members of a group who refuse SMS are left out and returned in excluded.
func (st *store) resolve(name string, ignoreOptOut bool) (recipients []recipient, groupName string,
	excluded []recipient, err error) {
	c, err := findContact(st.db, name)
	if err == nil {
		r := contactRecipient(c)
		if !ignoreOptOut {
			if err := checkOptOut(st.db, r); err != nil {
				return nil, "", nil, err
			}
		}
		r.IgnoreOptOut = ignoreOptOut
		return []recipient{r}, "", nil, nil
	}
	var nf notFoundError
	if !errors.As(err, &nf) {
		return nil, "", nil, err
	}
	g, err := scanGroup(st.db.QueryRow(`SELECT `+groupColumns+` FROM contact_group WHERE key = ?`, aliasKey(name)))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", nil, notFound(st.db, name, true, true)
	}
	if err != nil {
		return nil, "", nil, err
	}
	list, err := members(st.db, g.ID)
	if err != nil {
		return nil, "", nil, err
	}
	if len(list) == 0 {
		return nil, g.Name, nil, usagef("le groupe %s est vide", g.Name)
	}
	seen := map[string]bool{}
	for _, c := range list {
		if seen[c.Number] {
			continue
		}
		seen[c.Number] = true
		r := contactRecipient(c)
		r.IgnoreOptOut = ignoreOptOut
		if !ignoreOptOut {
			_, refuses, err := optedOutContact(st.db, c.Number)
			if err != nil {
				return nil, "", nil, err
			}
			if refuses {
				excluded = append(excluded, r)
				continue
			}
		}
		recipients = append(recipients, r)
	}
	if len(recipients) == 0 {
		return nil, g.Name, excluded, fmt.Errorf("%w : tous les membres du groupe %s refusent les SMS "+
			"(--ignore-opt-out pour passer outre)", errAllOptedOut, g.Name)
	}
	return recipients, g.Name, excluded, nil
}

// joinLabels formats a list of names for a message.
func joinLabels(list []string) string {
	if len(list) == 0 {
		return "aucun"
	}
	return strings.Join(list, ", ")
}
