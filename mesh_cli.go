package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// meshFollowPoll is the pace at which mesh send follows bsms serve.
var meshFollowPoll = 250 * time.Millisecond

func newMeshCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mesh",
		Short: "Envoie sur un réseau Meshtastic et transfère les SMS mesh:<canal> (send)",
		Long: "Parle à un nœud Meshtastic configuré (port USB série ou TCP, boucle locale\n" +
			"recommandée) : bsms n'écoute jamais pour le mesh, la connexion est sortante.\n\n" +
			"Réglages : mesh.node (/dev/ttyACM0 ou hôte:port, 4403 par défaut), mesh.channel\n" +
			"(canal par défaut de send ; pub, le public, n'est jamais implicite), mesh.max_parts (3),\n" +
			"mesh.rate (20 par heure), mesh.spacing (10s), mesh.ttl (6h).\n\n" +
			"« Remis au nœud » ne garantit pas la réception radio.",
		Example: "  bsms config set mesh.node 127.0.0.1:4403\n" +
			"  bsms mesh send --channel pub \"Hello world from github.com/adriens/bsms\"\n" +
			"  echo 'Bien arrivé' | bsms mesh send --channel famille -",
		Args: cobra.ArbitraryArgs,
		RunE: helpOrUsage(a.opts, a.stderr),
	}
	cmd.AddCommand(newMeshSendCmd(a))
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
