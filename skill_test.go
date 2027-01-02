package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// skillPath is the agent skill that documents the CLI (#102).
const skillPath = "skills/bsms/SKILL.md"

// shellWords splits a command line like a shell: quotes group words, a word
// starting with # begins a comment.
func shellWords(line string) []string {
	var words []string
	var cur strings.Builder
	in, quote, started := false, rune(0), false
	for _, r := range line {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, started = r, true
		case r == ' ' || r == '\t':
			if started {
				words = append(words, cur.String())
				cur.Reset()
				started = false
			}
		case r == '#' && !started:
			in = true
		default:
			cur.WriteRune(r)
			started = true
		}
		if in {
			break
		}
	}
	if started {
		words = append(words, cur.String())
	}
	return words
}

// skillCommands returns every bsms command line of the skill: lines of code
// blocks and inline code spans, from the word bsms onwards.
func skillCommands(doc string) []string {
	var cmds []string
	add := func(s string) {
		for _, part := range strings.Split(s, "|") {
			part = strings.TrimSpace(part)
			if strings.HasPrefix(part, "bsms ") {
				cmds = append(cmds, part)
			}
		}
	}
	inBlock := false
	for _, line := range strings.Split(doc, "\n") {
		if strings.HasPrefix(line, "```") {
			inBlock = !inBlock
			continue
		}
		if inBlock {
			add(line)
			continue
		}
		for _, m := range regexp.MustCompile("`([^`]+)`").FindAllStringSubmatch(line, -1) {
			add(m[1])
		}
	}
	return cmds
}

func hasFlag(cmd *cobra.Command, name string) bool {
	return cmd.Flags().Lookup(name) != nil || cmd.InheritedFlags().Lookup(name) != nil
}

// The skill only names commands and flags that exist: renaming or removing
// one without updating SKILL.md fails here (#102).
func TestSkillMatchesCLI(t *testing.T) {
	b, err := os.ReadFile(skillPath)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(b)
	root := newRootCmd(nil, nil, t.TempDir(), &options{}, strings.NewReader(""), io.Discard, io.Discard)
	cmds := skillCommands(doc)
	if len(cmds) < 20 {
		t.Fatalf("seulement %d commandes trouvées dans %s", len(cmds), skillPath)
	}
	for _, line := range cmds {
		words := shellWords(line)[1:]
		var path []string
		for _, w := range words {
			if strings.HasPrefix(w, "-") || strings.ContainsAny(w, "<[") {
				break
			}
			path = append(path, w)
		}
		cmd, rest, err := root.Find(path)
		if err != nil || cmd == root || (len(rest) > 0 && cmd.HasSubCommands()) {
			t.Errorf("%s : commande inconnue dans %q", skillPath, line)
			continue
		}
		for _, w := range words {
			if !strings.HasPrefix(w, "--") || w == "--" {
				continue
			}
			name, _, _ := strings.Cut(strings.TrimPrefix(w, "--"), "=")
			if !hasFlag(cmd, name) {
				t.Errorf("%s : option --%s inconnue de %q", skillPath, name, cmd.CommandPath())
			}
		}
	}
	// Flags named alone in the prose exist on at least one command.
	var known func(c *cobra.Command, name string) bool
	known = func(c *cobra.Command, name string) bool {
		if hasFlag(c, name) {
			return true
		}
		for _, s := range c.Commands() {
			if known(s, name) {
				return true
			}
		}
		return false
	}
	for _, m := range regexp.MustCompile("`--([a-z][a-z-]*)`").FindAllStringSubmatch(doc, -1) {
		if !known(root, m[1]) {
			t.Errorf("%s : option --%s inconnue de la CLI", skillPath, m[1])
		}
	}
}

