package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// app holds what the commands share once the flags are parsed.
type app struct {
	opts           *options
	stdin          io.Reader
	stdout, stderr io.Writer
	openStore      func(create bool) (*store, error)
	lockDir        string // transfer lock, independent of the database
	phone          phone
	newPhone       func(verbose io.Writer) phone
	verbose        io.Writer // stderr with --verbose, nil otherwise
	demoDir        string    // folder of the demo database (011)
	// demoSeen is set once the command opened a demo database: from then
	// on, no session can be opened on a real phone (research R3).
	demoSeen    bool
	consoleNote string // first status line of the console under serve/demo --console
}

// show is the display of the human output: masked with --mask (014).
func (a *app) show() display { return display{a.opts.mask} }

// pick chooses the phone: --device (or BSMS_DEVICE), otherwise the only
// compatible paired phone.
func (a *app) pick(ctx context.Context) (string, error) {
	addr, err := pickDevice(ctx, a.phone, a.opts.device)
	if err == nil {
		stepf(a.verbose, "téléphone choisi : %s", a.show().mac(addr))
	}
	return addr, err
}

// withStore opens the database for the duration of fn.
func (a *app) withStore(fn func(*store) error) error {
	st, err := a.openStore(true)
	if err != nil {
		return err
	}
	defer st.Close()
	a.demoSeen = a.demoSeen || st.demo
	a.announceUpgrade(st)
	st.evFile.warn = a.stderr
	return fn(st)
}

// withExistingStore runs fn with the database if it already exists, and
// with nil otherwise: it never creates it.
func (a *app) withExistingStore(fn func(*store) error) error {
	st, err := a.openStore(false)
	if errors.Is(err, errNoStore) {
		return fn(nil)
	}
	if err != nil {
		return err
	}
	defer st.Close()
	a.demoSeen = a.demoSeen || st.demo
	a.announceUpgrade(st)
	st.evFile.warn = a.stderr
	return fn(st)
}

// announceUpgrade tells once, on stderr, that opening the database merged
// duplicate contacts (026, contracts/cli.md): the counts and the paths, and
// the detail only on a terminal since it names contacts (principle II).
func (a *app) announceUpgrade(st *store) {
	r := st.upgrade
	if r.empty() {
		return
	}
	st.upgrade = nil
	fmt.Fprintln(a.stderr, "bsms:", r.summary())
	if isTTY(a.stderr) {
		for _, l := range r.details(a.show()) {
			fmt.Fprintln(a.stderr, "  "+l)
		}
	}
	fmt.Fprintln(a.stderr, "  copie de la base d'avant :", r.Backup)
	if r.FileErr != nil {
		fmt.Fprintln(a.stderr, "  compte rendu non écrit :", r.FileErr)
	} else {
		fmt.Fprintln(a.stderr, "  compte rendu :", r.File)
	}
}

// stepTimeout marks the commands where --timeout bounds each step rather
// than the whole command.
const stepTimeout = "stepTimeout"

