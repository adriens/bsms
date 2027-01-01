package main

import (
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// oldBook builds a database of schema 7 (before 026) holding duplicates:
// papa, mamie and tata share a number; jean and jeanne share an e-mail.
func oldBook(t *testing.T, e *testEnv) {
	t.Helper()
	all := migrations
	migrations = all[:mergeSchema-1]
	defer func() { migrations = all }()
	st, err := e.openStore()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	at := func(d time.Duration) string { return ts(e.clock.now().Add(-d)) }
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := st.db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	add := func(id int, alias, number string, created time.Duration, display, client, email, note any, optAt any) {
		optOut := optAt != nil
		exec(`INSERT INTO contact (id, alias, key, number, display_name, client_id, email, note, sms_opt_out,
			sms_opt_out_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, alias, alias, number, display, client, email, note, optOut, optAt, at(created), at(created))
	}
	// mamie and papa were created at the same time: the smaller id wins.
	add(1, "mamie", "+687000001", 3*time.Hour, nil, nil, nil, "voisine", at(time.Hour))
	add(2, "papa", "+687000001", 3*time.Hour, "Papa", nil, nil, "cousin", at(2*time.Hour))
	add(3, "tata", "+687000001", time.Hour, nil, "CRM-9", "tata@exemple.nc", nil, nil)
	add(4, "jean", "+687000002", 2*time.Hour, nil, nil, "jean@exemple.nc", nil, nil)
	add(5, "jeanne", "+687000003", time.Hour, nil, nil, "Jean@Exemple.nc", nil, nil)
	add(6, "zoe", "+687000004", time.Hour, nil, nil, "zoe@exemple.nc", nil, nil)
	exec(`INSERT INTO contact_group (id, name, key, created_at, updated_at) VALUES (1, 'famille', 'famille', ?, ?),
		(2, 'voisins', 'voisins', ?, ?)`, at(0), at(0), at(0), at(0))
	exec(`INSERT INTO group_member (group_id, contact_id) VALUES (1, 1), (1, 2), (2, 3)`)
	exec(`INSERT INTO sms (queue, number, text, encoding, segments, priority, state, enqueued_at, deadline)
		VALUES ('default', '+687000001', 'a', 'gsm7', 1, 1, 'sent', ?, ?)`, at(time.Hour), at(0))
	exec(`INSERT INTO inbox (sender, number, received_at, fetched_at, text, fingerprint)
		VALUES ('+687000001', '+687000001', ?, ?, 'b', 'f1')`, at(0), at(0))
}

func TestMergeDuplicates(t *testing.T) {
	e := newTestEnv(t)
	oldBook(t, e)
	st := e.open()
	r := st.upgrade
	if r.empty() || r.removed() != 2 || r.emailsRemoved() != 1 {
		t.Fatalf("compte rendu : %+v", r)
	}
	if len(r.Merges) != 1 || r.Merges[0].Kept != "mamie" || !slices.Equal(r.Merges[0].Removed, []string{"papa", "tata"}) {
		t.Errorf("fusion : %+v", r.Merges)
	}
	if len(r.Merges[0].Abandoned) != 1 || r.Merges[0].Abandoned[0] != (abandoned{"note", "cousin", "papa"}) {
		t.Errorf("abandonnés : %+v", r.Merges[0].Abandoned)
	}
	if len(r.Emails) != 1 || r.Emails[0].Kept != "jean" || r.Emails[0].Email != "jean@exemple.nc" ||
		!slices.Equal(r.Emails[0].Removed, []string{"jeanne"}) {
		t.Errorf("e-mails : %+v", r.Emails)
	}

	c, err := st.getContact("mamie")
	if err != nil {
		t.Fatal(err)
	}
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	if str(c.Note) != "voisine" || str(c.DisplayName) != "Papa" || str(c.ClientID) != "CRM-9" ||
		str(c.Email) != "tata@exemple.nc" {
		t.Errorf("champs complétés : %+v", c)
	}
	if !c.SMSOptOut || c.SMSOptOutAt == nil || !c.SMSOptOutAt.Equal(e.clock.now().Add(-2*time.Hour)) {
		t.Errorf("refus le plus ancien : %+v", c.SMSOptOutAt)
	}
	for _, alias := range []string{"papa", "tata"} {
		if _, err := st.getContact(alias); err == nil {
			t.Errorf("%s toujours là", alias)
		}
	}
	for _, g := range []string{"famille", "voisins"} {
		gr, err := st.getGroup(g)
		if err != nil || !slices.Contains(gr.Members, "mamie") {
			t.Errorf("groupe %s : %+v %v", g, gr, err)
		}
	}
	if j, _ := st.getContact("jeanne"); j.Email != nil {
		t.Errorf("e-mail de jeanne gardé : %v", *j.Email)
	}
	if z, _ := st.getContact("zoe"); str(z.Email) != "zoe@exemple.nc" {
		t.Error("e-mail de zoe touché")
	}
	var sms, inbox int
	st.db.QueryRow(`SELECT count(*) FROM sms`).Scan(&sms)
	st.db.QueryRow(`SELECT count(*) FROM inbox`).Scan(&inbox)
	if sms != 1 || inbox != 1 {
		t.Errorf("historique : %d %d", sms, inbox)
	}
}

func TestMergeBackupAndReport(t *testing.T) {
	e := newTestEnv(t)
	oldBook(t, e)
	st := e.open()
	r := st.upgrade
	want := e.db + ".avant-fusion-20261230-223000"
	if r.Backup != want || r.File != want+".txt" || r.FileErr != nil {
		t.Fatalf("chemins : %+v", r)
	}
	for _, p := range []string{r.Backup, r.File} {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s : %v %v", p, fi, err)
		}
	}
	old, err := sql.Open("sqlite", r.Backup)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	var version, n int
	old.QueryRow(`SELECT version FROM schema_version`).Scan(&version)
	old.QueryRow(`SELECT count(*) FROM contact`).Scan(&n)
	if version != mergeSchema-1 || n != 6 {
		t.Errorf("copie : schéma %d, %d contacts", version, n)
	}
	text, _ := os.ReadFile(r.File)
	for _, s := range []string{"2 contacts fusionnés, 1 e-mail retiré", "+687000001 : mamie gardé", "« cousin » (papa)", r.Backup} {
		if !strings.Contains(string(text), s) {
			t.Errorf("compte rendu sans %q :\n%s", s, text)
		}
	}
	var count, events int
	var name, level string
	if err := st.db.QueryRow(`SELECT name, level, count, events FROM event WHERE name = 'contacts_merged'`).
		Scan(&name, &level, &count, &events); err != nil || level != "warn" || count != 2 || events != 1 {
		t.Errorf("événement : %s %s %d %d %v", name, level, count, events, err)
	}

	st.Close()
	if again := e.open(); !again.upgrade.empty() {
		t.Error("deuxième ouverture : nouvelle fusion")
	}
	if m, _ := filepath.Glob(e.db + ".avant-fusion-*"); len(m) != 2 {
		t.Errorf("copies : %v", m)
	}
}

func TestMergeCleanBook(t *testing.T) {
	e := newTestEnv(t)
	all := migrations
	migrations = all[:mergeSchema-1]
	st := e.open()
	if _, _, err := st.addContact(contactInput{Alias: strPtr("maman"), Number: strPtr("+687000001")}, nil); err != nil {
		t.Fatal(err)
	}
	st.Close()
	migrations = all
	if st := e.open(); !st.upgrade.empty() {
		t.Errorf("base saine : %+v", st.upgrade)
	}
	if m, _ := filepath.Glob(e.db + ".avant-fusion-*"); len(m) != 0 {
		t.Errorf("copie inutile : %v", m)
	}
}

// A failing migration 8 leaves the database of schema 7 untouched.
func TestMergeFailureRollsBack(t *testing.T) {
	e := newTestEnv(t)
	oldBook(t, e)
	all := migrations
	migrations = append(slices.Clone(all[:mergeSchema-1]), all[mergeSchema-1]+"\nSELECT * FROM absente;")
	_, err := e.openStore()
	migrations = all
	if err == nil || !strings.Contains(err.Error(), "migration 8 :") ||
		!strings.Contains(err.Error(), "la base n'a pas été modifiée") {
		t.Fatalf("erreur : %v", err)
	}
	db, err := sql.Open("sqlite", e.db)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var version, n, merged int
	db.QueryRow(`SELECT version FROM schema_version`).Scan(&version)
	db.QueryRow(`SELECT count(*) FROM contact`).Scan(&n)
	db.QueryRow(`SELECT count(*) FROM event WHERE name = 'contacts_merged'`).Scan(&merged)
	if version != mergeSchema-1 || n != 6 || merged != 0 {
		t.Errorf("après échec : schéma %d, %d contacts, %d événements", version, n, merged)
	}
}

// The message of the upgrade: once, counts and paths only off a terminal;
// the detail on a terminal, masked with --mask.
func TestMergeAnnounce(t *testing.T) {
	e := newTestEnv(t)
	oldBook(t, e)
	f := &fakePhone{}
	_, errOut, code := e.run(f, nil, "contact", "list")
	if code != 0 || !strings.Contains(errOut, "bsms: mise à jour du carnet : 2 contacts fusionnés, 1 e-mail retiré") ||
		!strings.Contains(errOut, "copie de la base d'avant : "+e.db+".avant-fusion-") ||
		!strings.Contains(errOut, "compte rendu : ") || strings.Contains(errOut, "mamie") {
		t.Errorf("hors terminal : %d %q", code, errOut)
	}
	if _, errOut, _ := e.run(f, nil, "contact", "list"); strings.Contains(errOut, "mise à jour") {
		t.Errorf("message répété : %q", errOut)
	}

	defer func(f func(io.Writer) bool) { isTTY = f }(isTTY)
	isTTY = func(io.Writer) bool { return true }
	e2 := newTestEnv(t)
	oldBook(t, e2)
	_, errOut, _ = e2.run(f, nil, "contact", "list", "--mask")
	if !strings.Contains(errOut, "mamie gardé") || strings.Contains(errOut, "+687000001") ||
		!strings.Contains(errOut, maskNumber("+687000001")) {
		t.Errorf("terminal masqué : %q", errOut)
	}
}
