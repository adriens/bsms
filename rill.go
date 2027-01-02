package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

// rillFS is the Rill project over the reporting views (report/rill): models,
// metrics views and dashboard. Its tmp/ and .env stay out.
//
//go:embed report/rill/rill.yaml report/rill/connectors report/rill/models report/rill/metrics report/rill/dashboards
var rillFS embed.FS

// rillInstall is the hint given when Rill is missing.
const rillInstall = "brew install rilldata/tap/rill"

// rillProject is the project written by bsms rill.
type rillProject struct {
	Dir  string `json:"dir"`
	DB   string `json:"db"`
	TZ   string `json:"tz"`
	Rill string `json:"rill"` // rill binary started
	URL  string `json:"url"`
}

// rillDir is $XDG_DATA_HOME/bsms/rill, by default ~/.local/share/bsms/rill.
func rillDir() (string, error) {
	d, err := backupDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(d), "rill"), nil
}

// writeRillProject writes the embedded project in dir, replacing the files
// of a previous version, and its .env: the database read and the time zone
// of the local hours and weekdays. Rill's own data (tmp/) is kept.
func writeRillProject(dir, db, tz string) error {
	if strings.ContainsAny(db, "'\"\n") {
		return fmt.Errorf("chemin de base non pris en charge par Rill : %s", db)
	}
	const root = "report/rill"
	for _, sub := range []string{"connectors", "models", "metrics", "dashboards"} {
		if err := os.RemoveAll(filepath.Join(dir, sub)); err != nil {
			return err
		}
	}
	err := fs.WalkDir(rillFS, root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		dest := filepath.Join(dir, strings.TrimPrefix(path, root))
		if d.IsDir() {
			return os.MkdirAll(dest, 0o700)
		}
		b, err := rillFS.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dest, b, 0o600)
	})
	if err != nil {
		return fmt.Errorf("projet Rill : %w", err)
	}
	env := fmt.Sprintf("# Écrit par bsms rill : réécrit à chaque lancement.\nbsms_db=\"%s\"\nbsms_tz=\"%s\"\n", db, tz)
	return os.WriteFile(filepath.Join(dir, ".env"), []byte(env), 0o600)
}

func newRillCmd(a *app) *cobra.Command {
	var noOpen bool
	cmd := &cobra.Command{
		Use:   "rill",
		Short: "Ouvre les tableaux de bord de l'historique dans Rill (reporting)",
		Long: "Écrit le projet Rill de bsms dans ~/.local/share/bsms/rill ($XDG_DATA_HOME/bsms/rill) puis\n" +
			"lance rill start : tableau de bord « activité », explorations (SMS, journal, réseau, mesh,\n" +
			"contacts) et serveur MCP pour les agents IA sur http://localhost:9009/mcp.\n\n" +
			"Rill copie les vues de reporting de la base (lecture seule, sans gêner bsms) dans sa propre\n" +
			"base DuckDB et les relit chaque minute tant qu'il tourne. Arrêt : Ctrl+C.\n" +
			"Rill n'est pas fourni avec bsms : " + rillInstall + ".",
		Example: "  bsms rill\n" +
			"  bsms rill --no-open   # sans ouvrir le navigateur (agent, serveur)",
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			bin, err := exec.LookPath("rill")
			if err != nil {
				return fmt.Errorf("Rill absent : l'installer avec %s", rillInstall)
			}
			st, err := a.openStore(false)
			if errors.Is(err, errNoStore) {
				return errors.New("base absente : rien à analyser")
			}
			if err != nil {
				return err
			}
			a.announceUpgrade(st)
			db := st.path
			st.Close()
			dir, err := rillDir()
			if err != nil {
				return err
			}
			p := rillProject{Dir: dir, DB: db, TZ: cmpOr(localZone(), "UTC"), Rill: bin, URL: "http://localhost:9009"}
			if err := writeRillProject(p.Dir, p.DB, p.TZ); err != nil {
				return err
			}
			if a.opts.json {
				if err := printJSON(a.stdout, p); err != nil {
					return err
				}
			} else {
				printHuman(a.stdout, fmt.Sprintf("projet Rill : %s\nRill : %s (Ctrl+C pour arrêter)", p.Dir, p.URL))
			}
			return runRill(cmd.Context(), a, bin, p.Dir, noOpen)
		},
	}
	cmd.Flags().BoolVar(&noOpen, "no-open", false, "n'ouvre pas le navigateur")
	return cmd
}

// runRill runs rill start on the project until it stops. Its logs go to
// stderr, keeping stdout for the JSON of bsms.
func runRill(ctx context.Context, a *app, bin, dir string, noOpen bool) error {
	args := []string{"start", "--pull-env=false"}
	if noOpen {
		args = append(args, "--no-open")
	}
	c := exec.CommandContext(ctx, bin, append(args, dir)...)
	// Without it, DuckDB looks for AWS credentials on the cloud metadata
	// address at each model and Rill spends about 16 s on each one.
	c.Env = append(os.Environ(), "AWS_EC2_METADATA_DISABLED=true")
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, a.stderr, a.stderr
	if err := c.Run(); err != nil && ctx.Err() == nil {
		return fmt.Errorf("rill start : %w", err)
	}
	return nil
}
