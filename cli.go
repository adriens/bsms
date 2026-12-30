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

// newRootCmd builds the command tree. newPhone is called once the flags are
// parsed, with stderr if --verbose is set and nil otherwise.
func newRootCmd(newPhone func(verbose io.Writer) phone, opts *options, stdin io.Reader, stdout, stderr io.Writer) *cobra.Command {
	var (
		p       phone
		verbose io.Writer
		cancel  context.CancelFunc = func() {}
	)
	root := &cobra.Command{
		Use:   "bsms",
		Short: "Envoie des SMS depuis Linux via un téléphone appairé en Bluetooth",
		Long: "Envoie des SMS depuis Linux via un téléphone appairé en Bluetooth (profil MAP).\n\n" +
			"Sans --device ni variable BSMS_DEVICE, l'unique téléphone compatible est choisi.\n" +
			"Codes de sortie : 0 succès, 1 échec, 2 usage, 3 résultat inconnu.",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !opts.json {
				cmd.SetOut(stderr)
				_ = cmd.Help()
			}
			if len(args) == 0 {
				return usagef("commande manquante")
			}
			return usagef("commande inconnue : %q", args[0])
		},
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			if opts.verbose {
				verbose = stderr
			}
			p = newPhone(verbose)
			var ctx context.Context
			ctx, cancel = context.WithTimeout(cmd.Context(), opts.timeout)
			cmd.SetContext(ctx)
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
	pf.DurationVar(&opts.timeout, "timeout", 30*time.Second, "délai maximal de la commande")
	pf.BoolVar(&opts.json, "json", opts.json, "sortie JSON sur stdout, erreurs comprises")
	pf.BoolVar(&opts.verbose, "verbose", false, "affiche les étapes et la trace D-Bus sur stderr")

	pick := func(ctx context.Context) (string, error) {
		addr, err := pickDevice(ctx, p, opts.device)
		if err == nil {
			stepf(verbose, "téléphone choisi : %s", addr)
		}
		return addr, err
	}

	root.AddCommand(
		newSendCmd(&p, pick, opts, stdin, stdout, stderr, &verbose),
		newCheckCmd(&p, pick, opts, stdout, &verbose),
		newDevicesCmd(&p, opts, stdout),
	)
	return root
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

func newSendCmd(p *phone, pick func(context.Context) (string, error), opts *options, stdin io.Reader, stdout, stderr io.Writer, verbose *io.Writer) *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "send <numéro> [texte|-]",
		Short: "Envoie un SMS (texte lu sur l'entrée standard s'il est omis ou vaut -)",
		Example: `  bsms send +687123456 "Bonjour"
  uptime | bsms send +687123456
  bsms send --dry-run 06.12.34.56.78 -- "-1 °C ce matin"`,
		Args: usageArgs(cobra.RangeArgs(1, 2)),
		RunE: func(cmd *cobra.Command, args []string) error {
			text, err := readText(args, stdin)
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
			if details.Device, err = pick(ctx); err != nil {
				return err
			}
			s, err := (*p).Open(ctx, details.Device)
			if err != nil {
				return err
			}
			defer s.Close()
			stepf(*verbose, "session MAP ouverte")
			stepf(*verbose, "envoi à %s (%s, %d SMS)", number, enc, n)
			switch err := s.Send(ctx, number, text); {
			case errors.Is(err, errUnknown):
				return sendError{err, "unknown", details}
			case errors.Is(err, errRefused):
				return sendError{err, "refused", details}
			case err != nil:
				return err
			}
			stepf(*verbose, "statut : accepté")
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
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "affiche le bMessage sans rien envoyer")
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

func newCheckCmd(p *phone, pick func(context.Context) (string, error), opts *options, stdout io.Writer, verbose *io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:   "check",
		Short: "Teste l'accès aux messages du téléphone, sans rien envoyer",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			addr, err := pick(ctx)
			if err != nil {
				return err
			}
			s, err := (*p).Open(ctx, addr)
			if err != nil {
				return err
			}
			defer s.Close()
			stepf(*verbose, "session MAP ouverte")
			folders, err := s.Folders(ctx)
			if err != nil {
				return err
			}
			if opts.json {
				if folders == nil {
					folders = []string{}
				}
				return printJSON(stdout, map[string]any{"device": addr, "folders": folders})
			}
			printHuman(stdout, humanStyles(stdout).success.Render(
				fmt.Sprintf("%s : accès aux messages OK (dossiers : %s)", addr, strings.Join(folders, ", "))))
			return nil
		},
	}
}

func newDevicesCmd(p *phone, opts *options, stdout io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:   "devices",
		Short: "Liste les téléphones appairés compatibles (adresse, nom, état)",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			devices, err := (*p).Devices(cmd.Context())
			if err != nil {
				return err
			}
			if len(devices) == 0 {
				return errors.New("aucun téléphone appairé compatible")
			}
			if opts.json {
				return printJSON(stdout, map[string]any{"devices": devices})
			}
			st := humanStyles(stdout)
			for _, d := range devices {
				state := st.disconnected.Render("déconnecté")
				if d.Connected {
					state = st.connected.Render("connecté")
				}
				printHuman(stdout, d.Address+"\t"+d.Name+"\t"+state)
			}
			return nil
		},
	}
}
