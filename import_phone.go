package main

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

func newImportCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "import",
		Short: "Importe des données d'une source externe (phone)",
		Args:  cobra.ArbitraryArgs,
		RunE:  helpOrUsage(a.opts, a.stderr),
	}
	cmd.AddCommand(newImportPhoneCmd(a))
	return cmd
}

// importStop is a STOP request found among the imported SMS, never applied.
type importStop struct {
	Number     string  `json:"number"`
	ReceivedAt instant `json:"received_at"`
}

func newImportPhoneCmd(a *app) *cobra.Command {
	var since string
	cmd := &cobra.Command{
		Use:   "phone",
		Short: "Importe l'historique SMS du téléphone (reçus et envoyés), sans rien déclencher",
		Long: "Importe dans la base les SMS reçus et envoyés du téléphone, avec leur vraie date,\n" +
			"pour des rapports qui couvrent aussi la période d'avant bsms. Rien n'est modifié\n" +
			"sur le téléphone.\n\n" +
			"L'import est silencieux : les reçus arrivent lus, sans notification, relais mesh\n" +
			"ni ligne inbox.file, et un seul événement history_imported résume l'import. Les\n" +
			"demandes STOP trouvées sont listées, jamais appliquées : bsms inbox stop <id>\n" +
			"pour en appliquer une. Les SMS déjà envoyés par bsms sont reconnus (même numéro,\n" +
			"même texte, à 10 minutes près) et ne sont pas ajoutés une seconde fois.\n\n" +
			"--since all (défaut) remonte jusqu'au plus ancien SMS, --since 100d aux 100\n" +
			"derniers jours ; inbox.retention et retention bornent la profondeur. Relancer\n" +
			"l'import n'ajoute que ce qui manque : un import interrompu reprend là où il en\n" +
			"était. Refusé quand bsms serve tourne, et sur une base de démo.\n\n" +
			"Codes : 0 import fait, 1 échec ou import interrompu, 2 option invalide.",
		Example:     "  bsms import phone\n  bsms import phone --since 100d\n  bsms import phone --json",
		Args:        usageArgs(cobra.NoArgs),
		Annotations: map[string]string{stepTimeout: "true"},
		RunE: func(cmd *cobra.Command, _ []string) error {
			var from time.Duration
			if since != "all" {
				d, err := parseDays(since)
				if err != nil || d <= 0 {
					return usagef("--since invalide : %q (all, ou une durée : 100d, 72h)", since)
				}
				from = d
			}
			return a.withStore(func(st *store) error {
				if st.demo {
					return errDemoStore
				}
				if _, ok := readServeState(st.path); ok {
					return errors.New("bsms serve tourne : arrêtez-le le temps de l'import, puis relancez bsms import phone")
				}
				f := fetcher{st: st, phone: a.phone, pick: a.pick, lockDir: a.lockDir,
					lockWait: a.opts.timeout, step: a.opts.timeout, verbose: a.verbose,
					imported: true, maxNew: math.MaxInt, maxTime: math.MaxInt64, maxSeen: math.MaxInt}
				if from > 0 {
					f.since = st.now().Add(-from)
				}
				if !a.opts.json {
					f.progress = func(folder string, res fetchResult) {
						fmt.Fprintf(a.stderr, "import en cours : %d reçus, %d envoyés depuis le téléphone (%s)\n",
							res.New, res.Sent, folder)
					}
				}
				res, runErr := f.run(cmd.Context())
				if res.stored() > 0 || runErr == nil {
					st.record(event{Event: "history_imported", Count: res.New + res.Sent, Cause: fmt.Sprintf(
						"%d reçus, %d envoyés depuis le téléphone, %d envoyés par bsms reconnus, %d ignorés",
						res.New, res.Sent, res.Matched, res.Skipped)})
				}
				if runErr != nil {
					if res.stored() > 0 || cmd.Context().Err() != nil {
						return fmt.Errorf("import interrompu (%w) : relancez bsms import phone pour reprendre",
							fetchError(runErr))
					}
					return fetchError(runErr)
				}
				stops, err := st.importedStops()
				if err != nil {
					return err
				}
				if a.opts.json {
					label := "all"
					if from > 0 {
						label = since
					}
					return printJSON(a.stdout, struct {
						Since    string       `json:"since"`
						Received int          `json:"received"`
						Sent     int          `json:"sent"`
						Matched  int          `json:"matched"`
						Skipped  int          `json:"skipped"`
						Stops    []importStop `json:"stops"`
					}{label, res.New, res.Sent, res.Matched, res.Skipped, stops})
				}
				printHuman(a.stdout, fmt.Sprintf("import terminé : %d reçus, %d envoyés depuis le téléphone, "+
					"%d envoyés par bsms reconnus, %d ignorés (MMS ou vides)", res.New, res.Sent, res.Matched, res.Skipped))
				if len(stops) > 0 {
					var b strings.Builder
					b.WriteString("demandes STOP importées, non appliquées (bsms inbox list --stop, puis bsms inbox stop <id>) :")
					d := a.show()
					for _, s := range stops {
						fmt.Fprintf(&b, "\n  %s  %s", d.number(s.Number), s.ReceivedAt.Local().Format("2006-01-02 15:04"))
					}
					printHuman(a.stdout, b.String())
				}
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&since, "since", "all", "profondeur : all, ou une durée (100d, 72h)")
	return cmd
}

// importedStops returns the STOP requests of the imported SMS not applied
// yet, the oldest first (FR-003).
func (st *store) importedStops() ([]importStop, error) {
	rows, err := st.db.Query(`SELECT coalesce(number, sender), received_at FROM inbox
		WHERE imported = 1 AND stop_request = 1 AND stop_applied_at IS NULL ORDER BY received_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	stops := []importStop{}
	for rows.Next() {
		var s importStop
		var at string
		if err := rows.Scan(&s.Number, &at); err != nil {
			return nil, err
		}
		if s.ReceivedAt, err = parseTS(at); err != nil {
			return nil, err
		}
		stops = append(stops, s)
	}
	return stops, rows.Err()
}
