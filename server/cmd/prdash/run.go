package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/gofrs/flock"

	webui "github.com/ATP-MiNTo/PRDashboards/server"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/api"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/auth"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/events"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/github"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/homebase"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/jira"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/logging"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/merge"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/netguard"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/poller"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/review"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/secrets"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/store"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/update"
)

const oauthPort = 4317

type env struct {
	stdout, stderr io.Writer
	open           func(url string) error
	clock          func() time.Time
	rand           io.Reader
	version        string
	// prompt reads the passphrase of the encrypted secrets file when there is no keychain.
	prompt secrets.Prompter
	// getenv reads the environment variables HomeBase sets (the hub address and token). Nil reads none.
	getenv func(string) string
	// stdin is the pipe from the desktop shell, read only with --desktop.
	stdin io.Reader
}

// Environment variables HomeBase sets for an app it runs ("notifications protocol", v1).
const (
	envHubURL   = "HOMEBASE_HUB_URL"
	envHubToken = "HOMEBASE_HUB_TOKEN" //nolint:gosec // the name of the variable, not a credential
)

// hubFromEnv returns the hub client when both variables are set and the address is plain http on a
// loopback host with a port; the guard then opens that one address. Otherwise it returns nil, with a
// warning that names the reason and never the token, and the app runs as if there were no hub.
func hubFromEnv(e env, guard *netguard.Guard, httpClient *http.Client, log *slog.Logger) homebase.API {
	if e.getenv == nil {
		return nil
	}
	ep, on, err := homebase.ParseEndpoint(e.getenv(envHubURL), e.getenv(envHubToken))
	if err != nil {
		log.Warn("HomeBase notifications are off", "reason", err.Error())
		return nil
	}
	if !on {
		return nil
	}
	if err := guard.AllowHub(ep.HostPort); err != nil {
		log.Warn("HomeBase notifications are off", "reason", err.Error())
		return nil
	}
	log.Info("HomeBase notifications are on", "hub", ep.String())
	return homebase.NewClient(httpClient, ep.Base, e.getenv(envHubToken))
}

// envHomeBase is set to 1 by HomeBase for an app it starts.
const envHomeBase = "HOMEBASE"

// startedByHomeBase reports HOMEBASE=1.
func startedByHomeBase(e env) bool { return e.getenv != nil && e.getenv(envHomeBase) == "1" }

// announce tells the person how to open the app. HomeBase starts the app with --no-browser and holds
// its own sign-in link, so under HomeBase the launch URL stays out of the output.
func announce(e env, url string) {
	if startedByHomeBase(e) {
		fmt.Fprintln(e.stderr, "prdash: started by HomeBase; open it from HomeBase")
		return
	}
	fmt.Fprintln(e.stderr, "Open", url)
}

// homeBaseOpenKey returns the hub token that signs POST /homebase/open, only when the hub is on and
// the token has the shape HomeBase generates (base64url, at least 32 characters). Otherwise it is
// empty and the route is not served.
func homeBaseOpenKey(e env, hubOn bool) string {
	if !hubOn || e.getenv == nil {
		return ""
	}
	tok := e.getenv(envHubToken)
	if len(tok) < 32 || strings.Trim(tok, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_") != "" {
		return ""
	}
	return tok
}

// fakeEnv is what the e2e build supplies for --fake: fake provider endpoints and a secrets store
// that needs no keychain or passphrase.
type fakeEnv struct {
	Endpoints auth.Endpoints
	GitHubAPI string
	JiraAPI   string
	Secrets   secrets.Store
	Close     func()
}

// startFakes is set only by the e2e build. It starts the fake servers, allows their loopback
// addresses in the guard and stores their client credentials.
var startFakes func(ctx context.Context, guard *netguard.Guard, log *slog.Logger) (*fakeEnv, error)

func launchURL(port int, token string) string {
	return fmt.Sprintf("http://127.0.0.1:%d/auth/launch#t=%s", port, token)
}

