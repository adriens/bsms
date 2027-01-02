package main

import (
	"bytes"
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"time"
)

// sendInputSchema is the JSON Schema (2020-12) of bsms send --input-json.
//
//go:embed send-input.schema.json
var sendInputSchema []byte

// sendInput is one SMS of bsms send --input-json (#121). Pointers tell an
// absent field from an empty one.
type sendInput struct {
	Schema       *string `json:"$schema"`
	To           *string `json:"to"`
	Text         *string `json:"text"`
	Priority     *string `json:"priority"`
	TTL          *string `json:"ttl"`
	Force        bool    `json:"force"`
	IgnoreOptOut bool    `json:"ignoreOptOut"`
}

// sendInputFields lists the fields of sendInput, as in the JSON.
func sendInputFields() []string {
	t := reflect.TypeFor[sendInput]()
	var names []string
	for i := range t.NumField() {
		names = append(names, t.Field(i).Tag.Get("json"))
	}
	return names
}

// plannedSMS is one validated entry of --input-json: what would be queued.
type plannedSMS struct {
	Index        int         `json:"index"`
	To           string      `json:"to,omitempty"`
	Self         bool        `json:"self,omitempty"`
	Group        string      `json:"group,omitempty"`
	Recipients   []recipient `json:"recipients"`
	Excluded     []recipient `json:"excluded,omitempty"`
	Text         string      `json:"text"`
	Encoding     string      `json:"encoding"`
	Segments     int         `json:"segments"`
	Priority     priority    `json:"priority"`
	Deadline     instant     `json:"deadline"`
	Force        bool        `json:"force"`
	IgnoreOptOut bool        `json:"ignore_opt_out"`
	label        string
}

// inputError is an invalid --input-json: every error found, with its
// position, and the JSON document of the error.
type inputError struct {
	errs []string
	doc  map[string]any
}

func (e inputError) Error() string {
	if len(e.errs) == 1 {
		return e.errs[0]
	}
	lines := make([]string, len(e.errs))
	for i, m := range e.errs {
		lines[i] = strings.ReplaceAll(m, "\n", "\n    ")
	}
	return fmt.Sprintf("%d erreurs dans --input-json :\n  %s", len(e.errs), strings.Join(lines, "\n  "))
}

func (a *app) invalidInput(errs []string, dryRun bool) error {
	doc := map[string]any{"valid": false, "errors": errs}
	if dryRun {
		doc["dry_run"] = true
	}
	return usageError{inputError{errs, doc}}
}

// readSendInput reads the file of --input-json, or standard input for "-".
func (a *app) readSendInput(path string) ([]byte, error) {
	if path == "-" {
		b, err := io.ReadAll(a.stdin)
		if err != nil {
			return nil, fmt.Errorf("lecture de l'entrée standard : %w", err)
		}
		return b, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, usagef("--input-json : lecture impossible : %v", err)
	}
	return b, nil
}

// inputEntry is one decoded object, with its position: label is "sms" for
// a single object, "sms[i]" in a list.
type inputEntry struct {
	sendInput
	index int
	label string
	err   string // decoding error, if any
}

// parseSendInput decodes one object or a list of objects.
func parseSendInput(data []byte) (items []inputEntry, errs []string) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, []string{"--input-json : entrée vide (un objet ou une liste d'objets attendu)"}
	}
	if trimmed[0] == '{' {
		in, err := decodeSendInput(trimmed, "sms")
		if err != "" {
			return nil, []string{err}
		}
		return []inputEntry{{in, 0, "sms", ""}}, nil
	}
	if trimmed[0] != '[' {
		return nil, []string{"--input-json : un objet ou une liste d'objets attendu"}
	}
	var raws []json.RawMessage
	if err := strictDecode(trimmed, &raws); err != nil {
		return nil, []string{jsonError(trimmed, "sms", err)}
	}
	if len(raws) == 0 {
		return nil, []string{"--input-json : liste vide, aucun SMS à envoyer"}
	}
	for i, raw := range raws {
		label := fmt.Sprintf("sms[%d]", i)
		in, err := decodeSendInput(raw, label)
		items = append(items, inputEntry{in, i, label, err})
	}
	return items, nil
}

// strictDecode decodes one JSON value, refusing unknown fields and any data
// after it.
func strictDecode(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errTrailing
	}
	return nil
}

