package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteRillProject(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"models/ancien.sql", "tmp/garde"} {
		os.MkdirAll(filepath.Join(dir, filepath.Dir(f)), 0o700)
		os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o600)
	}
	if err := writeRillProject(dir, "/base/bsms.db", "Pacific/Noumea"); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"rill.yaml", "connectors/duckdb.yaml", "models/messages.sql", "metrics/messages.yaml", "dashboards/activite.yaml", "tmp/garde"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("%s absent : %v", f, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "models/ancien.sql")); !os.IsNotExist(err) {
		t.Error("modèle d'une version précédente gardé")
	}
	env, _ := os.ReadFile(filepath.Join(dir, ".env"))
	for _, want := range []string{`bsms_db="/base/bsms.db"`, `bsms_tz="Pacific/Noumea"`} {
		if !strings.Contains(string(env), want) {
			t.Errorf(".env sans %s :\n%s", want, env)
		}
	}
	if err := writeRillProject(dir, "/base/l'autre.db", "UTC"); err == nil {
		t.Error("chemin avec apostrophe accepté : il casserait le SQL des modèles")
	}
}

func TestRillMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, stderr, code := runCLI(t, &fakePhone{}, nil, "rill")
	if code != 1 || !strings.Contains(stderr, rillInstall) {
		t.Errorf("code %d, stderr %q : attendu 1 et %q", code, stderr, rillInstall)
	}
}