// newRootCmd builds the command tree. newPhone is called once the flags are
// parsed, with stderr if --verbose is set and nil otherwise. openStore opens
// the queue database, creating it if create is set, else failing with
// errNoStore when it is missing; lockDir holds the Bluetooth transfer lock.
func newRootCmd(newPhone func(verbose io.Writer) phone, openStore func(create bool) (*store, error), lockDir string,
	opts *options, stdin io.Reader, stdout, stderr io.Writer) *cobra.Command {
	a := &app{opts: opts, stdin: stdin, stdout: stdout, stderr: stderr, openStore: openStore, lockDir: lockDir, newPhone: newPhone,
		demoDir: filepath.Join(lockDir, "demo")}
	cancel := context.CancelFunc(func() {})
	envMask, envMaskErr := parseMask(os.Getenv("BSMS_MASK"))
	root := &cobra.Command{
		Use:   "bsms",
		Short: "Un PC Linux, un téléphone : ta passerelle SMS.",
		Long: "Envoie des SMS depuis Linux via un téléphone appairé en Bluetooth (profil MAP),\n" +
			"immédiatement ou via une file d'attente (bsms send --queue, bsms queue), ou par une API\n" +
			"HTTP locale compatible SMS Gateway (bsms serve). bsms mesh envoie sur un réseau\n" +
			"Meshtastic, y transfère les SMS mesh:<canal> et renvoie par SMS les réponses du nœud de\n" +
			"confiance. bsms demo montre tout, sans téléphone ni aucun SMS réel.\n\n" +
			"Sans --device ni variable BSMS_DEVICE, l'unique téléphone compatible est choisi.\n" +
			"Variables : BSMS_DEVICE, BSMS_DB (base de la file, défaut ~/.config/bsms/bsms.db),\n" +
			"BSMS_RETENTION (conservation de l'historique, remplace le réglage retention),\n" +
			"BSMS_MASK=1 (affichage masqué pour les démos, comme --mask).\n" +
			"Codes de sortie : 0 succès, 1 échec, 2 usage, 3 résultat inconnu, 4 SMS encore en attente.",
		Example: `  bsms devices
  bsms check
  bsms send +687000001 "Bonjour"
  echo "Réunion à 14h" | bsms send famille -
  bsms send --queue --priority urgent +687000001 "Alerte"
  bsms queue list
  bsms contact add rastadidi +687000001 --name "Rastadidi"
  bsms mesh send --channel pub "Hello world from github.com/adriens/bsms"
  bsms serve
  bsms console
  bsms demo`,
		Args: cobra.ArbitraryArgs,
		RunE: helpOrUsage(opts, stderr),
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			if envMaskErr != nil && !cmd.Flags().Changed("mask") {
				return envMaskErr
			}
			if opts.mask && opts.json {
				fmt.Fprintln(stderr, "bsms: affichage masqué : la sortie JSON reste complète")
			}
			if opts.mask && opts.verbose {
				fmt.Fprintln(stderr, "bsms: affichage masqué : la trace --verbose reste complète")
			}
			if opts.verbose {
				a.verbose = stderr
			}
			a.phone = newPhone(a.verbose)
			// --follow runs until Ctrl-C: --timeout never ends it.
			if follow, _ := cmd.Flags().GetBool("follow"); cmd.Annotations[stepTimeout] == "" && !follow {
				var ctx context.Context
				ctx, cancel = context.WithTimeout(cmd.Context(), opts.timeout)
				cmd.SetContext(ctx)
			}
			return nil
		},
		PersistentPostRun: func(*cobra.Command, []string) { cancel() },
	}
	root.SetIn(stdin)
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return usageError{err} })

	pf := root.PersistentFlags()
	pf.StringVar(&opts.device, "device", os.Getenv("BSMS_DEVICE"), "adresse MAC du téléphone (défaut : $BSMS_DEVICE)")
	pf.DurationVar(&opts.timeout, "timeout", 30*time.Second, "délai maximal de la commande (de chaque étape pour queue poll et l'envoi à un groupe)")
	pf.BoolVar(&opts.json, "json", opts.json, "sortie JSON sur stdout, erreurs comprises")
	pf.BoolVar(&opts.verbose, "verbose", false, "affiche les étapes et la trace D-Bus sur stderr")
	pf.BoolVar(&opts.mask, "mask", envMask, "masque noms de famille, numéros et champs personnels à l'affichage (défaut : $BSMS_MASK) ; le JSON reste complet")

	root.AddCommand(newSendCmd(a), newMeshCmd(a), newCheckCmd(a), newDevicesCmd(a), newQueueCmd(a),
		newContactCmd(a), newGroupCmd(a), newInboxCmd(a), newImportCmd(a), newEventsCmd(a), newConfigCmd(a), newServeCmd(a), newDemoCmd(a), newTUICmd(a), newAboutCmd(a), newCompatCmd(a), newSetupCmd(a), newBackupCmd(a), newRestoreCmd(a), newSkillCmd(a), newVersionCmd(a), newNetworkCmd(a))
	addCompletionCmd(root)
	return root
}

// helpOrUsage shows the help of a command run without a subcommand
// (stdout, success), or fails with a usage error for an unknown one (help on
// stderr). With --json, a missing subcommand stays a usage error.
func helpOrUsage(opts *options, stderr io.Writer) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 && !opts.json {
			return cmd.Help()
		}
		if !opts.json {
			cmd.SetOut(stderr)
			_ = cmd.Help()
		}
		if len(args) == 0 {
			return usagef("commande manquante")
		}
		return usagef("commande inconnue : %q", args[0])
	}
}

// usageArgs turns a Cobra argument check into a usage error.
func usageArgs(check cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := check(cmd, args); err != nil {
			return usageError{err}
		}
		return nil
	}
}

// pickDevice chooses the phone: --device (or BSMS_DEVICE), otherwise the
// only compatible paired phone.
func pickDevice(ctx context.Context, p phone, addr string) (string, error) {
	if addr != "" {
		return addr, nil
	}
	devices, err := p.Devices(ctx)
	if err != nil {
		return "", err
	}
	if len(devices) != 1 {
		return "", fmt.Errorf("%d téléphones compatibles : précise --device (voir bsms devices)", len(devices))
	}
	return devices[0].Address, nil
}

