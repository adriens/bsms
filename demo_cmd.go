package main

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"
)

// Replaced by the tests: the seed of the demo, its clock and its phone.
var (
	demoSeed     = func() uint64 { return uint64(time.Now().UnixNano()) }
	demoNow      = time.Now
	newDemoPhone = newSimPhone
)

// simulate replaces the real phone by the simulated one: from then on,
// no D-Bus is opened (research R3). Its transfer lock lives next to the
// demo database (research R4).
func (a *app) simulate(dir string) {
	if _, sim := a.phone.(*simPhone); !sim {
		a.phone = newDemoPhone(demoSeed(), demoNow)
	}
	a.opts.device = simDeviceAddr
	a.lockDir = dir
	a.demoSeen = true
}

// seedDemo fills a new demo database: address book, then history.
func seedDemo(history bool, rnd *rand.Rand) func(*store) error {
	return func(st *store) error {
		if err := seedDemoBook(st); err != nil {
			return err
		}
		if !history {
			return nil
		}
		return seedDemoHistory(st, rnd)
	}
}

func newDemoCmd(a *app) *cobra.Command {
	var port int
	var pace string
	var noHistory, noTraffic, reset, console bool
	cmd := &cobra.Command{
		Use:   "demo",
		Short: "Lance une démonstration complète, sans téléphone ni aucun SMS réel",
		Long: "Lance bsms serve en mode SIMULATION : aucun SMS n'est envoyé, aucun téléphone ni\n" +
			"Bluetooth n'est utilisé. Un téléphone simulé accepte, refuse ou laisse en suspens les\n" +
			"SMS, avec des coupures, et un générateur met en file des messages fictifs et dépose\n" +
			"des SMS reçus fictifs (réception activée sur la base de démo), pour voir\n" +
			"l'accueil, le tableau de bord, l'API et la console vivre comme en production.\n\n" +
			"La démo a sa propre base (~/.config/bsms/demo/bsms.db), avec un carnet fictif\n" +
			"(numéros +687000001 à +687000030) et 7 jours d'historique ; BSMS_DB et --device sont\n" +
			"ignorés, la vraie base n'est jamais ouverte. Identifiants de l'API : demo / demo.\n" +
			"La base est conservée d'une démo à l'autre ; --reset la remplace par une neuve.\n\n" +
			"--console ouvre la console plein écran au lieu du journal ; la quitter arrête la démo.\n" +
			"Depuis un autre terminal : bsms console --demo.\n" +
			"Codes : 0 arrêt par Ctrl-C/SIGTERM ou sortie de la console, 1 port occupé, démo déjà\n" +
			"lancée ou fichier qui n'est pas une base de démo, 2 usage.",
		Example: "  bsms demo\n  bsms demo --pace charge\n  bsms demo --console\n  bsms demo --reset --no-history\n" +
			"  http -a demo:demo POST :8090/messages textMessage[text]=Bonjour phoneNumbers[]=demo-01",
		Args:        usageArgs(cobra.NoArgs),
		Annotations: map[string]string{stepTimeout: "true"},
		RunE: func(cmd *cobra.Command, _ []string) error {
			interval, ok := demoPaces[pace]
			switch {
			case port < 0 || port > 65535:
				return usagef("--port invalide : %d (de 0 à 65535)", port)
			case !ok:
				return usagef("--pace invalide : %q (calme, normal ou charge)", pace)
			}
			if console {
				if err := a.consoleUsage(); err != nil {
					return err
				}
			}
			if pace == "chargé" {
				pace = "charge"
			}
			if noTraffic {
				interval = 0
			}
			if reset {
				if err := a.resetDemo(); err != nil {
					return err
				}
			}
			rnd := rand.New(rand.NewPCG(demoSeed(), 0x6273_6d73))
			st, _, err := a.openDemoStore(true, demoNow, seedDemo(!noHistory, rnd))
			if err != nil {
				return err
			}
			defer st.Close()
			// The demo shows the reception too (research R11).
			if err := st.setInboxEnabled("true"); err != nil {
				return err
			}
			a.simulate(a.demoDir)
			o := serveOptions{port: port, poll: true,
				demo: &demoOptions{pace: pace, interval: interval, rnd: rnd}, quiet: console}
			if !console {
				return a.serve(cmd.Context(), st, o)
			}
			return a.serveConsole(cmd.Context(), st, o, demoNow, func(urls []string) string {
				return fmt.Sprintf("démo : tableau de bord %s/dashboard · identifiants %s / %s",
					urls[0], demoUser, demoPassword)
			})
		},
	}
	f := cmd.Flags()
	f.IntVar(&port, "port", demoPort, "port d'écoute (0 : port libre au hasard)")
	f.StringVar(&pace, "pace", "normal", "rythme du trafic fictif : calme, normal ou charge")
	f.BoolVar(&noHistory, "no-history", false, "n'ajoute pas 7 jours d'historique à une base neuve")
	f.BoolVar(&noTraffic, "no-traffic", false, "ne génère aucun message, ni envoyé ni reçu : seuls ceux soumis à l'API")
	f.BoolVar(&reset, "reset", false, "remplace la base de démo par une neuve")
	f.BoolVar(&console, "console", false, "ouvre la console plein écran au lieu du journal")
	return cmd
}

// consoleUsage checks the flags that --console of serve and demo refuses.
func (a *app) consoleUsage() error {
	switch {
	case a.opts.json:
		return usagef("--console et --json sont incompatibles")
	case a.opts.verbose:
		return usagef("--verbose n'est pas disponible avec --console : la trace brouillerait l'écran")
	case !tuiTerminal(a.stdin, a.stdout):
		return usagef(tuiNeedsTerminal)
	}
	return nil
}

// serveConsole runs serve (or the demo) in the background and the console in
// front, on a second connection so that it sees the traffic (research R8);
// note gives the console's first status line from the listening URLs.
// Leaving the console stops serve.
func (a *app) serveConsole(ctx context.Context, st *store, o serveOptions, now func() time.Time,
	note func(urls []string) string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ready := make(chan []string, 1)
	o.ready = func(urls []string) { ready <- urls }
	done := make(chan error, 1)
	go func() { done <- a.serve(ctx, st, o) }()
	var urls []string
	select {
	case urls = <-ready:
	case err := <-done:
		return err
	}
	view, err := openStore(st.path, now, 0)
	if err == nil {
		a.consoleNote = note(urls)
		err = a.runTUI(ctx, view, viewQueue)
		view.Close()
	}
	cancel()
	if serr := <-done; err == nil && !errors.Is(serr, context.Canceled) {
		err = serr
	}
	return err
}

// withDemoStore runs fn with the demo database, for bsms console --demo:
// it must exist already.
func (a *app) withDemoStore(fn func(*store) error) error {
	st, _, err := a.openDemoStore(false, demoNow, nil)
	if err != nil {
		return err
	}
	defer st.Close()
	a.simulate(filepath.Dir(st.path))
	return fn(st)
}
