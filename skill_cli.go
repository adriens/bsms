package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/spf13/cobra"
)

// skillName is the folder of the skill inside a skills folder.
const skillName = "bsms"

// skillDirs are the personal skills folders read by the agents: the shared
// one (Copilot CLI, Codex, Gemini CLI, Antigravity) and Claude Code's.
var skillDirs = []string{".agents/skills", ".claude/skills"}

// skillInstall is one SKILL.md written by bsms skill install.
type skillInstall struct {
	Path     string `json:"path"`
	Status   string `json:"status"`             // created, updated, unchanged
	Previous string `json:"previous,omitempty"` // version replaced, when updated
	Version  string `json:"version"`            // version written
}

// skillState is a SKILL.md as bsms skill status sees it.
type skillState struct {
	Path    string `json:"path"`
	Status  string `json:"status"`            // up_to_date, outdated, missing
	Version string `json:"version,omitempty"` // of the installed copy
}

// skillMeta reads the version and commit that bsms writes in the front
// matter of the skills it installs.
var skillMeta = regexp.MustCompile(`(?m)^  bsms-(version|commit): "([^"\n]*)"$`)

// skillBuild labels this binary: "v0.33.0 (a1b2c3d)", or "dev".
func skillBuild() string {
	b := currentBuild()
	label := versionLabel(b.Version)
	if b.Commit != "" {
		label += " (" + b.Commit + ")"
	}
	return label
}

// skillFile is the skill as installed: the embedded one, with this binary's
// version and commit in the standard metadata of its front matter, so that
// an update can tell which version it replaces.
func skillFile() []byte {
	b := currentBuild()
	meta := fmt.Sprintf("metadata:\n  bsms-version: %q\n  bsms-commit: %q\n", versionLabel(b.Version), b.Commit)
	end := bytes.Index(skillMD[4:], []byte("\n---\n"))
	if !bytes.HasPrefix(skillMD, []byte("---\n")) || end < 0 {
		return skillMD
	}
	end += 4 + 1
	return append(append(append([]byte{}, skillMD[:end]...), meta...), skillMD[end:]...)
}

// skillVersionOf labels an installed copy like skillBuild, or says that it
// predates the marker.
func skillVersionOf(b []byte) string {
	var v, c string
	for _, m := range skillMeta.FindAllSubmatch(b, -1) {
		if string(m[1]) == "version" {
			v = string(m[2])
		} else {
			c = string(m[2])
		}
	}
	switch {
	case v == "":
		return "version inconnue"
	case c == "":
		return v
	}
	return v + " (" + c + ")"
}

// defaultSkillDirs are the personal skills folders, or those of --dir.
func defaultSkillDirs(dirs []string) ([]string, error) {
	if len(dirs) > 0 {
		return dirs, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("dossier personnel introuvable : %w ; indiquer --dir", err)
	}
	for _, d := range skillDirs {
		dirs = append(dirs, filepath.Join(home, d))
	}
	return dirs, nil
}

func newSkillCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "skill",
		Short: "Installe la skill bsms pour les agents IA (Claude Code, Copilot CLI, Codex, Gemini…)",
		Long: "La skill apprend à un agent IA à utiliser bsms : commandes en --json, codes de sortie,\n" +
			"et règles de prudence. Elle est embarquée dans bsms, à la version de ce binaire.",
		Args: cobra.ArbitraryArgs,
		RunE: helpOrUsage(a.opts, a.stderr),
	}
	cmd.AddCommand(newSkillInstallCmd(a), newSkillUpdateCmd(a), newSkillStatusCmd(a), newSkillShowCmd(a))
	return cmd
}

func newSkillInstallCmd(a *app) *cobra.Command {
	var dirs []string
	cmd := &cobra.Command{
		Use:   "install",
		Short: "Copie la skill dans les dossiers de skills des agents",
		Long: "Écrit <dossier>/bsms/SKILL.md dans chaque dossier de skills personnel :\n" +
			"  ~/.agents/skills  lu par GitHub Copilot CLI, OpenAI Codex, Gemini CLI, Antigravity\n" +
			"  ~/.claude/skills  lu par Claude Code\n" +
			"Relancer la commande après une mise à jour de bsms met la skill à jour.",
		Example: "  bsms skill install\n  bsms skill install --dir ~/.gemini/skills\n  bsms skill install --json",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(*cobra.Command, []string) error {
			dirs, err := defaultSkillDirs(dirs)
			if err != nil {
				return err
			}
			var done []skillInstall
			for _, d := range dirs {
				r, err := installSkill(d)
				if err != nil {
					return err
				}
				done = append(done, r)
			}
			if a.opts.json {
				return printJSON(a.stdout, map[string]any{"installed": done})
			}
			printSkillInstalls(a.stdout, done)
			_, err = fmt.Fprintf(a.stdout, "Skill bsms %s prête : relancer l'agent pour qu'il la charge.\n", skillBuild())
			return err
		},
	}
	cmd.Flags().StringArrayVar(&dirs, "dir", nil, "dossier de skills où installer (répétable), à la place de ~/.agents/skills et ~/.claude/skills")
	return cmd
}