// openSession takes the transfer lock, then opens a MAP session; release
// closes both.
func (a *app) openSession(ctx context.Context, addr string) (s session, release func(), err error) {
	if _, sim := a.phone.(*simPhone); a.demoSeen && !sim {
		return nil, nil, errDemoStore
	}
	unlock, err := acquireTransferLock(ctx, a.lockDir)
	if err != nil {
		return nil, nil, err
	}
	if s, err = a.phone.Open(ctx, addr); err != nil {
		unlock()
		return nil, nil, err
	}
	stepf(a.verbose, "session MAP ouverte")
	return s, func() { s.Close(); unlock() }, nil
}

const urgentReminder = "rappel : ce SMS urgent partira au prochain traitement de la file : " +
	"lance « bsms queue poll » (ou « bsms queue poll --watch » en continu)"

func newSendCmd(a *app) *cobra.Command {
	var (
		dryRun, queued, force bool
		noPoll, ignoreOptOut  bool
		inputSchema           bool
		prio, ttl, inputJSON  string
	)
	opts, stdout, stderr := a.opts, a.stdout, a.stderr
	cmd := &cobra.Command{
		Use:   "send [destinataire] [texte|-]",
		Short: "Envoie un SMS à un numéro, un contact ou un groupe, via la file d'attente",
		Long: "Envoie un SMS en passant par la file d'attente (voir bsms queue) : il est enregistré en\n" +
			"base, puis une passe de traitement part aussitôt (toute la file, par priorité, comme\n" +
			"bsms queue poll). Chaque SMS finit par une ligne de résultat : « accepté par le\n" +
			"téléphone » (la livraison n'est jamais garantie), rejeté, inconnu ou en attente.\n" +
			"S'il ne peut pas partir (téléphone injoignable, autre transfert en cours), il reste en\n" +
			"file pour la passe suivante. Tout envoi apparaît ainsi dans bsms queue history, bsms\n" +
			"events, le tableau de bord et les journaux de bsms serve.\n" +
			"Si bsms serve envoie la file de cette base, send suit seulement ses SMS, envoyés\n" +
			"par serve, jusqu'à --timeout.\n" +
			"Codes : ceux de bsms queue poll (0 envoyé, 4 encore en attente, 1 rejeté, 3 inconnu).\n" +
			"--no-poll met seulement en file, sans contacter le téléphone. --queue est accepté et ne\n" +
			"change rien (c'est le comportement par défaut).\n\n" +
			"Priorités (--priority) : low (défaut), high, urgent. La file part par priorité, puis du\n" +
			"plus ancien au plus récent, et l'ordre est relu avant chaque SMS : un SMS urgent passe\n" +
			"devant tous ceux en attente, même mis en file avant lui, et, si une passe est en cours,\n" +
			"part juste après le SMS en cours d'envoi. Avec --no-poll, un rappel s'affiche pour lui.\n\n" +
			"Le destinataire est un numéro (commence par +, un chiffre ou « ( », envoyé tel quel),\n" +
			"ou l'alias d'un contact ou d'un groupe du carnet (voir bsms contact, bsms group).\n" +
			"Un envoi à un groupe demande confirmation, sauf avec --force (obligatoire hors terminal).\n" +
			"Un contact qui refuse les SMS (bsms contact edit --sms-opt-out) n'est jamais destinataire :\n" +
			"l'envoi est refusé, ou le membre est exclu du groupe, sauf --ignore-opt-out.\n" +
			"Sans texte, il est lu sur l'entrée standard si elle vient d'un pipe ou d'un fichier ;\n" +
			"depuis un terminal, il est obligatoire. « - » force la lecture de l'entrée standard,\n" +
			"même au terminal (termine la saisie par Ctrl-D).\n\n" +
			"Forme courte : bsms send \"texte\" (un seul argument, au terminal, qui n'est ni un\n" +
			"numéro ni un alias) t'envoie le SMS, au numéro phone.number (voir bsms config) ;\n" +
			"une ligne « → à toi-même » le rappelle, sauf avec --json.\n" +
			"Sans aucun argument (commande | bsms send), le texte lu sur le pipe t'est envoyé de même.\n\n" +
			"--input-json FICHIER (« - » : entrée standard) décrit les SMS en JSON : un objet, ou une\n" +
			"liste d'objets. Champs :\n" +
			"  text          obligatoire : le texte du SMS\n" +
			"  to            numéro, contact ou groupe ; absent : à toi-même (phone.number)\n" +
			"  priority      low (défaut), high ou urgent\n" +
			"  ttl           30m, 2h, 3d ou échéance RFC 3339 (défaut 24h)\n" +
			"  force         true : groupe sans confirmation (défaut false, obligatoire hors terminal)\n" +
			"  ignoreOptOut  true : passe outre le refus des SMS (défaut false)\n" +
			"  $schema       facultatif, ignoré (pour les éditeurs)\n" +
			"Un champ inconnu est refusé. Tout est validé d'abord : au moindre SMS invalide, rien\n" +
			"n'est mis en file (code 2) et l'erreur donne sa position, ex. sms[3].priority. Sinon\n" +
			"tous les SMS sont mis en file, puis une seule passe part (--no-poll, --json valables).\n" +
			"--input-json exclut destinataire et texte en arguments, ainsi que --priority, --ttl,\n" +
			"--force et --ignore-opt-out (champs du JSON). Avec --dry-run, il vérifie tout (JSON,\n" +
			"champs, contacts et groupes, refus des SMS, phone.number, priorité, échéance) et affiche\n" +
			"ce qui partirait (destinataires, nombre de SMS et de segments), sans rien mettre en\n" +
			"file ni contacter le téléphone : code 0 si tout est valide, 2 sinon.\n" +
			"--input-json-schema écrit le schéma JSON (2020-12) de ce format, à citer dans\n" +
			"\"$schema\" pour l'autocomplétion des éditeurs.",
		Example: `  bsms send +687000001 "Bonjour"
  bsms send "Réunion à 14 h"                     # à toi-même (phone.number)
  bsms send +33639980001 "Bonjour de Nouméa"     # tout pays, au format international
  bsms send "+44 7700 900001" "Hello"             # espaces, points, tirets et () acceptés
  bsms send "+1 (202) 555-0101" "Hi"
  bsms send rastadidi "Bonjour"
  bsms send famille "Repas dimanche à midi"
  uptime | bsms send +687000001
  uptime | bsms send                              # à toi-même (phone.number)
  bsms send --dry-run +687000001 "Test"           # affiche le bMessage sans l'envoyer
  bsms send +687000001 -- "-1 °C ce matin"        # « -- » : texte commençant par -
  bsms send --priority urgent --ttl 2h rastadidi "Alerte"
  bsms send --no-poll rastadidi "Plus tard"       # en file seulement
  echo ok | bsms send --force famille
  bsms send --input-json sms.json                 # un ou plusieurs SMS décrits en JSON
  bsms send --input-json sms.json --dry-run       # valide tout, n'envoie rien
  generer | bsms send --input-json -              # JSON lu sur l'entrée standard
  bsms send --input-json-schema > sms.schema.json # schéma JSON pour les éditeurs
  # sms.json, un objet :
  #   {"to": "famille", "text": "Repas dimanche", "priority": "urgent", "ttl": "2h", "force": true}
  # ou une liste (sans « to » : à toi-même) :
  #   [{"to": "+687000001", "text": "Bonjour"}, {"to": "rastadidi", "text": "Salut", "priority": "high"},
  #    {"text": "Note pour moi"}]`,
		Args:              usageArgs(cobra.RangeArgs(0, 2)),
		Annotations:       map[string]string{stepTimeout: "true"},
		ValidArgsFunction: a.completeNames(true, true, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if inputSchema {
				if len(args) > 0 || cmd.Flags().Changed("input-json") {
					return usagef("--input-json-schema s'utilise seul")
				}
				_, err := stdout.Write(sendInputSchema)
				return err
			}
			if cmd.Flags().Changed("input-json") {
				if len(args) > 0 {
					return usagef("--input-json exclut destinataire et texte en arguments : décris-les dans le JSON (to, text)")
				}
				for _, o := range [][2]string{{"priority", "priority"}, {"ttl", "ttl"}, {"force", "force"},
					{"ignore-opt-out", "ignoreOptOut"}} {
					if cmd.Flags().Changed(o[0]) {
						return usagef("--input-json : --%s est sans effet, utilise le champ « %s » du JSON", o[0], o[1])
					}
				}
				if inputJSON == "" {
					return usagef("--input-json : fichier manquant (« - » pour l'entrée standard)")
				}
				if dryRun && (queued || noPoll) {
					return usagef("--dry-run n'envoie rien : --queue et --no-poll sont sans effet")
				}
				return a.sendInputJSON(cmd.Context(), inputJSON, dryRun, noPoll)
			}
			if dryRun {
				if queued {
					return usagef("--queue et --dry-run sont incompatibles")
				}
				for _, o := range []string{"no-poll", "priority", "ttl"} {
					if cmd.Flags().Changed(o) {
						return usagef("--dry-run n'envoie rien : --%s est sans effet", o)
					}
				}
			}
			p, err := parsePriority(prio)
			if err != nil {
				return err
			}
			self, err := a.selfTarget(args)
			if err != nil {
				return err
			}
			if self != "" {
				args = append([]string{self}, args...)
			}
			text, err := readText(args, a.stdin)
			if err != nil {
				return err
			}
			var (
				recipients, excluded []recipient
				groupName            string
			)
			resolve := func(st *store) error {
				recipients, groupName, excluded, err = prepareRecipients(st, args[0], ignoreOptOut)
				return err
			}
			if isNumberLike(args[0]) {
				err = a.withExistingStore(resolve)
			} else {
				err = a.withStore(resolve)
			}
			if err != nil {
				return err
			}
			if ignoreOptOut {
				a.printWarnings("--ignore-opt-out : le refus des SMS des destinataires est ignoré pour cet envoi")
			}
			text, enc, n, err := prepareText(text)
			if err != nil {
				return err
			}
			if self != "" && !opts.json {
				fmt.Fprintln(stderr, "→ à toi-même ("+a.showNumber(self)+")")
			}
			if groupName != "" && !dryRun && !force {
				switch {
				case len(args) == 1 || args[1] == "-":
					return usagef("texte lu sur l'entrée standard pour un groupe : ajoute --force")
				case !interactive(a.stdin, stderr):
					return usagef("envoi à un groupe hors terminal : ajoute --force")
				}
				if err := confirmGroupSend(cmd.Context(), newPrompter(a.stdin, stderr), a.show(), groupName, recipients, excluded); err != nil {
					return err
				}
			}
			if n > 1 && !opts.json {
				printHuman(stderr, humanStyles(stderr).warning.Render(
					fmt.Sprintf("avertissement : texte de %d SMS (%s), découpé par le téléphone", n, enc)))
			}
			switch {
			case !dryRun:
				return a.withStore(func(st *store) error {
					deadline, err := parseTTL(ttl, st.now())
					if err != nil {
						return err
					}
					list, err := st.enqueueAll(recipients, groupName, text, enc, n, p, deadline)
					if err != nil {
						return err
					}
					if noPoll {
						if opts.json {
							return printJSON(stdout, queuedDoc(groupName, list, excluded))
						}
						a.printQueued(groupName, recipients, excluded, list)
						if p == urgent {
							printHuman(stderr, humanStyles(stderr).warning.Render(urgentReminder))
						}
						return nil
					}
					if !opts.json {
						a.printQueued(groupName, recipients, excluded, list)
					}
					return a.pollQueued(cmd.Context(), st, queuedDoc(groupName, list, excluded), list, recipients)
				})
			case dryRun && groupName != "":
				if opts.json {
					doc := map[string]any{"dry_run": true, "group": groupName, "encoding": enc,
						"segments": n, "recipients": recipients}
					if len(excluded) > 0 {
						doc["excluded"] = excluded
					}
					return printJSON(stdout, doc)
				}
				fmt.Fprintf(stdout, "essai à blanc : groupe %s, %s (%s, %s chacun)\n", groupName,
					plural(len(recipients), "destinataire"), enc, fmt.Sprintf("%d SMS", n))
				writeRecipients(stdout, a.show(), recipients)
				writeExcluded(stdout, a.show(), excluded)
				return nil
			default:
				r := recipients[0]
				msg := bmessage(r.Number, text)
				if opts.json {
					return printJSON(stdout, struct {
						DryRun   bool    `json:"dry_run"`
						Alias    string  `json:"alias,omitempty"`
						Name     *string `json:"name,omitempty"`
						Number   string  `json:"number"`
						Encoding string  `json:"encoding"`
						Segments int     `json:"segments"`
						BMessage string  `json:"bmessage"`
					}{true, r.Alias, r.Name, r.Number, enc, n, msg})
				}
				if r.Alias != "" {
					fmt.Fprintln(stderr, "destinataire : "+a.show().recipient(r))
				}
				_, err := io.WriteString(stdout, a.show().scrub(msg))
				return err
			}
		},
	}
	f := cmd.Flags()
	f.BoolVar(&dryRun, "dry-run", false, "affiche le bMessage (ou les destinataires d'un groupe, ou valide --input-json) sans rien envoyer")
	f.BoolVar(&queued, "queue", false, "sans effet : tout envoi passe par la file (gardé pour compatibilité)")
	f.BoolVar(&noPoll, "no-poll", false, "met seulement en file, sans traiter la file")
	f.StringVar(&prio, "priority", "low", "priorité dans la file : low, high ou urgent (passe devant toute la file)")
	f.StringVar(&ttl, "ttl", "", "durée de validité (30m, 2h, 3d) ou échéance RFC 3339 ; défaut 24h")
	f.BoolVar(&force, "force", false, "envoie à un groupe sans demander confirmation")
	f.BoolVar(&ignoreOptOut, "ignore-opt-out", false, "passe outre le refus des SMS des destinataires, pour cet envoi seulement")
	f.StringVar(&inputJSON, "input-json", "", "SMS décrits en JSON (objet ou liste) : chemin d'un fichier, ou « - » pour l'entrée standard")
	f.BoolVar(&inputSchema, "input-json-schema", false, "écrit le schéma JSON (2020-12) de --input-json sur stdout")
	return cmd
}