var errTrailing = errors.New("données après la fin du JSON")

func decodeSendInput(raw []byte, label string) (sendInput, string) {
	if t := bytes.TrimSpace(raw); len(t) == 0 || t[0] != '{' {
		return sendInput{}, fmt.Sprintf("%s : objet attendu, pas %s", label, jsonKind(t))
	}
	var in sendInput
	if err := strictDecode(raw, &in); err != nil {
		return in, jsonError(raw, label, err)
	}
	return in, ""
}

// jsonError explains a decoding error in French, with its position.
func jsonError(data []byte, label string, err error) string {
	var (
		syn *json.SyntaxError
		typ *json.UnmarshalTypeError
	)
	switch {
	case errors.As(err, &syn):
		line, col := position(data, syn.Offset)
		return fmt.Sprintf("--input-json : JSON invalide ligne %d, colonne %d : %v", line, col, syn)
	case errors.Is(err, io.ErrUnexpectedEOF):
		return "--input-json : JSON invalide : fin de fichier inattendue"
	case errors.Is(err, errTrailing):
		return "--input-json : " + err.Error()
	case errors.As(err, &typ):
		if typ.Field == "" {
			return fmt.Sprintf("%s : objet attendu, pas %s", label, kindName(typ.Value))
		}
		want := "une chaîne"
		if typ.Type.Kind() == reflect.Bool {
			want = "un booléen (true ou false)"
		}
		return fmt.Sprintf("%s.%s : %s attendu, pas %s", label, typ.Field, want, kindName(typ.Value))
	}
	if name, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
		return fmt.Sprintf("%s : champ inconnu « %s » (champs : %s)", label, strings.Trim(name, `"`),
			strings.Join(sendInputFields()[1:], ", "))
	}
	return fmt.Sprintf("%s : %v", label, err)
}

// position turns a byte offset into a line and a column, from 1.
func position(data []byte, offset int64) (line, col int) {
	before := data[:min(int(offset), len(data))]
	line = bytes.Count(before, []byte("\n")) + 1
	return line, len(before) - bytes.LastIndexByte(before, '\n') - 1
}

// jsonKind names the kind of a JSON value from its first byte.
func jsonKind(t []byte) string {
	if len(t) == 0 {
		return "rien"
	}
	switch t[0] {
	case '[':
		return kindName("array")
	case '"':
		return kindName("string")
	case 't', 'f':
		return kindName("bool")
	case 'n':
		return "null"
	}
	return kindName("number")
}

func kindName(v string) string {
	switch {
	case v == "string":
		return "une chaîne"
	case v == "bool":
		return "un booléen"
	case v == "array" || strings.HasPrefix(v, "array"):
		return "une liste"
	case v == "object":
		return "un objet"
	case strings.HasPrefix(v, "number"):
		return "un nombre"
	}
	return v
}

// needsAddressBook reports whether an entry names a contact or a group.
func needsAddressBook(items []inputEntry) bool {
	for _, in := range items {
		if in.To != nil && *in.To != "" && !isNumberLike(*in.To) {
			return true
		}
	}
	return false
}

