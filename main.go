// Command bsms sends SMS from Linux through a paired phone, over Bluetooth.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"
)

const usage = `bsms : envoie des SMS depuis Linux via un téléphone appairé en Bluetooth

  bsms devices                            téléphones appairés compatibles
  bsms check [--device MAC]               teste l'accès aux messages, sans rien envoyer
  bsms send  [--device MAC] [--dry-run] <numéro> <texte>
                                          texte "-" : lu sur l'entrée standard

Sans --device ni variable BSMS_DEVICE, l'unique téléphone compatible est choisi.
Codes de sortie : 0 accepté par le téléphone, 1 échec, 2 usage, 3 résultat inconnu.
`

var errUsage = errors.New("usage")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	err := run(ctx, os.Args[1:])
	switch {
	case err == nil:
		return
	case errors.Is(err, errUsage):
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	fmt.Fprintln(os.Stderr, "bsms:", err)
	if errors.Is(err, errUnknown) {
		os.Exit(3)
	}
	os.Exit(1)
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errUsage
	}
	cmd := args[0]
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	addr := fs.String("device", os.Getenv("BSMS_DEVICE"), "")
	dryRun := fs.Bool("dry-run", false, "")
	timeout := fs.Duration("timeout", 30*time.Second, "")

	switch cmd {
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	case "devices", "check", "send":
	default:
		return errUsage
	}
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Print(usage)
			return nil
		}
		fmt.Fprintln(os.Stderr, "bsms:", err)
		return errUsage
	}
	if want := map[string]int{"send": 2}[cmd]; fs.NArg() != want {
		return errUsage
	}
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()

	switch cmd {
	case "devices":
		return listDevices(ctx)
	case "check":
		return check(ctx, *addr)
	}
	return send(ctx, *addr, fs.Arg(0), fs.Arg(1), *dryRun)
}

func listDevices(ctx context.Context) error {
	devices, err := smsDevices(ctx)
	if err != nil {
		return err
	}
	if len(devices) == 0 {
		return errors.New("aucun téléphone appairé compatible")
	}
	for _, d := range devices {
		state := "déconnecté"
		if d.Connected {
			state = "connecté"
		}
		fmt.Printf("%s\t%s\t%s\n", d.Address, d.Name, state)
	}
	return nil
}

func pickDevice(ctx context.Context, addr string) (string, error) {
	if addr != "" {
		return addr, nil
	}
	devices, err := smsDevices(ctx)
	if err != nil {
		return "", err
	}
	if len(devices) != 1 {
		return "", fmt.Errorf("%d téléphones compatibles : précise --device (voir bsms devices)", len(devices))
	}
	return devices[0].Address, nil
}

func check(ctx context.Context, addr string) error {
	addr, err := pickDevice(ctx, addr)
	if err != nil {
		return err
	}
	s, err := openSession(ctx, addr)
	if err != nil {
		return err
	}
	defer s.Close()
	folders, err := s.Folders(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("%s : accès aux messages OK (dossiers : %s)\n", addr, strings.Join(folders, ", "))
	return nil
}

func send(ctx context.Context, addr, number, text string, dryRun bool) error {
	if text == "-" {
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			return err
		}
		text = string(b)
	}
	number, err := normalizeNumber(number)
	if err != nil {
		return err
	}
	if text, err = normalizeText(text); err != nil {
		return err
	}
	if dryRun {
		fmt.Print(bmessage(number, text))
		return nil
	}
	if addr, err = pickDevice(ctx, addr); err != nil {
		return err
	}
	s, err := openSession(ctx, addr)
	if err != nil {
		return err
	}
	defer s.Close()
	if err := s.Send(ctx, number, text); err != nil {
		return err
	}
	fmt.Printf("accepté par le téléphone pour %s (livraison non garantie)\n", number)
	return nil
}
