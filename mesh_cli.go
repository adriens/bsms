package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// meshFollowPoll is the pace at which mesh send follows bsms serve.
var meshFollowPoll = 250 * time.Millisecond

func newMeshCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mesh",
		Short: "Envoie sur un réseau Meshtastic et transfère les SMS mesh:<canal>",
		Long: "Parle à un nœud Meshtastic configuré (port USB série ou TCP, boucle locale\n" +
			"recommandée) : bsms n'écoute jamais pour le mesh, la connexion est sortante.\n\n" +
			"Transfert : quand il est actif (on), un SMS « mesh:<canal> texte » reçu d'un contact\n" +
			"permis sur ce canal (allow) est mis en file mesh, envoyé par bsms serve ou inbox fetch.\n\n" +
			"Réponses : un SMS « mesh: texte » part en message direct vers le nœud de confiance\n" +
			"(trust). Une réponse faite dans l'appli (Répondre), chiffrée par clé publique, part par\n" +
			"SMS au contact d'origine, pendant bsms serve, avec on --replies ; accusés ⏳ puis ✅ ou ❌.\n" +
			"Plafonds : mesh.reply_rate (10 par heure), mesh.reply_daily (20 sur 24 h, au-delà les\n" +
			"réponses sont coupées), fenêtre mesh.reply_window (24h). Un SMS mesh:stop d'un contact\n" +
			"autorisé au direct les coupe. direct et stop sont des noms réservés.\n\n" +
			"Réglages : mesh.node (/dev/ttyACM0 ou hôte:port, 4403 par défaut), mesh.channel\n" +
			"(canal par défaut de send ; pub, le public, n'est jamais implicite), mesh.max_parts (3),\n" +
			"mesh.rate (20 par heure), mesh.spacing (10s), mesh.ttl (6h).\n\n" +
			"« Remis au nœud » ne garantit pas la réception radio.",
		Example: "  bsms config set mesh.node 127.0.0.1:4403\n" +
			"  bsms mesh send --channel pub \"Hello world from github.com/adriens/bsms\"\n" +
			"  bsms mesh allow famille famille\n" +
			"  bsms mesh trust !0000000b\n" +
			"  bsms mesh allow jeanne direct\n" +
			"  bsms mesh on --replies --until 3d\n" +
			"  bsms mesh status",
		Args: cobra.ArbitraryArgs,
		RunE: helpOrUsage(a.opts, a.stderr),
	}
	cmd.AddCommand(newMeshSendCmd(a), newMeshOnCmd(a), newMeshOffCmd(a), newMeshRightCmd(a, true),
		newMeshRightCmd(a, false), newMeshRightsCmd(a), newMeshStatusCmd(a), newMeshTrustCmd(a), newMeshUntrustCmd(a))
	return cmd
}

// meshStatusError carries a French message and the exit code of its kind
// (errPending, errUnknown), without their own text.
type meshStatusError struct {
	msg  string
	kind error
}

func (e meshStatusError) Error() string { return e.msg }
func (e meshStatusError) Unwrap() error { return e.kind }

// meshReason is what to check when the node could not be reached: the
// serial error alone, it says what to do.
func meshReason(err error) string {
	var se meshSerialError
	if errors.As(err, &se) {
		return se.Error()
	}
	return err.Error()
}

func meshSendText(args []string, stdin io.Reader) (string, error) {
	if len(args) == 1 && args[0] != "-" {
		return args[0], nil
	}
	if len(args) == 0 && stdinTerminal(stdin) {
		return "", usagef("texte manquant : passe-le en argument ou via un pipe (-)")
	}
	b, err := io.ReadAll(stdin)
	if err != nil {
		return "", fmt.Errorf("lecture de l'entrée standard : %w", err)
	}
	return string(b), nil
}

