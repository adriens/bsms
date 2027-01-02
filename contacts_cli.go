package main

import (
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"
)

func newContactCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "contact",
		Short: "Gère le carnet d'adresses (add, list, show, edit, rm, import)",
		Long: "Gère le carnet d'adresses : un alias (ex. rastadidi) désigne un numéro, utilisable\n" +
			"comme destinataire de bsms send. Les alias ne tiennent pas compte de la casse et\n" +
			"partagent leur espace de noms avec les groupes (voir bsms group).\n" +
			"Les numéros locaux sont convertis avec l'indicatif réglé par bsms config set country.",
		Example: `  bsms contact add rastadidi +687000001 --display-name "Rastadidi"
  bsms contact list
  bsms send rastadidi "Bonjour"`,
		Args: cobra.ArbitraryArgs,
		RunE: helpOrUsage(a.opts, a.stderr),
	}
	cmd.AddCommand(newContactAddCmd(a), newContactListCmd(a), newContactShowCmd(a), newContactEditCmd(a),
		newContactRmCmd(a), newContactImportCmd(a), newContactConsoleCmd(a))
	return cmd
}

// newContactConsoleCmd opens bsms console on the contacts view (research.md R9).
func newContactConsoleCmd(a *app) *cobra.Command {
	var demo bool
	cmd := &cobra.Command{
		Use:     "console",
		Aliases: []string{"tui"},
		Short:   "Édite le carnet et les groupes dans la console plein écran",
		Long: "Ouvre bsms console sur l'onglet contacts : parcourir et filtrer le carnet (/),\n" +
			"voir la fiche d'un contact (Entrée), l'ajouter (a) ou le modifier (e) dans un\n" +
			"formulaire validé à la frappe (Ctrl-S enregistre, Échap annule), marquer ou lever\n" +
			"le refus des SMS (x), le supprimer (Suppr). L'onglet 5 gère les groupes et leurs membres.\n" +
			"Les onglets 1 à 3 de la file restent accessibles. Demande un terminal ; hors terminal,\n" +
			"utilise bsms contact add, edit, rm, list et bsms group.",
		Example:     "  bsms contact console\n  BSMS_DB=/srv/bsms/bsms.db bsms contact tui",
		Args:        usageArgs(cobra.NoArgs),
		Annotations: map[string]string{stepTimeout: "true"},
		RunE: func(cmd *cobra.Command, _ []string) error {
			switch {
			case a.opts.verbose:
				return usagef("--verbose n'est pas disponible avec bsms contact console : la trace brouillerait l'écran")
			case a.opts.json || !tuiTerminal(a.stdin, a.stdout):
				return usagef("bsms contact console demande un terminal interactif : utilise bsms contact add, edit, rm, list et bsms group")
			}
			return a.consoleStore(demo, func(st *store) error { return a.runTUI(cmd.Context(), st, viewContacts) })
		},
	}
	cmd.Flags().BoolVar(&demo, "demo", false, "ouvre la base de démo (bsms demo) au lieu de BSMS_DB")
	return cmd
}

// printWarnings writes the warnings on stderr, unless --json is set.
func (a *app) printWarnings(warnings ...string) {
	if a.opts.json {
		return
	}
	for _, w := range warnings {
		if w != "" {
			printHuman(a.stderr, humanStyles(a.stderr).warning.Render("avertissement : "+w))
		}
	}
}

// printContact reports a contact added or changed.
func (a *app) printContact(c contact, warning, verb string) error {
	if a.opts.json {
		out := map[string]any{"contact": c}
		if warning != "" {
			out["warnings"] = []string{warning}
		}
		return printJSON(a.stdout, out)
	}
	a.printWarnings(warning)
	who := contactRecipient(c).labelOrNumber()
	if d := a.show(); d.masked {
		who = d.recipient(contactRecipient(c))
	}
	printHuman(a.stdout, humanStyles(a.stdout).success.Render(
		fmt.Sprintf("contact %s %s : %s", c.Alias, verb, who)))
	return nil
}

// labelOrNumber shows "Name (+number)", or the number alone without name.
func (r recipient) labelOrNumber() string {
	if r.Name != nil {
		return *r.Name + " (" + r.Number + ")"
	}
	return r.Number
}

