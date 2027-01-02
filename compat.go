package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/spf13/cobra"
)

// compatCheck is one check of bsms compat: ok, failed or untested.
type compatCheck struct {
	Name   string `json:"name"`
	Result string `json:"result"`
	Reason string `json:"reason,omitempty"`
	Count  int    `json:"count,omitempty"`
	More   bool   `json:"more,omitempty"`
}

// compatFacts is what the computer and the phone tell without asking.
type compatFacts struct {
	VendorID   string   `json:"vendor_id,omitempty"`
	Brand      string   `json:"brand,omitempty"`
	DeviceType string   `json:"device_type,omitempty"`
	Profiles   []string `json:"profiles"`
	Folders    []string `json:"folders,omitempty"`
	Battery    *int     `json:"battery,omitempty"`
	Bsms       string   `json:"bsms"`
	Bluez      string   `json:"bluez,omitempty"`
	Distro     string   `json:"distro,omitempty"`
	Desktop    string   `json:"desktop,omitempty"`
}

// compatAnswers is what only the user knows.
type compatAnswers struct {
	Brand   string `json:"brand"`
	Model   string `json:"model"`
	Android string `json:"android"`
}

// compatReport is a compatibility feedback, with no personal data.
type compatReport struct {
	Checks  []compatCheck `json:"checks"`
	Facts   compatFacts   `json:"facts"`
	Answers compatAnswers `json:"answers"`
	Link    string        `json:"link"`
}

const (
	compatOK       = "ok"
	compatFailed   = "failed"
	compatUntested = "untested"

	compatInboxMax   = 100
	compatAnswerMax  = 80
	compatLinkMax    = 8000
	compatIssueURL   = repoURL + "/issues/new"
	compatAccessHint = "sur le téléphone, autorise l'accès aux messages pour cet ordinateur " +
		"(Bluetooth → appareil → Accès aux messages)"
)

func newCompatCmd(a *app) *cobra.Command {
	var answers compatAnswers
	cmd := &cobra.Command{
		Use:   "compat",
		Short: "Prépare un retour de compatibilité pré-rempli, sans rien envoyer",
		Long: "Vérifie le téléphone sans envoyer de SMS ni en marquer comme lu (bsms devices, bsms check,\n" +
			"lecture de la boîte de réception), relève ce que la machine et le téléphone exposent déjà,\n" +
			"demande le modèle et la version d'Android, puis affiche un rapport sans donnée personnelle\n" +
			"et un lien vers une issue « Retour de compatibilité » pré-remplie.\n\n" +
			"bsms ne contacte aucun service et n'ouvre pas de navigateur : le lien est seulement affiché.",
		Example: "  bsms compat\n" +
			"  bsms compat --model \"Pixel 8a\" --android \"Android 15\" --json",
		Args:        usageArgs(cobra.NoArgs),
		Annotations: map[string]string{stepTimeout: "true"},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := a.refuseDemo(); err != nil {
				return err
			}
			r, err := a.compat(cmd.Context(), answers)
			if err != nil {
				return err
			}
			if a.opts.json {
				return printJSON(a.stdout, r)
			}
			writeCompat(a.stdout, r)
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&answers.Brand, "brand", "", "marque du téléphone (sinon déduite ou demandée)")
	f.StringVar(&answers.Model, "model", "", "modèle exact du téléphone (sinon demandé)")
	f.StringVar(&answers.Android, "android", "", "version d'Android et surcouche (sinon demandée)")
	return cmd
}

// refuseDemo refuses the simulated phone and the demo database (research R8).
func (a *app) refuseDemo() error {
	if _, sim := a.phone.(*simPhone); sim {
		return errDemoStore
	}
	if path, err := storePath(); err == nil && !storeMissing(path) && isDemoDB(path) {
		return errDemoStore
	}
	return nil
}

