package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// Conditions of a working installation, in the order they are checked
// (data-model.md).
const (
	condBluetooth = "bluetooth"
	condObex      = "obex"
	condAdapter   = "adapter"
	condPowered   = "powered"
	condPhone     = "phone"
	condMAP       = "map"
	condTrusted   = "trusted"
	condConnected = "connected"
	condAccess    = "access"
	condNetwork   = "network"

	resultOK        = "ok"
	resultMissing   = "missing"
	resultUnchecked = "unchecked"
	resultWarn      = "warn"

	kindPhone   = "phone"
	kindUnknown = "unknown"

	setupPairTimeout = 90 * time.Second
	setupServeUnit   = "bsms-serve.service"
	setupServeCmd    = "systemctl --user enable --now bsms-serve"
)

var setupTitles = map[string]string{
	condBluetooth: "Service Bluetooth",
	condObex:      "Service de transfert (obexd)",
	condAdapter:   "Adaptateur",
	condPowered:   "Adaptateur allumé",
	condPhone:     "Téléphone",
	condMAP:       "Accès aux messages annoncé",
	condTrusted:   "Appareil de confiance",
	condConnected: "Connecté",
	condAccess:    "Accès aux messages",
	condNetwork:   "Réseau du téléphone",
}

var setupOrder = []string{condBluetooth, condObex, condAdapter, condPowered, condPhone, condMAP,
	condTrusted, condConnected, condAccess, condNetwork}

// setupCondition is one checked step of bsms setup.
type setupCondition struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Result string `json:"result"`
	Hint   string `json:"hint,omitempty"`
	detail string // human output only (adapter, phone, folders)
}

// setupState is what BlueZ, the buses and rfkill tell.
type setupState struct {
	Bluetooth bool
	Obex      bool
	NoSession bool // no D-Bus session bus
	Adapter   string
	Powered   bool
	Blocked   string // "", "soft" or "hard"
	Paired    []pairedDevice
}

type pairedDevice struct {
	Address   string
	Name      string
	Phone     bool // class or icon of a phone
	MAP       bool // advertises message access
	Trusted   bool
	Connected bool
}

// nearbyDevice is a device found by the search. Its name and address are
// only shown on screen, never traced nor stored (FR-017).
type nearbyDevice struct {
	Address string
	Name    string
	Kind    string // kindPhone or kindUnknown
}

// pairPrompts are the questions of the pairing agent.
type pairPrompts struct {
	confirm func(ctx context.Context, passkey uint32) bool
	display func(code string)
	ask     func(ctx context.Context) (string, bool)
}

// btSetup is implemented by the phones able to set up Bluetooth: dbusPhone
// and the tests' fake (research R11).
type btSetup interface {
	setupState(ctx context.Context) (setupState, error)
	powerOn(ctx context.Context) error
	// discover sends the phones and unknown devices seen until ctx ends,
	// then always stops the search.
	discover(ctx context.Context, found chan<- nearbyDevice) error
	// pair pairs addr with bsms as default agent, cancels the pairing if ctx
	// ends first, and always gives the agent back.
	pair(ctx context.Context, addr string, prompts pairPrompts) error
	trust(ctx context.Context, addr string) error
	connect(ctx context.Context, addr string) error
	remove(ctx context.Context, addr string) error
}

// setupReport is the result of bsms setup.
type setupReport struct {
	Complete   bool             `json:"complete"`
	Device     string           `json:"device,omitempty"`
	Folders    []string         `json:"folders,omitempty"`
	Conditions []setupCondition `json:"conditions"`
	Next       []string         `json:"next,omitempty"`
	// Service is the outcome of --service: enabled, unit-missing,
	// no-systemd or failed.
	Service string `json:"service,omitempty"`
	// Linger tells whether the service also runs without a session, from
	// boot on: enabled or failed (--service only).
	Linger    string `json:"linger,omitempty"`
	lingerErr error

	number        string // of the phone, for the closing hint only: never in JSON
	numberMissing bool   // the number question was skipped (terminal only)
	numberSet     bool   // phone.number is saved: bsms send "texte" works
}

// setupError is an incomplete setup: exit code 1, with its report.
type setupError struct {
	err    error
	report setupReport
}

func (e setupError) Error() string { return e.err.Error() }
func (e setupError) Unwrap() error { return e.err }

// deviceKind classifies a device from its class of device and icon
// (research R2): "" means not a phone, to leave out.
func deviceKind(class uint32, icon string) string {
	switch {
	case (class>>8)&0x1F == 2 || icon == "phone":
		return kindPhone
	case class == 0 && icon == "":
		return kindUnknown
	}
	return ""
}

