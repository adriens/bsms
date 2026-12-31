package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"
)

// servePoll is serve's database polling interval: the CLI only writes to
// the queue, serve notices its SMS within 500 ms (research R7).
const servePoll = 500 * time.Millisecond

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

// listenLoopback listens on 127.0.0.1:port and [::1]:port; port 0 picks a
// free port, the same for both. ::1 is optional (warning).
func listenLoopback(port int, warn func(string)) ([]net.Listener, int, error) {
	l4, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		if errors.Is(err, syscall.EADDRINUSE) {
			return nil, 0, fmt.Errorf("port %d occupé : choisis-en un autre avec --port", port)
		}
		return nil, 0, fmt.Errorf("écoute sur 127.0.0.1:%d : %w", port, err)
	}
	port = l4.Addr().(*net.TCPAddr).Port
	l6, err := net.Listen("tcp", net.JoinHostPort("::1", strconv.Itoa(port)))
	if err != nil {
		if errors.Is(err, syscall.EADDRINUSE) {
			l4.Close()
			return nil, 0, fmt.Errorf("port %d occupé : choisis-en un autre avec --port", port)
		}
		warn(fmt.Sprintf("écoute sur [::1]:%d impossible (%v) : IPv4 seulement", port, err))
		return []net.Listener{l4}, port, nil
	}
	return []net.Listener{l4, l6}, port, nil
}

func newServeCmd(a *app) *cobra.Command {
	var port int
	var noPoll bool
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
			"Un seul serve par base. Journal : une ligne par événement et par requête, sans\n" +
			"numéro ni texte (stderr, ou JSON Lines sur stdout avec --json).\n" +
			"--timeout s'applique à chaque étape (connexion, envoi d'un SMS).\n" +
			"Codes : 0 arrêt par Ctrl-C/SIGTERM, 1 port occupé ou serve déjà actif, 2 usage.",
		Example: "  bsms serve\n  bsms serve --port 9090 --json\n  bsms serve --no-poll\n" +
			"  http -a bsms:MOT_DE_PASSE POST :8080/messages textMessage[text]=Bonjour phoneNumbers[]=+687000001",
		Args:        usageArgs(cobra.NoArgs),
		Annotations: map[string]string{stepTimeout: "true"},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if port < 0 || port > 65535 {
				return usagef("--port invalide : %d (de 0 à 65535)", port)
			}
			return a.withStore(func(st *store) error {
				return a.serve(cmd.Context(), st, port, !noPoll)
			})
		},
	}
	cmd.Flags().IntVar(&port, "port", 8080, "port d'écoute (0 : port libre au hasard)")
	cmd.Flags().BoolVar(&noPoll, "no-poll", false, "n'envoie pas la file : l'API ne fait que mettre en file")
	return cmd
}

// serveReady is called by the tests once serve listens.
var serveReady = func(port int) {}

func (a *app) serve(ctx context.Context, st *store, port int, poll bool) error {
	lock, held, err := acquireServeLock(st.path)
	if err != nil {
		return err
	}
	if held != nil {
		if held.Port == 0 {
			return errors.New("bsms serve tourne déjà pour cette base")
		}
		return fmt.Errorf("bsms serve tourne déjà pour cette base (port %d)", held.Port)
	}
	defer lock.Close()
	user, password, _, err := st.apiCredentials()
	if err != nil {
		return err
	}
	mu := &sync.Mutex{}
	stdout, stderr := lockedWriter{mu, a.stdout}, lockedWriter{mu, a.stderr}
	styles := humanStyles(a.stderr)
	warn := func(s string) { printHuman(stderr, styles.warning.Render("attention : "+s)) }
	listeners, port, err := listenLoopback(port, warn)
	if err != nil {
		return err
	}
	if err := writeServeState(lock, serveState{port, poll}); err != nil {
		for _, l := range listeners {
			l.Close()
		}
		return fmt.Errorf("verrou de serve : %w", err)
	}

	wake := make(chan struct{}, 1)
	api := &apiServer{st: st, user: user, password: password, port: port, poll: poll,
		wake: func() {
			select {
			case wake <- struct{}{}:
			default:
			}
		}}
	if a.opts.json {
		api.logRequest = func(method, route string, status int, d time.Duration) {
			printJSONLine(stdout, requestLog{instant{time.Now()}, "request", method, route, status, d.Milliseconds()})
		}
	} else {
		api.logRequest = func(method, route string, status int, d time.Duration) {
			printHuman(stderr, strings.Join([]string{time.Now().Format(time.RFC3339), method, route,
				strconv.Itoa(status), d.Round(time.Millisecond).String()}, "  "))
		}
	}
	srv := &http.Server{Handler: api.handler(), ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second,
		BaseContext: func(net.Listener) context.Context { return context.WithoutCancel(ctx) }}

	urls := []string{fmt.Sprintf("http://127.0.0.1:%d", port)}
	if len(listeners) == 2 {
		urls = append(urls, fmt.Sprintf("http://[::1]:%d", port))
	}
	printHuman(stderr, fmt.Sprintf("API bsms : %s (documentation : /docs)", strings.Join(urls, " et ")))
	printHuman(stderr, fmt.Sprintf("identifiants : utilisateur %s, mot de passe : bsms config get api.password", user))
	if poll {
		printHuman(stderr, "traitement de la file : actif")
	} else {
		warn("traitement de la file : désactivé (les messages restent en file)")
	}

	errs := make(chan error, len(listeners))
	for _, l := range listeners {
		go func() {
			if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
				errs <- err
			}
		}()
	}
	serveReady(port)

	var loopErr error
	loopDone := make(chan struct{})
	loopCtx, stopLoop := context.WithCancel(ctx)
	defer stopLoop()
	go func() {
		defer close(loopDone)
		if !poll {
			<-loopCtx.Done()
			return
		}
		ps := a.newPass(st, 0)
		ps.wake, ps.every = wake, servePoll
		ps.log = eventLogger(a.opts.json, stdout, stderr)
		loopErr = ps.watch(loopCtx, watchSleep)
	}()

	var serveErr error
	select {
	case <-loopDone:
	case serveErr = <-errs:
	}
	stopLoop()
	<-loopDone
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	srv.Shutdown(shutdownCtx)
	if serveErr != nil {
		return serveErr
	}
	return loopErr
}