// compat runs the checks, reads the facts, asks the questions and builds the
// link. A failed check never stops it.
func (a *app) compat(ctx context.Context, answers compatAnswers) (compatReport, error) {
	var ask *prompter
	if interactive(a.stdin, a.stderr) {
		ask = newPrompter(a.stdin, a.stderr)
	}
	r := compatReport{Checks: []compatCheck{
		{Name: "devices", Result: compatUntested},
		{Name: "check", Result: compatUntested},
		{Name: "inbox", Result: compatUntested},
	}, Facts: compatFacts{Profiles: []string{}}}
	step := func() (context.Context, context.CancelFunc) { return context.WithTimeout(ctx, a.opts.timeout) }

	sctx, cancel := step()
	addr, name, err := a.compatDevice(sctx, ask, &r.Checks[0])
	cancel()
	if err != nil {
		return r, err
	}
	if addr != "" {
		sctx, cancel := step()
		a.compatSession(sctx, addr, &r)
		cancel()
	}
	sctx, cancel = step()
	a.compatFacts(sctx, addr, &r.Facts)
	cancel()

	r.Answers = compatAnswers{Brand: clean(answers.Brand), Model: clean(answers.Model), Android: clean(answers.Android)}
	if r.Answers.Brand == "" {
		r.Answers.Brand = r.Facts.Brand
	}
	if ask != nil {
		questions := []struct {
			value    *string
			question string
			def      string
		}{
			{&r.Answers.Brand, "Marque du téléphone", ""},
			{&r.Answers.Model, "Modèle exact (Réglages → À propos)", clean(name)},
			{&r.Answers.Android, "Version d'Android et surcouche (ex. Android 15, One UI 7)", ""},
		}
		for _, q := range questions {
			if *q.value != "" {
				continue
			}
			question := q.question
			if q.def != "" {
				question += " [" + q.def + "]"
			}
			answer, err := ask.ask(ctx, question+" : ")
			if errors.Is(err, errAborted) {
				break
			}
			*q.value = cmpOr(clean(answer), q.def)
		}
	}
	r.Link = compatLink(r)
	return r, nil
}

// compatDevice runs the devices check and chooses the phone (research R5).
// It returns its address and Bluetooth name, or "" if there is none.
func (a *app) compatDevice(ctx context.Context, ask *prompter, c *compatCheck) (addr, name string, err error) {
	devices, err := a.phone.Devices(ctx)
	if err != nil {
		c.Result, c.Reason = compatFailed, scrubAddresses(err.Error())
		return "", "", nil
	}
	if want := a.opts.device; want != "" {
		for _, d := range devices {
			if strings.EqualFold(d.Address, want) {
				c.Result = compatOK
				return d.Address, d.Name, nil
			}
		}
		c.Result, c.Reason = compatFailed, "le téléphone choisi par --device n'est pas dans bsms devices"
		return "", "", nil
	}
	switch {
	case len(devices) == 0:
		c.Result, c.Reason = compatFailed, "aucun téléphone appairé compatible"
		return "", "", nil
	case len(devices) == 1:
		c.Result = compatOK
		return devices[0].Address, devices[0].Name, nil
	case ask == nil:
		return "", "", usagef("%d téléphones compatibles : précise --device (voir bsms devices)", len(devices))
	}
	fmt.Fprintln(ask.out, "Plusieurs téléphones compatibles :")
	for i, d := range devices {
		fmt.Fprintf(ask.out, "  %d) %s (%s)\n", i+1, d.Name, display{true}.mac(d.Address))
	}
	for {
		answer, err := ask.ask(ctx, "Lequel tester ? ")
		if err != nil {
			return "", "", err
		}
		var i int
		if _, err := fmt.Sscan(answer, &i); err == nil && i >= 1 && i <= len(devices) {
			c.Result = compatOK
			return devices[i-1].Address, devices[i-1].Name, nil
		}
	}
}