func newSetupCmd(a *app) *cobra.Command {
	var scan time.Duration
	var service bool
	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Assistant d'installation : appaire le téléphone et vérifie l'accès aux messages",
		Long: "Vérifie dans l'ordre ce dont bsms a besoin : service Bluetooth, service de transfert\n" +
			"(obexd), adaptateur allumé, téléphone appairé annonçant l'accès aux messages, de confiance\n" +
			"et connecté, puis un test d'accès aux messages (le même que bsms check). Enfin, il lit\n" +
			"le réseau du téléphone (facultatif : un échec n'empêche pas l'installation d'être complète).\n\n" +
			"Dans un terminal, l'assistant allume l'adaptateur, recherche les téléphones à proximité,\n" +
			"appaire celui choisi (le code s'affiche ici, quel que soit le bureau, ou sans bureau),\n" +
			"le marque de confiance et le connecte. Pour le reste, il affiche la consigne et revérifie\n" +
			"après Entrée. Il ne lance jamais sudo et n'installe rien. Chaque étape longue s'anime.\n\n" +
			"Si le service audio (WirePlumber 0.5 ou plus) réserve le profil mains-libres, il propose\n" +
			"[O/n] de le libérer : fichier ~/.config/wireplumber/wireplumber.conf.d/51-bsms-reseau.conf\n" +
			"puis relance de WirePlumber ; le téléphone se déconnecte, bsms le reconnecte. Le poste ne sert\n" +
			"plus de kit mains-libres ; supprimer le fichier et relancer WirePlumber pour revenir en arrière.\n\n" +
			"Les questions [o/N] et [O/n] se répondent d'une touche, sans Entrée. La fin des adresses\n" +
			"Bluetooth est masquée (sortie faite pour être partagée), sauf dans export BSMS_DEVICE=….\n" +
			"Si country n'est pas réglé, il propose l'indicatif du réseau du téléphone (hors itinérance),\n" +
			"sinon celui du fuseau horaire.\n" +
			"Si phone.number n'est pas réglé, il propose le numéro que donne le téléphone [O/n],\n" +
			"sinon le demande (Entrée pour passer), et l'enregistre au format international.\n" +
			"Une fois l'installation complète et le numéro connu, il propose [O/n] d'envoyer un SMS de\n" +
			"test au téléphone lui-même, puis attend sa réception (60 s au plus) sans rien écrire\n" +
			"dans l'historique. Refusé, l'exemple final « bsms send » reste affiché.\n\n" +
			"Sans terminal, il ne pose aucune question et ne modifie rien : il rapporte l'état.\n\n" +
			"--service : une fois l'installation complète, lance bsms serve en arrière-plan, maintenant\n" +
			"et à chaque session (systemctl --user enable --now bsms-serve, sans sudo), y compris hors\n" +
			"terminal. L'unité bsms-serve.service doit être installée (paquets .deb, .rpm, Arch, Nix) ;\n" +
			"sinon il explique comment faire. Installation incomplète : rien n'est lancé.\n" +
			"Il active aussi le démarrage sans session (loginctl enable-linger) : le service tourne\n" +
			"dès le démarrage, même sans connexion ; un refus est seulement signalé.\n" +
			"Codes de sortie : 0 installation complète, 1 incomplète, abandon ou service non lancé, 2 usage.",
		Example: "  bsms setup\n" +
			"  bsms setup --service\n" +
			"  bsms setup --scan 1m\n" +
			"  bsms setup --json < /dev/null",
		Args:        usageArgs(cobra.NoArgs),
		Annotations: map[string]string{stepTimeout: "true"},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if scan <= 0 {
				return usagef("--scan doit être positif : %s", scan)
			}
			if err := a.refuseDemo(); err != nil {
				return err
			}
			bt, ok := a.phone.(btSetup)
			if !ok {
				return errors.New("assistant indisponible avec ce téléphone")
			}
			r := &setupRun{a: a, bt: bt, scan: scan, device: a.opts.device}
			if interactive(a.stdin, a.stderr) {
				r.ask = newPrompter(a.stdin, a.stderr)
			}
			report, err := r.run(cmd.Context())
			var ue usageError
			if errors.As(err, &ue) {
				return err
			}
			var serr error
			if err == nil && service {
				serr = enableServeService(cmd.Context(), &report)
			}
			if a.opts.json {
				if err == nil {
					err = serr
				}
				if err != nil {
					return setupError{err, report}
				}
				return printJSON(a.stdout, report)
			}
			writeSetup(a.stdout, a.show(), report)
			if err != nil {
				return setupError{err, report}
			}
			t := r.testSMS(cmd.Context(), report)
			writeSetupNext(a.stdout, a.show(), report, t)
			if serr != nil {
				return setupError{serr, report}
			}
			return nil
		},
	}
	cmd.Flags().DurationVar(&scan, "scan", 30*time.Second, "durée maximale d'une recherche de téléphones")
	cmd.Flags().BoolVar(&service, "service", false, "lance bsms serve en arrière-plan (service utilisateur) une fois l'installation complète")
	return cmd
}

// setupRun is one run of bsms setup. ask is nil off a terminal: then
// nothing is changed.
type setupRun struct {
	a      *app
	bt     btSetup
	ask    *prompter
	scan   time.Duration
	device string // chosen phone

	accessTried, connectTried bool
	accessErr                 error
	folders                   []string

	// The network reading (optional: never missing, research R10).
	netTried, netOffered bool
	net                  networkState
	netErr               error
	id                   phoneIdentity // number often unknown
	numberAsked          bool
	numberSkipped        bool
	countryAsked         bool
}

var errSetupIncomplete = errors.New("installation incomplète")

// step bounds one call to Bluetooth by --timeout.
func (r *setupRun) step(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, r.a.opts.timeout)
}

// run checks the conditions until they are all met, acting on the first
// missing one when it can.
func (r *setupRun) run(ctx context.Context) (setupReport, error) {
	var report setupReport
	for {
		st, err := r.state(ctx)
		if err != nil {
			return report, err
		}
		if err := r.checkDevice(st); err != nil {
			return report, err
		}
		conds := r.evaluate(st)
		i, last := firstMissing(conds), condIndex(condAccess)
		if r.ask != nil && !r.connectTried && conds[condIndex(condConnected)].Result == resultWarn && (i < 0 || i == last) {
			r.connectTried = true
			err := r.busy("Connexion au téléphone…", func() error {
				sctx, cancel := r.step(ctx)
				defer cancel()
				return r.bt.connect(sctx, r.device)
			})
			if err != nil {
				fmt.Fprintln(r.ask.out, "  connexion impossible pour l'instant : le test d'accès ouvre sa propre connexion")
				stepf(r.a.verbose, "connexion : %v", err)
			}
			continue
		}
		if i == last && !r.accessTried {
			r.testAccess(ctx)
			continue
		}
		if i < 0 && !r.netTried {
			r.readNetwork(ctx)
			if r.offerFree(ctx) {
				continue
			}
			conds = r.evaluate(st)
		}
		if i < 0 {
			r.askCountry(ctx)
			r.askNumber(ctx)
		}
		report = r.report(st, conds)
		if i < 0 {
			return report, nil
		}
		if r.ask == nil {
			return report, fmt.Errorf("%w : %s", errSetupIncomplete, conds[i].Title)
		}
		if err := r.act(ctx, st, conds[i]); err != nil {
			report = r.report(st, r.evaluate(st))
			if errors.Is(err, errAborted) {
				return report, errors.New("abandon : installation incomplète")
			}
			return report, err
		}
	}
}