// planSendInput validates every entry like bsms send would, without
// queuing anything: errs holds the invalid entries and fields, in order, err
// a database error. st may be nil when no entry names a contact or group.
// confirm, if set, checks that a group entry can be sent.
func (a *app) planSendInput(st *store, items []inputEntry, confirm func(plannedSMS) string) (plan []plannedSMS,
	errs []string, err error) {
	now := time.Now()
	var self string
	if st != nil {
		now = st.now()
		if self, err = getSetting(st.db, phoneNumberS); err != nil {
			return nil, nil, err
		}
	}
	for _, in := range items {
		if in.err != "" {
			errs = append(errs, in.err)
			continue
		}
		label := in.label
		p := plannedSMS{Index: in.index, Force: in.Force, IgnoreOptOut: in.IgnoreOptOut, label: label}
		bad := func(field, format string, args ...any) {
			errs = append(errs, fmt.Sprintf("%s.%s : ", label, field)+fmt.Sprintf(format, args...))
		}
		ok := true
		if in.Priority != nil {
			if p.Priority, err = parsePriority(*in.Priority); err != nil {
				bad("priority", "« %s » inconnue (%s)", *in.Priority, strings.Join(priorityNames, ", "))
				ok = false
			}
		}
		ttl := ""
		if in.TTL != nil {
			if ttl = *in.TTL; ttl == "" {
				bad("ttl", "vide (30m, 2h, 3d ou échéance RFC 3339 ; omets-le pour 24h)")
				ok = false
			}
		}
		if in.TTL == nil || ttl != "" {
			deadline, terr := parseTTL(ttl, now)
			if terr != nil {
				bad("ttl", "%s", strings.TrimPrefix(terr.Error(), "--ttl "))
				ok = false
			}
			p.Deadline = instant{deadline}
		}
		switch {
		case in.Text == nil:
			bad("text", "obligatoire")
			ok = false
		default:
			var terr error
			if p.Text, p.Encoding, p.Segments, terr = prepareText(*in.Text); terr != nil {
				bad("text", "%v", terr)
				ok = false
			}
		}
		dest := ""
		switch {
		case in.To == nil && self == "":
			bad("to", "absent, le SMS serait pour toi-même, mais %s n'est pas réglé : "+
				"bsms config set %s <numéro>", phoneNumberS, phoneNumberS)
			ok = false
		case in.To == nil:
			dest, p.Self = self, true
		case *in.To == "":
			bad("to", "vide (omets « to » pour t'envoyer le SMS)")
			ok = false
		default:
			dest, p.To = *in.To, *in.To
		}
		if dest != "" {
			var rerr error
			p.Recipients, p.Group, p.Excluded, rerr = prepareRecipients(st, dest, in.IgnoreOptOut)
			var (
				ue usageError
				oe optOutError
			)
			switch {
			case errors.As(rerr, &ue) || errors.As(rerr, &oe):
				bad("to", "%v", rerr)
				ok = false
			case rerr != nil:
				return nil, nil, rerr
			}
		}
		if ok && confirm != nil {
			if msg := confirm(p); msg != "" {
				errs = append(errs, msg)
				ok = false
			}
		}
		if ok {
			plan = append(plan, p)
		}
	}
	return plan, errs, nil
}

// sendInputJSON runs bsms send --input-json (#121): everything is validated
// first, then all the SMS are queued at once and one pass follows.
func (a *app) sendInputJSON(ctx context.Context, path string, dryRun, noPoll bool) error {
	data, err := a.readSendInput(path)
	if err != nil {
		return err
	}
	items, errs := parseSendInput(data)
	if len(errs) > 0 {
		return a.invalidInput(errs, dryRun)
	}
	open := a.withStore
	if dryRun && !needsAddressBook(items) {
		open = a.withExistingStore
	}
	return open(func(st *store) error {
		var confirm func(plannedSMS) string
		if !dryRun {
			confirm = func(p plannedSMS) string { return a.checkGroupConfirmation(p, path) }
		}
		plan, errs, err := a.planSendInput(st, items, confirm)
		if err != nil {
			return err
		}
		if len(errs) > 0 {
			return a.invalidInput(errs, dryRun)
		}
		if dryRun {
			return a.printInputPlan(plan)
		}
		return a.sendPlan(ctx, st, plan, noPoll)
	})
}

// checkGroupConfirmation refuses, like bsms send, a group entry without
// force when no confirmation can be asked.
func (a *app) checkGroupConfirmation(p plannedSMS, path string) string {
	switch {
	case p.Group == "" || p.Force:
		return ""
	case path == "-":
		return fmt.Sprintf("%s : envoi au groupe %s avec le JSON lu sur l'entrée standard : "+
			"ajoute \"force\": true", p.label, p.Group)
	case !interactive(a.stdin, a.stderr):
		return fmt.Sprintf("%s : envoi au groupe %s hors terminal : ajoute \"force\": true", p.label, p.Group)
	}
	return ""
}