// contactTextFlags are the optional text fields of contact add and edit.
var contactTextFlags = []struct {
	name, usage string
	field       func(*contactInput) **string
}{
	{"display-name", "nom affiché (100 caractères au plus ; par défaut « prénom nom », sinon l'alias)",
		func(in *contactInput) **string { return &in.DisplayName }},
	{"first-name", "prénom (100 caractères au plus)", func(in *contactInput) **string { return &in.FirstName }},
	{"last-name", "nom de famille (100 caractères au plus)", func(in *contactInput) **string { return &in.LastName }},
	{"client-id", "identifiant client, unique (64 caractères au plus, ex. CRM-0001)",
		func(in *contactInput) **string { return &in.ClientID }},
	{"email", "adresse e-mail (ex. jeanne@example.nc)", func(in *contactInput) **string { return &in.Email }},
	{"organization", "organisation (100 caractères au plus)", func(in *contactInput) **string { return &in.Organization }},
	{"title", "fonction (100 caractères au plus)", func(in *contactInput) **string { return &in.Title }},
	{"birthday", "anniversaire : AAAA-MM-JJ, ou --MM-JJ sans l'année (--birthday=--12-31)",
		func(in *contactInput) **string { return &in.Birthday }},
	{"language", "langue (fr, en, fr-NC…)", func(in *contactInput) **string { return &in.Language }},
	{"note", "note libre (500 caractères au plus)", func(in *contactInput) **string { return &in.Note }},
}

// addContactFlags declares the optional fields of contact add and edit;
// --name stays accepted for --display-name, hidden from the help.
func addContactFlags(cmd *cobra.Command) {
	f := cmd.Flags()
	for _, fl := range contactTextFlags {
		f.String(fl.name, "", fl.usage)
	}
	f.String("name", "", "ancien nom de --display-name")
	_ = f.MarkHidden("name")
	f.Bool("sms-opt-out", false, "le contact refuse les SMS (--sms-opt-out=false lève le refus)")
}

// readContactFlags sets in from the optional fields given on the command
// line ("" clears a field) and reports whether any was given.
func readContactFlags(cmd *cobra.Command, in *contactInput) (bool, error) {
	f := cmd.Flags()
	if f.Changed("name") && f.Changed("display-name") {
		return false, usagef("--name et --display-name désignent le même champ : garde --display-name")
	}
	changed := false
	for _, fl := range contactTextFlags {
		name := fl.name
		if name == "display-name" && f.Changed("name") {
			name = "name"
		}
		if f.Changed(name) {
			v, _ := f.GetString(name)
			*fl.field(in), changed = &v, true
		}
	}
	if f.Changed("sms-opt-out") {
		v, _ := f.GetBool("sms-opt-out")
		in.OptOut, changed = &v, true
	}
	return changed, nil
}

func newContactAddCmd(a *app) *cobra.Command {
	var groups []string
	cmd := &cobra.Command{
		Use:   "add [<alias> <numéro>]",
		Short: "Ajoute un contact (assistant interactif sans argument)",
		Example: `  bsms contact add rastadidi +687000001 --display-name "Rastadidi"
  bsms contact add jeanne +687000001 --first-name Jeanne --last-name Fictive --client-id CRM-0001 \
    --email jeanne@example.nc --birthday=--12-31 --language fr-NC
  bsms contact add paul +687000002 --group famille --group amis
  bsms contact add`,
		Args: usageArgs(func(_ *cobra.Command, args []string) error {
			if len(args) != 0 && len(args) != 2 {
				return fmt.Errorf("attendu : <alias> <numéro>, ou aucun argument pour l'assistant")
			}
			return nil
		}),
		Annotations: map[string]string{stepTimeout: "true"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				if !interactive(a.stdin, a.stderr) {
					return usagef("assistant indisponible hors terminal : bsms contact add <alias> <numéro> [--display-name N]")
				}
				return a.withStore(func(st *store) error {
					c, err := contactWizard(cmd.Context(), newPrompter(a.stdin, a.stderr), st)
					if err != nil {
						return err
					}
					return a.printContact(c, "", "ajouté")
				})
			}
			in := contactInput{Alias: &args[0], Number: &args[1]}
			if _, err := readContactFlags(cmd, &in); err != nil {
				return err
			}
			return a.withStore(func(st *store) error {
				c, warning, err := st.addContact(in, groups)
				if err != nil {
					return err
				}
				return a.printContact(c, warning, "ajouté")
			})
		},
	}
	addContactFlags(cmd)
	cmd.Flags().StringArrayVar(&groups, "group", nil, "ajoute le contact à ce groupe existant (répétable)")
	return cmd
}

func newContactListCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:     "list [fragment]",
		Short:   "Liste les contacts par alias, filtrés sur un fragment d'alias, de nom, d'organisation, de numéro ou d'identifiant client",
		Example: "  bsms contact list\n  bsms contact list rasta\n  bsms contact list --json",
		Args:    usageArgs(cobra.MaximumNArgs(1)),
		RunE: func(_ *cobra.Command, args []string) error {
			fragment := ""
			if len(args) == 1 {
				fragment = args[0]
			}
			return a.withStore(func(st *store) error {
				list, err := st.listContacts(fragment)
				if err != nil {
					return err
				}
				if a.opts.json {
					return printJSON(a.stdout, map[string]any{"contacts": list})
				}
				if len(list) == 0 {
					printHuman(a.stdout, "aucun contact")
					return nil
				}
				var rows [][]string
				for _, c := range list {
					refuses := ""
					if c.SMSOptOut {
						refuses = "oui"
					}
					rows = append(rows, []string{c.Alias, a.show().label(deref(contactRecipient(c).Name), c.Alias), a.show().number(c.Number),
						strings.Join(c.Groups, ", "), refuses})
				}
				writeTable(a.stdout, []string{"ALIAS", "NOM", "NUMÉRO", "GROUPES", "REFUS"}, rows)
				return nil
			})
		},
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// contactFields are the fields shown by contact show; empty ones are
// skipped by writeFields.
func contactFields(c contact, d display) [][2]string {
	optOut := ""
	if c.SMSOptOut {
		optOut = "oui"
		if c.SMSOptOutAt != nil {
			optOut += " (depuis le " + c.SMSOptOutAt.Local().Format("2006-01-02 15:04") + ")"
		}
	}
	return [][2]string{{"alias", c.Alias}, {"nom affiché", d.label(deref(contactRecipient(c).Name), c.Alias)},
		{"prénom", deref(c.FirstName)}, {"nom de famille", d.lastName(deref(c.LastName))}, {"numéro", d.number(c.Number)},
		{"identifiant client", d.secret(deref(c.ClientID))}, {"e-mail", d.email(deref(c.Email))},
		{"organisation", d.secret(deref(c.Organization))}, {"fonction", d.secret(deref(c.Title))},
		{"anniversaire", d.secret(deref(c.Birthday))}, {"langue", deref(c.Language)}, {"refus des SMS", optOut},
		{"note", d.secret(deref(c.Note))}, {"groupes", strings.Join(c.Groups, ", ")}}
}

