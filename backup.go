package main

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// backupKeepS is the number of copies kept in the backup folder (#94).
const (
	backupKeepS       = "backup.keep"
	defaultBackupKeep = 10
	maxBackupKeep     = 1000
)

// parseBackupKeep reads backup.keep: 1 to 1000, 0 keeps them all, 10 by
// default.
func parseBackupKeep(s string) (int, error) {
	if s == "" {
		return defaultBackupKeep, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > maxBackupKeep {
		return 0, usagef("nombre de sauvegardes gardées invalide : %q (de 1 à %d, 0 = toutes)", s, maxBackupKeep)
	}
	return n, nil
}

// backupDir is the folder of the dated backups: $XDG_DATA_HOME/bsms/backups,
// by default ~/.local/share/bsms/backups.
func backupDir() (string, error) {
	if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "bsms", "backups"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("dossier des sauvegardes : %w", err)
	}
	return filepath.Join(home, ".local", "share", "bsms", "backups"), nil
}

// backupStem is the start of the names of the backups of the database at
// path: its file name without extension (bsms for bsms.db).
func backupStem(path string) string {
	return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
}

// backupResult is what bsms backup reports.
type backupResult struct {
	File    string   `json:"file"`
	Size    int64    `json:"size"`
	Removed []string `json:"removed"` // older copies removed by the rotation
}

// createBackupFile creates dest empty, with mode 0600, failing if it
// exists: VACUUM INTO then fills it, never readable by others.
func createBackupFile(dest string) error {
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%s existe déjà : choisissez un autre nom", dest)
		}
		return fmt.Errorf("sauvegarde : %w", err)
	}
	return f.Close()
}

// createDatedBackup creates an empty dated file in dir, named
// <stem>-AAAAMMJJ-HHMMSS[-tag].db, with -2, -3… if the name is taken.
func createDatedBackup(dir, stem string, now time.Time, tag string) (string, error) {
	base := stem + "-" + now.Format("20060102-150405")
	if tag != "" {
		base += "-" + tag
	}
	for i := 1; ; i++ {
		name := base
		if i > 1 {
			name += "-" + strconv.Itoa(i)
		}
		path := filepath.Join(dir, name+".db")
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			return path, f.Close()
		}
		if !errors.Is(err, fs.ErrExist) || i == 100 {
			return "", fmt.Errorf("sauvegarde : %w", err)
		}
	}
}

// vacuumInto copies the database db into the empty file dest: a consistent
// copy, even while another process writes (WAL).
func vacuumInto(db *sql.DB, dest string) (int64, error) {
	if _, err := db.Exec(`VACUUM INTO ?`, dest); err != nil {
		os.Remove(dest)
		return 0, fmt.Errorf("copie de la base : %w", err)
	}
	if err := os.Chmod(dest, 0o600); err != nil {
		return 0, err
	}
	fi, err := os.Stat(dest)
	if err != nil {
		return 0, err
	}
	return fi.Size(), nil
}

// backup copies the database into dest. An empty dest is a dated file of the
// backup folder, which then keeps only the backup.keep latest copies of this
// database; an existing folder gets a dated file, without rotation.
func (st *store) backup(dest, tag string) (backupResult, error) {
	r := backupResult{Removed: []string{}}
	rotate := dest == ""
	if rotate {
		dir, err := backupDir()
		if err != nil {
			return r, err
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return r, fmt.Errorf("dossier des sauvegardes : %w", err)
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			return r, fmt.Errorf("dossier des sauvegardes : %w", err)
		}
		dest = dir
	}
	var err error
	if fi, serr := os.Stat(dest); serr == nil && fi.IsDir() {
		dest, err = createDatedBackup(dest, backupStem(st.path), st.now(), tag)
	} else {
		err = createBackupFile(dest)
	}
	if err != nil {
		return r, err
	}
	if abs, err := filepath.Abs(dest); err == nil {
		dest = abs
	}
	r.File = dest
	if r.Size, err = vacuumInto(st.db, dest); err != nil {
		return r, err
	}
	if rotate {
		r.Removed, err = st.rotateBackups(filepath.Dir(dest))
	}
	return r, err
}

// rotateBackups removes the oldest dated copies of this database from dir
// beyond backup.keep; it returns their names.
func (st *store) rotateBackups(dir string) ([]string, error) {
	removed := []string{}
	v, err := getSetting(st.db, backupKeepS)
	if err != nil && !strings.Contains(err.Error(), "no such table") {
		return removed, err
	}
	keep, err := parseBackupKeep(v)
	if err != nil || keep == 0 {
		return removed, err
	}
	names, err := listBackups(dir, st.path)
	if err != nil {
		return removed, err
	}
	for _, name := range names[:max(len(names)-keep, 0)] {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			return removed, fmt.Errorf("rotation des sauvegardes : %w", err)
		}
		removed = append(removed, name)
	}
	return removed, nil
}