// state reads BlueZ, the session bus (obexd) and rfkill.
func (r *setupRun) state(ctx context.Context) (setupState, error) {
	var st setupState
	err := r.spin("Vérification de l'installation…", func() error {
		sctx, cancel := r.step(ctx)
		defer cancel()
		var err error
		if st, err = r.bt.setupState(sctx); err != nil {
			return err
		}
		if ctx.Err() != nil {
			return errAborted
		}
		b := probes.buses(sctx)
		st.NoSession = !b.Session
		st.Obex = b.Session && (b.ObexRunning || b.ObexActivatable)
		if !st.Powered {
			st.Blocked = rfkillBlocked(probes.rfkill)
		}
		return nil
	})
	return st, err
}

// checkDevice refuses a --device that is not paired (usage error).
func (r *setupRun) checkDevice(st setupState) error {
	want := r.a.opts.device
	if want == "" || st.Adapter == "" {
		return nil
	}
	for _, d := range st.Paired {
		if strings.EqualFold(d.Address, want) {
			return nil
		}
	}
	return usagef("%s n'est pas appairé : lance bsms setup sans --device pour l'appairer", r.a.show().mac(want))
}

// candidates are the paired phones offered: those with message access, or
// else every paired phone.
func candidates(st setupState) []pairedDevice {
	var withMAP, phones []pairedDevice
	for _, d := range st.Paired {
		if d.MAP {
			withMAP = append(withMAP, d)
		}
		if d.MAP || d.Phone {
			phones = append(phones, d)
		}
	}
	if len(withMAP) > 0 {
		return withMAP
	}
	return phones
}

func (st setupState) find(addr string) (pairedDevice, bool) {
	for _, d := range st.Paired {
		if addr != "" && strings.EqualFold(d.Address, addr) {
			return d, true
		}
	}
	return pairedDevice{}, false
}

// evaluate gives the state of each condition: those after the first
// missing one are unchecked; only the connection is a warning.
func (r *setupRun) evaluate(st setupState) []setupCondition {
	conds := make([]setupCondition, len(setupOrder))
	for i, id := range setupOrder {
		conds[i] = setupCondition{ID: id, Title: setupTitles[id], Result: resultOK}
	}
	if r.device == "" && r.ask == nil {
		if c := candidates(st); len(c) == 1 {
			r.device = c[0].Address
		}
	}
	d, found := st.find(r.device)
	missing := func(id, hint string) bool {
		conds[condIndex(id)].Result, conds[condIndex(id)].Hint = resultMissing, hint
		return true
	}
	stop := (!st.Bluetooth && missing(condBluetooth, "démarre le service : sudo systemctl enable --now bluetooth")) ||
		(!st.Obex && missing(condObex, obexHint(st.NoSession))) ||
		(st.Adapter == "" && missing(condAdapter, "aucun adaptateur Bluetooth : branche une clé Bluetooth USB")) ||
		(!st.Powered && missing(condPowered, poweredHint(st.Blocked, r.ask != nil))) ||
		(!found && missing(condPhone, r.phoneHint(st))) ||
		(!d.MAP && missing(condMAP, "sur le téléphone, Bluetooth → ⚙ à côté de ce PC → active « Accès aux messages », "+
			"puis supprime l'appairage et appaire à nouveau (bsms setup le propose)")) ||
		(!d.Trusted && missing(condTrusted, "relance bsms setup dans un terminal pour le marquer de confiance"))
	if !stop {
		if !d.Connected {
			conds[condIndex(condConnected)].Result, conds[condIndex(condConnected)].Hint = resultWarn, "non connecté : le test d'accès ouvre sa propre connexion"
		}
		switch {
		case r.accessErr != nil:
			missing(condAccess, compatAccessHint+", puis réessaie ("+scrubAddresses(r.accessErr.Error())+")")
		case !r.accessTried:
			missing(condAccess, "test non lancé")
		}
	}
	conds[condIndex(condAdapter)].detail = st.Adapter
	if found {
		conds[condIndex(condPhone)].detail = cmpOr(d.Name, "(sans nom)")
	}
	if r.accessTried && r.accessErr == nil {
		conds[condIndex(condAccess)].detail = "dossiers : " + strings.Join(r.folders, ", ")
	}
	net := &conds[condIndex(condNetwork)]
	switch {
	case !r.netTried:
		net.Result = resultUnchecked
	case r.netErr != nil:
		net.Result, net.Hint = resultWarn, networkHint(r.netErr)
	case !r.net.Service:
		net.detail = "pas de réseau"
	default:
		net.detail = strings.TrimPrefix(r.net.Operator+", ", ", ") + strconv.Itoa(signalLevel(r.net.Signal)) + "/4"
	}
	seen := false
	for i := range conds {
		if seen {
			conds[i].Result, conds[i].Hint, conds[i].detail = resultUnchecked, "", ""
		}
		seen = seen || conds[i].Result == resultMissing
	}
	return conds
}

// networkHint is the warning of the network condition.
func networkHint(err error) string {
	switch cause := networkCause(err); {
	case errors.Is(err, errNoNetReader):
		return "lecture impossible avec ce téléphone"
	case cause == netReserved:
		return "profil mains-libres réservé par le service audio"
	default:
		return networkCauseText(cause)
	}
}

var errNoNetReader = errors.New("lecture du réseau indisponible")