// prepareRecipients turns a destination into its recipients: a number
// (normalized), or a contact or group of the address book. groupName is set
// for a group; excluded lists its members left out because they refuse SMS.
// Unless ignoreOptOut, a number or contact who refuses SMS is an optOutError;
// st may be nil for a number when there is no database. The other errors are
// usage or not-found errors, except database errors.
func prepareRecipients(st *store, dest string, ignoreOptOut bool) (recipients []recipient, groupName string,
	excluded []recipient, err error) {
	if isNumberLike(dest) {
		number, err := normalizeNumber(dest)
		if err != nil {
			return nil, "", nil, usageError{err}
		}
		r := recipient{Number: number, IgnoreOptOut: ignoreOptOut}
		if st != nil && !ignoreOptOut {
			if err := checkOptOut(st.db, r); err != nil {
				return nil, "", nil, err
			}
		}
		return []recipient{r}, "", nil, nil
	}
	return st.resolve(dest, ignoreOptOut)
}

// prepareText normalizes a text and checks that it fits in maxSegments SMS.
func prepareText(text string) (normalized, encoding string, segments int, err error) {
	if text, err = normalizeText(text); err != nil {
		return "", "", 0, usageError{err}
	}
	enc, n := smsSegments(text)
	if n > maxSegments {
		return "", "", 0, usagef("texte trop long : %d SMS (maximum %d)", n, maxSegments)
	}
	return text, enc, n, nil
}

