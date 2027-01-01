package main

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// mergeSchema is the migration that makes the numbers and the e-mails
// unique, after merging the duplicates (spec 026).
const mergeSchema = 8

// upgradeReport tells what the merge of the duplicates changed
// (data-model.md, UpgradeReport). It is empty when there was none.
type upgradeReport struct {
	Backup  string // copy of the database taken before the merge
	File    string // report written next to the copy, "" if it failed
	FileErr error
	Merges  []numberMerge
	Emails  []emailRemoval
}

// numberMerge is a number that several contacts had: the oldest is kept.
type numberMerge struct {
	Number    string
	Kept      string
	Removed   []string
	Abandoned []abandoned
}

// abandoned is a value of a removed contact that the kept one already had,
// with another value.
type abandoned struct {
	Field string
	Value string
	From  string
}

// emailRemoval is an e-mail that several contacts had: the oldest keeps it.
type emailRemoval struct {
	Email   string
	Kept    string
	Removed []string
}

func (r *upgradeReport) empty() bool { return r == nil || len(r.Merges) == 0 && len(r.Emails) == 0 }

// removed is the number of contacts deleted by the merge.
func (r *upgradeReport) removed() int {
	n := 0
	for _, m := range r.Merges {
		n += len(m.Removed)
	}
	return n
}

// emailsRemoved is the number of contacts that lost their e-mail.
func (r *upgradeReport) emailsRemoved() int {
	n := 0
	for _, e := range r.Emails {
		n += len(e.Removed)
	}
	return n
}

// summary is the first line of the message, without any contact.
func (r *upgradeReport) summary() string {
	return fmt.Sprintf("mise à jour du carnet : %s fusionné%s, %s retiré%s",
		plural(r.removed(), "contact"), pluralS(r.removed()), plural(r.emailsRemoved(), "e-mail"),
		pluralS(r.emailsRemoved()))
}

// details are the merges, one line each, then the abandoned values, shown
// through d.
func (r *upgradeReport) details(d display) []string {
	var out []string
	for _, m := range r.Merges {
		out = append(out, fmt.Sprintf("%s : %s gardé, supprimé : %s", d.number(m.Number), m.Kept,
			strings.Join(m.Removed, ", ")))
		for _, a := range m.Abandoned {
			out = append(out, fmt.Sprintf("  abandonné : %s « %s » (%s)", a.Field, d.text(a.Value), a.From))
		}
	}
	for _, e := range r.Emails {
		out = append(out, fmt.Sprintf("%s : gardé par %s, retiré de : %s", d.email(e.Email), e.Kept,
			strings.Join(e.Removed, ", ")))
	}
	return out
}

// text is the full report, written next to the copy.
func (r *upgradeReport) text(at time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "bsms — fusion des doublons du carnet, %s\n", at.Format(time.RFC3339))
	fmt.Fprintf(&b, "%s\n", r.summary())
	fmt.Fprintf(&b, "copie de la base d'avant : %s\n\n", r.Backup)
	for _, l := range r.details(display{}) {
		b.WriteString(l + "\n")
	}
	return b.String()
}

// textFields names the optional text fields, in the order of texts().
var textFields = strings.Fields(strings.ReplaceAll(contactTextColumns, ",", " "))

// hasDuplicates tells whether a number, or an e-mail when the column
// exists, is held by several contacts.
func hasDuplicates(q querier, withEmail bool) (bool, error) {
	query := `SELECT EXISTS (SELECT 1 FROM contact GROUP BY number HAVING count(*) > 1)`
	if withEmail {
		query += ` OR EXISTS (SELECT 1 FROM contact WHERE email IS NOT NULL GROUP BY lower(email) HAVING count(*) > 1)`
	}
	var dup bool
	err := q.QueryRow(query).Scan(&dup)
	return dup, err
}