// readNetwork reads the network once; it never changes anything.
func (r *setupRun) readNetwork(ctx context.Context) {
	r.netTried = true
	nr, ok := r.a.phone.(netReader)
	if !ok {
		r.netErr = errNoNetReader
		return
	}
	_ = r.busy("Lecture du réseau du téléphone…", func() error {
		sctx, cancel := context.WithTimeout(ctx, networkTimeout)
		defer cancel()
		r.net, r.netErr = nr.readNetwork(withIdentity(sctx, &r.id), r.device)
		return nil
	})
	if r.netErr != nil {
		stepf(r.a.verbose, "réseau : %v", r.netErr)
	}
}

// offerFree offers, once and in a terminal only, to free the hands-free
// profile reserved by WirePlumber (research R10). It reports whether the
// network is to be read again.
func (r *setupRun) offerFree(ctx context.Context) bool {
	if r.ask == nil || r.netOffered || networkCause(r.netErr) != netReserved {
		return false
	}
	r.netOffered = true
	out := r.ask.out
	dir, why := canFreeHandsfree(readAudio(ctx))
	if why != nil {
		fmt.Fprintln(out, "! Réseau du téléphone : profil mains-libres réservé par le service audio ; "+why.Error())
		return false
	}
	path := homePath(filepath.Join(dir, wireplumberConfName))
	fmt.Fprintln(out, "Le service audio (WirePlumber) réserve le profil mains-libres : bsms ne peut pas lire le réseau.")
	fmt.Fprintln(out, "Le libérer : le poste ne servira plus de kit mains-libres pour les appels, et le téléphone se")
	fmt.Fprintln(out, "déconnecte quelques secondes. Retour arrière : supprimer")
	fmt.Fprintln(out, path+".")
	ok, err := r.ask.confirm(ctx, "Libérer le profil mains-libres ? [O/n] ", true)
	if err != nil || !ok {
		return false
	}
	sctx, cancel := r.step(ctx)
	written, err := freeHandsfree(sctx, dir)
	cancel()
	if written != "" {
		fmt.Fprintln(out, "  ✓ "+homePath(written)+" écrit")
	}
	if err != nil {
		fmt.Fprintln(out, "  relance de WirePlumber impossible : "+err.Error())
		fmt.Fprintln(out, "  lance « systemctl --user restart wireplumber » puis bsms setup")
		return false
	}
	fmt.Fprintln(out, "  WirePlumber relancé, attente de la reconnexion du téléphone…")
	_ = r.spin("Reconnexion du téléphone…", func() error { r.waitConnected(ctx); return nil })
	r.netTried, r.netErr = false, nil
	return true
}

// stored reads a setting; "" when unset or without a database (setup
// never creates it just to read).
func (r *setupRun) stored(key string) string {
	var v string
	err := r.a.withExistingStore(func(st *store) error {
		if st == nil {
			return nil
		}
		var err error
		v, err = getSetting(st.db, key)
		return err
	})
	if err != nil {
		stepf(r.a.verbose, "%s : %v", key, err)
	}
	return v
}

// save stores a setting, normalized, and tells where to change it.
func (r *setupRun) save(key, value string) error {
	err := r.a.withStore(func(st *store) error { return st.setSetting(key, value) })
	if err == nil {
		fmt.Fprintf(r.ask.out, "  ✓ enregistré (bsms config set %s pour le changer)\n", key)
	}
	return err
}

// guessCountry gives the calling code of the network of the phone, out of
// roaming, else of the time zone; "" when neither is known.
func (r *setupRun) guessCountry() (code, from string) {
	if r.netErr == nil && !r.net.Roaming {
		if c := countryOfMCC(r.id.mcc); c != "" {
			return c, "réseau du téléphone"
		}
	}
	if probes.zoneCountry != nil {
		if c := dialCode(probes.zoneCountry()); c != "" {
			return c, "fuseau horaire"
		}
	}
	return "", ""
}

// askCountry offers, once and in a terminal, the guessed calling code when
// the country setting is unset: one key keeps it, « n » asks another one
// (Enter skips). Without a guess, nothing is asked.
func (r *setupRun) askCountry(ctx context.Context) {
	if r.ask == nil || r.a.opts.json || r.countryAsked || r.stored("country") != "" {
		return
	}
	r.countryAsked = true
	code, from := r.guessCountry()
	if code == "" {
		return
	}
	ok, err := r.ask.confirm(ctx, fmt.Sprintf("Indicatif du pays, pour les numéros locaux : %s (%s). Le garder ? [O/n] ", code, from), true)
	switch {
	case err != nil:
		return
	case ok:
		if err := r.save("country", code); err != nil {
			fmt.Fprintln(r.ask.out, "  "+err.Error())
		}
		return
	}
	_, _ = r.ask.askValid(ctx, "Indicatif du pays (ex. +33, Entrée pour passer) : ", func(s string) (string, error) {
		if s == "" {
			return "", nil
		}
		return s, r.save("country", s)
	})
}

// askNumber has the number of the phone saved as phone.number, once and in
// a terminal, when it is unset: the number given by the phone is offered
// (Enter keeps it), else or on « n » it is typed, asked again while
// invalid. Enter skips: a warning ends the report and the question comes
// back at the next setup.
func (r *setupRun) askNumber(ctx context.Context) {
	if r.ask == nil || r.a.opts.json || r.numberAsked || r.stored(phoneNumberS) != "" {
		return
	}
	r.numberAsked = true
	country := r.stored("country")
	if n, err := phoneNumber(r.id.number, country); r.id.number != "" && err == nil {
		ok, err := r.ask.confirm(ctx, fmt.Sprintf("Numéro de ce téléphone : %s. Le garder ? [O/n] ", r.showNumber(n)), true)
		switch {
		case err != nil:
			return
		case ok:
			if err := r.save(phoneNumberS, n); err != nil {
				fmt.Fprintln(r.ask.out, "  "+err.Error())
			}
			return
		}
	}
	n, err := r.ask.askValid(ctx, "Numéro de ce téléphone (Entrée pour passer) : ", func(s string) (string, error) {
		if s == "" {
			return "", nil
		}
		n, err := phoneNumber(s, country)
		if err != nil {
			return "", err
		}
		return n, r.save(phoneNumberS, n)
	})
	r.numberSkipped = err == nil && n == ""
}