// queuedDoc is the JSON document of the SMS just enqueued.
func queuedDoc(groupName string, list []queuedSMS, excluded []recipient) map[string]any {
	if groupName != "" {
		doc := map[string]any{"queued": true, "group": groupName, "sms": list}
		if len(excluded) > 0 {
			doc["excluded"] = excluded
		}
		return doc
	}
	return map[string]any{"queued": true, "sms": list[0]}
}

// printQueued reports the SMS just enqueued.
func (a *app) printQueued(groupName string, recipients, excluded []recipient, list []queuedSMS) {
	ok := humanStyles(a.stdout).success
	if groupName != "" {
		printHuman(a.stdout, ok.Render(fmt.Sprintf("%s pour le groupe %s (#%d à #%d), priorité %s, échéance %s",
			fmt.Sprintf("%d SMS mis en file", len(list)), groupName, list[0].ID, list[len(list)-1].ID,
			list[0].Priority, list[0].Deadline.Local().Format("2006-01-02 15:04"))))
		ids := make([]int64, len(list))
		for i, m := range list {
			ids[i] = m.ID
		}
		writeRecipients(a.stdout, a.show(), recipients, ids...)
		writeExcluded(a.stdout, a.show(), excluded)
		return
	}
	m := list[0]
	printHuman(a.stdout, ok.Render(fmt.Sprintf("en file #%d (file %s, priorité %s) pour %s, échéance %s",
		m.ID, m.Queue, m.Priority, a.show().recipient(recipients[0]), m.Deadline.Local().Format("2006-01-02 15:04"))))
}

