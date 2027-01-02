package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/spf13/cobra"
)

func newInboxCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "inbox",
		Short: "Lit les SMS reçus par le téléphone (fetch, list, show, stop, purge)",
		Long: "Lit les SMS reçus, relevés depuis le téléphone par bsms serve et gardés dans la\n" +
			"base locale. Rien n'est jamais modifié ni effacé sur le téléphone.\n\n" +
			"La réception est désactivée par défaut : bsms config set inbox.enabled true. Seuls\n" +
			"les SMS reçus après l'activation sont relevés. Réglages : inbox.interval (60s par\n" +
			"défaut), inbox.retention (illimitée par défaut, 0), inbox.live_window (24h par défaut :\n" +
			"un SMS plus ancien à sa relève est rangé sans rien déclencher).\n\n" +
			"bsms inbox fetch relève sans serve, une fois ou en continu avec --watch.\n" +
			"bsms inbox list ne marque rien comme lu ; bsms inbox show marque lu. Un SMS « STOP »\n" +
			"est signalé (⚑) ; bsms inbox stop l'applique au contact.",
		Example: "  bsms config set inbox.enabled true\n  bsms inbox fetch\n  bsms inbox fetch --watch\n" +
			"  bsms inbox list --unread\n" +
			"  bsms inbox show 7\n  bsms inbox stop 6",
		Args: cobra.ArbitraryArgs,
		RunE: helpOrUsage(a.opts, a.stderr),
	}
	cmd.AddCommand(newInboxFetchCmd(a), newInboxListCmd(a), newInboxShowCmd(a), newInboxStopCmd(a),
		newInboxPurgeCmd(a))
	return cmd
}

// receivedJSON is a received SMS in the JSON outputs and the API
// (contracts/api.md).
type receivedJSON struct {
	ID            int64        `json:"id"`
	ReceivedAt    instant      `json:"received_at"`
	FetchedAt     instant      `json:"fetched_at"`
	From          receivedFrom `json:"from"`
	Text          string       `json:"text"`
	Read          bool         `json:"read"`
	StopRequest   bool         `json:"stop_request"`
	StopAppliedAt *instant     `json:"stop_applied_at"`
}

type receivedFrom struct {
	Sender    string           `json:"sender"`
	Number    *string          `json:"number"`
	Contact   *receivedContact `json:"contact"`
	Ambiguous []string         `json:"ambiguous"` // always empty since 026, kept for the scripts
}

type receivedContact struct {
	Alias    string  `json:"alias"`
	Name     *string `json:"name"`
	ClientID *string `json:"client_id"`
}

func newReceivedJSON(r receivedSMS, s sender) receivedJSON {
	j := receivedJSON{ID: r.ID, ReceivedAt: r.ReceivedAt, FetchedAt: r.FetchedAt, Text: r.Text,
		Read: r.ReadAt != nil, StopRequest: r.StopRequest, StopAppliedAt: r.StopAppliedAt,
		From: receivedFrom{Sender: s.Raw, Number: s.Number, Ambiguous: []string{}}}
	if c := s.Contact; c != nil {
		j.From.Contact = &receivedContact{Alias: c.Alias, Name: contactRecipient(*c).Name, ClientID: c.ClientID}
	}
	return j
}

// receivedWithSenders resolves the sender of each SMS.
func (st *store) receivedWithSenders(list []receivedSMS) ([]receivedJSON, []sender, error) {
	out, senders := make([]receivedJSON, 0, len(list)), make([]sender, 0, len(list))
	for _, r := range list {
		s, err := resolveSender(st.db, r)
		if err != nil {
			return nil, nil, err
		}
		out, senders = append(out, newReceivedJSON(r, s)), append(senders, s)
	}
	return out, senders, nil
}

// parseInstant reads --since and --until: an RFC 3339 date, a day
// (2027-01-01, local midnight; the next one with end) or, if ago, a
// duration before now (30m, 7d).
func parseInstant(flag, s string, now time.Time, ago, end bool) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	if t, err := time.ParseInLocation(time.DateOnly, s, time.Local); err == nil {
		if end {
			t = t.AddDate(0, 0, 1)
		}
		return t, nil
	}
	if ago {
		if d, err := parseDays(s); err == nil && d > 0 {
			return now.Add(-d), nil
		}
		return time.Time{}, usagef("%s invalide : %q (exemples : 2h, 7d, 2027-01-01, 2027-01-01T09:00:00+11:00)", flag, s)
	}
	return time.Time{}, usagef("%s invalide : %q (exemples : 2027-01-01, 2027-01-01T09:00:00+11:00)", flag, s)
}

