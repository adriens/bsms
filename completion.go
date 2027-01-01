package main

import (
	"fmt"

	"github.com/spf13/cobra"
)

// completionShort and completionLong replace cobra's English help: the
// completion comes from the shell, not the terminal (kitty, Ghostty…).
var completionShort = map[string]string{
	"bash":       "Script d'autocomplétion pour bash",
	"zsh":        "Script d'autocomplétion pour zsh",
	"fish":       "Script d'autocomplétion pour fish",
	"powershell": "Script d'autocomplétion pour PowerShell",
	"nushell":    "Script d'autocomplétion pour nushell",
}

var completionLong = map[string]string{
	"bash": `Écrit le script d'autocomplétion pour bash (paquet bash-completion requis).

Pour chaque nouveau terminal (une seule fois, sans sudo) :

  mkdir -p ~/.local/share/bash-completion/completions
  bsms completion bash > ~/.local/share/bash-completion/completions/bsms

Ou, dans ~/.bashrc : source <(bsms completion bash)
Puis ouvre un nouveau terminal.`,
	"zsh": `Écrit le script d'autocomplétion pour zsh.

Ajoute à la fin de ~/.zshrc :

  autoload -U compinit && compinit   # inutile avec Oh My Zsh
  source <(bsms completion zsh)

Puis ouvre un nouveau terminal (ou tape exec zsh).

Installé avec Homebrew : remplace la ligne source par, avant compinit,
  FPATH="$(brew --prefix)/share/zsh/site-functions:$FPATH"`,
	"fish": `Écrit le script d'autocomplétion pour fish.

Une seule fois :

  bsms completion fish > ~/.config/fish/completions/bsms.fish

Puis ouvre un nouveau terminal.`,
	"powershell": `Écrit le script d'autocomplétion pour PowerShell.

Ajoute à ton profil ($PROFILE) :

  bsms completion powershell | Out-String | Invoke-Expression`,
	"nushell": `Écrit le script d'autocomplétion pour nushell.

Une seule fois :

  mkdir ($nu.data-dir | path join "vendor/autoload")
  bsms completion nushell | save -f ($nu.data-dir | path join "vendor/autoload/bsms.nu")

Puis ouvre un nouveau terminal.`,
}

const completionHelp = `Active l'autocomplétion de bsms : Tab complète les commandes, les options, et les
alias de contacts et de groupes (send, contact, group…).

L'autocomplétion vient du shell, pas du terminal : elle marche pareil dans kitty,
Ghostty ou tout autre terminal. Ton shell : echo $SHELL

zsh, à la fin de ~/.zshrc :
  autoload -U compinit && compinit   # inutile avec Oh My Zsh
  source <(bsms completion zsh)

bash, à la fin de ~/.bashrc (paquet bash-completion requis) :
  source <(bsms completion bash)

fish, une seule fois :
  bsms completion fish > ~/.config/fish/completions/bsms.fish

Puis ouvre un nouveau terminal. nushell, PowerShell et variantes :
bsms completion <shell> --help.

Installé avec Homebrew ? Le script est déjà en place ; pour zsh, il suffit
d'ajouter avant compinit dans ~/.zshrc :
  FPATH="$(brew --prefix)/share/zsh/site-functions:$FPATH"`

// nushellCompletion is adapted from charm.land/fang (MIT), which only adds
// it to cobra's default completion command, replaced here.
const nushellCompletion = `# nushell completion for %[1]s

$env.config.completions.external.enable = true
$env.config.completions.external.completer = (do {
  let previous = $env.config.completions.external.completer
  {|spans|
    if ($spans.0 | path basename) != "%[1]s" {
      if $previous != null { do $previous $spans }
    } else {
      let lines = run-external $spans.0 "%[2]s" ...($spans | skip 1) | complete | get stdout | lines
      if ($lines | is-empty) { null } else {
        let directive = $lines | last | str substring 1.. | into int
        let comps = $lines | drop 1 | where $it != "" and not ($it | str starts-with "_activeHelp_") | each {|line|
          let parts = $line | split row -n 2 "\t"
          {value: $parts.0, description: ($parts | skip 1 | str join)}
        }
        if ($directive bit-and 1) != 0 or (($comps | is-empty) and ($directive bit-and 4) == 0) { null } else { $comps }
      }
    }
  }
})
`

// addCompletionCmd builds cobra's completion command with a French help
// and a nushell sub-command.
func addCompletionCmd(root *cobra.Command) {
	root.InitDefaultCompletionCmd()
	for _, c := range root.Commands() {
		if c.Name() != "completion" {
			continue
		}
		c.Short = "Active l'autocomplétion (Tab) dans ton shell"
		c.Long = completionHelp
		c.Example = "  source <(bsms completion zsh)\n  bsms completion zsh --help"
		c.AddCommand(&cobra.Command{
			Use:               "nushell",
			Args:              cobra.NoArgs,
			ValidArgsFunction: cobra.NoFileCompletions,
			RunE: func(cmd *cobra.Command, _ []string) error {
				_, err := fmt.Fprintf(cmd.OutOrStdout(), nushellCompletion, root.Name(), cobra.ShellCompRequestCmd)
				return err
			},
		})
		for _, sh := range c.Commands() {
			if s, ok := completionShort[sh.Name()]; ok {
				sh.Short, sh.Long = s, completionLong[sh.Name()]
			}
		}
	}
}