// sendPlan asks the pending group confirmations, queues every SMS of the
// plan in one transaction, then reports and runs the pass.
func (a *app) sendPlan(ctx context.Context, st *store, plan []plannedSMS, noPoll bool) error {
	opts, stderr := a.opts, a.stderr
	var ignored []string
	for _, p := range plan {
		if p.IgnoreOptOut {
			ignored = append(ignored, p.label)
		}
	}
	if len(ignored) > 0 {
		a.printWarnings("ignoreOptOut : le refus des SMS des destinataires est ignoré pour " + strings.Join(ignored, ", "))
	}
	for _, p := range plan {
		if p.Self && !opts.json {
			fmt.Fprintln(stderr, "→ à toi-même ("+a.showNumber(p.Recipients[0].Number)+")")
			break
		}
	}
	for _, p := range plan {
		if p.Group != "" && !p.Force {
			if err := confirmGroupSend(ctx, newPrompter(a.stdin, stderr), a.show(), p.Group, p.Recipients, p.Excluded); err != nil {
				return err
			}
		}
	}
	for _, p := range plan {
		if p.Segments > 1 && !opts.json {
			printHuman(stderr, humanStyles(stderr).warning.Render(
				fmt.Sprintf("avertissement : %s : texte de %d SMS (%s), découpé par le téléphone", p.label, p.Segments, p.Encoding)))
		}
	}
	perEntry := make([][]int64, len(plan))
	_, err := st.change(func(tx *sql.Tx, rec func(event)) error {
		for i, p := range plan {
			rows := make([]queuedRecipient, len(p.Recipients))
			for j, r := range p.Recipients {
				rows[j] = queuedRecipient{r, p.Group}
			}
			ids, err := st.insertSMS(tx, rec, "", rows, p.Text, p.Encoding, p.Segments, p.Priority, p.Deadline.Time)
			if err != nil {
				return err
			}
			perEntry[i] = ids
		}
		return nil
	})
	if err != nil {
		return err
	}
	var (
		all        []queuedSMS
		recipients []recipient
		excluded   []recipient
		urgentOne  bool
	)
	for i, p := range plan {
		list, err := st.getAll(perEntry[i])
		if err != nil {
			return err
		}
		if !opts.json {
			a.printQueued(p.Group, p.Recipients, p.Excluded, list)
		}
		all, recipients = append(all, list...), append(recipients, p.Recipients...)
		excluded = append(excluded, p.Excluded...)
		urgentOne = urgentOne || p.Priority == urgent
	}
	doc := map[string]any{"queued": true, "sms": all}
	if len(excluded) > 0 {
		doc["excluded"] = excluded
	}
	if noPoll {
		if opts.json {
			return printJSON(a.stdout, doc)
		}
		if urgentOne {
			printHuman(stderr, humanStyles(stderr).warning.Render(urgentReminder))
		}
		return nil
	}
	return a.pollQueued(ctx, st, doc, all, recipients)
}

// printInputPlan is the report of --input-json --dry-run: what would be
// queued, without queuing anything.
func (a *app) printInputPlan(plan []plannedSMS) error {
	count, segments := 0, 0
	for _, p := range plan {
		count += len(p.Recipients)
		segments += len(p.Recipients) * p.Segments
	}
	if a.opts.json {
		return printJSON(a.stdout, map[string]any{"dry_run": true, "valid": true, "count": count,
			"segments": segments, "sms": plan})
	}
	w, d := a.stdout, a.show()
	fmt.Fprintf(w, "essai à blanc : %s valide%s, %d SMS (%s), rien n'est mis en file\n",
		plural(len(plan), "entrée"), pluralS(len(plan)), count, plural(segments, "segment"))
	for _, p := range plan {
		sms := fmt.Sprintf("%d SMS (%s)", p.Segments, p.Encoding)
		rest := fmt.Sprintf("priorité %s, échéance %s", p.Priority, p.Deadline.Local().Format("2006-01-02 15:04"))
		details := sms + ", " + rest
		switch {
		case p.Group != "":
			if !p.Force {
				rest += ", confirmation demandée"
			}
			fmt.Fprintf(w, "%s → groupe %s, %s, %s chacun, %s\n", p.label, p.Group,
				plural(len(p.Recipients), "destinataire"), sms, rest)
			writeRecipients(w, d, p.Recipients)
			writeExcluded(w, d, p.Excluded)
		case p.Self:
			fmt.Fprintf(w, "%s → à toi-même (%s), %s\n", p.label, a.showNumber(p.Recipients[0].Number), details)
		default:
			fmt.Fprintf(w, "%s → %s, %s\n", p.label, d.recipient(p.Recipients[0]), details)
		}
	}
	return nil
}
