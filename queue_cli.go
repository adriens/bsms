package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"
)

func newQueueCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "queue",
		Short: "Gère la file d'attente des SMS (list, history, dlq, poll, cancel, priority, replay, delete, purge)",
		Long: "Gère la file d'attente « default » des SMS mis en file par bsms send --queue.\n\n" +
			"Les SMS partent par priorité (urgent avant high avant low), puis du plus ancien au plus\n" +
			"récent. L'ordre est relu avant chaque SMS : un urgent mis en file pendant une passe part\n" +
			"juste après le SMS en cours d'envoi. Les SMS partent lors d'un traitement : bsms queue\n" +
			"poll, la passe que bsms send --queue lance aussitôt (sauf avec --no-poll), ou en continu\n" +
			"par bsms serve.\n" +
			"Un SMS dont l'échéance (--ttl) est passée n'est jamais envoyé.\n" +
			"La DLQ regroupe les SMS rejetés, au résultat inconnu ou expirés ; bsms queue replay\n" +
			"en remet un en file.\n\n" +
			"bsms queue cancel annule un SMS en attente en gardant une trace (état annulé) ;\n" +
			"bsms queue delete et bsms queue purge suppriment définitivement. Les SMS terminés\n" +
			"sont gardés sans limite, sauf délai de conservation : bsms config set retention 90d\n" +
			"(0 = illimitée, par défaut).",
		Example: `  bsms send --queue --priority urgent +687000001 "Alerte"
  bsms queue list
  bsms queue poll
  bsms queue dlq`,
		Args: cobra.ArbitraryArgs,
		RunE: helpOrUsage(a.opts, a.stderr),
	}
	cmd.AddCommand(newQueueListCmd(a), newQueueHistoryCmd(a), newQueueDLQCmd(a), newQueuePollCmd(a),
		newQueueCancelCmd(a), newQueuePriorityCmd(a), newQueueReplayCmd(a), newQueueDeleteCmd(a), newQueuePurgeCmd(a))
	return cmd
}

func newQueueListCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Short:   "Liste les SMS en attente, dans l'ordre d'envoi",
		Example: "  bsms queue list\n  bsms queue list --json",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(*cobra.Command, []string) error {
			return a.withStore(func(st *store) error {
				list, err := st.listPending()
				if err != nil {
					return err
				}
				if a.opts.json {
					return printJSON(a.stdout, map[string]any{"queue": st.queue, "sms": list})
				}
				if len(list) == 0 {
					printHuman(a.stdout, "file "+st.queue+" : vide")
				}
				r := newRenderer(a.stdout, st.now(), a.show())
				var rows [][]string
				for _, m := range list {
					rows = append(rows, r.pendingRow(m))
				}
				if rows != nil {
					writeTable(a.stdout, pendingHeaders, rows)
				}
				return nil
			})
		},
	}
}

// finishedFlags adds --state and --limit to history and dlq.
func finishedFlags(cmd *cobra.Command, states []string, state *string, limit *int) func() error {
	cmd.Flags().StringVar(state, "state", "", "filtre sur un état : "+strings.Join(states, ", "))
	cmd.Flags().IntVar(limit, "limit", 20, "nombre maximal de SMS affichés")
	return func() error {
		if *state != "" && !slices.Contains(states, *state) {
			return usagef("état invalide : %q (%s)", *state, strings.Join(states, ", "))
		}
		if *limit <= 0 {
			return usagef("--limit doit être positif")
		}
		return nil
	}
}

