package main

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestMain keeps the backups made by the tests (before a migration) out of
// the real ~/.local/share.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "bsms-test-data-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("XDG_DATA_HOME", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// backupEnv is a test environment with its own backup folder.
func backupEnv(t *testing.T) (*testEnv, string) {
	e := newTestEnv(t)
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	return e, filepath.Join(data, "bsms", "backups")
}

func sqlCount(t *testing.T, path, query string) int {
	t.Helper()
	db, err := openReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(query).Scan(&n); err != nil {
		t.Fatal(path, query, err)
	}
	return n
}

func TestBackupWhileWriting(t *testing.T) {
	e, dir := backupEnv(t)
	f := &fakePhone{}
	st := e.open()
	for range 20 {
		enqueue(t, st, "+687000001", low)
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				if _, err := st.enqueue("+687000002", "texte", "gsm7", 1, low, st.now().Add(time.Hour)); err != nil {
					t.Error(err)
					return
				}
				// A steady writer, like serve: a busy loop would starve the
				// other connections beyond busy_timeout.
				time.Sleep(time.Millisecond)
			}
		}
	}()
	var files []string
	for range 3 {
		m := decode(t, e.mustRun(f, nil, "backup", "--json"))
		files = append(files, m["file"].(string))
		if fi, err := os.Stat(m["file"].(string)); err != nil || fi.Size() != int64(m["size"].(float64)) {
			t.Errorf("taille : %v %v", m, err)
		}
	}
	close(stop)
	wg.Wait()

	if files[0] != filepath.Join(dir, "bsms-20261230-223000.db") || files[1] != filepath.Join(dir, "bsms-20261230-223000-2.db") {
		t.Errorf("noms : %v", files)
	}
	if m := mode(t, dir); m != 0o700 {
		t.Errorf("dossier %o", m)
	}
	for _, p := range files {
		if m := mode(t, p); m != 0o600 {
			t.Errorf("%s : %o", p, m)
		}
		if n := sqlCount(t, p, `SELECT count(*) FROM sms`); n < 20 {
			t.Errorf("%s : %d SMS", p, n)
		}
		if _, _, err := checkBackup(p); err != nil {
			t.Error(err)
		}
	}
	var cause string
	var count int
	if err := st.db.QueryRow(`SELECT cause, count FROM event WHERE name = 'backup_done' ORDER BY seq LIMIT 1`).
		Scan(&cause, &count); err != nil || cause != "bsms-20261230-223000.db" || count <= 0 {
		t.Errorf("événement : %q %d %v", cause, count, err)
	}
	out := e.mustRun(f, nil, "backup", filepath.Join(t.TempDir(), "copie.db"))
	if !strings.Contains(out, "copie.db (") || !strings.Contains(out, "io)") {
		t.Errorf("sortie : %q", out)
	}
	if out := e.mustRun(f, nil, "events", "--name", "backup_done"); !strings.Contains(out, "Base sauvegardée") {
		t.Errorf("journal : %q", out)
	}
}

func TestBackupRotationAndErrors(t *testing.T) {
	e, dir := backupEnv(t)
	f := &fakePhone{}
	if _, _, code := e.run(f, nil, "backup"); code != 1 {
		t.Errorf("base absente : code %d", code)
	}
	e.mustRun(f, nil, "config", "set", "backup.keep", "2")
	var removed []any
	for range 4 {
		e.clock.add(time.Minute)
		removed = decode(t, e.mustRun(f, nil, "backup", "--json"))["removed"].([]any)
	}
	other := filepath.Join(dir, "autre-20200101-000000.db") // another database: untouched
	os.WriteFile(other, nil, 0o600)
	e.clock.add(time.Minute)
	e.mustRun(f, nil, "backup")
	names, _ := filepath.Glob(filepath.Join(dir, "*.db"))
	want := []string{"autre-20200101-000000.db", "bsms-20261230-223400.db", "bsms-20261230-223500.db"}
	if len(names) != 3 || len(removed) != 1 || removed[0] != "bsms-20261230-223200.db" {
		t.Errorf("fichiers %v, supprimés %v", names, removed)
	}
	for i, n := range names {
		if filepath.Base(n) != want[i] {
			t.Errorf("fichier %d : %s", i, n)
		}
	}
	for _, v := range []string{"-1", "1001", "deux"} {
		if _, _, code := e.run(f, nil, "config", "set", "backup.keep", v); code != 2 {
			t.Errorf("backup.keep %s : code %d", v, code)
		}
	}
	target := t.TempDir()
	m := decode(t, e.mustRun(f, nil, "backup", target, "--json"))
	if filepath.Dir(m["file"].(string)) != target {
		t.Errorf("dossier : %v", m)
	}
	out, _, code := e.run(f, nil, "backup", m["file"].(string), "--json")
	if code != 1 || !strings.Contains(decode(t, out)["error"].(string), "existe déjà") {
		t.Errorf("fichier existant : code %d, %s", code, out)
	}
	if _, _, code := e.run(f, nil, "backup", "a", "b"); code != 2 {
		t.Errorf("deux arguments : code %d", code)
	}
}

