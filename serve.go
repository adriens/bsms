package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"
)

// servePoll is serve's database polling interval: the CLI only writes to
// the queue, serve notices its SMS within 500 ms (research R7).
const servePoll = 500 * time.Millisecond

// cleanupEvery is how often serve erases the finished SMS and the events
// older than the retention (research R8); a variable for the tests.
var cleanupEvery = time.Hour

// backupCheckEvery is how often serve checks whether a backup is due
// (029); the tests shorten it.
var backupCheckEvery = time.Minute

// scheduledBackups turns the copies of backup.schedule on; off in the tests
// but theirs, so that serve does not copy each test database.
var scheduledBackups = true

// serveState is the content of <db>.serve.lock while bsms serve runs.
type serveState struct {
	Port int  `json:"port"`
	Poll bool `json:"poll"`
}

func serveLockPath(db string) string { return db + ".serve.lock" }

// acquireServeLock takes the exclusive lock of the database's serve, retried
// for about 500 ms; held is the state of the serve already running, if any.
func acquireServeLock(db string) (f *os.File, held *serveState, err error) {
	f, err = os.OpenFile(serveLockPath(db), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, nil, fmt.Errorf("verrou de serve : %w", err)
	}
	for i := 0; ; i++ {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			// Forget the previous serve's state: until writeServeState, readers
			// see an empty file, that is no serve.
			if err := f.Truncate(0); err != nil {
				f.Close()
				return nil, nil, fmt.Errorf("verrou de serve : %w", err)
			}
			return f, nil, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			f.Close()
			return nil, nil, fmt.Errorf("verrou de serve : %w", err)
		}
		if i == 5 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	var s serveState
	data, _ := io.ReadAll(f)
	f.Close()
	if json.Unmarshal(data, &s) != nil {
		return nil, &serveState{}, nil
	}
	return nil, &s, nil
}

// writeServeState records the port and the polling mode in the held lock.
func writeServeState(f *os.File, s serveState) error {
	data, _ := json.Marshal(s)
	if err := f.Truncate(0); err != nil {
		return err
	}
	_, err := f.WriteAt(data, 0)
	return err
}

// readServeState tells whether a bsms serve runs on the database, and how.
// It never blocks: a free lock means no serve.
func readServeState(db string) (serveState, bool) {
	f, err := os.Open(serveLockPath(db))
	if err != nil {
		return serveState{}, false
	}
	defer f.Close()
	if syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) == nil {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		return serveState{}, false
	}
	var s serveState
	data, _ := io.ReadAll(f)
	if json.Unmarshal(data, &s) != nil {
		return serveState{}, false // being written: treat as absent
	}
	return s, true
}

// lockedWriter serialises the log lines of the HTTP handlers and of the
// queue loop.
type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (l lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// requestLog is the JSON line of an HTTP request (never a body or an id).
type requestLog struct {
	Time       instant `json:"time"`
	Event      string  `json:"event"`
	Method     string  `json:"method"`
	Route      string  `json:"route"`
	Status     int     `json:"status"`
	DurationMS int64   `json:"duration_ms"`
}

// portBusyError is a port already used by another program.
type portBusyError int

func (p portBusyError) Error() string {
	return fmt.Sprintf("port %d occupé : choisis-en un autre avec --port", int(p))
}

// listenLoopback listens on 127.0.0.1:port and [::1]:port; port 0 picks a
// free port, the same for both. ::1 is optional (warning).
func listenLoopback(port int, warn func(string)) ([]net.Listener, int, error) {
	l4, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		if errors.Is(err, syscall.EADDRINUSE) {
			return nil, 0, portBusyError(port)
		}
		return nil, 0, fmt.Errorf("écoute sur 127.0.0.1:%d : %w", port, err)
	}
	port = l4.Addr().(*net.TCPAddr).Port
	l6, err := net.Listen("tcp", net.JoinHostPort("::1", strconv.Itoa(port)))
	if err != nil {
		if errors.Is(err, syscall.EADDRINUSE) {
			l4.Close()
			return nil, 0, portBusyError(port)
		}
		warn(fmt.Sprintf("écoute sur [::1]:%d impossible (%v) : IPv4 seulement", port, err))
		return []net.Listener{l4}, port, nil
	}
	return []net.Listener{l4, l6}, port, nil
}