// compatSession runs the check and inbox checks in one session, without
// sending nor downloading any message (research R4).
func (a *app) compatSession(ctx context.Context, addr string, r *compatReport) {
	check, inbox := &r.Checks[1], &r.Checks[2]
	s, release, err := a.openSession(ctx, addr)
	if err != nil {
		check.Result, check.Reason = compatFailed, scrubAddresses(err.Error())+" ; "+compatAccessHint
		return
	}
	defer release()
	folders, err := s.Folders(ctx)
	if err != nil {
		check.Result, check.Reason = compatFailed, scrubAddresses(err.Error())
		return
	}
	check.Result, r.Facts.Folders = compatOK, folders
	entries, err := s.Inbox(ctx, time.Time{}, time.Time{}, compatInboxMax)
	if err != nil {
		inbox.Result, inbox.Reason = compatFailed, scrubAddresses(err.Error())
		return
	}
	inbox.Result, inbox.Count, inbox.More = compatOK, len(entries), len(entries) >= compatInboxMax
}

// compatFacts reads what is known locally (research R1–R3).
func (a *app) compatFacts(ctx context.Context, addr string, f *compatFacts) {
	f.Bsms = currentBuild().Version
	f.Bluez = bluezVersion(ctx)
	f.Distro = readSystem().v.Distro
	f.Desktop = cmpOr(os.Getenv("XDG_CURRENT_DESKTOP"), os.Getenv("DESKTOP_SESSION"))
	bi, ok := a.phone.(bluetoothInformer)
	if !ok || addr == "" {
		return
	}
	info, err := bi.bluetoothInfo(ctx)
	if err != nil {
		return
	}
	for _, d := range info.Devices {
		if !strings.EqualFold(d.Address, addr) {
			continue
		}
		if v, ok := vendorFromModalias(d.Modalias); ok {
			f.VendorID = fmt.Sprintf("0x%04X", v)
			f.Brand = brandOf(v)
		}
		f.DeviceType = deviceType(d.Class)
		f.Profiles = profileNames(d.UUIDs)
		f.Battery = d.Battery
		return
	}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// clean removes the control characters of an answer and bounds its length.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > compatAnswerMax {
		s = string(r[:compatAnswerMax])
	}
	return s
}

// compatLabels are the form options of the check results.
var compatLabels = map[string]string{compatOK: "OK", compatFailed: "Échec", compatUntested: "Non testé"}

// compatDetails is the reasons of the failed checks, one per line.
func compatDetails(r compatReport) string {
	var lines []string
	for _, c := range r.Checks {
		if c.Result == compatFailed {
			lines = append(lines, c.Name+" : "+c.Reason)
		}
	}
	return strings.Join(lines, "\n")
}

// inboxText describes the inbox check.
func inboxText(c compatCheck) string {
	switch c.Result {
	case compatOK:
		more := ""
		if c.More {
			more = "+"
		}
		return fmt.Sprintf("lisible (%d%s messages)", c.Count, more)
	case compatFailed:
		return "Échec : " + c.Reason
	}
	return "Non testé"
}

// compatRapport is the rapport field: the facts without a form field.
func compatRapport(r compatReport) string {
	f := r.Facts
	var lines []string
	add := func(k, v string) {
		if v != "" {
			lines = append(lines, k+" : "+v)
		}
	}
	vendor := f.VendorID
	if vendor != "" && f.Brand != "" {
		vendor += " (" + f.Brand + ")"
	}
	add("constructeur", vendor)
	add("type", f.DeviceType)
	add("profils", strings.Join(f.Profiles, ", "))
	add("dossiers", strings.Join(f.Folders, ", "))
	if f.Battery != nil {
		add("batterie", fmt.Sprintf("%d %%", *f.Battery))
	}
	add("réception", inboxText(r.Checks[2]))
	return strings.Join(lines, "\n")
}