func run(ctx context.Context, o options, e env) error {
	// In desktop mode stdout carries only protocol lines, and the shell closing stdin stops the app.
	var shell *lineWriter
	cancelRun := func() {}
	if o.desktop {
		if e.stdin == nil {
			return errors.New("--desktop needs the shell on stdin")
		}
		shell = newLineWriter(e.stdout)
		ctx, cancelRun = context.WithCancel(ctx)
		defer cancelRun()
	}
	dir, err := expandHome(o.dataDir)
	if err != nil {
		return fmt.Errorf("resolve data dir: %w", err)
	}
	if err := prepareDataDir(dir); err != nil {
		return err
	}

	lock := flock.New(filepath.Join(dir, "prdash.lock"))
	locked, err := lock.TryLock()
	if err != nil {
		return fmt.Errorf("lock data dir: %w", err)
	}
	if !locked {
		if o.desktop {
			if err := shell.Write(typeMsg{Type: msgRunning}); err != nil {
				return fmt.Errorf("write to the shell: %w", err)
			}
			return errAlreadyRunning
		}
		return openRunning(dir, o, e)
	}
	defer func() { _ = lock.Unlock() }()
	if err := checkPrivateFiles(dir); err != nil {
		return err
	}

	ln, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", o.port))
	if err != nil {
		if isAddrInUse(err) {
			return fmt.Errorf("port %d is busy; stop the program using it or pass --port", o.port)
		}
		return fmt.Errorf("listen on 127.0.0.1:%d: %w", o.port, err)
	}
	defer func() { _ = ln.Close() }()

	logOut := e.stdout
	if o.desktop {
		logOut = e.stderr
	}
	log := slog.New(logging.NewRedactingHandler(slog.NewJSONHandler(logOut, nil)))
	if o.port != oauthPort {
		log.Warn("OAuth callbacks need port 4317; sign-in will not work on this port", "port", o.port)
	}

	guard := netguard.New()
	endpoints := auth.DefaultEndpoints()
	githubAPI, jiraAPI := github.DefaultAPIBase, jira.DefaultBase
	var sec secrets.Store
	if o.fake {
		if startFakes == nil {
			return errors.New("--fake is not available in this build")
		}
		fake, err := startFakes(ctx, guard, log)
		if err != nil {
			return fmt.Errorf("start fakes: %w", err)
		}
		defer fake.Close()
		sec, endpoints, githubAPI, jiraAPI = fake.Secrets, fake.Endpoints, fake.GitHubAPI, fake.JiraAPI
	} else {
		var backend string
		prompt := e.prompt
		if o.desktop {
			prompt = func(bool) ([]byte, error) { return nil, errDesktopNoKeychain }
		}
		if sec, backend, err = secrets.Open(dir, e.rand, prompt, log); err != nil {
			return fmt.Errorf("secrets: %w", err)
		}
		log.Info("secrets backend", "backend", backend)
	}

	db, err := store.Open(filepath.Join(dir, "data.db"), e.clock)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			log.Error("close database", "err", err)
		}
	}()

	key, err := auth.LoadOrCreateKey(sec, filepath.Join(dir, "session.key"), e.rand, log)
	if err != nil {
		return fmt.Errorf("session key: %w", err)
	}
	sessions := auth.NewSessions(key, e.clock, e.rand, db, log)
	if err := sessions.Load(ctx); err != nil {
		return err
	}
	launcher, err := auth.NewLauncher(filepath.Join(dir, "launch.token"), o.port, e.clock, e.rand, log)
	if err != nil {
		return fmt.Errorf("launch token: %w", err)
	}
	defer func() { _ = launcher.Close() }()

	httpClient := guard.Client()
	ghClient := &github.Client{HTTP: httpClient, APIBase: githubAPI, Log: log}
	oauth := auth.NewOAuth(auth.Config{
		Secrets:   sec,
		States:    db,
		HTTP:      httpClient,
		GitHub:    ghClient,
		Endpoints: endpoints,
		Clock:     e.clock,
		Rand:      e.rand,
		Port:      o.port,
	})
	if err := oauth.MigrateGitHub(); err != nil {
		return fmt.Errorf("github tokens: %w", err)
	}
	jiraClient := &jira.Client{HTTP: httpClient, Base: jiraAPI, Access: oauth.AtlassianAccess}
	hub := events.NewHub(events.Options{})
	acc := accounts{oauth: oauth, store: db}
	hubAPI := hubFromEnv(e, guard, httpClient, log)
	notifier := homebase.New(homebase.Options{API: hubAPI, Store: db, Log: log, Clock: e.clock})
	if err := notifier.Load(ctx); err != nil {
		return fmt.Errorf("load notification routes: %w", err)
	}
	// A nil interface (not a nil *Service) tells the poller and the merge flow that notifications are off.
	var pollNotifier poller.Notifier
	var mergeNotifier merge.Notifier
	if notifier.Enabled() {
		pollNotifier, mergeNotifier = notifier, notifier
	}
	snapshots := poller.New(poller.Config{
		Store:     db,
		GitHub:    ghClient,
		Jira:      jiraClient,
		Accounts:  acc,
		Publisher: hub,
		Notifier:  pollNotifier,
		Log:       log,
		Clock:     e.clock,
	})
	if err := snapshots.Load(ctx); err != nil {
		return fmt.Errorf("load snapshot: %w", err)
	}
	merger := merge.New(merge.Config{
		GitHub:    ghClient,
		Jira:      jiraClient,
		Store:     db,
		Snapshot:  snapshots,
		Accounts:  acc,
		Refresh:   func(keys []string) { snapshots.TriggerAfterAction(keys) },
		Publisher: hub,
		Notifier:  mergeNotifier,
		Log:       log,
		Clock:     e.clock,
	})
	reviewer := review.New(review.Config{
		GitHub:   ghClient,
		Snapshot: snapshots,
		Accounts: acc,
		Refresh:  func([]string) { snapshots.TriggerAfterAction(nil) },
		Log:      log,
	})
	updOpts := update.Options{
		Supported:   o.desktop,
		Installable: !startedByHomeBase(e),
		Current:     e.version,
		Store:       db,
		Publisher:   hub,
		Busy:        []func() bool{merger.Busy, func() bool { return snapshots.Status().Running }},
		Log:         log,
		Clock:       e.clock,
	}
	if o.desktop {
		updOpts.Shell = shellLink{out: shell}
	}
	updates := update.New(updOpts)
	if err := updates.Load(ctx); err != nil {
		return fmt.Errorf("load update state: %w", err)
	}
	handler, err := api.New(api.Config{
		Port:          o.port,
		Version:       e.version,
		Sessions:      sessions,
		Launcher:      launcher,
		Store:         db,
		OAuth:         oauth,
		Poller:        snapshots,
		Merger:        merger,
		Reviewer:      reviewer,
		Jira:          jiraClient,
		Accounts:      acc,
		Notifications: notifier,
		Updates:       updates,
		HomeBaseToken: homeBaseOpenKey(e, hubAPI != nil),
		Events:        hub,
		Web:           webui.WebFS(),
		Log:           log,
		Clock:         e.clock,
	})
	if err != nil {
		return err
	}
	srv := newHTTPServer(handler, log)
	srv.RegisterOnShutdown(hub.Close)

	pollCtx, stopPoll := context.WithCancel(ctx)
	polled := make(chan struct{})
	go func() {
		defer close(polled)
		snapshots.Run(pollCtx)
	}()
	defer func() {
		stopPoll()
		<-polled
	}()

	notifyCtx, stopNotify := context.WithCancel(ctx)
	notified := make(chan struct{})
	go func() {
		defer close(notified)
		notifier.Run(notifyCtx)
	}()
	defer func() {
		stopNotify()
		<-notified
	}()

	rotateCtx, stopRotate := context.WithCancel(ctx)
	rotated := make(chan struct{})
	go func() {
		defer close(rotated)
		launcher.Run(rotateCtx)
	}()
	defer func() {
		stopRotate()
		<-rotated
	}()

	updCtx, stopUpd := context.WithCancel(ctx)
	updated := make(chan struct{})
	go func() {
		defer close(updated)
		updates.Run(updCtx)
	}()
	defer func() {
		stopUpd()
		<-updated
	}()

	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()

	url := launchURL(o.port, launcher.Current())
	if o.desktop {
		// The shell closing stdin (or a read error) ends the run like a signal does.
		go func() {
			if err := readShell(e.stdin, updates, log); err != nil {
				log.Warn("reading the shell failed", "err", err.Error())
			}
			cancelRun()
		}()
		if err := shell.Write(readyMsg{Type: msgReady, URL: url}); err != nil {
			return fmt.Errorf("write to the shell: %w", err)
		}
	} else if o.noBrowser {
		announce(e, url)
	} else if err := e.open(url); err != nil {
		fmt.Fprintf(e.stderr, "Could not open the browser (%v). Open %s\n", err, url)
	}
	log.Info("listening", "addr", ln.Addr().String(), "version", e.version)

	select {
	case err := <-served:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}
	shutCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout())
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	log.Info("stopped")
	return nil
}