func newServeCmd(a *app) *cobra.Command {
	var port int
	var noPoll, console, noClear bool
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Sert l'API HTTP locale (compatible SMS Gateway) et envoie la file en continu",
		Long: "Démarre l'API HTTP locale de bsms, compatible avec SMS Gateway for Android, sur\n" +
			"127.0.0.1 et [::1] seulement, avec authentification Basic (bsms config get api.user,\n" +
			"bsms config get api.password ; mot de passe généré au premier lancement).\n" +
			"Documentation interactive : /docs ; spécification : /openapi.json ; santé : /health.\n\n" +
			"Par défaut, serve envoie aussi la file en continu, comme queue poll --watch : chaque\n" +
			"SMS mis en file (par l'API ou par bsms send) part dès que possible. --no-poll\n" +
			"désactive l'envoi : les messages restent en file pour un autre processus.\n" +
			"Si la réception est activée (bsms config set inbox.enabled true), serve relève\n" +
			"aussi les SMS reçus : dès le démarrage, puis toutes les inbox.interval, entre\n" +
			"deux SMS envoyés même si la file ne se vide pas, et même avec --no-poll.\n" +
			"Toutes les 5 min (network.interval), serve lit le réseau du téléphone par une brève\n" +
			"connexion mains-libres, sans déconnecter le téléphone, et consigne les changements\n" +
			"(réseau perdu ou retrouvé, opérateur, itinérance, batterie faible) ; voir /health.\n" +
			"Téléphone déconnecté (hors de portée…), serve redemande la connexion après 30 s,\n" +
			"puis jusqu'à toutes les 5 min, sans limite (connect_failed) ; à son retour\n" +
			"(phone_back), la file part, la relève et le relevé du réseau ont lieu aussitôt.\n" +
			"bsms config set phone.reconnect false l'arrête.\n" +
			"Un seul serve par base. Journal : une ligne par événement et par requête, sans\n" +
			"numéro ni texte (stderr, ou JSON Lines sur stdout avec --json).\n" +
			"Dans un terminal qui les sait afficher (kitty, Ghostty, WezTerm, iTerm2…), serve envoie\n" +
			"aussi les notifications de bureau de la console : SMS reçu, demande STOP, SMS en échec,\n" +
			"téléphone déconnecté puis de retour (console.notify off les coupe).\n" +
			"--timeout s'applique à chaque étape (connexion, envoi d'un SMS).\n" +
			"Dans un terminal, serve efface d'abord l'écran (l'historique reste accessible en\n" +
			"remontant) ; --no-clear le garde.\n" +
			"--console ouvre la console plein écran (bsms console) au lieu du journal, avec serve\n" +
			"en arrière-plan : le journal d'événements est la vue 7 ; quitter la console arrête serve.\n" +
			"Codes : 0 arrêt par Ctrl-C/SIGTERM ou sortie de la console, 1 port occupé ou serve déjà\n" +
			"actif, 2 usage.",
		Example: "  bsms serve\n  bsms serve --console\n  bsms serve --port 9090 --json\n  bsms serve --no-poll\n" +
			"  http -a bsms:MOT_DE_PASSE POST :8080/messages textMessage[text]=Bonjour phoneNumbers[]=+687000001",
		Args:        usageArgs(cobra.NoArgs),
		Annotations: map[string]string{stepTimeout: "true"},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if port < 0 || port > 65535 {
				return usagef("--port invalide : %d (de 0 à 65535)", port)
			}
			if console {
				if err := a.consoleUsage(); err != nil {
					return err
				}
			}
			return a.withStore(func(st *store) error {
				o := serveOptions{port: port, poll: !noPoll, quiet: console, clear: !noClear}
				if !console {
					return a.serve(cmd.Context(), st, o)
				}
				user, _, _, err := st.apiCredentials()
				if err != nil {
					return err
				}
				return a.serveConsole(cmd.Context(), st, o, time.Now, func(urls []string) string {
					return fmt.Sprintf("serve : tableau de bord %s/dashboard · identifiants %s / bsms config get api.password",
						urls[0], user)
				})
			})
		},
	}
	cmd.Flags().IntVar(&port, "port", 8080, "port d'écoute (0 : port libre au hasard)")
	cmd.Flags().BoolVar(&noPoll, "no-poll", false, "n'envoie pas la file : l'API ne fait que mettre en file")
	cmd.Flags().BoolVar(&console, "console", false, "ouvre la console plein écran au lieu du journal")
	cmd.Flags().BoolVar(&noClear, "no-clear", false, "n'efface pas l'écran du terminal au démarrage")
	return cmd
}

// serveReady is called by the tests once serve listens.
var serveReady = func(port int) {}

// serveOptions are the settings of a.serve; demo is set by bsms demo.
type serveOptions struct {
	port  int
	poll  bool
	demo  *demoOptions
	quiet bool                // --console: no log, it would break the screen
	clear bool                // clears the terminal first (not --no-clear)
	ready func(urls []string) // called once serve listens
}