func newContactShowCmd(a *app) *cobra.Command {
	var clientID string
	cmd := &cobra.Command{
		Use:   "show <alias> | --client-id <id>",
		Short: "Affiche un contact, désigné par son alias ou son identifiant client",
		Example: "  bsms contact show rastadidi\n  bsms contact show rastadidi --json\n" +
			"  bsms contact show --client-id CRM-0001",
		Args: usageArgs(func(cmd *cobra.Command, args []string) error {
			switch {
			case cmd.Flags().Changed("client-id") && len(args) > 0:
				return fmt.Errorf("précise l'alias ou --client-id, pas les deux")
			case !cmd.Flags().Changed("client-id") && len(args) != 1:
				return fmt.Errorf("attendu : <alias>, ou --client-id <id>")
			}
			return nil
		}),
		ValidArgsFunction: a.completeNames(true, false, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.withStore(func(st *store) error {
				var (
					c   contact
					err error
				)
				if cmd.Flags().Changed("client-id") {
					c, err = st.getContactByClientID(clientID)
				} else {
					c, err = st.getContact(args[0])
				}
				if err != nil {
					return err
				}
				if a.opts.json {
					return printJSON(a.stdout, map[string]any{"contact": c})
				}
				writeFields(a.stdout, contactFields(c, a.show())...)
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&clientID, "client-id", "", "désigne le contact par son identifiant client (casse comprise)")
	return cmd
}

func newContactEditCmd(a *app) *cobra.Command {
	var alias, number string
	cmd := &cobra.Command{
		Use:   "edit <alias>",
		Short: "Modifie un contact (--champ \"\" efface le champ)",
		Example: `  bsms contact edit rastadidi --number +687000003
  bsms contact edit rastadidi --alias didi --display-name ""
  bsms contact edit jeanne --client-id CRM-0001 --email jeanne@example.nc
  bsms contact edit jeanne --sms-opt-out          # refuse les SMS
  bsms contact edit jeanne --sms-opt-out=false    # lève le refus`,
		Args:              usageArgs(cobra.ExactArgs(1)),
		ValidArgsFunction: a.completeNames(true, false, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var in contactInput
			changed, err := readContactFlags(cmd, &in)
			if err != nil {
				return err
			}
			for flag, dst := range map[string]**string{"alias": &in.Alias, "number": &in.Number} {
				if cmd.Flags().Changed(flag) {
					v, _ := cmd.Flags().GetString(flag)
					*dst, changed = &v, true
				}
			}
			if !changed {
				return usagef("rien à modifier : précise --alias, --number, --display-name, --first-name, --last-name, " +
					"--client-id, --email, --organization, --title, --birthday, --language, --note ou --sms-opt-out")
			}
			return a.withStore(func(st *store) error {
				c, warning, err := st.updateContact(args[0], in)
				if err != nil {
					return err
				}
				return a.printContact(c, warning, "modifié")
			})
		},
	}
	f := cmd.Flags()
	f.StringVar(&alias, "alias", "", "nouvel alias")
	f.StringVar(&number, "number", "", "nouveau numéro")
	addContactFlags(cmd)
	return cmd
}

func newContactRmCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:               "rm <alias>",
		Short:             "Supprime un contact (les SMS déjà en file partent quand même)",
		Example:           "  bsms contact rm rastadidi",
		Args:              usageArgs(cobra.ExactArgs(1)),
		ValidArgsFunction: a.completeNames(true, false, 1),
		RunE: func(_ *cobra.Command, args []string) error {
			return a.withStore(func(st *store) error {
				c, err := st.removeContact(args[0])
				if err != nil {
					return err
				}
				if a.opts.json {
					return printJSON(a.stdout, map[string]any{"removed": c.Alias, "groups": c.Groups})
				}
				msg := "contact " + c.Alias + " supprimé"
				if len(c.Groups) > 0 {
					msg += " (retiré de : " + strings.Join(c.Groups, ", ") + ")"
				}
				printHuman(a.stdout, humanStyles(a.stdout).success.Render(msg))
				return nil
			})
		},
	}
}

func newContactImportCmd(a *app) *cobra.Command {
	var dryRun, replace bool
	cmd := &cobra.Command{
		Use:   "import <fichier.vcf|->",
		Short: "Importe les contacts d'un fichier vCard (export Android, - pour l'entrée standard)",
		Long: "Importe les contacts d'un fichier vCard 2.1, 3.0 ou 4.0 (export des contacts d'Android).\n" +
			"L'alias vient du surnom, sinon du nom (« Jean Dupont » → jean-dupont) ; le numéro mobile\n" +
			"est préféré. Une fiche dont l'alias ou le numéro existe déjà est ignorée, sauf\n" +
			"--replace qui remplace le contact de même alias. Tout est enregistré en une fois.",
		Example: `  bsms contact import contacts.vcf --dry-run
  bsms contact import contacts.vcf
  cat contacts.vcf | bsms contact import -`,
		Args: usageArgs(cobra.ExactArgs(1)),
		RunE: func(_ *cobra.Command, args []string) error {
			var r io.Reader = a.stdin
			if args[0] != "-" {
				f, err := os.Open(args[0])
				if err != nil {
					return usagef("fichier illisible : %v", err)
				}
				defer f.Close()
				r = f
			}
			cards, err := parseVCards(r)
			if err != nil {
				return usageError{err}
			}
			return a.withStore(func(st *store) error {
				plan, err := st.importContacts(cards, replace, dryRun)
				if err != nil {
					return err
				}
				return a.printImport(plan, dryRun)
			})
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "affiche ce qui serait importé, sans rien enregistrer")
	cmd.Flags().BoolVar(&replace, "replace", false, "remplace le contact qui porte déjà l'alias d'une fiche")
	return cmd
}

func (a *app) printImport(plan []importEntry, dryRun bool) error {
	counts := map[string]int{}
	for _, e := range plan {
		counts[e.Action]++
	}
	if a.opts.json {
		return printJSON(a.stdout, map[string]any{"dry_run": dryRun, "added": counts[actionAdded],
			"replaced": counts[actionReplaced], "skipped": counts[actionSkipped], "entries": plan})
	}
	st, d := humanStyles(a.stdout), a.show()
	for _, e := range plan {
		note := ""
		if e.Note != "" {
			note = " (" + d.scrub(e.Note) + ")"
		}
		switch e.Action {
		case actionAdded:
			printHuman(a.stdout, st.success.Render("+ "+e.Alias+" "+d.number(e.Number)+note))
		case actionReplaced:
			printHuman(a.stdout, st.success.Render("= "+e.Alias+" "+d.number(e.Number)+" (remplacé)"+note))
		default:
			who := e.Alias
			if who == "" {
				who = d.label(e.Card, "")
			}
			printHuman(a.stdout, st.warning.Render("! "+who+" ignorée : "+d.scrub(e.Cause)))
		}
	}
	printHuman(a.stdout, strings.Join([]string{plural(counts[actionAdded], "ajouté"),
		plural(counts[actionReplaced], "remplacé"), plural(counts[actionSkipped], "ignoré")}, ", "))
	if dryRun {
		printHuman(a.stdout, "essai à blanc : rien n'est enregistré")
	}
	return nil
}

func newGroupCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "group",
		Short: "Gère les groupes de contacts (create, list, show, add, remove, rename, rm)",
		Long: "Gère les groupes : un nom (ex. famille) désigne une liste de contacts, utilisable comme\n" +
			"destinataire de bsms send (un SMS par membre, après confirmation ou avec --force).\n" +
			"Un nom de groupe ne peut pas être l'alias d'un contact.",
		Example: `  bsms group create famille rastadidi paul
  bsms group add famille zoe
  bsms send famille "Repas dimanche à midi"`,
		Args: cobra.ArbitraryArgs,
		RunE: helpOrUsage(a.opts, a.stderr),
	}
	cmd.AddCommand(newGroupCreateCmd(a), newGroupListCmd(a), newGroupShowCmd(a), newGroupMembersCmd(a, true),
		newGroupMembersCmd(a, false), newGroupRenameCmd(a), newGroupRmCmd(a))
	return cmd
}