const inboxDisabledHint = "réception désactivée : bsms config set inbox.enabled true"

func newInboxListCmd(a *app) *cobra.Command {
	var (
		from         []string
		since, until string
		unread, stop bool
		follow       bool
		limit        int
	)
	cmd := &cobra.Command{
		Use:   "list",
		Short: "Liste les SMS reçus, du plus récent au plus ancien (sans les marquer lus)",
		Long: "Liste les SMS reçus, du plus récent au plus ancien, sans les marquer lus.\n\n" +
			"Avec --follow, affiche les derniers (--limit) puis chaque nouveau SMS dès qu'il est\n" +
			"enregistré, jusqu'à Ctrl-C : une ligne par SMS, une ligne JSON avec --json. Ne relève\n" +
			"pas le téléphone : bsms serve ou bsms inbox fetch --watch s'en chargent.",
		Example: "  bsms inbox list\n  bsms inbox list --unread\n  bsms inbox list --from famille --since 7d\n" +
			"  bsms inbox list --stop --json\n  bsms inbox list --follow\n  bsms inbox list --follow --json | jq -r .text",
		Args: usageArgs(cobra.NoArgs),
	}
	cmd.Flags().StringArrayVar(&from, "from", nil, "expéditeur : alias, groupe, numéro ou nom (répétable)")
	cmd.Flags().StringVar(&since, "since", "", "reçus depuis : durée (2h, 7d) ou date (2027-01-01, RFC 3339)")
	cmd.Flags().StringVar(&until, "until", "", "reçus jusqu'à cette date incluse (2027-01-01, RFC 3339)")
	cmd.Flags().BoolVar(&unread, "unread", false, "seulement les non lus")
	cmd.Flags().BoolVar(&stop, "stop", false, "seulement les demandes de désinscription")
	cmd.Flags().IntVar(&limit, "limit", 20, "nombre maximal de SMS affichés")
	cmd.Flags().BoolVar(&follow, "follow", false, "suit les nouveaux SMS reçus jusqu'à Ctrl-C")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if limit <= 0 {
			return usagef("--limit doit être positif")
		}
		if follow && until != "" {
			return usagef("--until et --follow sont incompatibles")
		}
		return a.withStore(func(st *store) error {
			f := inboxFilter{Unread: unread, Stop: stop, Limit: limit}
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
			if len(from) > 0 {
				f.HasFrom = true
				if f.Numbers, f.Senders, err = st.fromFilter(from); err != nil {
					return err
				}
			}
			if follow {
				return a.followReceived(cmd.Context(), st, f)
			}
			list, total, unreadN, err := st.listReceived(f)
			if err != nil {
				return err
			}
			items, senders, err := st.receivedWithSenders(list)
			if err != nil {
				return err
			}
			if a.opts.json {
				return printJSON(a.stdout, map[string]any{"sms": items, "total": total, "unread": unreadN})
			}
			if len(list) == 0 {
				printHuman(a.stdout, "aucun SMS reçu")
				if c, err := st.inboxConfig(); err == nil && !c.Enabled {
					printHuman(a.stderr, humanStyles(a.stderr).warning.Render(inboxDisabledHint))
				}
				return nil
			}
			r := newRenderer(a.stdout, st.now(), a.show())
			rows := make([][]string, len(list))
			for i, m := range list {
				rows[i] = r.receivedRow(m, senders[i])
			}
			writeTable(a.stdout, receivedHeaders, rows)
			if total > len(list) {
				printHuman(a.stdout, fmt.Sprintf("%d sur %d affichés (--limit)", len(list), total))
			}
			if unreadN > 0 {
				printHuman(a.stdout, plural(unreadN, "non lu"))
			}
			return nil
		})
	}
	return cmd
}

