package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"syscall"
	"time"

	"github.com/spf13/cobra"
)

// Bounds of inbox fetch --interval, those of inbox.interval.
const (
	watchIntervalMin = 10 * time.Second
	watchIntervalMax = time.Hour
)

var errPhoneBusy = errors.New("téléphone occupé (envoi ou relève en cours)")

func newInboxFetchCmd(a *app) *cobra.Command {
	var since, interval string
	var watchMode bool
	cmd := &cobra.Command{
		Use:   "fetch",
		Short: "Relève les SMS reçus du téléphone : une fois, ou en continu avec --watch",
		Long: "Relève les nouveaux SMS reçus par le téléphone, sans bsms serve, et les garde dans\n" +
			"la base. Rien n'est modifié sur le téléphone. --timeout borne chaque étape et\n" +
			"l'attente du téléphone quand un envoi ou une relève est en cours.\n\n" +
			"--since 7d relève aussi les SMS des 7 derniers jours, au plus inbox.retention.\n\n" +
			"Avec --watch, relève en continu jusqu'à Ctrl-C (toutes les inbox.interval, ou\n" +
			"--interval de 10s à 1h) et affiche chaque nouveau SMS sur une ligne (une ligne\n" +
			"JSON avec --json). Une relève en échec est signalée sans arrêter la boucle.\n" +
			"Refusé quand bsms serve tourne : il relève déjà ces SMS.\n\n" +
			"Codes : 0 relève faite (même sans nouveau SMS), 1 échec ou réception désactivée,\n" +
			"2 option invalide.",
		Example: "  bsms inbox fetch\n  bsms inbox fetch --since 7d\n  bsms inbox fetch --watch\n" +
			"  bsms inbox fetch --watch --interval 30s --json | jq .text",
		Args:        usageArgs(cobra.NoArgs),
		Annotations: map[string]string{stepTimeout: "true"},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if interval != "" && !watchMode {
				return usagef("--interval ne s'emploie qu'avec --watch")
			}
			return a.withStore(func(st *store) error {
				c, err := st.inboxConfig()
				if err != nil {
					return err
				}
				if !c.Enabled {
					return errors.New(inboxDisabledHint)
				}
				f := fetcher{st: st, phone: a.phone, pick: a.pick, lockDir: a.lockDir,
					lockWait: a.opts.timeout, step: a.opts.timeout, verbose: a.verbose}
				if since != "" {
					d, err := parseDays(since)
					if err != nil || d <= 0 {
						return usagef("--since invalide : %q (exemples : 7d, 12h)", since)
					}
					if c.Retention > 0 && d > c.Retention {
						return usagef("--since %s dépasse la durée de conservation inbox.retention (%s)",
							since, formatDays(c.Retention))
					}
					f.since = st.now().Add(-d)
				}
				if !watchMode {
					return a.fetchOnce(cmd.Context(), f)
				}
				every := c.Interval
				if interval != "" {
					if every, err = time.ParseDuration(interval); err != nil ||
						every < watchIntervalMin || every > watchIntervalMax {
						return usagef("--interval invalide : %q (de 10s à 1h)", interval)
					}
				}
				if _, ok := readServeState(st.path); ok {
					return errors.New("bsms serve relève déjà ces SMS : bsms inbox list pour les lire")
				}
				return a.fetchWatch(cmd.Context(), f, every)
			})
		},
	}
	cmd.Flags().StringVar(&since, "since", "", "relève aussi les SMS reçus depuis cette durée (7d, 12h)")
	cmd.Flags().BoolVar(&watchMode, "watch", false, "relève en continu jusqu'à Ctrl-C")
	cmd.Flags().StringVar(&interval, "interval", "", "avec --watch : délai entre deux relèves (défaut inbox.interval)")
	return cmd
}