// printGroup reports a group created or changed; ignored lists the aliases
// already (or not) members, with their mention.
func (a *app) printGroup(g group, msg string, ignored []string, mention string) error {
	if a.opts.json {
		return printJSON(a.stdout, map[string]any{"group": g})
	}
	for _, alias := range ignored {
		printHuman(a.stderr, humanStyles(a.stderr).warning.Render(mention+" : "+alias))
	}
	printHuman(a.stdout, humanStyles(a.stdout).success.Render(
		fmt.Sprintf("%s : %s (%s)", msg, plural(g.Size, "membre"), joinLabels(g.Members))))
	return nil
}

func newGroupCreateCmd(a *app) *cobra.Command {
	var description string
	cmd := &cobra.Command{
		Use:   "create [<nom> [alias…]]",
		Short: "Crée un groupe, avec ses premiers membres (assistant interactif sans argument)",
		Example: `  bsms group create famille rastadidi paul --description "La famille"
  bsms group create`,
		Args:              usageArgs(cobra.ArbitraryArgs),
		Annotations:       map[string]string{stepTimeout: "true"},
		ValidArgsFunction: a.completer(func(pos int) (bool, bool) { return pos > 0, false }),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				if !interactive(a.stdin, a.stderr) {
					return usagef("assistant indisponible hors terminal : bsms group create <nom> [alias…] [--description T]")
				}
				return a.withStore(func(st *store) error {
					g, err := groupWizard(cmd.Context(), newPrompter(a.stdin, a.stderr), a.show(), st)
					if err != nil {
						return err
					}
					return a.printGroup(g, "groupe "+g.Name+" créé", nil, "")
				})
			}
			return a.withStore(func(st *store) error {
				g, err := st.createGroup(args[0], description, args[1:])
				if err != nil {
					return err
				}
				return a.printGroup(g, "groupe "+g.Name+" créé", nil, "")
			})
		},
	}
	cmd.Flags().StringVar(&description, "description", "", "description (200 caractères au plus)")
	return cmd
}

func newGroupListCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Short:   "Liste les groupes, avec leur nombre de membres",
		Example: "  bsms group list\n  bsms group list --json",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(*cobra.Command, []string) error {
			return a.withStore(func(st *store) error {
				list, err := st.listGroups()
				if err != nil {
					return err
				}
				if a.opts.json {
					type summary struct {
						Name        string  `json:"name"`
						Description *string `json:"description"`
						Size        int     `json:"size"`
						CreatedAt   instant `json:"created_at"`
						UpdatedAt   instant `json:"updated_at"`
					}
					out := []summary{}
					for _, g := range list {
						out = append(out, summary{g.Name, g.Description, g.Size, g.CreatedAt, g.UpdatedAt})
					}
					return printJSON(a.stdout, map[string]any{"groups": out})
				}
				if len(list) == 0 {
					printHuman(a.stdout, "aucun groupe")
					return nil
				}
				var rows [][]string
				for _, g := range list {
					rows = append(rows, []string{g.Name, fmt.Sprint(g.Size), deref(g.Description)})
				}
				writeTable(a.stdout, []string{"NOM", "MEMBRES", "DESCRIPTION"}, rows)
				return nil
			})
		},
	}
}

func newGroupShowCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:               "show <nom>",
		Short:             "Affiche un groupe et ses membres",
		Example:           "  bsms group show famille\n  bsms group show famille --json",
		Args:              usageArgs(cobra.ExactArgs(1)),
		ValidArgsFunction: a.completeNames(false, true, 1),
		RunE: func(_ *cobra.Command, args []string) error {
			return a.withStore(func(st *store) error {
				g, err := st.getGroup(args[0])
				if err != nil {
					return err
				}
				if a.opts.json {
					return printJSON(a.stdout, map[string]any{"group": g})
				}
				writeFields(a.stdout, [2]string{"groupe", g.Name}, [2]string{"description", deref(g.Description)},
					[2]string{"membres", plural(g.Size, "membre")})
				list, err := members(st.db, g.ID)
				if err != nil {
					return err
				}
				var rs []recipient
				for _, c := range list {
					rs = append(rs, contactRecipient(c))
				}
				writeRecipients(a.stdout, a.show(), rs)
				return nil
			})
		},
	}
}