// followReceived shows the last SMS of f, the oldest first, then each new
// one as soon as it is saved, until ctx ends (Ctrl-C: code 0). It wakes up
// on the sms_received events, written with the SMS (research R1).
func (a *app) followReceived(ctx context.Context, st *store, f inboxFilter) error {
	a.warnNoFetch(st)
	from, err := st.lastSeq()
	if err != nil {
		return err
	}
	last, err := st.lastReceivedID()
	if err != nil {
		return err
	}
	first, _, _, err := st.listReceived(f)
	if err != nil {
		return err
	}
	first = slices.DeleteFunc(first, func(r receivedSMS) bool { return r.ID > last })
	slices.Reverse(first)
	if err := a.printReceivedLines(st, first); err != nil {
		return err
	}
	fl := st.follow(ctx, from, eventFilter{Names: []string{"sms_received"}})
	defer fl.Close()
	for {
		if last, err = a.printNewReceived(st, f, last); err != nil {
			return err
		}
		_, err := fl.next(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// warnNoFetch tells, on stderr, that no fetch will bring new SMS.
func (a *app) warnNoFetch(st *store) {
	msg := ""
	if c, err := st.inboxConfig(); err == nil && !c.Enabled {
		msg = inboxDisabledHint
	} else if _, served := readServeState(st.path); !served && !watchRunning(st.path) {
		msg = "aucune relève en cours : lance bsms serve ou bsms inbox fetch --watch"
	}
	if msg != "" {
		printHuman(a.stderr, humanStyles(a.stderr).warning.Render(msg))
	}
}

var receivedHeaders = []string{"ID", "REÇU", "", "DE", "TEXTE", ""}

func (r renderer) receivedRow(m receivedSMS, s sender) []string {
	dot, flag := "", ""
	if m.ReadAt == nil {
		dot = r.st.success.Render("●")
	}
	if m.StopRequest {
		flag = r.st.warning.Render("⚑ désinscription")
		if m.StopAppliedAt != nil {
			flag = r.st.disconnected.Render("⚑ appliquée")
		}
	}
	return []string{fmt.Sprint(m.ID), r.when(m.ReceivedAt), dot, s.label(r.d), preview(cleanText(m.Text, false)), flag}
}

func newInboxShowCmd(a *app) *cobra.Command {
	var keep bool
	cmd := &cobra.Command{
		Use:     "show <id>",
		Short:   "Affiche un SMS reçu en entier et le marque lu",
		Example: "  bsms inbox show 7\n  bsms inbox show 7 --keep-unread --json",
		Args:    usageArgs(cobra.ExactArgs(1)),
	}
	cmd.Flags().BoolVar(&keep, "keep-unread", false, "ne marque pas le SMS comme lu")
	cmd.RunE = func(_ *cobra.Command, args []string) error {
		id, err := parseID(args[0])
		if err != nil {
			return err
		}
		return a.withStore(func(st *store) error {
			r, err := st.getReceived(id)
			if errors.Is(err, errReceivedNotFound) {
				return fmt.Errorf("SMS reçu #%d introuvable", id)
			}
			if err != nil {
				return err
			}
			if !keep && r.ReadAt == nil {
				if err := st.markReceivedRead(id); err != nil {
					return err
				}
				if r, err = st.getReceived(id); err != nil {
					return err
				}
			}
			s, err := resolveSender(st.db, r)
			if err != nil {
				return err
			}
			if a.opts.json {
				return printJSON(a.stdout, newReceivedJSON(r, s))
			}
			d := a.show()
			from := s.label(d)
			if s.Contact != nil && s.Number != nil {
				from += " (" + d.number(*s.Number) + ")"
			}
			var client, stopLine string
			if s.Contact != nil {
				client = d.secret(deref(s.Contact.ClientID))
			}
			switch {
			case r.StopAppliedAt != nil:
				stopLine = "appliquée le " + r.StopAppliedAt.Local().Format("2006-01-02 15:04")
			case r.StopRequest:
				stopLine = fmt.Sprintf("demandée — bsms inbox stop %d pour l'appliquer", r.ID)
			}
			writeFields(a.stdout,
				[2]string{"id", fmt.Sprint(r.ID)},
				[2]string{"reçu le", r.ReceivedAt.Local().Format("2006-01-02 15:04")},
				[2]string{"de", from},
				[2]string{"identifiant client", client},
				[2]string{"texte", d.text(r.Text)},
				[2]string{"désinscription", stopLine})
			return nil
		})
	}
	return cmd
}

func newInboxStopCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "stop <id>",
		Short: "Applique une demande de désinscription reçue : le contact refuse désormais les SMS",
		Long: "Applique la demande de désinscription d'un SMS reçu (STOP, ARRÊT, DÉSABONNER…) :\n" +
			"le seul contact du carnet ayant ce numéro refuse désormais les SMS, depuis la date du\n" +
			"SMS reçu. Expéditeur inconnu ou partagé par plusieurs contacts : rien n'est fait.\n" +
			"Annuler : bsms contact edit <alias> --sms-opt-out=false.",
		Example: "  bsms inbox list --stop\n  bsms inbox stop 6",
		Args:    usageArgs(cobra.ExactArgs(1)),
		RunE: func(_ *cobra.Command, args []string) error {
			id, err := parseID(args[0])
			if err != nil {
				return err
			}
			return a.withStore(func(st *store) error {
				out, err := st.applyStop(id)
				if errors.Is(err, errReceivedNotFound) {
					return fmt.Errorf("SMS reçu #%d introuvable", id)
				}
				if err != nil {
					return err
				}
				if a.opts.json {
					return printJSON(a.stdout, map[string]any{"contact": out.Contact, "already": out.Already})
				}
				since := "?"
				if at := out.Contact.SMSOptOutAt; at != nil {
					since = at.Local().Format("02/01/2006")
				}
				if out.Already {
					printHuman(a.stdout, fmt.Sprintf("%s refusait déjà les SMS depuis le %s : rien de changé",
						out.Contact.Alias, since))
					return nil
				}
				printHuman(a.stdout, humanStyles(a.stdout).success.Render(fmt.Sprintf(
					"%s refuse désormais les SMS (depuis le %s, date du SMS reçu)", out.Contact.Alias, since)))
				return nil
			})
		},
	}
}

func newInboxPurgeCmd(a *app) *cobra.Command {
	var olderThan, before string
	var force bool
	cmd := &cobra.Command{
		Use:   "purge",
		Short: "Efface des SMS reçus de la base locale (jamais du téléphone)",
		Long: "Efface définitivement des SMS reçus de la base locale : tous, ceux reçus depuis plus\n" +
			"de --older-than, ou avant --before. Rien n'est effacé sur le téléphone, et un SMS\n" +
			"effacé n'est pas relevé à nouveau.\n\n" +
			"Demande confirmation dans un terminal ; ailleurs, ou avec --json, ajoute --force.\n" +
			"L'effacement automatique suit inbox.retention (illimitée par défaut, 0).",
		Example: "  bsms inbox purge --older-than 7d\n  bsms inbox purge --before 2026-12-01\n" +
			"  bsms inbox purge --force --json",
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if olderThan != "" && before != "" {
				return usagef("--older-than et --before s'excluent")
			}
			return a.withStore(func(st *store) error {
				var cutoff time.Time
				switch {
				case olderThan != "":
					d, err := parseDays(olderThan)
					if err != nil || d <= 0 {
						return usagef("--older-than invalide : %q (exemples : 7d, 12h)", olderThan)
					}
					cutoff = st.now().Add(-d)
				case before != "":
					var err error
					if cutoff, err = parseInstant("--before", before, st.now(), false, false); err != nil {
						return err
					}
				}
				n, err := st.countReceivedBefore(cutoff)
				if err != nil {
					return err
				}
				if n > 0 {
					if err := a.confirmErase(cmd.Context(), force, "effacer des SMS reçus hors terminal", nil,
						fmt.Sprintf("Effacer %d SMS reçu%s ? [o/N] ", n, pluralS(n)), errDeleteRefused); err != nil {
						return err
					}
					if n, err = st.purgeReceived(cutoff); err != nil {
						return err
					}
				}
				if a.opts.json {
					return printJSON(a.stdout, map[string]int{"removed": n})
				}
				if n == 0 {
					printHuman(a.stdout, "aucun SMS reçu à effacer")
					return nil
				}
				printHuman(a.stdout, humanStyles(a.stdout).success.Render(fmt.Sprintf(
					"%d SMS reçu%s effacé%[2]s de la base (rien n'est touché sur le téléphone)", n, pluralS(n))))
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&olderThan, "older-than", "", "efface les SMS reçus depuis plus de cette durée (7d, 12h)")
	cmd.Flags().StringVar(&before, "before", "", "efface les SMS reçus avant cette date (2026-12-01 ou RFC 3339)")
	cmd.Flags().BoolVar(&force, "force", false, "ne demande pas confirmation (obligatoire hors terminal et avec --json)")
	return cmd
}