// shutdownTimeout is how long Shutdown may take. Windows kills a console process about 5 seconds
// after its console window is closed, so stay under that there.
func shutdownTimeout() time.Duration {
	if runtime.GOOS == "windows" {
		return 4 * time.Second
	}
	return 10 * time.Second
}

func newHTTPServer(h http.Handler, log *slog.Logger) *http.Server {
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		// Bodies are capped at 64 KiB, so 30 s is generous and stops slow-body clients from holding
		// a connection. WriteTimeout stays unset on purpose: the SSE stream (/events) is a
		// long-lived response and a write deadline would cut it.
		ReadTimeout:    30 * time.Second,
		IdleTimeout:    2 * time.Minute,
		MaxHeaderBytes: 16 << 10,
		ErrorLog:       slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
}

// openRunning handles a second start: it opens the browser on the running instance, using the
// port that instance wrote to the launch file.
func openRunning(dir string, o options, e env) error {
	lf, err := auth.ReadLaunchFile(filepath.Join(dir, "launch.token"))
	if err != nil {
		return fmt.Errorf("prdash is already running but its launch file is unreadable: %w", err)
	}
	url := launchURL(lf.Port, lf.Token)
	if o.noBrowser {
		announce(e, url)
		return nil
	}
	if err := e.open(url); err != nil {
		fmt.Fprintf(e.stderr, "Could not open the browser (%v). Open %s\n", err, url)
	}
	return nil
}