const stillQueuedHint = "le SMS reste en file : il partira à la prochaine passe (bsms queue poll, ou le service)"

const servedHint = "le SMS reste en file : bsms serve l'enverra dès que possible"

// pollQueued runs the pass that follows send --queue (research R1–R6). The
// lock wait is bounded by --timeout: a running service may hold it. When a
// bsms serve sends the queue of this database, it follows its SMS instead.
func (a *app) pollQueued(ctx context.Context, st *store, doc map[string]any, list []queuedSMS,
	recipients []recipient) error {
	if s, ok := readServeState(st.path); ok && s.Poll {
		return a.followQueued(ctx, st, doc, list, recipients)
	}
	sum, perr := a.runPass(ctx, st, a.opts.timeout, false)
	switch {
	case perr != nil && ctx.Err() != nil:
		// Interrupted (Ctrl+C, SIGTERM): the SMS is safely queued.
		if n, _, err := st.countActive(); err == nil && n > 0 {
			sum.Pending = n
			perr = fmt.Errorf("%d %w : passe interrompue", sum.Pending, errPending)
		}
	case perr == nil:
		perr = sum.err()
	}
	if a.opts.json {
		doc["poll"] = sum
		if perr != nil {
			return queuedPollError{perr, doc}
		}
		return printJSON(a.stdout, doc)
	}
	a.printOutcomes(st, list, recipients)
	if errors.Is(perr, errPending) {
		printHuman(a.stderr, humanStyles(a.stderr).warning.Render(stillQueuedHint))
	}
	return perr
}