// phoneNumber is raw as stored in phone.number: international, with the
// country code for a local number; an error without one.
func phoneNumber(raw, country string) (string, error) {
	n, _, err := normalizeContactNumber(raw, country)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(n, "+") {
		return "", fmt.Errorf("numéro sans indicatif : %q (ex. +687 00.00.42)", raw)
	}
	return n, nil
}

// showNumber shows a number in the format of its country, masked with
// --mask.
func (r *setupRun) showNumber(n string) string { return r.a.showNumber(n) }

// waitConnected gives the phone back its connection after the restart of
// the audio service: the phone does not come back by itself (T030), and it
// may still look connected for a moment before dropping. So bsms lets the
// restart settle, then asks for the connection, again until it holds or
// 15 s have passed.
func (r *setupRun) waitConnected(ctx context.Context) {
	deadline := time.Now().Add(audioReconnect)
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(audioSettle):
		}
		sctx, cancel := r.step(ctx)
		err := r.bt.connect(sctx, r.device)
		cancel()
		if err == nil || time.Now().After(deadline) {
			if err != nil {
				stepf(r.a.verbose, "reconnexion : %v", err)
			}
			return
		}
	}
}

func condIndex(id string) int {
	for i, c := range setupOrder {
		if c == id {
			return i
		}
	}
	panic("condition inconnue " + id)
}

func firstMissing(conds []setupCondition) int {
	for i, c := range conds {
		if c.Result == resultMissing {
			return i
		}
	}
	return -1
}

func (r *setupRun) phoneHint(st setupState) string {
	switch c := candidates(st); {
	case len(c) > 1:
		return fmt.Sprintf("%d téléphones appairés : précise --device (voir bsms devices)", len(c))
	case r.ask == nil:
		return "aucun téléphone appairé : lance bsms setup dans un terminal pour l'appairer"
	}
	return "aucun téléphone choisi"
}

// poweredHint explains how to turn the adapter on (research R4).
func poweredHint(blocked string, interactive bool) string {
	switch {
	case blocked == "hard":
		return "Bluetooth bloqué par le matériel : active-le avec l'interrupteur ou la touche du PC"
	case blocked == "soft":
		return "Bluetooth bloqué : rfkill unblock bluetooth"
	case interactive:
		return "allumage impossible"
	}
	return "Bluetooth du PC éteint : lance bsms setup dans un terminal pour l'allumer"
}

// obexHint names the package providing obexd on this distribution
// (research R5).
func obexHint(noSession bool) string {
	if noSession {
		return "aucun bus de session D-Bus (nécessaire à obexd) : ouvre une session utilisateur " +
			"(sur un serveur : loginctl enable-linger $USER)"
	}
	ids := osReleaseIDs()
	has := func(names ...string) bool {
		for _, n := range names {
			for _, id := range ids {
				if id == n {
					return true
				}
			}
		}
		return false
	}
	var install string
	switch {
	case has("nixos"):
		return "ajoute hardware.bluetooth.enable = true; à configuration.nix, puis nixos-rebuild switch"
	case has("debian", "ubuntu"):
		install = "sudo apt install bluez-obexd"
	case has("fedora", "rhel"):
		install = "sudo dnf install bluez-obexd"
	case has("steamos"):
		// Read-only system: pacman would need steamos-readonly disable, undone by updates.
		return "SteamOS est en lecture seule : installe bluez-obex dans un conteneur distrobox " +
			"(distrobox create -i archlinux, puis sudo pacman -S bluez-obex dans le conteneur) " +
			"et lance-y /usr/lib/bluetooth/obexd ; il rejoint la session D-Bus de l'hôte"
	case has("arch"):
		install = "sudo pacman -S bluez bluez-utils bluez-obex"
	default:
		install = "installe le paquet obexd de ta distribution (souvent bluez-obexd)"
	}
	return install + ", puis systemctl --user start obex"
}

// osReleaseIDs reads ID and ID_LIKE from the first os-release file found.
func osReleaseIDs() []string {
	rel := osRelease()
	return strings.Fields(strings.ToLower(rel["ID"] + " " + rel["ID_LIKE"]))
}

// rfkillBlocked reads the Bluetooth radio block in dir (/sys/class/rfkill).
func rfkillBlocked(dir string) string {
	if dir == "" {
		return ""
	}
	entries, _ := os.ReadDir(dir)
	blocked := ""
	read := func(p string) string {
		b, _ := os.ReadFile(p)
		return strings.TrimSpace(string(b))
	}
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if read(filepath.Join(p, "type")) != "bluetooth" {
			continue
		}
		if read(filepath.Join(p, "hard")) == "1" {
			return "hard"
		}
		if read(filepath.Join(p, "soft")) == "1" {
			blocked = "soft"
		}
	}
	return blocked
}

// testAccess is the test of bsms check: a MAP session and its folders.
func (r *setupRun) testAccess(ctx context.Context) {
	r.accessTried = true
	r.accessErr = r.busy("Test d'accès aux messages… accepte la demande sur le téléphone si elle s'affiche.", func() error {
		sctx, cancel := r.step(ctx)
		defer cancel()
		s, release, err := r.a.openSession(sctx, r.device)
		if err == nil {
			defer release()
			r.folders, err = s.Folders(sctx)
		}
		return err
	})
}