// backupBeforeMerge copies the database before the migration that merges
// the duplicates, when it will merge some (research.md R4). It returns the
// path of the copy, or "".
func (st *store) backupBeforeMerge() (string, error) {
	var version int
	err := st.db.QueryRow(`SELECT version FROM schema_version`).Scan(&version)
	if err != nil || version < 2 || version >= mergeSchema {
		return "", nil // new database, or already merged
	}
	dup, err := hasDuplicates(st.db, version >= 4)
	if err != nil || !dup {
		return "", err
	}
	path := st.path + ".avant-fusion-" + st.now().Format("20060102-150405")
	if _, err := st.db.Exec(`VACUUM INTO ?`, path); err != nil {
		return "", fmt.Errorf("copie de la base avant la fusion des doublons : %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// mergeDuplicates merges the contacts that share a number into the oldest,
// then keeps each e-mail on its oldest contact (research.md R3). It runs in
// the transaction of the migration, before its unique indexes.
func (st *store) mergeDuplicates(tx *sql.Tx, backup string) (*upgradeReport, error) {
	dup, err := hasDuplicates(tx, true)
	if err != nil || !dup {
		return nil, err
	}
	if backup == "" {
		return nil, errors.New("doublons apparus pendant la mise à jour ; relance la commande")
	}
	r := &upgradeReport{Backup: backup}
	numbers, err := column(tx, `SELECT number FROM contact GROUP BY number HAVING count(*) > 1 ORDER BY number`)
	if err != nil {
		return nil, err
	}
	now := st.now()
	for _, n := range numbers {
		m, err := mergeNumber(tx, n, now)
		if err != nil {
			return nil, err
		}
		r.Merges = append(r.Merges, m)
	}
	emails, err := column(tx, `SELECT lower(email) FROM contact WHERE email IS NOT NULL
		GROUP BY lower(email) HAVING count(*) > 1 ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	for _, e := range emails {
		rm, err := keepEmail(tx, e, now)
		if err != nil {
			return nil, err
		}
		r.Emails = append(r.Emails, rm)
	}
	if _, err := tx.Exec(`INSERT INTO event (at, source, name, level, queue, count, events)
		VALUES (?, ?, 'contacts_merged', 'warn', ?, ?, ?)`,
		ts(now), st.source, st.queue, r.removed(), r.emailsRemoved()); err != nil {
		return nil, err
	}
	return r, nil
}

// column returns the first column of the rows of query.
func column(q querier, query string, args ...any) ([]string, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// mergeNumber merges the contacts of number into the oldest.
func mergeNumber(tx *sql.Tx, number string, now time.Time) (numberMerge, error) {
	m := numberMerge{Number: number}
	rows, err := tx.Query(`SELECT `+contactColumns+` FROM contact WHERE number = ? ORDER BY created_at, id`, number)
	if err != nil {
		return m, err
	}
	var list []contact
	for rows.Next() {
		c, err := scanContact(rows)
		if err != nil {
			rows.Close()
			return m, err
		}
		list = append(list, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return m, err
	}
	keep := list[0]
	m.Kept = keep.Alias
	for _, o := range list[1:] {
		m.Removed = append(m.Removed, o.Alias)
		if _, err := tx.Exec(`INSERT OR IGNORE INTO group_member (group_id, contact_id)
			SELECT group_id, ? FROM group_member WHERE contact_id = ?`, keep.ID, o.ID); err != nil {
			return m, err
		}
		kt, ot := keep.texts(), o.texts()
		for i := range kt {
			switch {
			case *ot[i] == nil:
			case *kt[i] == nil:
				*kt[i] = *ot[i]
			case **kt[i] != **ot[i]:
				m.Abandoned = append(m.Abandoned, abandoned{Field: textFields[i], Value: **ot[i], From: o.Alias})
			}
		}
		if o.SMSOptOut && (!keep.SMSOptOut || o.SMSOptOutAt.Before(keep.SMSOptOutAt.Time)) {
			keep.SMSOptOut, keep.SMSOptOutAt = true, o.SMSOptOutAt
		}
		if _, err := tx.Exec(`DELETE FROM contact WHERE id = ?`, o.ID); err != nil {
			return m, err
		}
	}
	args := []any{}
	for _, p := range keep.texts() {
		args = append(args, optional(*p))
	}
	args = append(args, keep.SMSOptOut, optAtValue(keep.SMSOptOutAt), ts(now), keep.ID)
	_, err = tx.Exec(`UPDATE contact SET display_name = ?, first_name = ?, last_name = ?, client_id = ?, email = ?,
		organization = ?, title = ?, birthday = ?, language = ?, note = ?, sms_opt_out = ?, sms_opt_out_at = ?,
		updated_at = ? WHERE id = ?`, args...)
	return m, err
}

// keepEmail leaves the e-mail (lowercased) on its oldest contact only.
func keepEmail(tx *sql.Tx, email string, now time.Time) (emailRemoval, error) {
	rm := emailRemoval{}
	rows, err := tx.Query(`SELECT id, alias, email FROM contact WHERE lower(email) = ? ORDER BY created_at, id`, email)
	if err != nil {
		return rm, err
	}
	var ids []int64
	for rows.Next() {
		var (
			id           int64
			alias, value string
		)
		if err := rows.Scan(&id, &alias, &value); err != nil {
			rows.Close()
			return rm, err
		}
		if rm.Kept == "" {
			rm.Kept, rm.Email = alias, value
			continue
		}
		ids = append(ids, id)
		rm.Removed = append(rm.Removed, alias)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return rm, err
	}
	for _, id := range ids {
		if _, err := tx.Exec(`UPDATE contact SET email = NULL, updated_at = ? WHERE id = ?`, ts(now), id); err != nil {
			return rm, err
		}
	}
	return rm, nil
}

// writeUpgradeReport writes the report next to the copy, in mode 0600.
func (st *store) writeUpgradeReport(r *upgradeReport) {
	path := r.Backup + ".txt"
	if err := os.WriteFile(path, []byte(r.text(st.now())), 0o600); err != nil {
		r.FileErr = err
		return
	}
	r.File = path
}