// newGroupMembersCmd builds "group add" (add) or "group remove".
func newGroupMembersCmd(a *app, add bool) *cobra.Command {
	use, short, example, verb, mention := "add", "Ajoute des contacts à un groupe", "  bsms group add famille zoe léa",
		"complété", "déjà membre"
	if !add {
		use, short, example, verb, mention = "remove", "Retire des contacts d'un groupe (sans les supprimer)",
			"  bsms group remove famille zoe", "modifié", "pas membre"
	}
	return &cobra.Command{
		Use:               use + " <nom> <alias>…",
		Short:             short,
		Example:           example,
		Args:              usageArgs(cobra.MinimumNArgs(2)),
		ValidArgsFunction: a.completer(func(pos int) (bool, bool) { return pos > 0, pos == 0 }),
		RunE: func(_ *cobra.Command, args []string) error {
			return a.withStore(func(st *store) error {
				g, ignored, err := st.changeMembers(args[0], args[1:], add)
				if err != nil {
					return err
				}
				return a.printGroup(g, "groupe "+g.Name+" "+verb, ignored, mention)
			})
		},
	}
}

func newGroupRenameCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:               "rename <nom> <nouveau>",
		Short:             "Renomme un groupe",
		Example:           "  bsms group rename famille proches",
		Args:              usageArgs(cobra.ExactArgs(2)),
		ValidArgsFunction: a.completeNames(false, true, 1),
		RunE: func(_ *cobra.Command, args []string) error {
			return a.withStore(func(st *store) error {
				g, err := st.renameGroup(args[0], args[1])
				if err != nil {
					return err
				}
				return a.printGroup(g, "groupe "+args[0]+" renommé en "+g.Name, nil, "")
			})
		},
	}
}

func newGroupRmCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:               "rm <nom>",
		Short:             "Supprime un groupe (ses contacts sont conservés)",
		Example:           "  bsms group rm famille",
		Args:              usageArgs(cobra.ExactArgs(1)),
		ValidArgsFunction: a.completeNames(false, true, 1),
		RunE: func(_ *cobra.Command, args []string) error {
			return a.withStore(func(st *store) error {
				g, err := st.removeGroup(args[0])
				if err != nil {
					return err
				}
				if a.opts.json {
					return printJSON(a.stdout, map[string]any{"removed": g.Name, "members": g.Size})
				}
				printHuman(a.stdout, humanStyles(a.stdout).success.Render(fmt.Sprintf(
					"groupe %s supprimé (%s, contacts conservés)", g.Name, plural(g.Size, "membre"))))
				return nil
			})
		},
	}
}

func newConfigCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Lit ou modifie les réglages (country, api.*, retention, send.interval, inbox.*, network.*, phone.number, console.notify)",
		Long: "Lit ou modifie les réglages enregistrés dans la base.\n\n" +
			"country : indicatif ajouté aux numéros locaux des contacts (ex. +687, +33) ; le premier 0\n" +
			"d'un numéro local est retiré. Changer l'indicatif ne modifie pas les contacts existants.\n\n" +
			"api.user, api.password : identifiants de l'API locale (bsms serve), utilisateur bsms par\n" +
			"défaut, mot de passe généré au premier lancement de bsms serve (12 caractères minimum).\n" +
			"bsms config get masque le mot de passe ; bsms config get api.password l'affiche.\n" +
			"Relance bsms serve après un changement.\n\n" +
			"send.interval : pause entre deux SMS d'une passe, de 0 (défaut) à 10m (ex. 500ms, 2s) ;\n" +
			"prise en compte à la passe suivante.\n\n" +
			"retention : durée de conservation des SMS terminés (envoyés, rejetés, expirés…), illimitée par\n" +
			"défaut (0 ; ex. 7d, 72h) ; au-delà, ils sont supprimés. BSMS_RETENTION, si elle est définie,\n" +
			"prend le dessus.\n\n" +
			"inbox.enabled : relève des SMS reçus par bsms serve, false par défaut ; l'activer fixe le\n" +
			"point de départ : seuls les SMS reçus ensuite sont relevés (bsms inbox fetch --since\n" +
			"remonte plus loin). inbox.interval : délai entre deux relèves, de 10s à 1h, 60s par\n" +
			"défaut. inbox.retention : conservation des SMS reçus, illimitée par défaut (0).\n" +
			"inbox.live_window : un nouveau SMS reçu plus de 24h (défaut) avant sa relève (rattrapage\n" +
			"après un long arrêt) est rangé sans rien déclencher (ni sms_received, ni transfert mesh,\n" +
			"ni inbox.file) ; un seul événement inbox_late les résume. De 1h à 365d, 0 = toujours.\n" +
			"inbox.file : fichier JSON Lines (chemin absolu, ~ accepté) où chaque relève ajoute une\n" +
			"ligne par nouveau SMS reçu, l'objet de bsms inbox list --json, pour tail -F | jq ; vide\n" +
			"par défaut (désactivé). Fichier 0600, jamais masqué, jamais purgé par bsms.\n\n" +
			"network.enabled : relevé du réseau du téléphone par bsms serve, true par défaut.\n" +
			"network.interval : délai entre deux relevés, de 1m à 24h, 5m par défaut.\n" +
			"network.battery_low : seuil de batterie faible (événement battery_low), de 5 à 50 (%), 15 par\n" +
			"défaut. network.signal_low : seuil de signal faible (événement signal_low), en barres de 0\n" +
			"à 3, 1 par défaut, 0 = désactivé ; sans réseau, c'est network_lost.\n\n" +
			"phone.reconnect : bsms serve redemande la connexion Bluetooth du téléphone perdue (hors\n" +
			"de portée…), après 30 s puis jusqu'à toutes les 5 min, sans limite ; true par défaut.\n\n" +
			"backup.keep : nombre de sauvegardes gardées dans leur dossier (manuelles, programmées,\n" +
			"avant restauration), de 1 à 1000, 56 par défaut (7 jours), 0 = toutes ; les 5 dernières\n" +
			"copies de version ou d'avant migration sont gardées à part.\n\n" +
			"backup.schedule : calendrier des sauvegardes de bsms serve, en cron à 5 champs (minute\n" +
			"heure jour mois jour-semaine) ou @hourly, @daily, @weekly ; \"0 */3 * * *\" (toutes les\n" +
			"3 h) par défaut, off les coupe. Une sauvegarde manquée (arrêt, veille) est rattrapée au\n" +
			"démarrage.\n\n" +
			"phone.number : numéro du téléphone émetteur, enregistré comme celui d'un contact (country\n" +
			"s'applique) ; bsms setup le demande s'il manque et s'en sert pour l'exemple final. Jamais\n" +
			"dans le journal ni l'API ; masqué avec --mask.\n\n" +
			"console.notify : notifications de bureau de bsms console, et de bsms serve lancé dans un\n" +
			"terminal (SMS reçu, demande STOP, SMS en échec, téléphone déconnecté ou de retour), on par\n" +
			"défaut ; off les coupe. La touche n de la console les coupe le temps d'une session.",
		Example: "  bsms config set country +687\n" +
			"  bsms config set country +33   # bsms contact add paul 0639980001 → +33639980001\n" +
			"  bsms config set send.interval 2s\n" +
			"  bsms config set retention 90d\n" +
			"  bsms config set inbox.enabled true\n" +
			"  bsms config set inbox.file ~/.local/share/bsms/inbox.jsonl\n" +
			"  bsms config set inbox.live_window 3d\n" +
			"  bsms config set network.interval 10m\n" +
			"  bsms config set phone.number +687000009\n" +
			"  bsms config set console.notify off\n" +
			"  bsms config set backup.schedule \"0 2 * * *\"   # chaque jour à 2 h\n" +
			"  bsms config get\n  bsms config get api.password",
		Args: cobra.ArbitraryArgs,
		RunE: helpOrUsage(a.opts, a.stderr),
	}
	completeSetting := func(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return []cobra.Completion{"country\tindicatif des numéros locaux", "api.user\tutilisateur de l'API locale",
			"api.password\tmot de passe de l'API locale", "retention\tconservation des SMS terminés",
			"send.interval\tpause entre deux envois", "inbox.enabled\trelève des SMS reçus",
			"inbox.interval\tdélai entre deux relèves", "inbox.retention\tconservation des SMS reçus",
			"inbox.file\tfichier JSON Lines des SMS reçus",
			"inbox.live_window\tâge au-delà duquel un SMS relevé ne déclenche rien",
			"network.enabled\trelevé du réseau du téléphone", "network.interval\tdélai entre deux relevés du réseau",
			"network.battery_low\tseuil de batterie faible",
			"network.signal_low\tseuil de signal faible (barres)", "phone.number\tnuméro du téléphone émetteur",
			"phone.reconnect\treconnexion du téléphone par bsms serve", "backup.keep\tsauvegardes gardées",
			"backup.schedule\tcalendrier des sauvegardes de bsms serve",
			"console.notify\tnotifications de bureau de la console"}, cobra.ShellCompDirectiveNoFileComp
	}
	show := func(st *store, only string) error {
		all, err := st.settings()
		if err != nil {
			return err
		}
		if only != "" {
			all = map[string]*string{only: all[only]}
		} else {
			for name, v := range all {
				if secretSettings[name] && v != nil {
					masked := "********"
					all[name] = &masked
				}
			}
		}
		if a.opts.json {
			return printJSON(a.stdout, map[string]any{"settings": all})
		}
		for _, name := range slices.Sorted(maps.Keys(all)) {
			value := "(non défini)"
			if v := all[name]; v != nil {
				value = *v
			}
			if name == phoneNumberS && all[name] != nil {
				value = a.show().number(value)
			}
			if env := os.Getenv("BSMS_RETENTION"); name == "retention" && env != "" {
				value += " (remplacé par BSMS_RETENTION=" + env + ")"
			}
			printHuman(a.stdout, name+" : "+value)
		}
		return nil
	}
	get := &cobra.Command{
		Use:               "get [nom]",
		Short:             "Affiche un réglage, ou tous",
		Example:           "  bsms config get\n  bsms config get country --json",
		Args:              usageArgs(cobra.MaximumNArgs(1)),
		ValidArgsFunction: completeSetting,
		RunE: func(_ *cobra.Command, args []string) error {
			only := ""
			if len(args) == 1 {
				if err := checkSettingName(args[0]); err != nil {
					return err
				}
				only = args[0]
			}
			return a.withStore(func(st *store) error { return show(st, only) })
		},
	}
	set := &cobra.Command{
		Use:               "set <nom> <valeur>",
		Short:             "Modifie un réglage",
		Example:           "  bsms config set country +687",
		Args:              usageArgs(cobra.ExactArgs(2)),
		ValidArgsFunction: completeSetting,
		RunE: func(_ *cobra.Command, args []string) error {
			return a.withStore(func(st *store) error {
				if err := st.setSetting(args[0], args[1]); err != nil {
					return err
				}
				return show(st, args[0])
			})
		},
	}
	unset := &cobra.Command{
		Use:               "unset <nom>",
		Short:             "Efface un réglage",
		Example:           "  bsms config unset country",
		Args:              usageArgs(cobra.ExactArgs(1)),
		ValidArgsFunction: completeSetting,
		RunE: func(_ *cobra.Command, args []string) error {
			return a.withStore(func(st *store) error {
				if err := st.unsetSetting(args[0]); err != nil {
					return err
				}
				return show(st, args[0])
			})
		},
	}
	cmd.AddCommand(get, set, unset)
	return cmd
}