// warnInboxFile reports a failure to write inbox.file: the SMS are saved.
func (a *app) warnInboxFile(res fetchResult) {
	if res.FileError != "" {
		printHuman(a.stderr, humanStyles(a.stderr).warning.Render("fichier des SMS reçus : "+res.FileError))
	}
}

// fetchError is a failed fetch as the user reads it.
func fetchError(err error) error {
	if errors.Is(err, errTransferBusy) {
		return errPhoneBusy
	}
	return err
}

func (a *app) fetchOnce(ctx context.Context, f fetcher) error {
	mark, err := f.st.lastMeshID()
	if err != nil {
		return err
	}
	res, err := f.run(ctx)
	if err != nil {
		return fetchError(err)
	}
	a.warnInboxFile(res)
	mesh := a.meshAfterFetch(ctx, f.st, mark)
	if a.opts.json {
		return printJSON(a.stdout, struct {
			New          int            `json:"new"`
			Seen         int            `json:"seen"`
			Late         int            `json:"late,omitempty"`
			Sent         int            `json:"sent"`
			Matched      int            `json:"matched"`
			StoppedEarly bool           `json:"stopped_early"`
			Mesh         *meshFetchJSON `json:"mesh,omitempty"`
		}{res.New, res.Seen, res.Late, res.Sent, res.Matched, res.StoppedEarly, mesh})
	}
	printHuman(a.stdout, fetchSummary(res))
	return nil
}

// meshFetchJSON is the mesh pass that follows a fetch.
type meshFetchJSON struct {
	Sent    int    `json:"sent"`
	Pending int    `json:"pending"`
	Unknown int    `json:"unknown"`
	Refused int    `json:"refused"`
	Error   string `json:"error,omitempty"`
}

// meshAfterFetch sends the mesh chunks queued by a fetch, when no bsms
// serve does it (research.md R11). A failure is only reported: the fetch
// itself succeeded, and the chunks wait in the queue.
func (a *app) meshAfterFetch(ctx context.Context, st *store, mark int64) *meshFetchJSON {
	if last, err := st.lastMeshID(); err != nil || last == mark {
		return nil
	}
	if _, served := readServeState(st.path); served {
		return nil
	}
	pass, cancel := context.WithTimeout(ctx, a.opts.timeout)
	defer cancel()
	r, err := st.meshPass(pass)
	out := &meshFetchJSON{Sent: r.Sent, Pending: r.Pending, Unknown: r.Unknown, Refused: r.Refused}
	if err == nil {
		err = r.Err
	}
	if err != nil {
		out.Error = meshReason(err)
	}
	if a.opts.json {
		return out
	}
	if r.Sent > 0 {
		printHuman(a.stdout, humanStyles(a.stdout).success.Render(
			fmt.Sprintf("mesh : %s remis au nœud", plural(r.Sent, "message"))))
	}
	if err != nil || r.Pending > 0 || r.Unknown > 0 {
		msg := fmt.Sprintf("mesh : %d en file, %d inconnu", r.Pending, r.Unknown)
		if err != nil {
			msg = "mesh : " + out.Error + " ; " + fmt.Sprintf("%d en file", r.Pending)
		}
		printHuman(a.stderr, humanStyles(a.stderr).warning.Render(msg))
	}
	return out
}

func fetchSummary(res fetchResult) string {
	s := "aucun nouveau SMS"
	switch {
	case res.New == 1:
		s = "1 nouveau SMS"
	case res.New > 1:
		s = fmt.Sprintf("%d nouveaux SMS", res.New)
	}
	if res.New > 0 {
		s += fmt.Sprintf(" (%s sur le téléphone)", plural(res.Seen, "vu"))
	}
	if res.Late > 0 {
		s += fmt.Sprintf(", dont %d anciens rangés sans rien déclencher", res.Late)
	}
	if res.Sent > 0 {
		s += fmt.Sprintf(" ; %s depuis le téléphone", plural(res.Sent, "envoyé"))
	}
	if res.StoppedEarly {
		s += " ; relève partielle : relance bsms inbox fetch pour la suite"
	}
	return s
}