// act fixes the missing condition c when it can, or shows its hint and
// waits for Enter.
func (r *setupRun) act(ctx context.Context, st setupState, c setupCondition) error {
	out := r.ask.out
	switch c.ID {
	case condAdapter:
		return fmt.Errorf("%w : %s", errSetupIncomplete, c.Hint)
	case condPowered:
		err := r.busy("Allumage du Bluetooth du PC…", func() error {
			sctx, cancel := r.step(ctx)
			defer cancel()
			return r.bt.powerOn(sctx)
		})
		if err == nil {
			fmt.Fprintln(out, "  ✓ Bluetooth du PC allumé")
			return nil
		}
		stepf(r.a.verbose, "allumage : %v", err)
		c.Hint = poweredHint(rfkillBlocked(probes.rfkill), true)
	case condPhone:
		return r.choosePhone(ctx, st)
	case condMAP:
		fmt.Fprintln(out, "✗ "+c.Title+" : "+c.Hint)
		ok, err := r.ask.confirm(ctx, "Supprimer cet appairage pour appairer à nouveau le téléphone ? [o/N] ", false)
		if err != nil {
			return err
		}
		if ok {
			sctx, cancel := r.step(ctx)
			err := r.bt.remove(sctx, r.device)
			cancel()
			if err != nil {
				return fmt.Errorf("suppression de l'appairage : %w", err)
			}
			fmt.Fprintln(out, "  appairage supprimé")
			r.device = ""
			return nil
		}
		return r.waitEnter(ctx)
	case condTrusted:
		sctx, cancel := r.step(ctx)
		err := r.bt.trust(sctx, r.device)
		cancel()
		if err == nil {
			fmt.Fprintln(out, "  ✓ téléphone marqué de confiance")
			return nil
		}
		c.Hint = "marquage impossible : " + err.Error()
	case condAccess:
		r.accessTried, r.accessErr = false, nil
	}
	fmt.Fprintln(out, "✗ "+c.Title+" : "+c.Hint)
	return r.waitEnter(ctx)
}

func (r *setupRun) waitEnter(ctx context.Context) error {
	answer, err := r.ask.ask(ctx, "Appuie sur Entrée pour revérifier (n pour abandonner) : ")
	if err != nil {
		return err
	}
	if a := strings.ToLower(answer); a == "n" || a == "non" {
		return errAborted
	}
	return nil
}

// choosePhone keeps a paired phone or pairs a new one (FR-013).
func (r *setupRun) choosePhone(ctx context.Context, st setupState) error {
	out := r.ask.out
	list := candidates(st)
	switch len(list) {
	case 0:
	case 1:
		p := list[0]
		keep, err := r.ask.confirm(ctx, fmt.Sprintf("Téléphone appairé : %s (%s). Le garder ? [O/n] ", p.Name, maskMAC(p.Address)), true)
		if err != nil {
			return err
		}
		if keep {
			r.device = p.Address
			return nil
		}
	default:
		fmt.Fprintln(out, "Téléphones appairés :")
		for i, p := range list {
			fmt.Fprintf(out, "  %d) %s (%s)\n", i+1, p.Name, maskMAC(p.Address))
		}
		fmt.Fprintf(out, "  %d) appairer un nouveau téléphone\n", len(list)+1)
		for {
			answer, err := r.ask.ask(ctx, "Numéro : ")
			if err != nil {
				return err
			}
			n, err := strconv.Atoi(answer)
			if err != nil || n < 1 || n > len(list)+1 {
				fmt.Fprintln(out, "numéro invalide")
				continue
			}
			if n <= len(list) {
				r.device = list[n-1].Address
				return nil
			}
			break
		}
	}
	return r.pairNew(ctx)
}

// pairNew searches, then pairs the phone chosen (FR-005 to FR-009).
func (r *setupRun) pairNew(ctx context.Context) error {
	out := r.ask.out
	for {
		fmt.Fprintf(out, "Rends le téléphone visible (Réglages → Bluetooth, écran ouvert). Recherche pendant %s…\n", r.scan)
		fmt.Fprintln(out, "Tape le numéro de ton téléphone dès qu'il apparaît.")
		dev, err := r.search(ctx)
		if err != nil {
			return err
		}
		if dev.Address != "" {
			ok, err := r.pairOne(ctx, dev)
			if err != nil || ok {
				return err
			}
		}
		again, err := r.ask.confirm(ctx, "Relancer la recherche ? [O/n] ", true)
		if err != nil {
			return err
		}
		if !again {
			return fmt.Errorf("%w : aucun téléphone appairé (rends-le visible dans Réglages → Bluetooth, "+
				"écran ouvert, puis relance bsms setup)", errSetupIncomplete)
		}
	}
}