// compatLink is the link to a prefilled issue, at most compatLinkMax long:
// details, then rapport, are shortened first (research R7).
func compatLink(r compatReport) string {
	details, rapport := compatDetails(r), compatRapport(r)
	devices := "Non"
	if r.Checks[0].Result == compatOK {
		devices = "Oui"
	}
	for {
		v := url.Values{"template": {"compatibilite.yml"}, "devices": {devices}, "check": {compatLabels[r.Checks[1].Result]}}
		set := func(k, s string) {
			if s != "" {
				v.Set(k, s)
			}
		}
		if title := strings.TrimSpace(r.Answers.Brand + " " + r.Answers.Model); title != "" {
			v.Set("title", "Compatibilité : "+title)
		}
		set("marque", r.Answers.Brand)
		set("modele", r.Answers.Model)
		set("android", r.Answers.Android)
		set("distribution", r.Facts.Distro)
		set("bureau", r.Facts.Desktop)
		set("bluez", r.Facts.Bluez)
		set("bsms", r.Facts.Bsms)
		set("details", details)
		set("rapport", rapport)
		link := compatIssueURL + "?" + v.Encode()
		over := len(link) - compatLinkMax
		switch {
		case over <= 0:
			return link
		case details != "":
			details = shorten(details, over)
		case rapport != "":
			rapport = shorten(rapport, over)
		default:
			return link
		}
	}
}

// shorten removes at least n encoded bytes from s, ending it with "…".
func shorten(s string, n int) string {
	r := []rune(s)
	keep := len(r) - n - 10
	if keep <= 0 {
		return ""
	}
	return string(r[:keep]) + "…"
}

// writeCompat writes the report for a human (contracts/cli.md).
func writeCompat(w io.Writer, r compatReport) {
	st := humanStyles(w)
	printHuman(w, st.header.Render("Retour de compatibilité bsms (rien n'a été envoyé)"))
	printHuman(w)
	labels := []string{"apparaît dans bsms devices", "bsms check", "boîte de réception"}
	for i, c := range r.Checks {
		text := compatLabels[c.Result]
		switch {
		case i == 1 && c.Result == compatOK && len(r.Facts.Folders) > 0:
			text += " (dossiers : " + strings.Join(r.Facts.Folders, ", ") + ")"
		case i == 2:
			text = inboxText(c)
		case c.Result == compatFailed:
			text += " : " + c.Reason
		}
		line := fmt.Sprintf("  %s %-28s %s", map[string]string{compatOK: "✓", compatFailed: "✗", compatUntested: "-"}[c.Result], labels[i], text)
		switch c.Result {
		case compatOK:
			line = st.success.Render(line)
		case compatFailed:
			line = st.warning.Render(line)
		}
		printHuman(w, line)
	}
	printHuman(w)
	f := r.Facts
	brand := r.Answers.Brand
	if f.VendorID != "" {
		brand = strings.TrimSpace(brand + " (" + f.VendorID + ")")
	}
	battery := ""
	if f.Battery != nil {
		battery = fmt.Sprintf("%d %%", *f.Battery)
	}
	for _, kv := range [][2]string{
		{"marque", brand}, {"modèle", r.Answers.Model}, {"android", r.Answers.Android},
		{"type", f.DeviceType}, {"profils", strings.Join(f.Profiles, ", ")}, {"batterie", battery},
		{"bsms", f.Bsms}, {"bluez", f.Bluez}, {"distribution", f.Distro}, {"bureau", f.Desktop},
	} {
		if kv[1] != "" {
			printHuman(w, fmt.Sprintf("  %s  %s", st.key.Render(fmt.Sprintf("%-12s", kv[0])), kv[1]))
		}
	}
	printHuman(w)
	printHuman(w, "À compléter dans le formulaire : l'envoi d'un SMS à votre propre numéro\n"+
		"  (bsms send <votre numéro> \"test bsms\"), et le nom du réglage « Accès aux messages ».")
	printHuman(w)
	printHuman(w, "Ouvrez ce lien pour publier le retour (rien n'est envoyé sans vous) :")
	fmt.Fprintln(w, r.Link)
}