// oldBackup writes a database of schema 5 (before the journal) holding the
// setting country=+33.
func oldBackup(t *testing.T, e *testEnv) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ancienne.db")
	all := migrations
	migrations = all[:5]
	defer func() { migrations = all }()
	st, err := openStore(path, e.clock.now, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.db.Exec(`INSERT INTO setting (name, value) VALUES ('country', '+33')`); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRestoreOlderSchema(t *testing.T) {
	e, dir := backupEnv(t)
	f := &fakePhone{}
	old := oldBackup(t, e)
	e.mustRun(f, nil, "config", "set", "country", "+687")

	m := decode(t, e.mustRun(f, nil, "restore", old, "--json"))
	if m["restored"] != old || m["schema"] != float64(5) || m["migrated"] != true ||
		m["backup"] != filepath.Join(dir, "bsms-20261230-223000-avant-restauration.db") {
		t.Errorf("restore : %v", m)
	}
	if n := sqlCount(t, m["backup"].(string), `SELECT count(*) FROM setting WHERE value = '+687'`); n != 1 {
		t.Error("copie d'avant sans la base remplacée")
	}
	st := e.open()
	var version int
	var country string
	st.db.QueryRow(`SELECT version FROM schema_version`).Scan(&version)
	st.db.QueryRow(`SELECT value FROM setting WHERE name = 'country'`).Scan(&country)
	if version != len(migrations) || country != "+33" {
		t.Errorf("base restaurée : schéma %d, country %q", version, country)
	}
	var cause string
	if err := st.db.QueryRow(`SELECT cause FROM event WHERE name = 'restore_done'`).Scan(&cause); err != nil || cause != "ancienne.db" {
		t.Errorf("événement : %q %v", cause, err)
	}
	if m := mode(t, e.db); m != 0o600 {
		t.Errorf("base %o", m)
	}
	if n := sqlCount(t, old, `SELECT version FROM schema_version`); n != 5 {
		t.Errorf("sauvegarde modifiée : schéma %d", n)
	}
	if _, err := os.Stat(e.db + ".restauration"); !os.IsNotExist(err) {
		t.Errorf("fichier intermédiaire laissé : %v", err)
	}
	out := e.mustRun(f, nil, "restore", m["backup"].(string))
	if !strings.Contains(out, "base restaurée depuis") || !strings.Contains(out, "copie de la base d'avant :") {
		t.Errorf("sortie : %q", out)
	}
}

func TestRestoreRefusals(t *testing.T) {
	e, _ := backupEnv(t)
	f := &fakePhone{}
	e.mustRun(f, nil, "config", "set", "country", "+687")
	good := decode(t, e.mustRun(f, nil, "backup", "--json"))["file"].(string)

	corrupt := filepath.Join(t.TempDir(), "corrompue.db")
	os.WriteFile(corrupt, []byte(strings.Repeat("pas une base ", 500)), 0o600)
	foreign := filepath.Join(t.TempDir(), "autre.db")
	db, err := sql.Open("sqlite", foreign)
	if err != nil {
		t.Fatal(err)
	}
	db.Exec(`CREATE TABLE t (x)`)
	db.Close()
	newer := filepath.Join(t.TempDir(), "recente.db")
	e.mustRun(f, nil, "backup", newer)
	db, _ = sql.Open("sqlite", newer)
	db.Exec(`UPDATE schema_version SET version = ?`, len(migrations)+1)
	db.Close()

	for file, want := range map[string]string{
		corrupt:                  "illisible ou corrompue",
		foreign:                  "pas une base bsms",
		newer:                    "plus récent",
		filepath.Join(good, "x"): "sauvegarde illisible",
	} {
		out, _, code := e.run(f, nil, "restore", file, "--json")
		if code != 1 || !strings.Contains(decode(t, out)["error"].(string), want) {
			t.Errorf("%s : code %d, %s", filepath.Base(file), code, out)
		}
	}
	for _, args := range [][]string{{"restore"}, {"restore", "a", "b"}, {"restore", e.db}} {
		if _, _, code := e.run(f, nil, args...); code != 2 {
			t.Errorf("%q : code %d", args, code)
		}
	}

	lock, held, err := acquireServeLock(e.db)
	if err != nil || held != nil {
		t.Fatal(err, held)
	}
	out, _, code := e.run(f, nil, "restore", good, "--json")
	lock.Close()
	if code != 1 || !strings.Contains(decode(t, out)["error"].(string), "bsms serve tourne") {
		t.Errorf("serve : code %d, %s", code, out)
	}
	if n := sqlCount(t, e.db, `SELECT count(*) FROM event WHERE name = 'restore_done'`); n != 0 {
		t.Error("base remplacée malgré un refus")
	}
}

func TestBackupBeforeMigration(t *testing.T) {
	e, dir := backupEnv(t)
	all := migrations
	migrations = all[:5]
	st := e.open()
	st.Close()
	migrations = all
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("sauvegarde d'une base neuve : %v", err)
	}
	e.open().Close()
	e.open().Close() // up to date: no new copy
	names, _ := filepath.Glob(filepath.Join(dir, "*.db"))
	if len(names) != 1 || filepath.Base(names[0]) != "bsms-20261230-223000-avant-migration.db" {
		t.Fatalf("copies : %v", names)
	}
	if n := sqlCount(t, names[0], `SELECT version FROM schema_version`); n != 5 {
		t.Errorf("copie : schéma %d", n)
	}
}