func newQueueHistoryCmd(a *app) *cobra.Command {
	var (
		state  string
		limit  int
		origin string
	)
	cmd := &cobra.Command{
		Use:   "history",
		Short: "Liste les SMS terminés, du plus récent au plus ancien",
		Long: "Liste les SMS terminés de la file, du plus récent au plus ancien.\n\n" +
			"--origin phone liste les SMS envoyés depuis le téléphone lui-même (relevés par\n" +
			"bsms serve, bsms inbox fetch ou importés par bsms import phone) ; --origin all\n" +
			"mêle les deux, avec une colonne ORIGINE.",
		Example: "  bsms queue history\n  bsms queue history --state sent --limit 5\n  bsms queue history --origin all",
		Args:    usageArgs(cobra.NoArgs),
	}
	check := finishedFlags(cmd, finalStates, &state, &limit)
	cmd.Flags().StringVar(&origin, "origin", originBsms, "origine des SMS : bsms, phone ou all")
	cmd.RunE = func(*cobra.Command, []string) error {
		if err := check(); err != nil {
			return err
		}
		if !slices.Contains([]string{originBsms, originPhone, "all"}, origin) {
			return usagef("origine invalide : %q (bsms, phone, all)", origin)
		}
		return a.withStore(func(st *store) error {
			if origin != originBsms {
				return a.mixedHistory(st, origin, state, limit)
			}
			list, err := st.history(state, limit)
			if err != nil {
				return err
			}
			if a.opts.json {
				return printJSON(a.stdout, map[string]any{"queue": st.queue, "sms": list})
			}
			if len(list) == 0 {
				printHuman(a.stdout, "file "+st.queue+" : historique vide")
			}
			r := newRenderer(a.stdout, st.now(), a.show())
			var rows [][]string
			for _, m := range list {
				rows = append(rows, r.historyRow(m))
			}
			if rows != nil {
				writeTable(a.stdout, historyHeaders, rows)
			}
			return nil
		})
	}
	return cmd
}

func newQueueDLQCmd(a *app) *cobra.Command {
	var (
		state string
		limit int
	)
	cmd := &cobra.Command{
		Use:   "dlq",
		Short: "Liste la DLQ : SMS rejetés, au résultat inconnu ou expirés, avec le total par état",
		Example: "  bsms queue dlq\n  bsms queue dlq --state unknown\n" +
			"  bsms queue replay 12 --ttl 1h",
		Args: usageArgs(cobra.NoArgs),
	}
	check := finishedFlags(cmd, dlqStates, &state, &limit)
	cmd.RunE = func(*cobra.Command, []string) error {
		if err := check(); err != nil {
			return err
		}
		return a.withStore(func(st *store) error {
			list, err := st.dlq(state, limit)
			if err != nil {
				return err
			}
			totals, err := st.dlqTotals()
			if err != nil {
				return err
			}
			if a.opts.json {
				return printJSON(a.stdout, map[string]any{"queue": st.queue, "sms": list, "totals": totals})
			}
			r := newRenderer(a.stdout, st.now(), a.show())
			var rows [][]string
			for _, m := range list {
				rows = append(rows, r.dlqRow(m))
			}
			if rows != nil {
				writeTable(a.stdout, dlqHeaders, rows)
			}
			printHuman(a.stdout, fmt.Sprintf("DLQ file %s : %d SMS (résultat inconnu %d, expiré %d, rejeté %d)",
				st.queue, totals[stateUnknown]+totals[stateExpired]+totals[stateRejected],
				totals[stateUnknown], totals[stateExpired], totals[stateRejected]))
			return nil
		})
	}
	return cmd
}

// watchSleep is replaced by the tests.
var watchSleep = sleepCtx

func newQueuePollCmd(a *app) *cobra.Command {
	var watchMode, plain bool
	cmd := &cobra.Command{
		Use:   "poll",
		Short: "Envoie les SMS en file : une passe, ou en continu avec --watch",
		Long: "Envoie les SMS en attente un par un, par priorité puis ancienneté, sur une seule\n" +
			"session Bluetooth ; les SMS échus passent « expiré » sans être envoyés.\n" +
			"--timeout s'applique à chaque étape (connexion, envoi d'un SMS).\n" +
			"Codes : 0 file traitée, 1 SMS rejeté ou erreur, 3 résultat inconnu, 4 SMS encore en attente.\n\n" +
			"Avec --watch, traite la file en continu jusqu'à Ctrl-C/SIGTERM : une ligne de journal\n" +
			"par événement, sans numéro ni texte (stderr, ou JSON Lines sur stdout avec --json).\n\n" +
			"Dans un terminal, une ligne animée montre l'étape en cours (connexion, envoi #n n/N,\n" +
			"attente, nouvel essai) et un récapitulatif termine l'affichage. Hors terminal, avec\n" +
			"--json, --plain ou TERM=dumb, la sortie reste le journal brut.",
		Example:     "  bsms queue poll\n  bsms queue poll --watch\n  bsms queue poll --watch --plain\n  bsms queue poll --watch --json",
		Args:        usageArgs(cobra.NoArgs),
		Annotations: map[string]string{stepTimeout: "true"},
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.withStore(func(st *store) error {
				if watchMode {
					if liveEnabled(a.stderr, a.opts.json, plain) {
						return a.watchLive(cmd.Context(), st)
					}
					ps := a.newPass(st, 0)
					ps.log = eventLogger(a.opts.json, a.stdout, newLogSink(a.stderr, false))
					return ps.watch(cmd.Context(), watchSleep)
				}
				sum, err := a.runPass(cmd.Context(), st, 0, plain)
				if err != nil {
					return err
				}
				if a.opts.json {
					if err := sum.err(); err != nil {
						return pollError{err, sum}
					}
					return printJSON(a.stdout, sum)
				}
				return sum.err()
			})
		},
	}
	cmd.Flags().BoolVar(&watchMode, "watch", false, "traite la file en continu jusqu'à Ctrl-C ou SIGTERM")
	cmd.Flags().BoolVar(&plain, "plain", false, "journal brut, sans affichage animé, même dans un terminal")
	return cmd
}