func newMeshSendCmd(a *app) *cobra.Command {
	var (
		channel string
		dryRun  bool
	)
	cmd := &cobra.Command{
		Use:   "send [--channel <canal>] <texte|->",
		Short: "Envoie un texte sur un canal du nœud Meshtastic",
		Long: "Met le texte dans la file mesh puis l'envoie au nœud, découpé en messages k/n de\n" +
			"233 octets au plus (mesh.max_parts, 3 par défaut, au-delà le texte est tronqué).\n" +
			"Si bsms serve tourne sur cette base, il s'en charge et la commande suit l'envoi.\n\n" +
			"Codes : 0 remis au nœud, 1 refusé (canal inconnu à l'envoi), 2 usage ou réglage,\n" +
			"3 résultat inconnu (jamais renvoyé), 4 encore en file.",
		Example: "  bsms mesh send --channel pub \"Hello world from github.com/adriens/bsms\"\n" +
			"  bsms mesh send --channel famille --dry-run \"$(cat long.txt)\"\n" +
			"  echo 'Bien arrivé' | bsms mesh send --channel famille -",
		Args: usageArgs(cobra.MaximumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			text, err := meshSendText(args, a.stdin)
			if err != nil {
				return err
			}
			text = strings.TrimSpace(text)
			if text == "" {
				return usagef("texte vide")
			}
			return a.withStore(func(st *store) error {
				return a.meshSend(cmd.Context(), st.with("cli"), channel, text, dryRun)
			})
		},
	}
	cmd.Flags().StringVar(&channel, "channel", "", "canal du nœud (défaut : mesh.channel ; pub = public)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "affiche le canal et le découpage, sans rien mettre en file")
	return cmd
}

// meshSendChannel checks the channel on the copy of the node's channels,
// read again when the name is missing (contracts/cli.md, step 2). It returns
// the channel, nil when it cannot be checked now (node unreachable).
func (a *app) meshSendChannel(ctx context.Context, st *store, cfg meshConfig, key string) (*meshChannel, error) {
	find := func() (*meshChannel, []meshChannel, error) {
		list, err := st.meshChannels()
		if err != nil {
			return nil, nil, err
		}
		for i := range list {
			if list[i].Key == key {
				return &list[i], list, nil
			}
		}
		return nil, list, nil
	}
	c, list, err := find()
	if c != nil || err != nil {
		return c, err
	}
	refresh, cancel := context.WithTimeout(ctx, a.opts.timeout)
	defer cancel()
	if _, rerr := st.meshRefresh(refresh, cfg); rerr != nil {
		return nil, nil // checked when sending
	}
	if c, list, err = find(); c != nil || err != nil {
		return c, err
	}
	names := make([]string, len(list))
	for i, c := range list {
		names[i] = c.display()
	}
	if len(names) == 0 {
		return nil, usagef("canal %s inconnu du nœud, qui n'a aucun canal", key)
	}
	return nil, usagef("canal %s inconnu du nœud ; canaux : %s", key, strings.Join(names, ", "))
}

func (a *app) meshSend(ctx context.Context, st *store, channel, text string, dryRun bool) error {
	cfg, err := loadMeshConfig(st.db)
	if err != nil {
		return err
	}
	if channel == "" {
		channel = cfg.Channel
	}
	if channel == "" {
		return usagef("précise --channel (ou bsms config set mesh.channel <canal>) ; le public (pub) n'est jamais choisi implicitement")
	}
	key := meshKey(channel)
	if key != meshPublic {
		if err := validMeshChannel(key); err != nil {
			return usageError{err}
		}
	}
	if !st.demo && cfg.Node == "" && !dryRun {
		return usageError{errMeshNoNode}
	}
	var known *meshChannel
	if st.demo || cfg.Node != "" {
		if known, err = a.meshSendChannel(ctx, st, cfg, key); err != nil {
			return err
		}
	}
	chunks, truncated := meshChunks("", text, cfg.MaxParts)
	size := 0
	for _, c := range chunks {
		size += len(c)
	}
	doc := map[string]any{"channel": key, "channel_index": nil, "parts": len(chunks), "bytes": size}
	where := key
	if known != nil {
		doc["channel_index"] = known.Index
		where = known.display()
	}
	if truncated > 0 {
		doc["truncated"] = truncated
	}
	if dryRun {
		return a.meshDryRun(doc, where, known, chunks, truncated)
	}

	var batch int64
	_, err = st.change(func(tx *sql.Tx, rec func(event)) error {
		if batch, err = enqueueMesh(tx, "send", 0, key, chunks, st.now(), cfg.TTL); err != nil {
			return err
		}
		rec(event{Event: "mesh_enqueued", Ref: batch, Channel: key, Count: len(chunks)})
		if truncated > 0 {
			rec(event{Event: "mesh_truncated", Ref: batch, Channel: key, Count: truncated,
				Cause: fmt.Sprintf("%d car. coupés (mesh.max_parts = %d)", truncated, cfg.MaxParts)})
		}
		return nil
	})
	if err != nil {
		return err
	}
	doc["id"] = batch
	if !a.opts.json {
		styles := humanStyles(a.stdout)
		printHuman(a.stdout, styles.success.Render(fmt.Sprintf("✓ en file mesh #%d sur %s, %s, %d octets",
			batch, where, plural(len(chunks), "message"), size)))
		if truncated > 0 {
			printHuman(a.stderr, humanStyles(a.stderr).warning.Render(fmt.Sprintf(
				"texte tronqué : %d car. coupés (mesh.max_parts = %d)", truncated, cfg.MaxParts)))
		}
	}

	var passErr error
	if _, served := readServeState(st.path); served {
		if !a.opts.json {
			printHuman(a.stdout, "pris en charge par bsms serve")
		}
		doc["via"] = "serve"
		a.meshFollow(ctx, st, batch)
	} else {
		pass, cancel := context.WithTimeout(ctx, a.opts.timeout)
		r, err := st.meshPass(pass)
		cancel()
		switch {
		case errors.Is(err, errMeshBusy):
			passErr = errors.New("une autre passe mesh est en cours")
		case errors.Is(err, errMeshNoNode):
			return usageError{err}
		case err != nil:
			return err
		}
		if r.Err != nil {
			passErr = r.Err
		}
		if r.Node != "" {
			doc["node"] = r.Node
		}
		if !r.ResumeAt.IsZero() {
			doc["resume_at"] = instant{r.ResumeAt}
		}
	}
	return a.meshSendOutcome(st, doc, batch, passErr)
}

// meshFollow waits until bsms serve has handled the chunks, or --timeout.
func (a *app) meshFollow(ctx context.Context, st *store, batch int64) {
	wait, cancel := context.WithTimeout(ctx, a.opts.timeout)
	defer cancel()
	for {
		list, err := st.meshBatch(batch)
		if err != nil || !slices.ContainsFunc(list, func(m meshMessage) bool {
			return m.State == "pending" || m.State == "sending"
		}) {
			return
		}
		select {
		case <-wait.Done():
			return
		case <-time.After(meshFollowPoll):
		}
	}
}

// meshSendOutcome reports each chunk and turns the states into the exit
// code (research.md R12).
func (a *app) meshSendOutcome(st *store, doc map[string]any, batch int64, passErr error) error {
	list, err := st.meshBatch(batch)
	if err != nil {
		return err
	}
	type chunkJSON struct {
		ID     int64    `json:"id"`
		Part   int      `json:"part"`
		State  string   `json:"state"`
		SentAt *instant `json:"sent_at"`
		Cause  *string  `json:"cause,omitempty"`
	}
	msgs := make([]chunkJSON, len(list))
	count := map[string]int{}
	for i, m := range list {
		msgs[i] = chunkJSON{m.ID, m.Part, m.State, m.SentAt, m.Cause}
		count[m.State]++
	}
	doc["messages"] = msgs
	node, _ := doc["node"].(string)
	var result string
	var rerr error
	ref := fmt.Sprintf("#%d", batch)
	switch {
	case count["unknown"] > 0:
		result = "unknown"
		rerr = meshStatusError{ref + " : résultat inconnu après l'envoi, jamais renvoyé (vérifie sur le réseau mesh)", errUnknown}
	case count["refused"] > 0:
		result = "refused"
		rerr = fmt.Errorf("%s refusé : canal %s inconnu du nœud", ref, doc["channel"])
	case count["expired"] > 0:
		result = "expired"
		rerr = fmt.Errorf("%s expiré avant l'envoi", ref)
	case count["pending"]+count["sending"] > 0:
		result = "pending"
		why := "délai dépassé"
		if passErr != nil {
			why = meshReason(passErr)
		} else if r, ok := doc["resume_at"].(instant); ok {
			why = "débit horaire atteint, reprise à " + r.Local().Format("15:04")
		}
		rerr = meshStatusError{why + " : " + ref + " reste en file, nouvel essai par bsms serve", errPending}
	default:
		result = "sent"
	}
	doc["result"] = result
	if a.opts.json {
		if rerr != nil {
			return queuedPollError{rerr, doc}
		}
		return printJSON(a.stdout, doc)
	}
	ok := humanStyles(a.stdout).success
	to := "au nœud"
	if node != "" {
		to += " " + node
	}
	for _, m := range list {
		if m.State != "sent" {
			continue
		}
		part := ""
		if m.Parts > 1 {
			part = fmt.Sprintf(" %d/%d", m.Part, m.Parts)
		}
		printHuman(a.stdout, ok.Render(fmt.Sprintf("✓ #%d%s remis %s (réception radio non garantie)", batch, part, to)))
	}
	return rerr
}

func (a *app) meshDryRun(doc map[string]any, where string, known *meshChannel, chunks []string, truncated int) error {
	if a.opts.json {
		type part struct {
			Part  int    `json:"part"`
			Bytes int    `json:"bytes"`
			Text  string `json:"text"`
		}
		parts := make([]part, len(chunks))
		for i, c := range chunks {
			parts[i] = part{i + 1, len(c), c}
		}
		doc["dry_run"], doc["messages"] = true, parts
		return printJSON(a.stdout, doc)
	}
	sizes := make([]string, len(chunks))
	for i, c := range chunks {
		sizes[i] = fmt.Sprint(len(c))
	}
	head := "canal " + where
	if known != nil {
		head += fmt.Sprintf(" (#%d)", known.Index)
	}
	line := fmt.Sprintf("%s · %d octets · %s", head, doc["bytes"], plural(len(chunks), "message"))
	if len(chunks) > 1 {
		line += " (" + strings.Join(sizes, " + ") + " octets)"
	}
	printHuman(a.stdout, line)
	for _, c := range chunks {
		printHuman(a.stdout, "  "+c)
	}
	if truncated > 0 {
		printHuman(a.stderr, humanStyles(a.stderr).warning.Render(fmt.Sprintf("texte tronqué : %d car. coupés", truncated)))
	}
	return nil
}

// parseMeshUntil reads --until: a duration from now (2d, 12h) or a date
// (2027-01-04: the end of that day; RFC 3339). It must be in the future.
func parseMeshUntil(s string, now time.Time) (time.Time, error) {
	t, err := parseInstant("--until", s, now, false, true)
	if d, derr := parseDays(s); derr == nil && d > 0 {
		t, err = now.Add(d), nil
	}
	if err != nil {
		return time.Time{}, usagef("--until invalide : %q (exemples : 12h, 3d, 2027-01-04, 2027-01-04T18:00:00+11:00)", s)
	}
	if !t.After(now) {
		return time.Time{}, usagef("--until doit désigner un instant futur : %q", s)
	}
	return t.UTC(), nil
}

func meshUntilText(t time.Time) string {
	if t.IsZero() {
		return "sans échéance"
	}
	return "jusqu'au " + t.Local().Format("2006-01-02 15:04")
}

func newMeshOnCmd(a *app) *cobra.Command {
	var (
		until   string
		replies bool
	)
	cmd := &cobra.Command{
		Use:   "on [--replies] [--until <date|durée>]",
		Short: "Active le transfert des SMS mesh:<canal> vers le nœud, et les réponses",
		Long: "Transfère les SMS « mesh:<canal> texte » reçus à partir de maintenant, venus d'un\n" +
			"contact qui a le droit sur ce canal (bsms mesh allow). --replies active aussi les\n" +
			"réponses des nœuds de confiance (bsms mesh trust), envoyées par SMS ; sans --replies,\n" +
			"elles sont désactivées. --until arrête le transfert et les réponses à l'échéance.\n" +
			"Sans effet si déjà actif (--until remplace alors l'échéance).",
		Example: "  bsms mesh on\n  bsms mesh on --replies --until 3d\n  bsms mesh on --until 2027-01-04",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.withStore(func(st *store) error {
				return a.meshOn(st.with("cli"), until, cmd.Flags().Changed("until"), replies)
			})
		},
	}
	cmd.Flags().StringVar(&until, "until", "", "échéance : une durée (12h, 3d) ou une date (2027-01-04)")
	cmd.Flags().BoolVar(&replies, "replies", false, "active aussi les réponses par SMS des nœuds de confiance")
	return cmd
}

