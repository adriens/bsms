package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
)

var (
	errAborted   = errors.New("abandon, rien n'est enregistré")
	errCancelled = errors.New("envoi annulé")
)

// interactive reports whether questions can be asked: stdin and stderr are
// terminals. Tests replace it.
var interactive = func(stdin io.Reader, stderr io.Writer) bool {
	return isTerminal(stdin) && isTerminal(stderr)
}

// prompter asks questions on out and reads the answers line by line. A
// reading goroutine lets Ctrl+C (ctx cancelled) interrupt a pending answer.
type prompter struct {
	lines <-chan string
	out   io.Writer
}

func newPrompter(in io.Reader, out io.Writer) *prompter {
	lines := make(chan string)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(in)
		for sc.Scan() {
			lines <- sc.Text()
		}
	}()
	return &prompter{lines: lines, out: out}
}

// ask shows the question and returns the trimmed answer; end of input or
// Ctrl+C returns errAborted.
func (p *prompter) ask(ctx context.Context, question string) (string, error) {
	fmt.Fprint(p.out, question)
	select {
	case <-ctx.Done():
	case line, ok := <-p.lines:
		if ok {
			return strings.TrimSpace(line), nil
		}
	}
	fmt.Fprintln(p.out)
	return "", errAborted
}

// confirm asks a yes/no question; def is the answer to an empty line.
func (p *prompter) confirm(ctx context.Context, question string, def bool) (bool, error) {
	for {
		answer, err := p.ask(ctx, question)
		if err != nil {
			return false, err
		}
		switch strings.ToLower(answer) {
		case "":
			return def, nil
		case "o", "oui", "y", "yes":
			return true, nil
		case "n", "non", "no":
			return false, nil
		}
		fmt.Fprintln(p.out, "réponds o (oui) ou n (non)")
	}
}

// confirmGroupSend lists the recipients of a group send on the prompter
// output and asks for confirmation; only "o" or "oui" accept (FR-020).
func confirmGroupSend(ctx context.Context, p *prompter, d display, group string, recipients, excluded []recipient) error {
	fmt.Fprintf(p.out, "Groupe %s : %s\n", group, plural(len(recipients), "destinataire"))
	writeRecipients(p.out, d, recipients)
	writeExcluded(p.out, d, excluded)
	answer, err := p.ask(ctx, fmt.Sprintf("Envoyer à ces %d destinataires ? [o/N] ", len(recipients)))
	if err != nil {
		return errCancelled
	}
	if a := strings.ToLower(answer); a != "o" && a != "oui" {
		return errCancelled
	}
	return nil
}

// writeRecipients writes the recipients as a table, with the SMS ids when
// given (one per recipient, same order).
func writeRecipients(w io.Writer, d display, recipients []recipient, ids ...int64) {
	headers := []string{"ALIAS", "NOM", "NUMÉRO"}
	if ids != nil {
		headers = append([]string{"SMS"}, headers...)
	}
	var rows [][]string
	for i, r := range recipients {
		row := []string{r.Alias, d.label(deref(r.Name), r.Alias), d.number(r.Number)}
		if ids != nil {
			row = append([]string{fmt.Sprintf("#%d", ids[i])}, row...)
		}
		rows = append(rows, row)
	}
	writeTable(w, headers, rows)
}

// writeExcluded lists the members of a group left out because they refuse SMS.
func writeExcluded(w io.Writer, d display, excluded []recipient) {
	if len(excluded) == 0 {
		return
	}
	labels := make([]string, len(excluded))
	for i, r := range excluded {
		labels[i] = d.recipient(r)
	}
	fmt.Fprintln(w, "exclus (refus des SMS) : "+strings.Join(labels, ", "))
}