func printSummaryLine(w io.Writer, sum passSummary) {
	printHuman(w, fmt.Sprintf("file %s : %s, %s, %s, %s, %d en attente", sum.Queue,
		plural(sum.Sent, "envoyé"), plural(sum.Rejected, "rejeté"), plural(sum.Unknown, "inconnu"),
		plural(sum.Expired, "expiré"), sum.Pending)+cancelledNote(sum))
}

// cancelledNote mentions the SMS cancelled for opt-out, only when there are.
func cancelledNote(sum passSummary) string {
	if sum.Cancelled == 0 {
		return ""
	}
	return ", " + plural(sum.Cancelled, "annulé") + " (refus des SMS)"
}

// liveRefresh is replaced by the tests (0: no redraw goroutine).
var liveRefresh = liveInterval

func (a *app) newPass(st *store, lockWait time.Duration) pass {
	return pass{st: st, phone: a.phone, pick: a.pick, lockDir: a.lockDir, lockWait: lockWait,
		step: a.opts.timeout, verbose: a.verbose}
}

// livePass returns a pass drawn on live, counting its events in recap.
func (a *app) livePass(st *store, lockWait time.Duration, live *liveDisplay, recap *liveSummary) pass {
	if _, sim := a.phone.(*simPhone); a.verbose != nil && !sim {
		a.verbose = live
		a.phone = a.newPhone(live)
	}
	ps := a.newPass(st, lockWait)
	ps.status = live.Set
	ps.log = func(e event) {
		recap.count(e)
		live.Println(liveEventLine(e, live.st))
	}
	return ps
}

// runPass performs a single pass, used by queue poll and send --queue. On a
// terminal it draws the animated display on stderr and the recap table on
// stdout; otherwise it prints the summary line, except in JSON mode where the
// caller prints the summary. Its error is a database, lock or context error.
func (a *app) runPass(ctx context.Context, st *store, lockWait time.Duration, plain bool) (passSummary, error) {
	if !liveEnabled(a.stderr, a.opts.json, plain) {
		sum, err := a.newPass(st, lockWait).run(ctx)
		if err == nil && !a.opts.json {
			printSummaryLine(a.stdout, sum)
		}
		return sum, err
	}
	start := time.Now()
	live := newLiveDisplay(a.stderr, liveRefresh)
	defer live.Stop()
	sum, err := a.livePass(st, lockWait, live, &liveSummary{}).run(ctx)
	live.Stop()
	if err != nil {
		return sum, err
	}
	if isTTY(a.stdout) {
		writeLiveSummary(a.stdout, liveSummary{Queue: sum.Queue, Sent: sum.Sent, Rejected: sum.Rejected,
			Unknown: sum.Unknown, Expired: sum.Expired, Pending: sum.Pending, Duration: time.Since(start)})
	} else {
		printSummaryLine(a.stdout, sum)
	}
	return sum, nil
}