func newSkillUpdateCmd(a *app) *cobra.Command {
	var dirs []string
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Met à jour les skills déjà installées, sans en créer",
		Long: "Comme install, mais seulement là où la skill est déjà installée : un dossier sans skill\n" +
			"reste intact. bsms le fait aussi seul au premier lancement après une mise à jour.",
		Example: "  bsms skill update",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(*cobra.Command, []string) error {
			dirs, err := defaultSkillDirs(dirs)
			if err != nil {
				return err
			}
			done := []skillInstall{}
			for _, d := range dirs {
				st, err := skillStatus(d)
				if err != nil {
					return err
				}
				if st.Status == "missing" {
					continue
				}
				r, err := installSkill(d)
				if err != nil {
					return err
				}
				done = append(done, r)
			}
			if a.opts.json {
				return printJSON(a.stdout, map[string]any{"installed": done})
			}
			printSkillInstalls(a.stdout, done)
			if len(done) == 0 {
				_, err = fmt.Fprintln(a.stdout, "Aucune skill bsms installée : rien à mettre à jour (bsms skill install pour l'installer).")
			}
			return err
		},
	}
	cmd.Flags().StringArrayVar(&dirs, "dir", nil, "dossier de skills à mettre à jour (répétable), à la place de ~/.agents/skills et ~/.claude/skills")
	return cmd
}

func newSkillStatusCmd(a *app) *cobra.Command {
	var dirs []string
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Dit si la skill installée est à jour, par exemple après une mise à jour de bsms",
		Long: "Compare chaque SKILL.md installé à la skill de ce binaire. Code de sortie 0 si toutes\n" +
			"les copies présentes sont à jour, 1 si l'une est périmée ou si aucune n'est installée.",
		Example: "  bsms skill status\n  bsms skill status --json",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(*cobra.Command, []string) error {
			dirs, err := defaultSkillDirs(dirs)
			if err != nil {
				return err
			}
			var states []skillState
			outdated, present := false, false
			for _, d := range dirs {
				st, err := skillStatus(d)
				if err != nil {
					return err
				}
				outdated = outdated || st.Status == "outdated"
				present = present || st.Status != "missing"
				states = append(states, st)
			}
			var fail string
			switch {
			case outdated:
				fail = "skill périmée : lancer bsms skill install pour la mettre à jour"
			case !present:
				fail = "skill absente : lancer bsms skill install"
			}
			if a.opts.json {
				doc := map[string]any{"version": skillBuild(), "up_to_date": fail == "", "skills": states}
				if fail != "" {
					return inputError{[]string{fail}, doc}
				}
				return printJSON(a.stdout, doc)
			}
			labels := map[string]string{"up_to_date": "à jour", "outdated": "périmée", "missing": "absente"}
			for _, st := range states {
				switch st.Status {
				case "outdated":
					fmt.Fprintf(a.stdout, "%-8s %s (%s ; ce bsms : %s)\n", labels[st.Status], st.Path, st.Version, skillBuild())
				case "up_to_date":
					fmt.Fprintf(a.stdout, "%-8s %s (%s)\n", labels[st.Status], st.Path, st.Version)
				default:
					fmt.Fprintf(a.stdout, "%-8s %s\n", labels[st.Status], st.Path)
				}
			}
			if fail != "" {
				return errors.New(fail)
			}
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&dirs, "dir", nil, "dossier de skills à vérifier (répétable), à la place de ~/.agents/skills et ~/.claude/skills")
	return cmd
}