func (a *app) meshOn(st *store, until string, withUntil, replies bool) error {
	now := st.now()
	var end time.Time
	if withUntil {
		var err error
		if end, err = parseMeshUntil(until, now); err != nil {
			return err
		}
	}
	var cfg meshConfig
	changed, repliesChanged := false, false
	_, err := st.change(func(tx *sql.Tx, rec func(event)) error {
		var err error
		if cfg, err = loadMeshConfig(tx); err != nil {
			return err
		}
		if replies != cfg.Replies {
			repliesChanged = true
			if replies {
				err = setMeshReplies(tx, true, "", 0, now)
				rec(event{Event: "mesh_replies_on"})
			} else {
				err = setMeshReplies(tx, false, "manual", 0, now)
			}
			if err != nil {
				return err
			}
			cfg.Replies = replies
		}
		active := cfg.active(now)
		if active && (!withUntil || end.Equal(cfg.Until)) {
			return nil
		}
		changed = true
		if !active {
			cfg.Since = now
			if err := putSetting(tx, meshSinceS, ts(now)); err != nil {
				return err
			}
		}
		cfg.Enabled, cfg.Until = true, end
		if err := putSetting(tx, meshEnabledS, "true"); err != nil {
			return err
		}
		u := ""
		if !end.IsZero() {
			u = ts(end)
		}
		if err := putSetting(tx, meshUntilS, u); err != nil {
			return err
		}
		rec(event{Event: "mesh_enabled", Cause: meshUntilText(end)})
		return nil
	})
	if err != nil {
		return err
	}
	var warnings []string
	if n, err := st.meshRightsCount(); err != nil {
		return err
	} else if n == 0 {
		warnings = append(warnings, "aucun droit configuré : aucun SMS ne sera transféré (bsms mesh allow <contact|groupe> <canal>)")
	}
	if cfg.Node == "" && !st.demo {
		warnings = append(warnings, "mesh.node n'est pas réglé : les SMS resteront en file (bsms config set mesh.node /dev/ttyACM0 ou hôte:port)")
	}
	if replies {
		w, err := st.meshRepliesWarnings()
		if err != nil {
			return err
		}
		warnings = append(warnings, w...)
	}
	if a.opts.json {
		doc := map[string]any{"enabled": true, "changed": changed, "since": instant{cfg.Since}, "until": nil,
			"replies": cfg.Replies, "replies_changed": repliesChanged, "warnings": append([]string{}, warnings...)}
		if !cfg.Until.IsZero() {
			doc["until"] = instant{cfg.Until}
		}
		return printJSON(a.stdout, doc)
	}
	ok := humanStyles(a.stdout).success
	msg := "✓ transfert mesh actif " + meshUntilText(cfg.Until)
	if !changed {
		msg = "transfert mesh déjà actif " + meshUntilText(cfg.Until)
	}
	printHuman(a.stdout, ok.Render(msg))
	limits := fmt.Sprintf("(%d/h, %d/24 h, fenêtre %s)", cfg.ReplyRate, cfg.ReplyDaily, meshWindowText(cfg.ReplyWindow))
	switch {
	case replies && repliesChanged:
		printHuman(a.stdout, ok.Render("✓ réponses par SMS actives "+limits))
	case replies:
		printHuman(a.stdout, "réponses par SMS déjà actives "+limits)
	case repliesChanged:
		printHuman(a.stdout, ok.Render("✓ réponses par SMS désactivées (bsms mesh on --replies pour les garder)"))
	}
	warn := humanStyles(a.stderr).warning
	for _, w := range warnings {
		printHuman(a.stderr, warn.Render("⚠ "+w))
	}
	return nil
}