// watchLive runs queue poll --watch with the animated display on stderr and,
// on a terminal stdout, a recap table when it stops.
func (a *app) watchLive(ctx context.Context, st *store) error {
	start := time.Now()
	live := newLiveDisplay(a.stderr, liveRefresh)
	defer live.Stop()
	recap := liveSummary{Queue: st.queue}
	if err := a.livePass(st, 0, live, &recap).watch(ctx, watchSleep); err != nil {
		return err
	}
	live.Stop()
	if isTTY(a.stdout) {
		var err error
		if recap.Pending, _, err = st.countActive(); err != nil {
			return err
		}
		recap.Duration = time.Since(start)
		writeLiveSummary(a.stdout, recap)
	}
	return nil
}

func plural(n int, word string) string {
	if n > 1 {
		word += "s"
	}
	return fmt.Sprintf("%d %s", n, word)
}

// eventLogger writes one line per event: JSON Lines on stdout with --json,
// a line with a level in the log otherwise.
func eventLogger(jsonMode bool, stdout io.Writer, logs *logSink) func(event) {
	if jsonMode {
		return func(e event) { printJSONLine(stdout, e) }
	}
	logs.self = sourceCLI
	return logs.event
}

func newQueueCancelCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:     "cancel <id>",
		Short:   "Annule un SMS en attente",
		Example: "  bsms queue cancel 12",
		Args:    usageArgs(cobra.ExactArgs(1)),
		RunE: func(_ *cobra.Command, args []string) error {
			id, err := parseID(args[0])
			if err != nil {
				return err
			}
			return a.withStore(func(st *store) error {
				m, err := st.cancel(id)
				if err != nil {
					return err
				}
				if a.opts.json {
					return printJSON(a.stdout, map[string]any{"queue": st.queue, "sms": m})
				}
				printHuman(a.stdout, fmt.Sprintf("#%d annulé", m.ID))
				return nil
			})
		},
	}
}

func newQueuePriorityCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:     "priority <id> low|high|urgent",
		Short:   "Change la priorité d'un SMS en attente",
		Example: "  bsms queue priority 12 urgent",
		Args:    usageArgs(cobra.ExactArgs(2)),
		RunE: func(_ *cobra.Command, args []string) error {
			id, err := parseID(args[0])
			if err != nil {
				return err
			}
			p, err := parsePriority(args[1])
			if err != nil {
				return err
			}
			return a.withStore(func(st *store) error {
				before, err := st.get(id)
				if err != nil {
					return err
				}
				m, err := st.setPriority(id, p)
				if err != nil {
					return err
				}
				if a.opts.json {
					return printJSON(a.stdout, map[string]any{"queue": st.queue, "sms": m})
				}
				printHuman(a.stdout, fmt.Sprintf("#%d : priorité %s → %s", m.ID, before.Priority, m.Priority))
				if p == urgent && !a.opts.json {
					printHuman(a.stderr, humanStyles(a.stderr).warning.Render(urgentReminder))
				}
				return nil
			})
		},
	}
}