// printOutcomes ends a send with the result of each SMS just enqueued: an
// acceptance by the phone, never a delivery (constitution III).
func (a *app) printOutcomes(st *store, list []queuedSMS, recipients []recipient) {
	ids := make([]int64, len(list))
	for i, m := range list {
		ids[i] = m.ID
	}
	current, err := st.getAll(ids)
	if err != nil {
		return
	}
	styles := humanStyles(a.stdout)
	for i, m := range current {
		who := a.show().number(m.Number)
		if i < len(recipients) {
			who = a.show().recipient(recipients[i])
		}
		var line string
		switch m.State {
		case stateSent:
			line = styles.success.Render(fmt.Sprintf("✓ #%d accepté par le téléphone pour %s (livraison non garantie)", m.ID, who))
		case stateRejected:
			line = styles.warning.Render(fmt.Sprintf("✗ #%d rejeté par le téléphone pour %s", m.ID, who))
		case stateUnknown:
			line = styles.warning.Render(fmt.Sprintf("? #%d résultat inconnu pour %s : vérifie sur le téléphone avant de relancer", m.ID, who))
		case stateExpired:
			line = fmt.Sprintf("- #%d expiré pour %s", m.ID, who)
		case stateCancelled:
			line = fmt.Sprintf("- #%d annulé pour %s (refus des SMS)", m.ID, who)
		default:
			line = fmt.Sprintf("… #%d en attente pour %s", m.ID, who)
		}
		printHuman(a.stdout, line)
	}
}

// followPoll is how often send --queue re-reads its SMS sent by serve.
var followPoll = 250 * time.Millisecond

// followQueued waits, at most --timeout, for bsms serve to send the SMS just
// enqueued, and reports them like a pass (research R6).
func (a *app) followQueued(ctx context.Context, st *store, doc map[string]any, list []queuedSMS,
	recipients []recipient) error {
	if !a.opts.json {
		printHuman(a.stdout, "pris en charge par bsms serve")
	}
	ids := make([]int64, len(list))
	for i, m := range list {
		ids[i] = m.ID
	}
	wait, cancel := context.WithTimeout(ctx, a.opts.timeout)
	defer cancel()
	var sum passSummary
	for {
		current, err := st.getAll(ids)
		if err != nil {
			return err
		}
		sum = passSummary{Queue: st.queue}
		for _, m := range current {
			switch m.State {
			case stateSent:
				sum.Sent++
				sum.Device = m.Device
			case stateRejected:
				sum.Rejected++
			case stateUnknown:
				sum.Unknown++
			case stateExpired:
				sum.Expired++
			case stateCancelled:
				sum.Cancelled++
			case statePending, stateSending:
				sum.Pending++
			}
		}
		if sum.Pending == 0 {
			break
		}
		select {
		case <-wait.Done():
		case <-time.After(followPoll):
			continue
		}
		break
	}
	perr := sum.err()
	if a.opts.json {
		doc["poll"], doc["via"] = sum, "serve"
		if perr != nil {
			return queuedPollError{perr, doc}
		}
		return printJSON(a.stdout, doc)
	}
	printSummaryLine(a.stdout, sum)
	a.printOutcomes(st, list, recipients)
	if errors.Is(perr, errPending) {
		printHuman(a.stderr, humanStyles(a.stderr).warning.Render(servedHint))
	}
	return perr
}

// queuedPollError is a pass error after a successful send --queue: the JSON
// error carries the enqueued SMS and the summary.
type queuedPollError struct {
	err error
	doc map[string]any
}

func (e queuedPollError) Error() string { return e.err.Error() }
func (e queuedPollError) Unwrap() error { return e.err }

// readText returns the text argument, or reads standard input when the text
// is "-" or omitted with a non-terminal standard input.
const selfHint = "texte manquant : passe-le en argument ou via un pipe ; " +
	"pour t'envoyer un SMS avec bsms send \"texte\" : bsms config set " + phoneNumberS + " <numéro>"