// askValid repeats a question until check accepts the answer; the error
// (with the rule) is shown before asking again.
func (p *prompter) askValid(ctx context.Context, question string, check func(string) (string, error)) (string, error) {
	for {
		answer, err := p.ask(ctx, question)
		if err != nil {
			return "", err
		}
		value, err := check(answer)
		if err == nil {
			return value, nil
		}
		fmt.Fprintln(p.out, "  "+strings.ReplaceAll(err.Error(), "\n", "\n  "))
	}
}

// contactWizard asks the fields of a new contact, each validated like the
// command line, then records it after a summary (FR-018).
func contactWizard(ctx context.Context, p *prompter, st *store) (contact, error) {
	alias, err := p.askValid(ctx, "Alias (ex. rastadidi) : ", func(s string) (string, error) {
		if err := validAlias(s, "alias"); err != nil {
			return "", err
		}
		return s, checkFree(st.db, s, "")
	})
	if err != nil {
		return contact{}, err
	}
	country, err := getSetting(st.db, "country")
	if err != nil {
		return contact{}, err
	}
	number, err := p.askValid(ctx, "Numéro (ex. +687000001) : ", func(s string) (string, error) {
		n, warning, err := normalizeContactNumber(s, country)
		if err != nil {
			return "", err
		}
		if raw, _ := normalizeNumber(s); raw != n {
			fmt.Fprintf(p.out, "  → %s (indicatif %s)\n", n, country)
		}
		if warning != "" {
			fmt.Fprintln(p.out, "  avertissement : "+warning)
		}
		return n, nil
	})
	if err != nil {
		return contact{}, err
	}
	in := contactInput{Alias: &alias, Number: &number}
	// optional asks a field that Enter skips; rule validates a non-empty answer.
	optional := func(question string, rule func(string) (string, error), dst **string) error {
		v, err := p.askValid(ctx, question, func(s string) (string, error) {
			if strings.TrimSpace(s) == "" {
				return "", nil
			}
			return rule(s)
		})
		if err == nil && v != "" {
			*dst = &v
		}
		return err
	}
	rules := fieldRules(st.now())
	if err := optional("Prénom [facultatif] : ", rules[1], &in.FirstName); err != nil {
		return contact{}, err
	}
	if err := optional("Nom de famille [facultatif] : ", rules[2], &in.LastName); err != nil {
		return contact{}, err
	}
	computed := contact{Alias: alias, FirstName: in.FirstName, LastName: in.LastName}.label()
	if err := optional("Nom affiché ["+computed+"] : ", rules[0], &in.DisplayName); err != nil {
		return contact{}, err
	}
	if err := optional("E-mail [facultatif, ex. jeanne@example.nc] : ", normEmail, &in.Email); err != nil {
		return contact{}, err
	}
	err = optional("Identifiant client [facultatif, ex. CRM-0001] : ", func(s string) (string, error) {
		v, err := normClientID(s)
		if err != nil {
			return "", err
		}
		return v, checkClientIDFree(st.db, &v, 0)
	}, &in.ClientID)
	if err != nil {
		return contact{}, err
	}
	more, err := p.confirm(ctx, "Autres champs (organisation, fonction, anniversaire, langue) ? [o/N] ", false)
	if err != nil {
		return contact{}, err
	}
	if more {
		for _, q := range []struct {
			question string
			rule     func(string) (string, error)
			dst      **string
		}{
			{"Organisation [facultatif] : ", rules[5], &in.Organization},
			{"Fonction [facultatif] : ", rules[6], &in.Title},
			{"Anniversaire [facultatif, AAAA-MM-JJ ou --MM-JJ] : ", rules[7], &in.Birthday},
			{"Langue [facultatif, ex. fr, fr-NC] : ", rules[8], &in.Language},
		} {
			if err := optional(q.question, q.rule, q.dst); err != nil {
				return contact{}, err
			}
		}
	}
	if err := optional("Note [facultatif] : ", rules[9], &in.Note); err != nil {
		return contact{}, err
	}
	var groups []string
	existing, err := names(st.db, false, true)
	if err != nil {
		return contact{}, err
	}
	if len(existing) > 0 {
		answer, err := p.askValid(ctx, fmt.Sprintf("Groupes [facultatif, existants : %s] : ", strings.Join(existing, ", ")),
			func(s string) (string, error) {
				_, err := findGroupIDs(st.db, strings.Fields(s))
				return s, err
			})
		if err != nil {
			return contact{}, err
		}
		groups = strings.Fields(answer)
	}
	fmt.Fprintln(p.out)
	preview := contact{Alias: alias, Number: number, Groups: groups}
	prevTexts := preview.texts()
	for i, f := range in.texts() {
		*prevTexts[i] = *f
	}
	writeFields(p.out, contactFields(preview, display{})...)
	if ok, err := p.confirm(ctx, "Enregistrer ? [O/n] ", true); err != nil || !ok {
		return contact{}, errAborted
	}
	c, _, err := st.addContact(in, groups)
	return c, err
}