// search lists the phones as they appear; a number typed during the search
// chooses one and stops it (research R2). The unknown devices are listed
// after the search. An empty result means nothing chosen.
func (r *setupRun) search(ctx context.Context) (nearbyDevice, error) {
	out := r.ask.out
	sctx, cancel := context.WithTimeout(ctx, r.scan)
	defer cancel()
	found := make(chan nearbyDevice, 64)
	done := make(chan error, 1)
	go func() { done <- r.bt.discover(sctx, found) }()
	stop := func() {
		cancel()
		<-done
	}

	var listed, unknown []nearbyDevice
	seen := map[string]bool{}
	show := func(dev nearbyDevice) {
		listed = append(listed, dev)
		name := cmpOr(dev.Name, "(sans nom)")
		if dev.Kind == kindUnknown {
			name += " — type inconnu"
		}
		fmt.Fprintf(out, "  %d) %s (%s)\n", len(listed), name, maskMAC(dev.Address))
	}
	add := func(dev nearbyDevice) {
		key := strings.ToUpper(dev.Address)
		switch {
		case seen[key]:
		case dev.Kind == kindPhone:
			seen[key] = true
			for i, u := range unknown {
				if strings.EqualFold(u.Address, dev.Address) {
					unknown = append(unknown[:i], unknown[i+1:]...)
					break
				}
			}
			show(dev)
		case dev.Kind == kindUnknown:
			for _, u := range unknown {
				if strings.EqualFold(u.Address, dev.Address) {
					return
				}
			}
			unknown = append(unknown, dev)
		}
	}
	pending := 0
	pick := func() (nearbyDevice, bool) {
		if pending >= 1 && pending <= len(listed) {
			return listed[pending-1], true
		}
		return nearbyDevice{}, false
	}
	eof := false
	// choose takes a typed number; ok when it names a listed phone.
	choose := func(line string) (nearbyDevice, bool) {
		if line == "" {
			return nearbyDevice{}, false
		}
		n, err := strconv.Atoi(line)
		if err != nil || n < 1 {
			fmt.Fprintln(out, "numéro invalide")
			return nearbyDevice{}, false
		}
		pending = n
		return pick()
	}
scan:
	for {
		// A line is read only when there is a phone to choose and no number
		// waiting: the answers typed ahead stay for the next questions.
		var chunks <-chan []byte
		if pending == 0 && len(listed) > 0 {
			if line, ok := r.ask.line(); ok {
				if dev, ok := choose(line); ok {
					stop()
					return dev, nil
				}
				continue
			}
			if !eof {
				chunks = r.ask.chunks
			}
		}
		select {
		case dev := <-found:
			add(dev)
			if dev, ok := pick(); ok {
				stop()
				return dev, nil
			}
		case c, ok := <-chunks:
			if !ok {
				eof = true
				if len(r.ask.buf) > 0 {
					r.ask.buf = append(r.ask.buf, '\n')
				}
				continue
			}
			r.ask.buf = append(r.ask.buf, c...)
		case err := <-done:
			if err != nil && ctx.Err() == nil {
				return nearbyDevice{}, fmt.Errorf("recherche impossible : %w", err)
			}
			break scan
		}
	}
	if ctx.Err() != nil {
		return nearbyDevice{}, errAborted
	}
	for more := true; more; {
		select {
		case dev := <-found:
			add(dev)
		default:
			more = false
		}
	}
	stepf(r.a.verbose, "recherche : %d téléphone(s), %d appareil(s) de type inconnu", len(listed), len(unknown))
	for _, u := range unknown {
		show(u)
	}
	if dev, ok := pick(); ok {
		return dev, nil
	}
	if len(listed) == 0 {
		fmt.Fprintln(out, "Aucun téléphone trouvé.")
		return nearbyDevice{}, nil
	}
	if eof {
		return nearbyDevice{}, errAborted
	}
	for {
		answer, err := r.ask.ask(ctx, "Numéro de ton téléphone (Entrée : aucun) : ")
		if err != nil || answer == "" {
			return nearbyDevice{}, err
		}
		if n, err := strconv.Atoi(answer); err == nil && n >= 1 && n <= len(listed) {
			return listed[n-1], nil
		}
		fmt.Fprintln(out, "numéro invalide")
	}
}

// pairOne pairs dev, the code being checked in the terminal. ok is false
// when the pairing failed or was refused: nothing is left half paired.
func (r *setupRun) pairOne(ctx context.Context, dev nearbyDevice) (ok bool, err error) {
	out, mac := r.ask.out, maskMAC(dev.Address)
	fmt.Fprintf(out, "Appairage de %s (%s)… accepte la demande sur le téléphone.\n", cmpOr(dev.Name, "(sans nom)"), mac)
	stepf(r.a.verbose, "appairage de %s", maskMAC(dev.Address))
	shown := ""
	prompts := pairPrompts{
		confirm: func(ctx context.Context, passkey uint32) bool {
			fmt.Fprintf(out, "Code d'appairage : %06d\n", passkey)
			answer, err := r.ask.ask(ctx, "Le même code s'affiche-t-il sur le téléphone ? [o/N] ")
			a := strings.ToLower(answer)
			return err == nil && (a == "o" || a == "oui")
		},
		display: func(code string) {
			if code != shown {
				shown = code
				fmt.Fprintf(out, "Saisis ce code sur le téléphone : %s\n", code)
			}
		},
		ask: func(ctx context.Context) (string, bool) {
			answer, err := r.ask.ask(ctx, "Code affiché par le téléphone : ")
			return answer, err == nil && answer != ""
		},
	}
	pctx, cancel := context.WithTimeout(ctx, setupPairTimeout)
	err = r.bt.pair(pctx, dev.Address, prompts)
	cancel()
	switch {
	case ctx.Err() != nil:
		return false, errAborted
	case err != nil:
		fmt.Fprintf(out, "✗ appairage échoué ou refusé (%s) : rien n'est resté appairé\n", scrubAddresses(err.Error()))
		return false, nil
	}
	fmt.Fprintln(out, "  ✓ téléphone appairé")
	r.device = dev.Address
	return true, nil
}

// report builds the report; on success it gives the next commands (FR-012).
func (r *setupRun) report(st setupState, conds []setupCondition) setupReport {
	rep := setupReport{Complete: firstMissing(conds) < 0, Conditions: conds}
	if _, ok := st.find(r.device); ok {
		rep.Device = r.device
	}
	if rep.Complete {
		rep.Folders = r.folders
		if rep.Folders == nil {
			rep.Folders = []string{}
		}
		rep.Next = []string{"bsms send", "bsms inbox"}
		rep.number = cmpOr(r.stored(phoneNumberS), r.id.number)
		rep.numberMissing = r.numberSkipped
		rep.numberSet = r.stored(phoneNumberS) != ""
		if serveUnitInstalled() {
			rep.Next = append(rep.Next, setupServeCmd)
		}
		if len(candidates(st)) > 1 {
			rep.Next = append(rep.Next, "export BSMS_DEVICE="+r.device)
		}
	}
	return rep
}

// Outcomes of bsms setup --service.
const (
	serviceEnabled     = "enabled"
	serviceUnitMissing = "unit-missing"
	serviceNoSystemd   = "no-systemd"
	serviceFailed      = "failed"
)