// listBackups returns the dated copies in dir of the database at path,
// oldest first; a missing dir has none.
func listBackups(dir, path string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	re := regexp.MustCompile(`^` + regexp.QuoteMeta(backupStem(path)) + `-\d{8}-\d{6}(-[a-z0-9-]+)?\.db$`)
	var names []string
	for _, e := range entries {
		if e.Type().IsRegular() && re.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	// The date follows the stem: name order, without .db (so that -2 comes
	// after the first copy of the same second), is time order.
	slices.SortFunc(names, func(x, y string) int {
		return strings.Compare(strings.TrimSuffix(x, ".db"), strings.TrimSuffix(y, ".db"))
	})
	return names, nil
}

// backupBeforeMigration copies an existing database before its schema
// changes (#94), unless it is a demo database or up to date.
func (st *store) backupBeforeMigration() error {
	var version int
	if err := st.db.QueryRow(`SELECT version FROM schema_version`).Scan(&version); err != nil {
		return nil // new database
	}
	if version == 0 || version >= len(migrations) {
		return nil
	}
	if demo, _ := getSetting(st.db, demoSetting); demo == "1" {
		return nil
	}
	if _, err := st.backup("", "avant-migration"); err != nil {
		return fmt.Errorf("sauvegarde avant la mise à jour du schéma %d : %w ; la base n'a pas été modifiée", version, err)
	}
	return nil
}

// humanSize is a file size in o, Kio or Mio.
func humanSize(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d o", n)
	case n < 1<<20:
		return strings.Replace(fmt.Sprintf("%.1f Kio", float64(n)/(1<<10)), ".", ",", 1)
	}
	return strings.Replace(fmt.Sprintf("%.1f Mio", float64(n)/(1<<20)), ".", ",", 1)
}

// checkBackup opens the file to restore for reading only and checks it: a
// sound SQLite database, of a bsms schema this binary knows. It returns the
// open database and its schema version.
func checkBackup(file string) (*sql.DB, int, error) {
	if _, err := os.Stat(file); err != nil {
		return nil, 0, fmt.Errorf("sauvegarde illisible : %w", err)
	}
	db, err := openReadOnly(file)
	if err != nil {
		return nil, 0, fmt.Errorf("%s : sauvegarde illisible : %w", file, err)
	}
	fail := func(err error) (*sql.DB, int, error) {
		db.Close()
		return nil, 0, err
	}
	var check string
	if err := db.QueryRow(`PRAGMA integrity_check`).Scan(&check); err != nil {
		return fail(fmt.Errorf("%s : base illisible ou corrompue : %w", file, err))
	}
	if check != "ok" {
		return fail(fmt.Errorf("%s : base corrompue (integrity_check : %s)", file, check))
	}
	var version int
	if err := db.QueryRow(`SELECT version FROM schema_version`).Scan(&version); err != nil || version < 1 {
		return fail(fmt.Errorf("%s : pas une base bsms", file))
	}
	if version > len(migrations) {
		return fail(fmt.Errorf("%s : schéma %d, plus récent que celui de ce bsms (%d) : mettez bsms à jour avant de restaurer",
			file, version, len(migrations)))
	}
	return db, version, nil
}

// restoreResult is what bsms restore reports.
type restoreResult struct {
	Restored string  `json:"restored"`
	Schema   int     `json:"schema"`   // of the file restored
	Migrated bool    `json:"migrated"` // brought to the current schema
	Backup   *string `json:"backup"`   // copy of the database replaced, if any
}

var errServeHoldsDB = errors.New("bsms serve tourne sur cette base : arrêtez-le (systemctl --user stop bsms-serve) avant de restaurer")

// restore replaces the database by the backup file, after checking it and
// copying the current database; serve must not run. Opening the restored
// database applies the migrations.
func (a *app) restore(file string) (restoreResult, error) {
	var r restoreResult
	path, err := storePath()
	if err != nil {
		return r, err
	}
	if file, err = filepath.Abs(file); err != nil {
		return r, err
	}
	if abs, err := filepath.Abs(path); err == nil && abs == file {
		return r, usagef("%s est la base elle-même : indiquez une sauvegarde", file)
	}
	src, version, err := checkBackup(file)
	if err != nil {
		return r, err
	}
	defer src.Close()
	r.Restored, r.Schema, r.Migrated = file, version, version < len(migrations)

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return r, fmt.Errorf("dossier de la base non inscriptible : %w", err)
	}
	lock, held, err := acquireServeLock(path)
	if err != nil {
		return r, err
	}
	if held != nil {
		return r, errServeHoldsDB
	}
	defer lock.Close()

	staging := path + ".restauration"
	os.Remove(staging) // left by an interrupted restore
	if err := createBackupFile(staging); err != nil {
		return r, err
	}
	size, err := vacuumInto(src, staging)
	if err != nil {
		return r, err
	}
	src.Close()
	if !storeMissing(path) {
		st, err := a.openStore(false)
		if err != nil {
			os.Remove(staging)
			return r, fmt.Errorf("base actuelle illisible (%w) : déplacez-la, avec ses fichiers -wal et -shm, puis relancez bsms restore", err)
		}
		b, err := st.backup("", "avant-restauration")
		st.Close()
		if err != nil {
			os.Remove(staging)
			return r, fmt.Errorf("copie de la base actuelle : %w ; rien n'a été restauré", err)
		}
		r.Backup = &b.File
	}
	if err := removeDB(path); err != nil {
		return r, err
	}
	if err := os.Rename(staging, path); err != nil {
		return r, fmt.Errorf("remplacement de la base : %w", err)
	}
	st, err := a.openStore(true)
	if err != nil {
		return r, err
	}
	defer st.Close()
	_, err = st.record(event{Event: "restore_done", Cause: filepath.Base(file), Count: int(size)})
	return r, err
}

func newBackupCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "backup [fichier]",
		Short: "Sauvegarde la base (copie cohérente, même pendant bsms serve)",
		Long: "Copie la base (contacts, historique, files, journal, réglages) avec VACUUM INTO : une\n" +
			"copie cohérente, même quand bsms serve écrit.\n\n" +
			"Sans argument, la copie va dans ~/.local/share/bsms/backups/ ($XDG_DATA_HOME/bsms/backups),\n" +
			"nommée bsms-AAAAMMJJ-HHMMSS.db ; seules les backup.keep dernières y sont gardées (10 par\n" +
			"défaut, 0 = toutes : bsms config set backup.keep 30). Avec un dossier, la copie datée y va,\n" +
			"sans rotation ; avec un fichier, il ne doit pas exister.\n\n" +
			"La base est aussi copiée dans ce dossier avant chaque mise à jour de son schéma.\n" +
			"Fichiers en 0600, dossier en 0700 : ils contiennent des données personnelles.\n" +
			"Restaurer : bsms restore <fichier>.",
		Example: "  bsms backup\n" +
			"  bsms backup ~/cle-usb/bsms.db\n" +
			"  bsms backup --json   # {\"file\":\"…\",\"size\":…,\"removed\":[…]}\n" +
			"  bsms config set backup.keep 30",
		Args: usageArgs(cobra.MaximumNArgs(1)),
		RunE: func(_ *cobra.Command, args []string) error {
			st, err := a.openStore(false)
			if errors.Is(err, errNoStore) {
				return errors.New("base absente : rien à sauvegarder")
			}
			if err != nil {
				return err
			}
			defer st.Close()
			a.announceUpgrade(st)
			dest := ""
			if len(args) == 1 {
				if dest = args[0]; dest == "" {
					return usagef("fichier de sauvegarde vide")
				}
			}
			r, err := st.backup(dest, "")
			if err != nil {
				return err
			}
			if _, err := st.record(event{Event: "backup_done", Cause: filepath.Base(r.File), Count: int(r.Size)}); err != nil {
				return err
			}
			if a.opts.json {
				return printJSON(a.stdout, r)
			}
			printHuman(a.stdout, fmt.Sprintf("sauvegarde : %s (%s)", r.File, humanSize(r.Size)))
			if len(r.Removed) > 0 {
				printHuman(a.stdout, fmt.Sprintf("anciennes sauvegardes supprimées : %d", len(r.Removed)))
			}
			return nil
		},
	}
}

func newRestoreCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "restore <fichier>",
		Short: "Restaure la base depuis une sauvegarde",
		Long: "Remplace la base par une sauvegarde de bsms backup, après l'avoir vérifiée : base SQLite\n" +
			"intacte (PRAGMA integrity_check) et schéma connu de ce bsms (pas plus récent). La base\n" +
			"actuelle est d'abord copiée dans le dossier des sauvegardes (…-avant-restauration.db).\n" +
			"Une sauvegarde plus ancienne est mise à jour (migrations) à l'ouverture.\n\n" +
			"Refusé tant que bsms serve tourne sur la base : arrêtez-le d'abord, et fermez la console.",
		Example: "  systemctl --user stop bsms-serve\n" +
			"  bsms restore ~/.local/share/bsms/backups/bsms-20270102-121500.db\n" +
			"  systemctl --user start bsms-serve\n" +
			"  bsms restore --json sauvegarde.db   # {\"restored\":\"…\",\"schema\":…,\"migrated\":…,\"backup\":\"…\"}",
		Args: usageArgs(cobra.ExactArgs(1)),
		RunE: func(_ *cobra.Command, args []string) error {
			if args[0] == "" {
				return usagef("fichier de sauvegarde vide")
			}
			r, err := a.restore(args[0])
			if err != nil {
				return err
			}
			if a.opts.json {
				return printJSON(a.stdout, r)
			}
			line := fmt.Sprintf("base restaurée depuis %s (schéma %d", r.Restored, r.Schema)
			if r.Migrated {
				line += fmt.Sprintf(", mis à jour vers %d", len(migrations))
			}
			printHuman(a.stdout, line+")")
			if r.Backup != nil {
				printHuman(a.stdout, "copie de la base d'avant : "+*r.Backup)
			}
			return nil
		},
	}
}