// meshRepliesWarnings is why replies turned on would not work.
func (st *store) meshRepliesWarnings() ([]string, error) {
	var out []string
	trusted, err := st.meshTrusted()
	if err != nil {
		return nil, err
	}
	if len(trusted) == 0 {
		out = append(out, "aucun nœud de confiance : bsms mesh trust <!id>")
	}
	var direct bool
	if err := st.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM mesh_right WHERE channel = ?)`, meshDirect).Scan(&direct); err != nil {
		return nil, err
	}
	if !direct {
		out = append(out, "aucun contact autorisé au direct : bsms mesh allow <contact|groupe> direct")
	}
	if _, ok := readServeState(st.path); !ok && !st.demo {
		out = append(out, "bsms serve ne tourne pas : les réponses ne sont reçues que pendant serve")
	}
	return out, nil
}

func newMeshOffCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "off",
		Short: "Désactive le transfert et annule les SMS mesh encore en file",
		Long: "Arrête le transfert des SMS mesh:<canal> ; les morceaux en attente venus de SMS\n" +
			"sont annulés, ceux de bsms mesh send restent. Sans effet si déjà inactif.",
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.withStore(func(st *store) error { return a.meshOff(st.with("cli")) })
		},
	}
}

func (a *app) meshOff(st *store) error {
	changed, cancelled := false, 0
	_, err := st.change(func(tx *sql.Tx, rec func(event)) error {
		cfg, err := loadMeshConfig(tx)
		if err != nil || !cfg.Enabled {
			return err
		}
		changed = true
		cancelled, err = meshDisable(tx, rec, "manuel", st.now())
		return err
	})
	if err != nil {
		return err
	}
	if a.opts.json {
		return printJSON(a.stdout, map[string]any{"enabled": false, "changed": changed, "cancelled": cancelled})
	}
	switch {
	case !changed:
		printHuman(a.stdout, "transfert mesh déjà inactif")
	case cancelled > 0:
		printHuman(a.stdout, humanStyles(a.stdout).success.Render(fmt.Sprintf("✓ transfert mesh désactivé, %s annulé%s",
			plural(cancelled, "message"), map[bool]string{true: "s"}[cancelled > 1])))
	default:
		printHuman(a.stdout, humanStyles(a.stdout).success.Render("✓ transfert mesh désactivé"))
	}
	return nil
}

func newMeshRightCmd(a *app, allow bool) *cobra.Command {
	use, short := "allow", "Permet à un contact ou un groupe de transférer vers des canaux"
	if !allow {
		use, short = "deny", "Retire à un contact ou un groupe le droit sur des canaux"
	}
	return &cobra.Command{
		Use:   use + " <contact|groupe> <canal>…",
		Short: short,
		Long: "La cible est l'alias d'un contact ou le nom d'un groupe (jamais un numéro) ; les\n" +
			"membres d'un groupe héritent de ses droits. Le public (pub) n'est permis qu'explicitement.\n" +
			"Le canal direct donne les messages directs vers le nœud de confiance (SMS « mesh: texte »),\n" +
			"les réponses par SMS et le droit d'envoyer mesh:stop ; stop est réservé.",
		Example: "  bsms mesh " + use + " famille famille\n  bsms mesh " + use + " jeanne bsms-prive pub\n" +
			"  bsms mesh " + use + " jeanne direct",
		Args: usageArgs(cobra.MinimumNArgs(2)),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.withStore(func(st *store) error { return a.meshRight(st.with("cli"), args[0], args[1:], allow) })
		},
	}
}

func (a *app) meshRight(st *store, target string, channels []string, allow bool) error {
	if isNumberLike(target) {
		return usagef("cible mesh invalide : %q (un alias de contact ou un nom de groupe, jamais un numéro)", target)
	}
	for _, c := range channels {
		if err := validMeshChannel(meshKey(c)); err != nil {
			return usageError{err}
		}
		if meshKey(c) == meshStop {
			return usagef("canal %s : nom réservé (un SMS mesh:stop coupe les réponses)", meshStop)
		}
	}
	known, err := st.meshChannels()
	if err != nil {
		return err
	}
	type result struct {
		Channel string `json:"channel"`
		Changed bool   `json:"changed"`
		Absent  bool   `json:"absent"`
	}
	var (
		label   string
		results []result
	)
	for _, c := range channels {
		key := meshKey(c)
		l, changed, err := st.setMeshRight(target, key, allow)
		if err != nil {
			return err
		}
		label = l
		absent := key != meshDirect && len(known) > 0 &&
			!slices.ContainsFunc(known, func(k meshChannel) bool { return k.Key == key })
		results = append(results, result{key, changed, absent})
	}
	if a.opts.json {
		return printJSON(a.stdout, map[string]any{"target": label, "allow": allow, "channels": results})
	}
	ok, warn := humanStyles(a.stdout).success, humanStyles(a.stderr).warning
	for _, r := range results {
		switch {
		case r.Changed && allow && r.Channel == meshDirect:
			printHuman(a.stdout, ok.Render(fmt.Sprintf("✓ %s peut transférer en direct (mesh:) et recevoir les réponses", label)))
		case r.Changed && r.Channel == meshDirect:
			printHuman(a.stdout, ok.Render(fmt.Sprintf("✓ %s ne peut plus transférer en direct ni recevoir de réponse", label)))
		case r.Changed && allow:
			printHuman(a.stdout, ok.Render(fmt.Sprintf("✓ %s peut transférer vers %s", label, r.Channel)))
		case r.Changed:
			printHuman(a.stdout, ok.Render(fmt.Sprintf("✓ %s ne peut plus transférer vers %s", label, r.Channel)))
		case allow:
			printHuman(a.stdout, fmt.Sprintf("%s a déjà le droit sur %s", label, r.Channel))
		default:
			printHuman(a.stdout, fmt.Sprintf("%s n'avait pas de droit sur %s", label, r.Channel))
		}
		if r.Absent && allow {
			printHuman(a.stderr, warn.Render(fmt.Sprintf("⚠ canal %s absent du nœud pour l'instant (le nœud fait foi à l'envoi)", r.Channel)))
		}
	}
	return nil
}

func newMeshRightsCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "rights",
		Short: "Liste les droits de transfert, directs et hérités des groupes",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.withStore(func(st *store) error {
				list, err := st.meshRights()
				if err != nil {
					return err
				}
				if a.opts.json {
					return printJSON(a.stdout, list)
				}
				if len(list) == 0 {
					printHuman(a.stdout, "aucun droit mesh (bsms mesh allow <contact|groupe> <canal>)")
					return nil
				}
				for _, line := range meshRightsLines(list) {
					printHuman(a.stdout, line)
				}
				return nil
			})
		},
	}
}

// meshRightsLines is one line per contact or group, its channels joined.
func meshRightsLines(list []meshRight) []string {
	var (
		order []string
		chans = map[string][]string{}
		width int
	)
	for _, r := range list {
		if _, ok := chans[r.Target]; !ok {
			order = append(order, r.Target)
			width = max(width, len([]rune(r.Target)))
		}
		c := r.Channel
		if r.Via != "" {
			c += " (via @" + r.Via + ")"
		}
		if r.Absent {
			c += " (absent du nœud)"
		}
		chans[r.Target] = append(chans[r.Target], c)
	}
	lines := make([]string, len(order))
	for i, t := range order {
		lines[i] = t + strings.Repeat(" ", width-len([]rune(t))+3) + strings.Join(chans[t], " · ")
	}
	return lines
}

// meshLocal tells whether the node is on this machine: a serial port, or
// TCP on the loopback.
func meshLocal(m meshAddr) bool {
	if m.Serial {
		return true
	}
	host, _, _ := net.SplitHostPort(m.Host)
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func newMeshStatusCmd(a *app) *cobra.Command {
	var offline bool
	cmd := &cobra.Command{
		Use:   "status [--offline]",
		Short: "Montre le transfert, les réponses, le nœud, ses canaux, les droits et la file mesh",
		Long: "Ouvre une courte session avec le nœud pour relire ses canaux, sauf --offline\n" +
			"(copie en base seulement) ou si bsms serve tient le lien. Montre aussi les réponses\n" +
			"(actives, ou coupées et pourquoi), les nœuds de confiance, les SMS nés du mesh et le\n" +
			"lien (permanent pendant serve, à la demande sinon). Code 0 même si le nœud est injoignable.",
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.withStore(func(st *store) error { return a.meshStatus(cmd.Context(), st.with("cli"), offline) })
		},
	}
	cmd.Flags().BoolVar(&offline, "offline", false, "sans session avec le nœud : la copie en base seulement")
	return cmd
}

func (a *app) meshStatus(ctx context.Context, st *store, offline bool) error {
	if err := st.meshCheckDeadline(); err != nil {
		return err
	}
	cfg, err := loadMeshConfig(st.db)
	if err != nil {
		return err
	}
	if cfg.Node == "" && !st.demo && !offline {
		return usageError{errMeshNoNode}
	}
	type nodeJSON struct {
		Address   string  `json:"address"`
		Link      string  `json:"link"`
		Local     bool    `json:"local"`
		ID        string  `json:"id,omitempty"`
		Reachable *bool   `json:"reachable"`
		Error     *string `json:"error,omitempty"`
	}
	var node *nodeJSON
	switch {
	case st.demo:
		node = &nodeJSON{Address: "démo", Link: "simulé", Local: true}
	case cfg.Node != "":
		m, err := parseMeshNode(cfg.Node)
		if err != nil {
			return err
		}
		node = &nodeJSON{Address: a.show().scrub(m.String()), Link: m.kind(), Local: meshLocal(m)}
	}
	link := st.meshLinkMode()
	if node != nil && !offline && link != "permanent" {
		check, cancel := context.WithTimeout(ctx, a.opts.timeout)
		s, err := func() (*meshSession, error) {
			unlock, err := acquireMeshLock(check, st.path)
			if err != nil {
				return nil, err
			}
			defer unlock()
			return st.meshRefresh(check, cfg)
		}()
		cancel()
		reachable := err == nil
		node.Reachable = &reachable
		if err != nil {
			cause := meshReason(err)
			var ue meshUnreachableError
			if errors.As(err, &ue) {
				cause = meshCause(ue.cause)
			}
			if errors.Is(err, errMeshBusy) {
				cause = "une passe mesh est en cours, réessaie"
			}
			node.Error = &cause
		} else {
			node.ID = s.nodeName()
		}
	}
	channels, err := st.meshChannels()
	if err != nil {
		return err
	}
	rights, err := st.meshRights()
	if err != nil {
		return err
	}
	counts, err := st.meshCounts()
	if err != nil {
		return err
	}
	replies, err := st.meshRepliesInfo(cfg)
	if err != nil {
		return err
	}
	trusted, err := st.meshTrusted()
	if err != nil {
		return err
	}
	latest, err := st.meshLatestSMS(5)
	if err != nil {
		return err
	}
	var resume time.Time
	if counts.SentHour >= cfg.Rate {
		var oldest sql.NullString
		if err := st.db.QueryRow(`SELECT min(sent_at) FROM mesh_message WHERE state = 'sent' AND sent_at > ?
			AND origin IN ('send', 'sms')`,
			ts(st.now().Add(-time.Hour))).Scan(&oldest); err != nil {
			return err
		}
		if t, err := parseTS(oldest.String); err == nil && oldest.Valid {
			resume = t.Add(time.Hour)
		}
	}

	if a.opts.json {
		doc := map[string]any{"enabled": cfg.Enabled, "active": cfg.active(st.now()), "since": nil, "until": nil,
			"node": node, "channels": channels, "rights": rights, "queue": counts, "rate": cfg.Rate, "resume_at": nil}
		if cfg.Enabled && !cfg.Since.IsZero() {
			doc["since"] = instant{cfg.Since}
		}
		if !cfg.Until.IsZero() {
			doc["until"] = instant{cfg.Until}
		}
		if !resume.IsZero() {
			doc["resume_at"] = instant{resume}
		}
		r := replies.json()
		r["by"] = nil
		if replies.By != nil {
			r["by"] = a.show().label(replies.By.label(), replies.By.Alias)
		}
		doc["replies"] = r
		type trustedJSON struct {
			Node       string `json:"node"`
			Name       string `json:"name"`
			KeyPrefix  string `json:"key_prefix"`
			KeyChanged bool   `json:"key_changed"`
		}
		list := []trustedJSON{}
		for _, n := range trusted {
			list = append(list, trustedJSON{meshNodeID(n.Num), n.Name, meshKeyPrefix(n.PublicKey), n.KeyChanged})
		}
		doc["trusted"], doc["link"] = list, link
		return printJSON(a.stdout, doc)
	}
	warn := humanStyles(a.stdout).warning
	row := func(k, v string) { printHuman(a.stdout, fmt.Sprintf("%-11s %s", k, v)) }
	if cfg.active(st.now()) {
		row("transfert", "actif "+meshUntilText(cfg.Until))
	} else {
		row("transfert", "inactif (bsms mesh on)")
	}
	day := func(t time.Time) string { return t.Local().Format("2006-01-02 15:04") }
	switch {
	case replies.Enabled:
		row("réponses", "actives")
	case replies.Cause == "daily":
		row("réponses", warn.Render("coupées le "+day(replies.At)+" par plafond du jour"))
	case replies.Cause == "stop":
		who := "un contact supprimé"
		if c := replies.By; c != nil {
			who = a.show().label(c.label(), c.Alias) + " (" + a.showNumber(c.Number) + ")"
		}
		row("réponses", warn.Render("coupées le "+day(replies.At)+" par SMS mesh:stop de "+who))
	case replies.Cause == "deadline":
		row("réponses", "arrêtées à l'échéance le "+day(replies.At))
	default:
		row("réponses", "désactivées")
	}
	if !replies.Enabled {
		row("", "pour rallumer : bsms mesh on --replies")
	}
	if len(trusted) == 0 {
		row("confiance", "aucun nœud (bsms mesh trust <!id>)")
	} else {
		parts := make([]string, len(trusted))
		for i, n := range trusted {
			parts[i] = fmt.Sprintf("%s %s (%s…", meshNodeID(n.Num), n.Name, meshKeyPrefix(n.PublicKey))
			if n.KeyChanged {
				parts[i] += ", " + warn.Render("clé changée : refaire bsms mesh trust")
			}
			parts[i] += ")"
		}
		row("confiance", strings.Join(parts, " · "))
	}
	row("sms mesh", fmt.Sprintf("%d sur l'heure (%d max) · %d sur 24 h (%d max) · fenêtre %s",
		replies.LastHour, cfg.ReplyRate, replies.LastDay, cfg.ReplyDaily, meshWindowText(cfg.ReplyWindow)))
	if len(latest) == 0 {
		row("derniers", "aucun SMS né du mesh")
	} else {
		parts := make([]string, len(latest))
		for i, m := range latest {
			who := a.showNumber(m.Number)
			if m.Contact != nil {
				who = a.show().label(m.Contact.label(), m.Contact.Alias) + " (" + who + ")"
			}
			parts[i] = fmt.Sprintf("#%d → %s %s", m.ID, who, meshSMSStates[m.State])
		}
		row("derniers", strings.Join(parts, " · "))
	}
	if link == "permanent" {
		row("lien", "permanent (serve)")
	} else {
		row("lien", "à la demande")
	}
	switch {
	case node == nil:
		row("nœud", "non réglé (bsms config set mesh.node /dev/ttyACM0 ou hôte:port)")
	default:
		v := node.Link + " " + node.Address
		if !node.Local {
			v += " · " + warn.Render("non locale (trafic TCP en clair sur le réseau)")
		}
		switch {
		case node.Reachable == nil:
		case *node.Reachable:
			v += " · " + node.ID + " · joignable"
		default:
			v += " · " + warn.Render("injoignable : "+*node.Error)
		}
		row("nœud", v)
	}
	if len(channels) == 0 {
		row("canaux", "inconnus (jamais relus)")
	} else {
		parts := make([]string, len(channels))
		for i, c := range channels {
			parts[i] = fmt.Sprintf("#%d %s", c.Index, c.display())
			if c.reserved() {
				parts[i] = "⚠ " + parts[i] + " (nom réservé)"
			}
		}
		row("canaux", strings.Join(parts, " · "))
	}
	if len(rights) == 0 {
		row("droits", "aucun (bsms mesh allow <contact|groupe> <canal>)")
	} else {
		for i, line := range meshRightsLines(rights) {
			k := ""
			if i == 0 {
				k = "droits"
			}
			row(k, line)
		}
	}
	file := fmt.Sprintf("%d en attente · %d inconnu · %d expiré sur 24 h · débit %d/%d sur l'heure",
		counts.Pending, counts.Unknown, counts.Expired, counts.SentHour, cfg.Rate)
	if !resume.IsZero() {
		file += " · reprise à " + resume.Local().Format("15:04")
	}
	row("file", file)
	return nil
}

// parseMeshNum reads a node given to trust or untrust: !abcd1234,
// abcd1234, or its decimal number; never a name, two nodes may share one.
func parseMeshNum(s string) (uint32, error) {
	bad := usagef("nœud invalide : %q (!abcd1234, abcd1234 ou le numéro décimal, jamais un nom)", s)
	hex, prefixed := strings.CutPrefix(strings.ToLower(strings.TrimSpace(s)), "!")
	var (
		n   uint64
		err error
	)
	switch {
	case prefixed || len(hex) == 8:
		if len(hex) != 8 {
			return 0, bad
		}
		n, err = strconv.ParseUint(hex, 16, 32)
	default:
		n, err = strconv.ParseUint(hex, 10, 32)
	}
	if err != nil || n == 0 || n == meshBroadcast {
		return 0, bad
	}
	return uint32(n), nil
}

// meshTrustLockWait bounds the wait for the mesh lock of bsms mesh trust:
// held by bsms serve, the copy of the NodeDB is up to date.
var meshTrustLockWait = 300 * time.Millisecond

func newMeshTrustCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "trust <!id>",
		Short: "Déclare un nœud de confiance, seul autorisé à répondre par SMS",
		Long: "Retient le nœud et sa clé publique, lue dans la liste des nœuds du nœud de bsms\n" +
			"(une session si le verrou est libre, sinon la copie tenue à jour par bsms serve).\n" +
			"Compare l'empreinte affichée avec celle de l'appli. Le nœud se désigne par !abcd1234,\n" +
			"abcd1234 ou son numéro décimal, jamais par son nom.",
		Example: "  bsms mesh trust !0000000b",
		Args:    usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.withStore(func(st *store) error { return a.meshTrust(cmd.Context(), st.with("cli"), args[0]) })
		},
	}
}

func (a *app) meshTrust(ctx context.Context, st *store, arg string) error {
	num, err := parseMeshNum(arg)
	if err != nil {
		return err
	}
	cfg, err := loadMeshConfig(st.db)
	if err != nil {
		return err
	}
	warn := humanStyles(a.stderr).warning
	var own uint32
	if cfg.Node != "" || st.demo {
		wait, cancel := context.WithTimeout(ctx, meshTrustLockWait)
		release, err := acquireMeshLock(wait, st.path)
		cancel()
		if err == nil {
			check, cancel := context.WithTimeout(ctx, a.opts.timeout)
			s, err := st.meshRefresh(check, cfg)
			cancel()
			release()
			if err != nil {
				if !a.opts.json {
					printHuman(a.stderr, warn.Render("⚠ nœud injoignable ("+meshReason(err)+") : copie de sa liste de nœuds"))
				}
			} else {
				own = s.NodeNum
			}
		}
	}
	r, err := st.meshTrust(num, own)
	if err != nil {
		return err
	}
	if a.opts.json {
		return printJSON(a.stdout, map[string]any{"node": meshNodeID(num), "name": r.Node.Name,
			"public_key": meshFingerprint(r.Node.PublicKey), "added": r.Added, "changed": r.Replaced})
	}
	ok := humanStyles(a.stdout).success
	id, fp := meshNodeID(num), meshFingerprint(r.Node.PublicKey)
	switch {
	case r.Replaced:
		printHuman(a.stderr, warn.Render("⚠ la clé de "+id+" a changé"))
		printHuman(a.stdout, "  ancienne  "+meshFingerprint(r.OldKey))
		printHuman(a.stdout, "  nouvelle  "+fp)
		printHuman(a.stdout, ok.Render("✓ nouvelle clé retenue"))
	case r.Added:
		printHuman(a.stdout, ok.Render(fmt.Sprintf("✓ nœud de confiance %s « %s »", id, r.Node.Name)))
		printHuman(a.stdout, "  clé  "+fp)
		printHuman(a.stdout, fmt.Sprintf("  compare avec l'appli : Nœuds › %s › Clé publique", r.Node.Name))
	default:
		printHuman(a.stdout, fmt.Sprintf("%s « %s » déjà de confiance", id, r.Node.Name))
		printHuman(a.stdout, "  clé  "+fp)
	}
	if c, err := loadMeshConfig(st.db); err == nil && !c.Replies {
		printHuman(a.stderr, warn.Render("⚠ les réponses sont désactivées : bsms mesh on --replies"))
	}
	return nil
}

func newMeshUntrustCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:     "untrust <!id>",
		Short:   "Retire un nœud de confiance ; les messages en attente vers lui sont annulés",
		Example: "  bsms mesh untrust !0000000b",
		Args:    usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.withStore(func(st *store) error {
				num, err := parseMeshNum(args[0])
				if err != nil {
					return err
				}
				removed, err := st.with("cli").meshUntrust(num)
				if err != nil {
					return err
				}
				id := meshNodeID(num)
				switch {
				case a.opts.json:
					return printJSON(a.stdout, map[string]any{"node": id, "removed": removed})
				case removed:
					printHuman(a.stdout, humanStyles(a.stdout).success.Render("✓ "+id+" retiré de la confiance"))
				default:
					printHuman(a.stdout, id+" n'était pas de confiance")
				}
				return nil
			})
		},
	}
}