var errServeUnitMissing = errors.New("service non lancé : unité " + setupServeUnit + " introuvable. " +
	"Paquets .deb, .rpm et Arch : elle est fournie. Nix : systemctl --user link " +
	"~/.nix-profile/lib/systemd/user/" + setupServeUnit + ". Sinon : copier packaging/" + setupServeUnit +
	" dans ~/.config/systemd/user/ (README, Service systemd)")

// enableServeService runs bsms serve as a user service (--service, issue #119);
// it records the outcome in the report, whose next steps then no longer
// suggest the systemctl command.
func enableServeService(ctx context.Context, rep *setupReport) error {
	rep.Next = slices.DeleteFunc(rep.Next, func(n string) bool { return n == setupServeCmd })
	switch {
	case !serveUnitInstalled():
		rep.Service = serviceUnitMissing
		return errServeUnitMissing
	case probes.userSystemd == nil || !probes.userSystemd() || probes.enableServe == nil:
		rep.Service = serviceNoSystemd
		return errors.New("service non lancé : gestionnaire systemd de la session introuvable (systemctl --user)")
	}
	if err := probes.enableServe(ctx); err != nil {
		rep.Service = serviceFailed
		return fmt.Errorf("service non lancé : %s : %w", setupServeCmd, err)
	}
	rep.Service = serviceEnabled
	// Without linger, the service stops with the last session and waits
	// for a login after a reboot; a refusal is only reported.
	rep.Linger = serviceEnabled
	if probes.enableLinger == nil {
		rep.Linger, rep.lingerErr = serviceFailed, errors.New("loginctl introuvable")
	} else if err := probes.enableLinger(ctx); err != nil {
		rep.Linger, rep.lingerErr = serviceFailed, err
	}
	return nil
}

// serveUnitInstalled looks for the user unit of bsms serve (research R10).
func serveUnitInstalled() bool {
	if probes.unitDirs == nil {
		return false
	}
	for _, dir := range probes.unitDirs() {
		if _, err := os.Stat(filepath.Join(dir, setupServeUnit)); err == nil {
			return true
		}
	}
	return false
}

// userUnitDirs are the folders of the systemd user units.
func userUnitDirs() []string {
	dirs := []string{"/usr/lib/systemd/user", "/etc/systemd/user"}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".config", "systemd", "user"))
	}
	return dirs
}

// writeSetup writes the report for a human (contracts/cli.md). setup
// always masks the end of the Bluetooth addresses, its output being the one
// shared to ask for help; only the export line, meant to be copied, shows
// the address whole (--mask aside).
func writeSetup(w io.Writer, d display, r setupReport) {
	st := humanStyles(w)
	for _, c := range r.Conditions {
		title := c.Title
		switch {
		case c.ID == condPhone && c.detail != "":
			title += " : " + c.detail + " (" + maskMAC(r.Device) + ")"
		case c.detail != "" && c.ID == condAdapter:
			title += " " + c.detail
		case c.detail != "":
			title += " (" + c.detail + ")"
		}
		var line string
		switch c.Result {
		case resultOK:
			line = st.success.Render("✓ " + title)
		case resultMissing:
			line = st.warning.Render("✗ " + title + " : " + c.Hint)
		case resultWarn:
			line = st.warning.Render("! " + title + " : " + c.Hint)
		default:
			line = "· " + title + " (non vérifié)"
		}
		printHuman(w, line)
	}
	if r.numberMissing {
		printHuman(w, st.warning.Render("! Numéro du téléphone : non réglé : bsms config set "+phoneNumberS+" <numéro>"))
	}
	if r.Complete {
		printHuman(w)
		printHuman(w, "Installation terminée.")
	}
}

// writeSetupNext ends the report of a complete setup with the next
// commands; an accepted test SMS replaces the send example.
func writeSetupNext(w io.Writer, d display, r setupReport, t testOutcome) {
	if !r.Complete {
		return
	}
	printHuman(w)
	printHuman(w, "Essaie :")
	switch {
	case t.accepted:
	case r.numberSet:
		// phone.number saved: the short form sends to oneself (021).
		printHuman(w, "  bsms send \""+testSMSText+"\"")
	default:
		// The phone's own number makes a real first try (an SMS to oneself);
		// masked, the fictitious example is clearer than a masked number.
		example := "+687000001"
		if r.number != "" && !d.masked {
			example = r.number
		}
		printHuman(w, "  bsms send "+example+" \""+testSMSText+"\"")
	}
	printHuman(w, "  bsms inbox")
	if r.Service == serviceEnabled {
		printHuman(w, humanStyles(w).success.Render("✓ bsms serve tourne en arrière-plan ("+setupServeUnit+", relancé à chaque session)"))
		printHuman(w, "  journalctl --user -u bsms-serve -f     # son journal")
		if r.Linger == serviceEnabled {
			printHuman(w, humanStyles(w).success.Render("✓ Démarrage sans session : le service tourne dès le démarrage, même sans connexion"))
		} else {
			printHuman(w, "! Démarrage sans session refusé ("+r.lingerErr.Error()+") : le service attendra une")
			printHuman(w, "  connexion après un redémarrage. Un administrateur peut l'autoriser :")
			printHuman(w, "  loginctl enable-linger "+cmpOr(os.Getenv("USER"), "<utilisateur>"))
		}
	}
	for _, n := range r.Next {
		switch {
		case n == setupServeCmd:
			printHuman(w, "Pour lancer bsms en arrière-plan (API locale, file traitée en continu) :")
			printHuman(w, "  "+n)
		case strings.HasPrefix(n, "export BSMS_DEVICE="):
			printHuman(w, "Plusieurs téléphones compatibles : pour choisir celui-ci par défaut :")
			printHuman(w, "  export BSMS_DEVICE="+d.mac(strings.TrimPrefix(n, "export BSMS_DEVICE=")))
		}
	}
}
