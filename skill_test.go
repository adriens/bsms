package main

import (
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
