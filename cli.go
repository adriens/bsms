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
	demoSeen bool
	demoNote string // first status line of the console under bsms demo --console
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
	return fn(st)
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
			"HTTP locale compatible SMS Gateway (bsms serve). bsms demo montre tout, sans téléphone\n" +
			"ni aucun SMS réel.\n\n" +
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
			if cmd.Annotations[stepTimeout] == "" {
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

	root.AddCommand(newSendCmd(a), newCheckCmd(a), newDevicesCmd(a), newQueueCmd(a),
		newContactCmd(a), newGroupCmd(a), newInboxCmd(a), newEventsCmd(a), newConfigCmd(a), newServeCmd(a), newDemoCmd(a), newTUICmd(a), newAboutCmd(a), newCompatCmd(a), newSetupCmd(a), newVersionCmd(a))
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
		prio, ttl             string
	)
	opts, stdout, stderr := a.opts, a.stdout, a.stderr
	cmd := &cobra.Command{
		Use:   "send <destinataire> [texte|-] | send <texte>",
		Short: "Envoie un SMS à un numéro, un contact ou un groupe, ou le met en file avec --queue",
		Long: "Envoie un SMS, ou le met en file avec --queue (voir bsms queue).\n\n" +
			"Avec --queue, le SMS est enregistré dans la file, puis une passe de traitement part\n" +
			"aussitôt (toute la file, par priorité, comme bsms queue poll) : s'il ne peut pas partir\n" +
			"(téléphone injoignable, autre transfert en cours), il reste en file pour la passe suivante.\n" +
			"Si bsms serve envoie la file de cette base, send --queue suit seulement ses SMS, envoyés\n" +
			"par serve, jusqu'à --timeout.\n" +
			"Codes : ceux de bsms queue poll (0 envoyé, 4 encore en attente, 1 rejeté, 3 inconnu).\n" +
			"--no-poll met seulement en file, sans contacter le téléphone.\n\n" +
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
			"une ligne « → à toi-même » le rappelle, sauf avec --json.",
		Example: `  bsms send +687000001 "Bonjour"
  bsms send "Réunion à 14 h"                     # à toi-même (phone.number)
  bsms send +33639980001 "Bonjour de Nouméa"     # tout pays, au format international
  bsms send "+44 7700 900001" "Hello"             # espaces, points, tirets et () acceptés
  bsms send "+1 (202) 555-0101" "Hi"
  bsms send rastadidi "Bonjour"
  bsms send famille "Repas dimanche à midi"
  uptime | bsms send +687000001
  bsms send --dry-run +687000001 "Test"           # affiche le bMessage sans l'envoyer
  bsms send +687000001 -- "-1 °C ce matin"        # « -- » : texte commençant par -
  bsms send --queue --priority urgent --ttl 2h rastadidi "Alerte"
  bsms send --queue --no-poll rastadidi "Plus tard"
  echo ok | bsms send --queue --force famille`,
		Args:              usageArgs(cobra.RangeArgs(1, 2)),
		Annotations:       map[string]string{stepTimeout: "true"},
		ValidArgsFunction: a.completeNames(true, true, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			switch {
			case queued && dryRun:
				return usagef("--queue et --dry-run sont incompatibles")
			case !queued && cmd.Flags().Changed("ttl"):
				return usagef("--ttl n'a de sens qu'avec --queue")
			case !queued && cmd.Flags().Changed("priority"):
				return usagef("--priority n'a de sens qu'avec --queue")
			case !queued && noPoll:
				return usagef("--no-poll n'a de sens qu'avec --queue")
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
				args = []string{self, args[0]}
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
			case queued:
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
					return a.pollQueued(cmd.Context(), st, queuedDoc(groupName, list, excluded), list)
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
			case dryRun:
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

			if groupName != "" {
				return a.sendGroup(cmd.Context(), groupName, recipients, excluded, text, enc, n)
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), opts.timeout)
			defer cancel()
			r := recipients[0]
			details := sendDetails{Alias: r.Alias, Name: r.Name, Number: r.Number, Encoding: enc, Segments: n}
			if details.Device, err = a.pick(ctx); err != nil {
				return err
			}
			s, release, err := a.openSession(ctx, details.Device)
			if err != nil {
				return err
			}
			defer release()
			stepf(a.verbose, "envoi (%s, %d SMS)", enc, n)
			switch err := s.Send(ctx, r.Number, text); {
			case errors.Is(err, errUnknown):
				return sendError{err, "unknown", details}
			case errors.Is(err, errRefused):
				return sendError{err, "refused", details}
			case err != nil:
				return err
			}
			stepf(a.verbose, "statut : accepté")
			if opts.json {
				return printJSON(stdout, struct {
					Result string `json:"result"`
					sendDetails
				}{"accepted", details})
			}
			printHuman(stdout, humanStyles(stdout).success.Render(
				fmt.Sprintf("accepté par le téléphone pour %s (livraison non garantie)", a.show().recipient(r))))
			return nil
		},
	}
	f := cmd.Flags()
	f.BoolVar(&dryRun, "dry-run", false, "affiche le bMessage (ou les destinataires d'un groupe) sans rien envoyer")
	f.BoolVar(&queued, "queue", false, "met le SMS en file d'attente puis traite la file (voir bsms queue)")
	f.BoolVar(&noPoll, "no-poll", false, "avec --queue : met seulement en file, sans traiter la file")
	f.StringVar(&prio, "priority", "low", "priorité dans la file : low, high ou urgent (passe devant toute la file) (avec --queue)")
	f.StringVar(&ttl, "ttl", "", "durée de validité (30m, 2h, 3d) ou échéance RFC 3339 ; défaut 24h (avec --queue)")
	f.BoolVar(&force, "force", false, "envoie à un groupe sans demander confirmation")
	f.BoolVar(&ignoreOptOut, "ignore-opt-out", false, "passe outre le refus des SMS des destinataires, pour cet envoi seulement")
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
func (a *app) pollQueued(ctx context.Context, st *store, doc map[string]any, list []queuedSMS) error {
	if s, ok := readServeState(st.path); ok && s.Poll {
		return a.followQueued(ctx, st, doc, list)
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
	if errors.Is(perr, errPending) {
		printHuman(a.stderr, humanStyles(a.stderr).warning.Render(stillQueuedHint))
	}
	return perr
}

// followPoll is how often send --queue re-reads its SMS sent by serve.
var followPoll = 250 * time.Millisecond

// followQueued waits, at most --timeout, for bsms serve to send the SMS just
// enqueued, and reports them like a pass (research R6).
func (a *app) followQueued(ctx context.Context, st *store, doc map[string]any, list []queuedSMS) error {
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

// groupResult is the outcome of a group send for one recipient.
type groupResult struct {
	Alias  string `json:"alias"`
	Number string `json:"number"`
	Result string `json:"result"` // accepted, rejected, unknown, not_sent
}

type groupReport struct {
	Group    string        `json:"group"`
	Device   string        `json:"device"`
	Encoding string        `json:"encoding"`
	Segments int           `json:"segments"`
	Sent     int           `json:"sent"`
	Rejected int           `json:"rejected"`
	Unknown  int           `json:"unknown"`
	NotSent  int           `json:"not_sent"`
	Results  []groupResult `json:"results"`
	// Excluded are the members left out because they refuse SMS.
	Excluded []recipient `json:"excluded,omitempty"`
}

func (r groupReport) summary() string {
	return strings.Join([]string{plural(r.Sent, "accepté"), plural(r.Rejected, "rejeté"),
		plural(r.Unknown, "inconnu"), plural(r.NotSent, "non envoyé")}, ", ")
}

// groupSendError is an incomplete group send: exit code 3 if a result is
// unknown, 1 otherwise.
type groupSendError struct{ report groupReport }

func (e groupSendError) Error() string {
	return "envoi au groupe " + e.report.Group + " incomplet : " + e.report.summary()
}

func (e groupSendError) Unwrap() error {
	if e.report.Unknown > 0 {
		return errUnknown
	}
	return nil
}

// sendGroup sends the SMS to each recipient in one MAP session. A rejected
// SMS does not stop the send; any other error stops it, the remaining
// recipients are not sent.
func (a *app) sendGroup(ctx context.Context, groupName string, recipients, excluded []recipient, text, enc string,
	n int) error {
	report := groupReport{Group: groupName, Encoding: enc, Segments: n, Results: []groupResult{}, Excluded: excluded}
	// --timeout bounds each step (connection, one SMS), as in queue poll, so
	// that a large group does not end in a spurious unknown result.
	stepCtx, cancel := context.WithTimeout(ctx, a.opts.timeout)
	defer cancel()
	var err error
	if report.Device, err = a.pick(stepCtx); err != nil {
		return err
	}
	s, release, err := a.openSession(stepCtx, report.Device)
	if err != nil {
		return err
	}
	defer release()
	st := humanStyles(a.stdout)
	stopped := false
	for i, r := range recipients {
		res := groupResult{Alias: r.Alias, Number: r.Number, Result: "not_sent"}
		if !stopped {
			stepf(a.verbose, "destinataire %d/%d : envoi (%s, %d SMS)", i+1, len(recipients), enc, n)
			sendCtx, cancel := context.WithTimeout(ctx, a.opts.timeout)
			err := s.Send(sendCtx, r.Number, text)
			cancel()
			switch {
			case err == nil:
				res.Result = "accepted"
			case errors.Is(err, errRefused):
				res.Result = "rejected"
			default:
				res.Result, stopped = "unknown", true
			}
			stepf(a.verbose, "destinataire %d/%d : %s", i+1, len(recipients), res.Result)
		}
		var line string
		who := r.Alias + " (" + a.show().number(r.Number) + ")"
		switch res.Result {
		case "accepted":
			report.Sent++
			line = st.success.Render("✓ " + who + " accepté")
		case "rejected":
			report.Rejected++
			line = st.warning.Render("✗ " + who + " rejeté")
		case "unknown":
			report.Unknown++
			line = st.warning.Render("? " + who + " résultat inconnu")
		default:
			report.NotSent++
			line = st.disconnected.Render("- " + who + " non envoyé")
		}
		report.Results = append(report.Results, res)
		if !a.opts.json {
			printHuman(a.stdout, line)
		}
	}
	if report.Sent < len(recipients) {
		return groupSendError{report}
	}
	if a.opts.json {
		return printJSON(a.stdout, report)
	}
	printHuman(a.stdout, report.summary())
	writeExcluded(a.stdout, a.show(), excluded)
	return nil
}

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
