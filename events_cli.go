package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"
)

// eventsHelp lists the events of the catalogue, for bsms events --help.
func eventsHelp() string {
	var b strings.Builder
	b.WriteString("Événements (--name) :\n")
	for _, name := range eventNames {
		k := eventKinds[name]
		fmt.Fprintf(&b, "  %-22s %s %s\n", name, padRight(k.Symbol+" "+k.Label, 24), k.Level)
	}
	b.WriteString("\nOrigines (--source) : " + strings.Join(eventSources, ", ") +
		" (backfill : issues reprises à la mise à jour)\n")
	return b.String()
}

func newEventsCmd(a *app) *cobra.Command {
	var (
		since, until, level string
		sms, received       int64
		names, sources      []string
		limit               int
		follow              bool
	)
	cmd := &cobra.Command{
		Use:   "events",
		Short: "Affiche le journal d'événements : ce qui est arrivé, d'où, et quand",
		Long: "Affiche le journal d'événements, du plus récent au plus ancien : mises en file,\n" +
			"envois, échecs, annulations, réceptions… consignés par la CLI, serve, l'API et la\n" +
			"console dans la base, au moment même où ils arrivent. Aucun numéro ni texte n'y figure.\n\n" +
			"Avec --follow, affiche les derniers puis chaque nouvel événement, de n'importe quel\n" +
			"processus, jusqu'à Ctrl-C. L'API les lit avec un curseur : GET /events?after=<seq>.\n\n" +
			eventsHelp(),
		Example: "  bsms events\n  bsms events --sms 42\n  bsms events --level warn --since 24h\n" +
			"  bsms events --follow --source api\n  bsms events --name sent --name rejected --json",
		Args: usageArgs(cobra.NoArgs),
	}
	fl := cmd.Flags()
	fl.StringVar(&since, "since", "", "depuis : durée (2h, 7d) ou date (2027-01-01, RFC 3339)")
	fl.StringVar(&until, "until", "", "jusqu'à cette date incluse (2027-01-01, RFC 3339)")
	fl.Int64Var(&sms, "sms", 0, "seulement le SMS envoyé #id (mise en file, issue, rejeu)")
	fl.Int64Var(&received, "received", 0, "seulement le SMS reçu #id")
	fl.StringVar(&level, "level", "", "niveau minimal : info, warn ou error")
	fl.StringArrayVar(&names, "name", nil, "seulement cet événement (répétable, liste ci-dessus)")
	fl.StringArrayVar(&sources, "source", nil, "seulement cette origine (répétable)")
	fl.IntVar(&limit, "limit", 50, "nombre maximal d'événements affichés")
	fl.BoolVar(&follow, "follow", false, "suit les nouveaux événements jusqu'à Ctrl-C")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if limit <= 0 {
			return usagef("--limit doit être positif")
		}
		if follow && until != "" {
			return usagef("--until et --follow sont incompatibles")
		}
		if _, ok := levelRanks[level]; level != "" && !ok {
			return usagef("--level invalide : %q (info, warn ou error)", level)
		}
		for _, n := range names {
			if _, ok := eventKinds[n]; !ok {
				return usagef("--name inconnu : %q (voir bsms events --help)", n)
			}
		}
		for _, s := range sources {
			if !slices.Contains(eventSources, s) {
				return usagef("--source inconnue : %q (%s)", s, strings.Join(eventSources, ", "))
			}
		}
		if sms < 0 || received < 0 {
			return usagef("identifiant invalide")
		}
		return a.withStore(func(st *store) error {
			f := eventFilter{SMS: sms, Received: received, Level: level, Names: names, Sources: sources, Limit: limit}
			var err error
			if since != "" {
				if f.Since, err = parseInstant("--since", since, st.now(), true, false); err != nil {
					return err
				}
			}
			if until != "" {
				if f.Until, err = parseInstant("--until", until, st.now(), false, true); err != nil {
					return err
				}
			}
			if follow {
				return a.followEvents(cmd.Context(), st, f)
			}
			list, err := st.events(f)
			if err != nil {
				return err
			}
			if a.opts.json {
				total, err := st.countEvents(f)
				if err != nil {
					return err
				}
				return printJSON(a.stdout, map[string]any{"events": list, "total": total})
			}
			if len(list) == 0 {
				printHuman(a.stdout, "aucun événement")
				return nil
			}
			today := st.now().Local().Format(time.DateOnly)
			st2 := humanStyles(a.stdout)
			for _, e := range list {
				fmt.Fprintln(a.stdout, eventRow(e, st2, today))
			}
			return nil
		})
	}
	return cmd
}

// followEvents shows the last matching events, oldest first, then each new
// one until ctx ends (Ctrl-C: code 0).
func (a *app) followEvents(ctx context.Context, st *store, f eventFilter) error {
	from, err := st.lastSeq()
	if err != nil {
		return err
	}
	f.UpTo = from
	first, err := st.events(f)
	if err != nil {
		return err
	}
	f.UpTo, f.Limit = 0, 0
	slices.Reverse(first)
	styles := humanStyles(a.stdout)
	show := func(evs []event) {
		for _, e := range evs {
			if a.opts.json {
				printJSONLine(a.stdout, e)
			} else {
				fmt.Fprintln(a.stdout, eventRow(e, styles, time.Now().Local().Format(time.DateOnly)))
			}
		}
	}
	show(first)
	fl := st.follow(ctx, from, f)
	defer fl.Close()
	for {
		evs, err := fl.next(ctx)
		show(evs)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// eventRow is one line of bsms events: date, level, origin, then the event
// as in the log (contracts/cli.md).
func eventRow(e event, st styles, today string) string {
	l := e.Time.Local()
	when := l.Format("02/01 15:04:05")
	if l.Format(time.DateOnly) == today {
		when = "      " + l.Format("15:04:05")
	}
	level := eventLevel(e.Event)
	return st.disconnected.Render(when) + "  " + levelColors[level].Render(levelNames[level]) + "  " +
		padRight(sourceLabel(e.Source), 8) + " " + eventText(e, st, e.Source)
}

func padRight(s string, n int) string {
	if w := ansi.StringWidth(s); w < n {
		return s + strings.Repeat(" ", n-w)
	}
	return s
}