// groupWizard asks the name, description and members of a new group;
// "?text" lists the matching contacts (FR-018).
func groupWizard(ctx context.Context, p *prompter, d display, st *store) (group, error) {
	name, err := p.askValid(ctx, "Nom du groupe (ex. famille) : ", func(s string) (string, error) {
		if err := validAlias(s, "nom de groupe"); err != nil {
			return "", err
		}
		return s, checkFree(st.db, s, "")
	})
	if err != nil {
		return group{}, err
	}
	desc, err := p.askValid(ctx, "Description [facultatif] : ", func(s string) (string, error) { return s, validDescription(s) })
	if err != nil {
		return group{}, err
	}
	var aliases []string
	for {
		answer, err := p.ask(ctx, "Membres [alias séparés par des espaces, ?texte pour chercher] : ")
		if err != nil {
			return group{}, err
		}
		if strings.HasPrefix(answer, "?") {
			list, err := st.listContacts(strings.TrimSpace(answer[1:]))
			if err != nil {
				return group{}, err
			}
			if len(list) == 0 {
				fmt.Fprintln(p.out, "  aucun contact")
			}
			var rs []recipient
			for _, c := range list {
				rs = append(rs, contactRecipient(c))
			}
			writeRecipients(p.out, d, rs)
			continue
		}
		aliases = strings.Fields(answer)
		if _, err := contactIDs(st.db, aliases); err != nil {
			fmt.Fprintln(p.out, "  "+strings.ReplaceAll(err.Error(), "\n", "\n  "))
			continue
		}
		break
	}
	fmt.Fprintln(p.out)
	writeFields(p.out, [2]string{"groupe", name}, [2]string{"description", desc},
		[2]string{"membres", joinLabels(aliases)})
	if ok, err := p.confirm(ctx, "Enregistrer ? [O/n] ", true); err != nil || !ok {
		return group{}, errAborted
	}
	return st.createGroup(name, desc, aliases)
}

var (
	errPurgeRefused  = errors.New("vidage annulé, rien n'est effacé")
	errDeleteRefused = errors.New("effacement annulé, rien n'est effacé")
)

// confirmErase asks before erasing SMS for good. --force skips the question;
// without it, off a terminal or with --json, it is a usage error (offTerminal
// says what was attempted). announce, if set, writes what will be erased
// before the question; only "o" or "oui" accept, anything else returns refused.
func (a *app) confirmErase(ctx context.Context, force bool, offTerminal string, announce func(io.Writer),
	question string, refused error) error {
	if force {
		return nil
	}
	if a.opts.json || !interactive(a.stdin, a.stderr) {
		return usagef("%s : ajoute --force", offTerminal)
	}
	if announce != nil {
		announce(a.stderr)
	}
	answer, err := newPrompter(a.stdin, a.stderr).ask(ctx, question)
	if err != nil {
		return refused
	}
	if s := strings.ToLower(answer); s != "o" && s != "oui" {
		return refused
	}
	return nil
}