func (a *app) serve(ctx context.Context, st *store, o serveOptions) error {
	port, poll, demo := o.port, o.poll, o.demo
	lock, held, err := acquireServeLock(st.path)
	if err != nil {
		return err
	}
	if held != nil {
		what := "bsms serve tourne"
		if demo != nil {
			what = "une démo tourne"
		}
		if held.Port == 0 {
			return fmt.Errorf("%s déjà pour cette base", what)
		}
		return fmt.Errorf("%s déjà pour cette base (port %d)", what, held.Port)
	}
	defer lock.Close()
	user, password, _, err := st.apiCredentials()
	if err != nil {
		return err
	}
	mu := &sync.Mutex{}
	stdout, stderr := lockedWriter{mu, a.stdout}, lockedWriter{mu, a.stderr}
	logs := newLogSink(stderr, liveEnabled(a.stderr, a.opts.json, false))
	logs.colorsFrom(a.stderr)
	jsonLine := func(v any) { printJSONLine(stdout, v) }
	if demo != nil {
		logs.prefix = demoLogPrefix
		jsonLine = func(v any) { printJSONLine(stdout, simulated(v)) }
	}
	if o.quiet {
		logs = newLogSink(io.Discard, false)
		jsonLine = func(any) {}
	}
	if o.clear && demo == nil && !o.quiet {
		logs.clearScreen()
	}
	warn := func(s string) { logs.warn(s) }
	listeners, port, err := listenLoopback(port, warn)
	if err != nil {
		var busy portBusyError
		if demo != nil && errors.As(err, &busy) {
			return fmt.Errorf("port %d occupé : choisissez un autre port avec --port", int(busy))
		}
		return err
	}
	if err := writeServeState(lock, serveState{port, poll}); err != nil {
		for _, l := range listeners {
			l.Close()
		}
		return fmt.Errorf("verrou de serve : %w", err)
	}

	wake := make(chan struct{}, 1)
	tracker := &statusTracker{}
	logs.self = sourceServe
	logEvent := logs.event
	if a.opts.json {
		logEvent = func(e event) { jsonLine(e) }
	}
	// The log follows the journal from now on: the events of this process
	// and of the others, written once committed (research R5).
	from, err := st.lastSeq()
	if err != nil {
		return err
	}
	// In a terminal, the events worth it also show as desktop notifications,
	// like in the console: SMS received or failed, phone lost or back.
	notify := func([]event) {}
	if on, err := st.consoleNotify(); err == nil && on && !o.quiet && os.Getenv("TERM") != "dumb" && isTTY(a.stderr) {
		nt := &notifier{st: st, masked: a.opts.mask}
		notify = func(evs []event) {
			for _, n := range nt.notifications(evs) {
				if seq := termNotification(n, os.Getenv); seq != "" {
					io.WriteString(stderr, seq)
				}
			}
		}
	}
	follower := st.follow(ctx, from, eventFilter{})
	defer follower.Close()
	followCtx, stopFollow := context.WithCancel(ctx)
	defer stopFollow()
	followDone := make(chan struct{})
	go func() {
		defer close(followDone)
		for {
			evs, err := follower.next(followCtx)
			for _, e := range evs {
				logEvent(e)
			}
			notify(evs)
			if followCtx.Err() != nil {
				return
			}
			if err != nil {
				logs.warn("journal : " + scrubNumbers(err.Error()))
				sleepCtx(followCtx, journalSafety)
			}
		}
	}()
	flushLog := func() {
		stopFollow()
		<-followDone
		evs, _ := follower.drain()
		for _, e := range evs {
			logEvent(e)
		}
	}

	served := st.with(sourceServe)
	inbox := a.newInboxLoop(served, nil)
	network := a.newNetworkLoop(served)
	api := &apiServer{st: st.with(sourceAPI), user: user, password: password, port: port, poll: poll,
		tracker: tracker, simulation: demo != nil, masked: a.opts.mask, inbox: inbox, network: network,
		closing: make(chan struct{}),
		wake: func() {
			select {
			case wake <- struct{}{}:
			default:
			}
		}}
	if a.opts.json {
		api.logRequest = func(method, route string, status int, d time.Duration) {
			jsonLine(requestLog{instant{time.Now()}, "request", method, route, status, d.Milliseconds()})
		}
	} else {
		api.logRequest = logs.request
	}
	srv := &http.Server{Handler: api.handler(), ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second,
		BaseContext: func(net.Listener) context.Context { return context.WithoutCancel(ctx) }}
	srv.RegisterOnShutdown(func() { close(api.closing) })

	urls := []string{fmt.Sprintf("http://127.0.0.1:%d", port)}
	if len(listeners) == 2 {
		urls = append(urls, fmt.Sprintf("http://[::1]:%d", port))
	}
	if demo != nil {
		logs.demoBanner(st.path, urls, user, password, demo)
	} else {
		logs.serveBanner(urls, user, st.queue, poll)
	}
	if a.opts.mask && !o.quiet {
		fmt.Fprintln(a.stderr, "bsms: affichage masqué : pages web masquées, API complète")
	}

	errs := make(chan error, len(listeners)+1)
	for _, l := range listeners {
		go func() {
			if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
				errs <- err
			}
		}()
	}
	serveReady(port)
	if o.ready != nil {
		o.ready(urls)
	}

	var loopErr error
	loopDone := make(chan struct{})
	loopCtx, stopLoop := context.WithCancel(ctx)
	defer stopLoop()
	go func() {
		defer close(loopDone)
		if !poll {
			inbox.loop(loopCtx, servePoll)
			return
		}
		ps := a.newPass(served, 0)
		ps.wake, ps.every = wake, servePoll
		ps.status = tracker.set
		ps.inbox = inbox.tick
		ps.inboxDue = inbox.overdue
		loopErr = ps.watch(loopCtx, watchSleep)
	}()

	networkDone := make(chan struct{})
	go func() {
		defer close(networkDone)
		network.loop(loopCtx)
	}()
	// Back in range, the phone gets its connection back and what waited is
	// handled at once: queue, reception, network.
	reconnect := a.newReconnectLoop(served, func() {
		inbox.now()
		network.now()
		api.wake()
	})
	go reconnect.loop(loopCtx)

	meshDone := make(chan struct{})
	go func() {
		defer close(meshDone)
		served.meshServe(loopCtx, func(s string) { logs.warn(scrubNumbers(s)) })
	}()

	every := cleanupEvery // read here: the tests change it between two serve
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-loopCtx.Done():
				return
			case <-t.C:
				if err := served.cleanup(); err != nil {
					logs.warn("nettoyage de l'historique : " + scrubNumbers(err.Error()))
				}
			}
		}
	}()

	flushEvery := eventsFileEvery
	go func() {
		t := time.NewTicker(flushEvery)
		defer t.Stop()
		for {
			select {
			case <-loopCtx.Done():
				return
			case <-t.C:
				served.flushEventsFile() // catch up after a failure (research R8)
			}
		}
	}()

	backupEvery := backupCheckEvery
	go func() {
		var failed time.Time // slot of the last failure: one event per slot
		check := func() {
			if served.demo || !scheduledBackups {
				return
			}
			slot, due, err := served.backupDue(served.now())
			if err == nil && !due {
				return
			}
			var r backupResult
			if err == nil {
				r, err = served.scheduledBackup()
			}
			if err != nil {
				if !slot.Equal(failed) {
					failed = slot
					if _, rerr := served.record(event{Event: "backup_failed", Cause: homeless(err.Error())}); rerr != nil {
						logs.warn("sauvegarde programmée : " + scrubNumbers(err.Error()))
					}
				}
				return
			}
			if _, err := served.record(event{Event: "backup_done", Cause: filepath.Base(r.File), Count: int(r.Size)}); err != nil {
				logs.warn("journal : " + scrubNumbers(err.Error()))
			}
		}
		check()
		t := time.NewTicker(backupEvery)
		defer t.Stop()
		for {
			select {
			case <-loopCtx.Done():
				return
			case <-t.C:
				check()
			}
		}
	}()

	if demo != nil && demo.interval > 0 {
		g := &demoTraffic{st: st, rnd: demo.rnd, interval: demo.interval, wake: api.wake, sleep: sleepCtx,
			report: func(ev trafficEvent) {
				if a.opts.json {
					jsonLine(ev.doc())
				} else {
					logs.traffic(ev)
				}
			}}
		if p, ok := a.phone.(*simPhone); ok {
			in := &demoInbound{phone: p, rnd: rand.New(rand.NewPCG(demo.rnd.Uint64(), 0x696e)), sleep: sleepCtx}
			go in.run(loopCtx)
		}
		go func() {
			if err := g.run(loopCtx); err != nil {
				select {
				case errs <- err:
				default:
				}
			}
		}()
	}

	var serveErr error
	select {
	case <-loopDone:
	case serveErr = <-errs:
	}
	stopLoop()
	<-loopDone
	<-networkDone
	<-meshDone
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	srv.Shutdown(shutdownCtx)
	flushLog()
	if serveErr != nil {
		return serveErr
	}
	return loopErr
}