// selfTarget gives phone.number when bsms send has only a text: one
// argument, typed at a terminal, neither a number nor a known alias
// (specs/021-send-self/contracts/cli.md); "" otherwise. Without
// phone.number, that form is an error with the hint to set it. It never
// creates the database.
func (a *app) selfTarget(args []string) (string, error) {
	if len(args) == 0 {
		return a.pipedSelfTarget()
	}
	if len(args) != 1 || !stdinTerminal(a.stdin) || isNumberLike(args[0]) {
		return "", nil
	}
	var number string
	alias := false
	err := a.withExistingStore(func(st *store) error {
		if st == nil {
			return nil
		}
		key := aliasKey(args[0])
		for _, table := range []string{"contact", "contact_group"} {
			var one int
			err := st.db.QueryRow(`SELECT 1 FROM `+table+` WHERE key = ?`, key).Scan(&one)
			if err == nil {
				alias = true
				return nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		var err error
		number, err = getSetting(st.db, phoneNumberS)
		return err
	})
	switch {
	case err != nil:
		return "", err
	case alias:
		return "", nil
	case number == "":
		return "", usagef("%s", selfHint)
	}
	return number, nil
}

// pipedSelfTarget gives phone.number to bsms send without argument: the
// text comes from a pipe (uptime | bsms send), the SMS goes to oneself.
func (a *app) pipedSelfTarget() (string, error) {
	if stdinTerminal(a.stdin) {
		return "", usagef("destinataire manquant : bsms send <destinataire> \"texte\", " +
			"ou bsms send \"texte\" pour t'envoyer un SMS")
	}
	var number string
	err := a.withExistingStore(func(st *store) error {
		if st == nil {
			return nil
		}
		var err error
		number, err = getSetting(st.db, phoneNumberS)
		return err
	})
	if err != nil {
		return "", err
	}
	if number == "" {
		return "", usagef("destinataire manquant : pour t'envoyer le texte reçu par le pipe, " +
			"bsms config set " + phoneNumberS + " <numéro> ; sinon bsms send <destinataire>")
	}
	return number, nil
}

// showNumber shows a number in the format of its country, masked with
// --mask.
func (a *app) showNumber(n string) string {
	if shown, _, _, ok := formatNumber(n); ok {
		n = shown
	}
	return a.show().number(n)
}

func readText(args []string, stdin io.Reader) (string, error) {
	if len(args) == 2 && args[1] != "-" {
		return args[1], nil
	}
	if len(args) == 1 {
		if stdinTerminal(stdin) {
			return "", usagef("texte manquant : passe-le en argument ou via un pipe")
		}
	}
	b, err := io.ReadAll(stdin)
	if err != nil {
		return "", fmt.Errorf("lecture de l'entrée standard : %w", err)
	}
	return string(b), nil
}

func newCheckCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:     "check",
		Short:   "Teste l'accès aux messages du téléphone, sans rien envoyer",
		Example: "  bsms check\n  bsms check --device AA:BB:CC:DD:EE:FF --json",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			addr, err := a.pick(ctx)
			if err != nil {
				return err
			}
			s, release, err := a.openSession(ctx, addr)
			if err != nil {
				return err
			}
			defer release()
			folders, err := s.Folders(ctx)
			if err != nil {
				return err
			}
			if a.opts.json {
				if folders == nil {
					folders = []string{}
				}
				return printJSON(a.stdout, map[string]any{"device": addr, "folders": folders})
			}
			printHuman(a.stdout, humanStyles(a.stdout).success.Render(
				fmt.Sprintf("%s : accès aux messages OK (dossiers : %s)", a.show().mac(addr), strings.Join(folders, ", "))))
			return nil
		},
	}
}

func newDevicesCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:     "devices",
		Short:   "Liste les téléphones appairés compatibles (adresse, nom, état)",
		Example: "  bsms devices\n  bsms devices --json",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			devices, err := a.phone.Devices(cmd.Context())
			if err != nil {
				return err
			}
			if len(devices) == 0 {
				return errors.New("aucun téléphone appairé compatible")
			}
			if a.opts.json {
				return printJSON(a.stdout, map[string]any{"devices": devices})
			}
			st := humanStyles(a.stdout)
			for _, d := range devices {
				state := st.disconnected.Render("déconnecté")
				if d.Connected {
					state = st.connected.Render("connecté")
				}
				printHuman(a.stdout, a.show().mac(d.Address)+"\t"+d.Name+"\t"+state)
			}
			return nil
		},
	}
}