// fetchWatch fetches every interval until ctx is done and prints each new
// SMS, the oldest first (contracts/cli.md, FR-008a).
func (a *app) fetchWatch(ctx context.Context, f fetcher, every time.Duration) error {
	st := f.st
	last, err := st.lastReceivedID()
	if err != nil {
		return err
	}
	if release := holdWatchLock(st.path); release != nil {
		defer release()
	}
	if !a.opts.json {
		printHuman(a.stderr, fmt.Sprintf("relève toutes les %s (Ctrl-C pour arrêter)", every))
	}
	for {
		mark, err := st.lastMeshID()
		if err != nil {
			return err
		}
		res, err := f.run(ctx)
		f.since = time.Time{}
		if ctx.Err() != nil {
			return nil
		}
		a.warnInboxFile(res)
		a.meshAfterFetch(ctx, st, mark)
		if err != nil {
			printHuman(a.stderr, "relève impossible : "+a.show().scrub(fetchError(err).Error()))
		}
		if last, err = a.printNewReceived(st, inboxFilter{}, last); err != nil {
			return err
		}
		if res.StoppedEarly {
			continue
		}
		if watchSleep(ctx, every) != nil {
			return nil
		}
	}
}

// printNewReceived prints the SMS of f saved after the id last, the oldest
// first, and returns the last id printed.
func (a *app) printNewReceived(st *store, f inboxFilter, last int64) (int64, error) {
	f.AfterID, f.Limit, f.Offset, f.Live = last, 0, 0, true
	list, _, _, err := st.listReceived(f)
	if err != nil {
		return last, err
	}
	slices.Reverse(list)
	if err := a.printReceivedLines(st, list); err != nil {
		return last, err
	}
	for _, r := range list {
		last = max(last, r.ID)
	}
	return last, nil
}

// printReceivedLines prints each SMS on a line, or a JSON line with --json.
func (a *app) printReceivedLines(st *store, list []receivedSMS) error {
	js, senders, err := st.receivedWithSenders(list)
	if err != nil {
		return err
	}
	d := a.show()
	for i, r := range list {
		if a.opts.json {
			if err := printJSONLine(a.stdout, js[i]); err != nil {
				return err
			}
		} else {
			printHuman(a.stdout, watchLine(r, senders[i], d))
		}
	}
	return nil
}

func watchLockPath(db string) string { return db + ".watch.lock" }

// holdWatchLock marks an inbox fetch --watch running on the database db
// until release; nil when the lock cannot be taken (research R3).
func holdWatchLock(db string) (release func()) {
	f, err := os.OpenFile(watchLockPath(db), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		f.Close()
		return nil
	}
	return func() { f.Close() }
}

// watchRunning tells whether an inbox fetch --watch holds the lock of db.
func watchRunning(db string) bool {
	f, err := os.Open(watchLockPath(db))
	if err != nil {
		return false
	}
	defer f.Close()
	if syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) == nil {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		return false
	}
	return true
}

// watchLine is "15:04  who  text  ⚑ désinscription", on a single line.
func watchLine(r receivedSMS, s sender, d display) string {
	who := s.label(d)
	if s.Contact != nil && s.Number != nil {
		who += " (" + d.number(*s.Number) + ")"
	}
	line := r.ReceivedAt.Local().Format("15:04") + "  " + cleanText(who, false) + "  " +
		cleanText(d.text(r.Text), false)
	if r.StopRequest {
		line += "  ⚑ désinscription"
	}
	return line
}

// formatDays writes a duration as parseDays reads it: "30d", or "12h0m0s".
func formatDays(d time.Duration) string {
	if d%(24*time.Hour) == 0 {
		return fmt.Sprintf("%dd", d/(24*time.Hour))
	}
	return d.String()
}