func newQueueReplayCmd(a *app) *cobra.Command {
	var prio, ttl string
	cmd := &cobra.Command{
		Use:     "replay <id>",
		Short:   "Remet en file un SMS de la DLQ (nouvel SMS lié à l'original, nouvelle échéance)",
		Example: "  bsms queue replay 12 --ttl 1h\n  bsms queue replay 12 --priority urgent",
		Args:    usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := parseID(args[0])
			if err != nil {
				return err
			}
			var p *priority
			if cmd.Flags().Changed("priority") {
				v, err := parsePriority(prio)
				if err != nil {
					return err
				}
				p = &v
			}
			return a.withStore(func(st *store) error {
				deadline, err := parseTTL(ttl, st.now())
				if err != nil {
					return err
				}
				m, err := st.replay(id, p, deadline)
				if err != nil {
					return err
				}
				if a.opts.json {
					return printJSON(a.stdout, map[string]any{"queue": st.queue, "replayed": id, "sms": m})
				}
				printHuman(a.stdout, humanStyles(a.stdout).success.Render(fmt.Sprintf(
					"#%d rejoué en #%d (priorité %s, échéance %s)",
					id, m.ID, m.Priority, m.Deadline.Local().Format("2006-01-02 15:04"))))
				if m.Priority == urgent {
					printHuman(a.stderr, humanStyles(a.stderr).warning.Render(urgentReminder))
				}
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&prio, "priority", "", "nouvelle priorité : low, high ou urgent (défaut : celle d'origine)")
	cmd.Flags().StringVar(&ttl, "ttl", "", "durée de validité (30m, 2h, 3d) ou échéance RFC 3339 ; défaut 24h")
	return cmd
}

// renderer formats the human lines of the queue commands.
type renderer struct {
	st    styles
	today string
	d     display
}

func newRenderer(w io.Writer, now time.Time, d display) renderer {
	return renderer{humanStyles(w), now.Local().Format("2006-01-02"), d}
}

// when shows only the time for today.
func (r renderer) when(t instant) string {
	l := t.Local()
	if l.Format("2006-01-02") == r.today {
		return l.Format("15:04")
	}
	return l.Format("2006-01-02 15:04")
}

func preview(text string) string {
	text = strings.ReplaceAll(text, "\r\n", " ")
	if utf8.RuneCountInString(text) > 20 {
		text = string([]rune(text)[:20]) + "…"
	}
	return "« " + text + " »"
}

func pad(s string, n int) string {
	return s + strings.Repeat(" ", max(0, n-utf8.RuneCountInString(s)))
}

func (r renderer) state(m queuedSMS) string {
	label := stateLabels[m.State]
	switch m.State {
	case stateSent:
		return r.st.success.Render(label)
	case stateRejected, stateUnknown:
		return r.st.warning.Render(label)
	case stateExpired, stateCancelled:
		return r.st.disconnected.Render(label)
	}
	return label
}

// smsRecipient shows the recipient of a queued SMS: "alias (number)", or
// "group/alias (number)" for a group send.
func (r renderer) recipient(m queuedSMS) string {
	who := r.d.number(m.Number)
	if m.Alias != nil {
		name := *m.Alias
		if m.Group != nil {
			name = *m.Group + "/" + name
		}
		who = name + " (" + who + ")"
	}
	if m.MeshNode != nil {
		who += " · mesh " + *m.MeshNode
	}
	return who
}

var (
	pendingHeaders = []string{"SMS", "PRIORITÉ", "DESTINATAIRE", "TEXTE", "ÉTAT", "SOUMIS", "ÉCHÉANCE", "TENTATIVES", "ERREUR"}
	historyHeaders = []string{"SMS", "ÉTAT", "SOUMIS", "FIN", "DESTINATAIRE", "TEXTE"}
	dlqHeaders     = []string{"SMS", "ÉTAT", "SOUMIS", "FIN", "PRIORITÉ", "DESTINATAIRE", "TEXTE", "TENTATIVES", "ERREUR", "REJOUÉ"}
)

func (r renderer) pendingRow(m queuedSMS) []string {
	state := ""
	if m.State == stateSending {
		state = r.state(m)
	}
	return []string{fmt.Sprintf("#%d", m.ID), m.Priority.String(), r.recipient(m), preview(m.Text), state,
		r.when(m.EnqueuedAt), r.when(m.Deadline), attempts(m), deref(m.LastError)}
}

// attempts is empty for an SMS never tried.
func attempts(m queuedSMS) string {
	if m.Attempts == 0 {
		return ""
	}
	return fmt.Sprint(m.Attempts)
}

func (r renderer) finishedAt(m queuedSMS) string {
	if m.FinishedAt == nil {
		return ""
	}
	return r.when(*m.FinishedAt)
}

func (r renderer) historyRow(m queuedSMS) []string {
	return []string{fmt.Sprintf("#%d", m.ID), r.state(m), r.when(m.EnqueuedAt), r.finishedAt(m), r.recipient(m), preview(m.Text)}
}

func (r renderer) dlqRow(m queuedSMS) []string {
	replayed := ""
	if m.ReplayedAs != nil {
		replayed = fmt.Sprintf("#%d", *m.ReplayedAs)
	}
	return []string{fmt.Sprintf("#%d", m.ID), r.state(m), r.when(m.EnqueuedAt), r.finishedAt(m), m.Priority.String(),
		r.recipient(m), preview(m.Text), fmt.Sprint(m.Attempts), r.d.scrub(deref(m.LastError)), replayed}
}
