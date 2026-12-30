package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// app holds what the commands share once the flags are parsed.
type app struct {
	opts           *options
	stdin          io.Reader
	stdout, stderr io.Writer
	openStore      func() (*store, error)
	lockDir        string // transfer lock, independent of the database
	phone          phone
	verbose        io.Writer // stderr with --verbose, nil otherwise
}

// pick chooses the phone: --device (or BSMS_DEVICE), otherwise the only
// compatible paired phone.
func (a *app) pick(ctx context.Context) (string, error) {
	addr, err := pickDevice(ctx, a.phone, a.opts.device)
	if err == nil {
		stepf(a.verbose, "téléphone choisi : %s", addr)
	}
	return addr, err
}

// withStore opens the database for the duration of fn.
func (a *app) withStore(fn func(*store) error) error {
	st, err := a.openStore()
	if err != nil {
		return err
	}
	defer st.Close()
	return fn(st)
}

// stepTimeout marks the commands where --timeout bounds each step rather
// than the whole command.
const stepTimeout = "stepTimeout"

// newRootCmd builds the command tree. newPhone is called once the flags are
// parsed, with stderr if --verbose is set and nil otherwise. openStore opens
// the queue database; lockDir holds the Bluetooth transfer lock.
func newRootCmd(newPhone func(verbose io.Writer) phone, openStore func() (*store, error), lockDir string,
	opts *options, stdin io.Reader, stdout, stderr io.Writer) *cobra.Command {
	a := &app{opts: opts, stdin: stdin, stdout: stdout, stderr: stderr, openStore: openStore, lockDir: lockDir}
	cancel := context.CancelFunc(func() {})
	root := &cobra.Command{
		Use:   "bsms",
		Short: "Envoie des SMS depuis Linux via un téléphone appairé en Bluetooth",
		Long: "Envoie des SMS depuis Linux via un téléphone appairé en Bluetooth (profil MAP),\n" +
			"immédiatement ou via une file d'attente (bsms send --queue, bsms queue).\n\n" +
			"Sans --device ni variable BSMS_DEVICE, l'unique téléphone compatible est choisi.\n" +
			"Variables : BSMS_DEVICE, BSMS_DB (base de la file, défaut ~/.config/bsms/bsms.db),\n" +
			"BSMS_RETENTION (conservation de l'historique, défaut 30d).\n" +
			"Codes de sortie : 0 succès, 1 échec, 2 usage, 3 résultat inconnu, 4 SMS encore en attente.",
		Args: cobra.ArbitraryArgs,
		RunE: helpOrUsage(opts, stderr),
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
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
	pf.DurationVar(&opts.timeout, "timeout", 30*time.Second, "délai maximal de la commande (de chaque étape pour queue poll)")
	pf.BoolVar(&opts.json, "json", opts.json, "sortie JSON sur stdout, erreurs comprises")
	pf.BoolVar(&opts.verbose, "verbose", false, "affiche les étapes et la trace D-Bus sur stderr")

	root.AddCommand(newSendCmd(a), newCheckCmd(a), newDevicesCmd(a), newQueueCmd(a))
	return root
}

// helpOrUsage shows the help of a command run without a valid subcommand,
// and fails with a usage error.
func helpOrUsage(opts *options, stderr io.Writer) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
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
		dryRun, queued bool
		prio, ttl      string
	)
	opts, stdout, stderr := a.opts, a.stdout, a.stderr
	cmd := &cobra.Command{
		Use:   "send <numéro> [texte|-]",
		Short: "Envoie un SMS, ou le met en file avec --queue (texte lu sur l'entrée standard s'il est omis ou vaut -)",
		Example: `  bsms send +687000001 "Bonjour"
  uptime | bsms send +687000001
  bsms send --dry-run 06.00.00.00.01 -- "-1 °C ce matin"
  bsms send --queue --priority urgent --ttl 2h +687000001 "Alerte"
  echo ok | bsms send --queue +687000001`,
		Args: usageArgs(cobra.RangeArgs(1, 2)),
		RunE: func(cmd *cobra.Command, args []string) error {
			switch {
			case queued && dryRun:
				return usagef("--queue et --dry-run sont incompatibles")
			case !queued && cmd.Flags().Changed("ttl"):
				return usagef("--ttl n'a de sens qu'avec --queue")
			case !queued && cmd.Flags().Changed("priority"):
				return usagef("--priority n'a de sens qu'avec --queue")
			}
			p, err := parsePriority(prio)
			if err != nil {
				return err
			}
			text, err := readText(args, a.stdin)
			if err != nil {
				return err
			}
			number, err := normalizeNumber(args[0])
			if err != nil {
				return usageError{err}
			}
			if text, err = normalizeText(text); err != nil {
				return usageError{err}
			}
			enc, n := smsSegments(text)
			if n > maxSegments {
				return usagef("texte trop long : %d SMS (maximum %d)", n, maxSegments)
			}
			if n > 1 && !opts.json {
				printHuman(stderr, humanStyles(stderr).warning.Render(
					fmt.Sprintf("avertissement : texte de %d SMS (%s), découpé par le téléphone", n, enc)))
			}
			if queued {
				return a.withStore(func(st *store) error {
					deadline, err := parseTTL(ttl, st.now())
					if err != nil {
						return err
					}
					m, err := st.enqueue(number, text, enc, n, p, deadline)
					if err != nil {
						return err
					}
					if opts.json {
						return printJSON(stdout, map[string]any{"queued": true, "sms": m})
					}
					printHuman(stdout, humanStyles(stdout).success.Render(fmt.Sprintf(
						"en file #%d (file %s, priorité %s) pour %s, échéance %s",
						m.ID, m.Queue, m.Priority, m.Number, m.Deadline.Local().Format("2006-01-02 15:04"))))
					if p == urgent {
						printHuman(stderr, humanStyles(stderr).warning.Render(urgentReminder))
					}
					return nil
				})
			}
			msg := bmessage(number, text)
			if dryRun {
				if opts.json {
					return printJSON(stdout, struct {
						DryRun   bool   `json:"dry_run"`
						Number   string `json:"number"`
						Encoding string `json:"encoding"`
						Segments int    `json:"segments"`
						BMessage string `json:"bmessage"`
					}{true, number, enc, n, msg})
				}
				_, err := io.WriteString(stdout, msg)
				return err
			}

			ctx := cmd.Context()
			details := sendDetails{Number: number, Encoding: enc, Segments: n}
			if details.Device, err = a.pick(ctx); err != nil {
				return err
			}
			s, release, err := a.openSession(ctx, details.Device)
			if err != nil {
				return err
			}
			defer release()
			stepf(a.verbose, "envoi à %s (%s, %d SMS)", number, enc, n)
			switch err := s.Send(ctx, number, text); {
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
				fmt.Sprintf("accepté par le téléphone pour %s (livraison non garantie)", number)))
			return nil
		},
	}
	f := cmd.Flags()
	f.BoolVar(&dryRun, "dry-run", false, "affiche le bMessage sans rien envoyer")
	f.BoolVar(&queued, "queue", false, "met le SMS en file d'attente au lieu de l'envoyer (voir bsms queue)")
	f.StringVar(&prio, "priority", "low", "priorité dans la file : low, high ou urgent (avec --queue)")
	f.StringVar(&ttl, "ttl", "", "durée de validité (30m, 2h, 3d) ou échéance RFC 3339 ; défaut 24h (avec --queue)")
	return cmd
}

// readText returns the text argument, or reads standard input when the text
// is "-" or omitted with a non-terminal standard input.
func readText(args []string, stdin io.Reader) (string, error) {
	if len(args) == 2 && args[1] != "-" {
		return args[1], nil
	}
	if len(args) == 1 {
		if isTerminal(stdin) {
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
				fmt.Sprintf("%s : accès aux messages OK (dossiers : %s)", addr, strings.Join(folders, ", "))))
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
				printHuman(a.stdout, d.Address+"\t"+d.Name+"\t"+state)
			}
			return nil
		},
	}
}
