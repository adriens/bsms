package main

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

// stateOrder lists the states in the order of the erase summaries.
var stateOrder = []string{statePending, stateSent, stateRejected, stateUnknown, stateExpired, stateCancelled}

// stateCounts formats the non-zero counts as "en attente 3, envoyé 7".
func stateCounts(counts map[string]int) string {
	var parts []string
	for _, s := range stateOrder {
		if counts[s] > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", stateLabels[s], counts[s]))
		}
	}
	return strings.Join(parts, ", ")
}

func announcePurge(w io.Writer, queue string, t purgeTarget, all bool) {
	n := 0
	for _, c := range t.Pending {
		n += c
	}
	line := fmt.Sprintf("File %s : %d SMS en attente (urgent %d, high %d, low %d)",
		queue, n, t.Pending[urgent], t.Pending[high], t.Pending[low])
	if all {
		f := 0
		for _, c := range t.Finished {
			f += c
		}
		line += fmt.Sprintf(", %d SMS terminés", f)
		if f > 0 {
			line += " (" + stateCounts(t.Finished) + ")"
		}
	}
	printHuman(w, line)
	warnSending(w, t.Sending)
}

func warnSending(w io.Writer, ids []int64) {
	for _, id := range ids {
		printHuman(w, humanStyles(w).warning.Render(fmt.Sprintf("#%d en cours d'envoi : laissé en place", id)))
	}
}

func newQueuePurgeCmd(a *app) *cobra.Command {
	var all, force bool
	cmd := &cobra.Command{
		Use:   "purge",
		Short: "Vide la file : supprime définitivement les SMS en attente (--all : aussi l'historique et la DLQ)",
		Long: "Supprime définitivement les SMS en attente de la file, qui ne partiront jamais ; avec --all,\n" +
			"efface aussi les SMS terminés (historique et DLQ). Un SMS en cours d'envoi n'est pas touché.\n" +
			"Contacts, groupes et réglages ne sont jamais touchés.\n\n" +
			"Demande confirmation dans un terminal ; ailleurs, ou avec --json, ajoute --force.\n" +
			"Pour garder une trace, préfère bsms queue cancel (état annulé).",
		Example: "  bsms queue purge\n  bsms queue purge --all\n  bsms queue purge --force --json",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.withStore(func(st *store) error {
				t, err := st.purgeTargets(all)
				if err != nil {
					return err
				}
				if t.count() == 0 {
					res := purgeResult{Queue: st.queue, All: all, Removed: map[string]int{}, IDs: []int64{}, Sending: t.Sending}
					if res.Sending == nil {
						res.Sending = []int64{}
					}
					if a.opts.json {
						return printJSON(a.stdout, res)
					}
					msg := "file " + st.queue + " déjà vide"
					if all {
						msg = "file " + st.queue + " : rien à effacer"
					}
					printHuman(a.stdout, msg)
					warnSending(a.stderr, t.Sending)
					return nil
				}
				if err := a.confirmErase(cmd.Context(), force, "vider la file hors terminal",
					func(w io.Writer) { announcePurge(w, st.queue, t, all) },
					fmt.Sprintf("Vider la file %s ? [o/N] ", st.queue), errPurgeRefused); err != nil {
					return err
				}
				res, err := st.purgeQueue(t, all)
				if err != nil {
					return err
				}
				if a.opts.json {
					return printJSON(a.stdout, res)
				}
				n := res.count()
				if all {
					msg := fmt.Sprintf("%d SMS effacé%s de la file %s", n, pluralS(n), st.queue)
					if n > 0 {
						msg += " (" + stateCounts(res.Removed) + ")"
					}
					printHuman(a.stdout, humanStyles(a.stdout).success.Render(msg))
				} else {
					printHuman(a.stdout, humanStyles(a.stdout).success.Render(
						fmt.Sprintf("%d SMS retiré%s de la file %s", n, pluralS(n), st.queue)))
				}
				if force {
					warnSending(a.stderr, res.Sending)
				}
				if res.Remaining > 0 {
					printHuman(a.stderr, humanStyles(a.stderr).warning.Render(fmt.Sprintf(
						"%d SMS en attente ajouté%s entre-temps : non retiré%[2]s", res.Remaining, pluralS(res.Remaining))))
				}
				return nil
			})
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "efface aussi les SMS terminés (historique et DLQ)")
	cmd.Flags().BoolVar(&force, "force", false, "ne demande pas confirmation (obligatoire hors terminal et avec --json)")
	return cmd
}

func pluralS(n int) string {
	if n > 1 {
		return "s"
	}
	return ""
}

// deleteError is a delete where at least one SMS could not be erased: exit
// code 1, with the report in JSON.
type deleteError struct{ report deleteReport }

func (e deleteError) Error() string {
	if len(e.report.Failed) == 1 && len(e.report.Deleted) == 0 {
		return e.report.Failed[0].Error
	}
	total := len(e.report.Failed) + len(e.report.Deleted)
	return fmt.Sprintf("%d SMS sur %d non effacé%s", len(e.report.Failed), total, pluralS(len(e.report.Failed)))
}

func newQueueDeleteCmd(a *app) *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "delete <id>...",
		Short: "Efface définitivement des SMS par leur numéro, en attente ou terminés",
		Long: "Efface définitivement les SMS désignés (« 12 » ou « #12 »), qu'ils soient en attente (ils ne\n" +
			"partiront jamais) ou terminés (ils disparaissent de l'historique et de la DLQ).\n" +
			"Un SMS en cours d'envoi ne peut pas être effacé.\n\n" +
			"Demande confirmation dans un terminal si un SMS visé est en attente ; ailleurs, ou avec\n" +
			"--json, ajoute alors --force. Pour garder une trace, préfère bsms queue cancel.",
		Example: "  bsms queue delete 12\n  bsms queue delete 3 4 '#7' --force",
		Args:    usageArgs(cobra.MinimumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			var ids []int64
			for _, s := range args {
				id, err := parseID(s)
				if err != nil {
					return err
				}
				if !slices.Contains(ids, id) {
					ids = append(ids, id)
				}
			}
			return a.withStore(func(st *store) error {
				var pending []string
				for _, id := range ids {
					if m, err := st.get(id); err == nil && m.State == statePending {
						pending = append(pending, fmt.Sprintf("#%d", id))
					}
				}
				if pending != nil {
					if err := a.confirmErase(cmd.Context(), force, "effacer un SMS en attente hors terminal", nil,
						fmt.Sprintf("Effacer définitivement %s (en attente) ? [o/N] ", strings.Join(pending, ", ")),
						errDeleteRefused); err != nil {
						return err
					}
				}
				rep, err := st.deleteSMS(ids)
				if err != nil {
					return err
				}
				if a.opts.json {
					if rep.Failed != nil {
						return deleteError{rep}
					}
					return printJSON(a.stdout, rep)
				}
				for _, d := range rep.Deleted {
					printHuman(a.stdout, humanStyles(a.stdout).success.Render(fmt.Sprintf("#%d effacé", d.ID)))
				}
				if rep.Failed == nil {
					return nil
				}
				if len(ids) > 1 {
					for _, f := range rep.Failed {
						printHuman(a.stderr, f.Error)
					}
				}
				return deleteError{rep}
			})
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "ne demande pas confirmation (obligatoire hors terminal et avec --json)")
	return cmd
}