// skillStatus compares dir/bsms/SKILL.md with the embedded skill.
func skillStatus(dir string) (skillState, error) {
	path := filepath.Join(dir, skillName, "SKILL.md")
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return skillState{Path: path, Status: "missing"}, nil
	case err != nil:
		return skillState{Path: path}, fmt.Errorf("lecture de %s : %w", path, err)
	case bytes.Equal(b, skillFile()):
		return skillState{path, "up_to_date", skillVersionOf(b)}, nil
	}
	return skillState{path, "outdated", skillVersionOf(b)}, nil
}

func newSkillShowCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:     "show",
		Short:   "Affiche la skill (SKILL.md) sur la sortie standard",
		Example: "  bsms skill show\n  bsms skill show > SKILL.md",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(*cobra.Command, []string) error {
			_, err := a.stdout.Write(skillFile())
			return err
		},
	}
}

// installSkill writes dir/bsms/SKILL.md, atomically, unless it already holds
// this very skill, and the Rill project next to it (writeSkillRill).
func installSkill(dir string) (skillInstall, error) {
	path := filepath.Join(dir, skillName, "SKILL.md")
	file := skillFile()
	r := skillInstall{Path: path, Status: "created", Version: skillBuild()}
	if err := writeSkillRill(filepath.Join(dir, skillName, "rill")); err != nil {
		return r, err
	}
	old, err := os.ReadFile(path)
	switch {
	case err == nil && bytes.Equal(old, file):
		r.Status = "unchanged"
		return r, nil
	case err == nil:
		r.Status, r.Previous = "updated", skillVersionOf(old)
	case !errors.Is(err, fs.ErrNotExist):
		return r, fmt.Errorf("lecture de %s : %w", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return r, fmt.Errorf("création de %s : %w", filepath.Dir(path), err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".SKILL.md.*")
	if err != nil {
		return r, fmt.Errorf("écriture dans %s : %w", filepath.Dir(path), err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(file); err != nil {
		tmp.Close()
		return r, fmt.Errorf("écriture de %s : %w", path, err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return r, err
	}
	if err := tmp.Close(); err != nil {
		return r, fmt.Errorf("écriture de %s : %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return r, fmt.Errorf("écriture de %s : %w", path, err)
	}
	return r, nil
}

// refreshSkills updates the skills already installed in the personal folders
// when they differ from the embedded one, as on the first run after an
// upgrade, whatever the package (brew, deb, rpm, AUR, Nix): no package hook
// may write in the user's home. It creates nothing, fails silently, and
// leaves the completion (Tab) and the skill commands alone.
func refreshSkills(args []string, stderr io.Writer) {
	for _, a := range args {
		if a == "" || a[0] == '-' {
			continue
		}
		switch a {
		case "skill", "completion", cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd:
			return
		}
		break
	}
	dirs, err := defaultSkillDirs(nil)
	if err != nil {
		return
	}
	for _, d := range dirs {
		if st, err := skillStatus(d); err != nil || st.Status != "outdated" {
			continue
		}
		if r, err := installSkill(d); err == nil {
			fmt.Fprintf(stderr, "bsms: skill bsms mise à jour, %s → %s : %s\n", r.Previous, r.Version, r.Path)
		}
	}
}

// printSkillInstalls lists the copies written by install or update, with the
// version replaced.
func printSkillInstalls(w io.Writer, done []skillInstall) {
	labels := map[string]string{"created": "installée", "updated": "mise à jour", "unchanged": "déjà à jour"}
	for _, r := range done {
		if r.Status == "updated" {
			fmt.Fprintf(w, "%-12s %s (%s → %s)\n", labels[r.Status], r.Path, r.Previous, r.Version)
			continue
		}
		fmt.Fprintf(w, "%-12s %s\n", labels[r.Status], r.Path)
	}
}

// writeSkillRill writes the Rill project of the skill in dir, replacing the
// files of a previous version; the .env written by the agent and Rill's own
// data (tmp/) are kept.
func writeSkillRill(dir string) error {
	const root = "skills/bsms/rill"
	for _, sub := range []string{"connectors", "models", "metrics", "dashboards"} {
		if err := os.RemoveAll(filepath.Join(dir, sub)); err != nil {
			return fmt.Errorf("projet Rill : %w", err)
		}
	}
	err := fs.WalkDir(skillRillFS, root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		dest := filepath.Join(dir, strings.TrimPrefix(path, root))
		if d.IsDir() {
			return os.MkdirAll(dest, 0o755)
		}
		b, err := skillRillFS.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dest, b, 0o644)
	})
	if err != nil {
		return fmt.Errorf("projet Rill : %w", err)
	}
	return nil
}