// bsms skill install writes the embedded skill in the agents' folders, then
// reports it up to date; a changed copy is replaced.
func TestSkillInstall(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	out, _, code := runCLI(t, &fakePhone{}, nil, "skill", "install")
	if code != 0 || strings.Count(out, "installée") != 2 {
		t.Fatalf("install : code %d, %q", code, out)
	}
	for _, d := range []string{".agents/skills", ".claude/skills"} {
		b, err := os.ReadFile(home + "/" + d + "/bsms/SKILL.md")
		if err != nil || string(b) != string(skillFile()) || !strings.Contains(string(b), "  bsms-version: \"dev\"") {
			t.Errorf("%s : %v", d, err)
		}
	}
	// The Rill project comes with the skill; a new version replaces its
	// models but keeps the .env of the agent and Rill's tmp/.
	rill := home + "/.claude/skills/bsms/rill"
	for _, f := range []string{"rill.yaml", "connectors/duckdb.yaml", "models/messages.sql", "dashboards/activite.yaml"} {
		if _, err := os.Stat(rill + "/" + f); err != nil {
			t.Error(err)
		}
	}
	os.WriteFile(rill+"/.env", []byte("bsms_db=\"/x.db\"\n"), 0o600)
	os.MkdirAll(rill+"/tmp", 0o755)
	os.WriteFile(rill+"/models/ancien.sql", []byte("SELECT 1"), 0o644)
	claude := home + "/.claude/skills/bsms/SKILL.md"
	os.WriteFile(claude, []byte("---\nname: bsms\nmetadata:\n  bsms-version: \"v0.32.0\"\n  bsms-commit: \"a1b2c3d\"\n---\n"), 0o644)
	out, _, _ = runCLI(t, &fakePhone{}, nil, "skill", "install", "--json")
	var got struct{ Installed []skillInstall }
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got.Installed) != 2 ||
		got.Installed[0].Status != "unchanged" || got.Installed[1] != (skillInstall{claude, "updated", "v0.32.0 (a1b2c3d)", "dev"}) {
		t.Errorf("réinstallation : %v %q", err, out)
	}
	if _, err := os.Stat(rill + "/models/ancien.sql"); err == nil {
		t.Error("ancien modèle Rill conservé")
	}
	for _, f := range []string{".env", "tmp", "models/messages.sql"} {
		if _, err := os.Stat(rill + "/" + f); err != nil {
			t.Error(err)
		}
	}
	other := t.TempDir()
	if _, _, code := runCLI(t, &fakePhone{}, nil, "skill", "install", "--dir", other); code != 0 {
		t.Errorf("--dir : code %d", code)
	}
	if _, err := os.Stat(other + "/bsms/SKILL.md"); err != nil {
		t.Error(err)
	}
	// update: only where the skill is installed.
	empty := t.TempDir()
	out, _, code = runCLI(t, &fakePhone{}, nil, "skill", "update", "--dir", empty, "--dir", home+"/.agents/skills", "--json")
	if m := decode(t, out); code != 0 || len(m["installed"].([]any)) != 1 {
		t.Errorf("update : code %d, %v", code, m)
	}
	if _, err := os.Stat(empty + "/bsms"); err == nil {
		t.Error("update a créé une skill absente")
	}
	// status: up to date, then outdated after a change (as after an upgrade).
	if out, _, code := runCLI(t, &fakePhone{}, nil, "skill", "status"); code != 0 || strings.Count(out, "à jour") != 2 {
		t.Errorf("status : code %d, %q", code, out)
	}
	os.WriteFile(claude, []byte("ancienne"), 0o644)
	out, _, code = runCLI(t, &fakePhone{}, nil, "skill", "status", "--json")
	if m := decode(t, out); code != 1 || m["up_to_date"] != false || !strings.Contains(fmt.Sprint(m["skills"]), "outdated") {
		t.Errorf("status périmée : code %d, %v", code, m)
	}
	if _, stderr, code := runCLI(t, &fakePhone{}, nil, "skill", "status", "--dir", t.TempDir()); code != 1 || !strings.Contains(stderr, "bsms skill install") {
		t.Errorf("status absente : code %d, %q", code, stderr)
	}
	if out, _, _ := runCLI(t, &fakePhone{}, nil, "skill", "show"); out != string(skillFile()) {
		t.Error("show : contenu différent de la skill embarquée")
	}
}

// After an upgrade, any bsms command replaces an outdated skill, but never
// creates one nor runs during the completion.
func TestRefreshSkills(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	agents := home + "/.agents/skills/bsms/SKILL.md"
	os.MkdirAll(home+"/.agents/skills/bsms", 0o755)
	os.WriteFile(agents, []byte("ancienne"), 0o644)
	var stderr strings.Builder
	refreshSkills([]string{"__complete", "send", ""}, &stderr)
	if b, _ := os.ReadFile(agents); string(b) != "ancienne" || stderr.Len() > 0 {
		t.Error("complétion : la skill ne doit pas bouger")
	}
	refreshSkills([]string{"--json", "queue", "list"}, &stderr)
	if b, _ := os.ReadFile(agents); string(b) != string(skillFile()) || !strings.Contains(stderr.String(), "mise à jour, version inconnue → dev : ") {
		t.Errorf("skill non mise à jour : %q", stderr.String())
	}
	if _, err := os.Stat(home + "/.claude/skills/bsms"); err == nil {
		t.Error("une skill absente a été créée")
	}
	stderr.Reset()
	refreshSkills(nil, &stderr)
	if stderr.Len() > 0 {
		t.Errorf("skill à jour : %q", stderr.String())
	}
}