// completeNames completes the first maxArgs arguments with contact aliases
// and/or group names.
func (a *app) completeNames(contacts, groups bool, maxArgs int) cobra.CompletionFunc {
	return a.completer(func(pos int) (bool, bool) {
		if pos >= maxArgs {
			return false, false
		}
		return contacts, groups
	})
}

// completer proposes the aliases and/or group names starting with the word
// being completed (case ignored), as "name\tdescription". Errors give an
// empty list, silently (FR-017).
func (a *app) completer(kinds func(pos int) (contacts, groups bool)) cobra.CompletionFunc {
	return func(_ *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
		contacts, groups := kinds(len(args))
		if !contacts && !groups {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		var out []cobra.Completion
		_ = a.withStore(func(st *store) error {
			var err error
			out, err = completions(st.db, toComplete, contacts, groups)
			return err
		})
		return out, cobra.ShellCompDirectiveNoFileComp
	}
}

func completions(q querier, prefix string, contacts, groups bool) ([]cobra.Completion, error) {
	var parts []string
	if contacts {
		parts = append(parts, `SELECT alias, coalesce(display_name,
			nullif(trim(coalesce(first_name, '') || ' ' || coalesce(last_name, '')), ''), number), key FROM contact`)
	}
	if groups {
		parts = append(parts, `SELECT name, 'groupe' || coalesce(' : ' || description, ''), key FROM contact_group`)
	}
	rows, err := q.Query(`SELECT * FROM (`+strings.Join(parts, " UNION ALL ")+`) WHERE substr(key, 1, ?) = ? ORDER BY 3`,
		utf8.RuneCountInString(prefix), aliasKey(prefix))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []cobra.Completion
	for rows.Next() {
		var name, desc, key string
		if err := rows.Scan(&name, &desc, &key); err != nil {
			return nil, err
		}
		out = append(out, name+"\t"+desc)
	}
	return out, rows.Err()
}
