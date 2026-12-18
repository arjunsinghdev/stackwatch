// Command stackwatch watches companies' public job boards and turns new
// postings into buying signals for sales teams.
//
//	stackwatch serve              run the dashboard, API and poller
//	stackwatch poll               poll every board once and exit
//	stackwatch add <ats> <board> [name]
//	stackwatch version
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/arjunsingh-glitch/stackwatch/internal/api"
	"github.com/arjunsingh-glitch/stackwatch/internal/ats"
	"github.com/arjunsingh-glitch/stackwatch/internal/notify"
	"github.com/arjunsingh-glitch/stackwatch/internal/poller"
	"github.com/arjunsingh-glitch/stackwatch/internal/store"
	"github.com/arjunsingh-glitch/stackwatch/web"
)

var version = "dev" // set with -ldflags "-X main.version=..."

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(log)

	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve(log)
	case "poll":
		err = pollOnce(log)
	case "add":
		err = add(os.Args[2:])
	case "version", "-v", "--version":
		fmt.Println(version)
	case "help", "-h", "--help":
		fmt.Println(usage)
	default:
		err = fmt.Errorf("unknown command %q\n\n%s", cmd, usage)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "stackwatch:", err)
		os.Exit(1)
	}
}

const usage = `usage:
  stackwatch serve                    run dashboard, API and poller
  stackwatch poll                     poll every board once and exit
  stackwatch add <ats|auto> <board> [name]
  stackwatch version

environment:
  STACKWATCH_ADDR           listen address (default :8080)
  STACKWATCH_DB             SQLite file (default stackwatch.db)
  STACKWATCH_POLL_INTERVAL  time between polls (default 6h, 0 disables)
  STACKWATCH_API_KEY        if set, required as "Authorization: Bearer <key>" on /api
  STACKWATCH_SEED           comma-separated ats:board pairs to watch on start, e.g. greenhouse:stripe,ashby:ramp
  STACKWATCH_ALLOW_PRIVATE_WEBHOOKS=1  allow webhooks on private/internal addresses (off by default)`

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func open() (*store.Store, error) { return store.Open(env("STACKWATCH_DB", "stackwatch.db")) }

func serve(log *slog.Logger) error {
	interval, err := time.ParseDuration(env("STACKWATCH_POLL_INTERVAL", "6h"))
	if err != nil || interval < 0 {
		return fmt.Errorf("STACKWATCH_POLL_INTERVAL must be a duration like 6h, got %q", os.Getenv("STACKWATCH_POLL_INTERVAL"))
	}
	if interval > 0 && interval < time.Minute {
		return errors.New("STACKWATCH_POLL_INTERVAL must be at least 1m, to be polite to the job boards")
	}
	st, err := open()
	if err != nil {
		return err
	}
	defer st.Close()

	client := ats.NewClient()
	if err := seed(st, env("STACKWATCH_SEED", ""), log); err != nil {
		return err
	}
	p := poller.New(st, client)
	p.Log = log
	if os.Getenv("STACKWATCH_ALLOW_PRIVATE_WEBHOOKS") == "1" {
		p.Sender = notify.NewSender(true)
	}

	srv := &api.Server{Store: st, ATS: client, Poller: p, APIKey: os.Getenv("STACKWATCH_API_KEY"),
		Static: web.FS(), Log: log, Version: version}
	addr := env("STACKWATCH_ADDR", ":8080")
	hs := &http.Server{Addr: addr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 90 * time.Second, IdleTimeout: 120 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if interval > 0 {
		go p.Run(ctx, interval)
	}
	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", addr, "version", version, "poll_interval", interval.String(), "auth", srv.APIKey != "")
		errc <- hs.ListenAndServe()
	}()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return hs.Shutdown(sctx)
}

// seed adds companies from STACKWATCH_SEED that are not tracked yet.
func seed(st *store.Store, spec string, log *slog.Logger) error {
	for _, pair := range strings.Split(spec, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		name, board, ok := strings.Cut(pair, ":")
		if !ok || !ats.ValidBoard(board) {
			return fmt.Errorf("STACKWATCH_SEED entry %q must look like greenhouse:stripe", pair)
		}
		if _, err := ats.NewClient().Provider(name); err != nil {
			return err
		}
		display := strings.ToUpper(board[:1]) + board[1:]
		if _, err := st.AddCompany(context.Background(), display, strings.ToLower(name), board); err != nil && !errors.Is(err, store.ErrExists) {
			return err
		}
		log.Info("seeded", "ats", name, "board", board)
	}
	return nil
}

func pollOnce(log *slog.Logger) error {
	st, err := open()
	if err != nil {
		return err
	}
	defer st.Close()
	p := poller.New(st, ats.NewClient())
	p.Log = log
	sum, err := p.PollAll(context.Background(), 0)
	if err != nil {
		return err
	}
	fmt.Printf("polled %d companies: %d new jobs, %d closed, %d signals, %d errors\n",
		sum.Companies, sum.NewJobs, sum.Closed, sum.Signals, sum.Errors)
	return nil
}

func add(args []string) error {
	if len(args) < 2 {
		return errors.New("usage: stackwatch add <greenhouse|lever|ashby|auto> <board> [name]")
	}
	name, board := args[0], args[1]
	display := board
	if len(args) > 2 {
		display = strings.Join(args[2:], " ")
	}
	if !ats.ValidBoard(board) {
		return fmt.Errorf("%q is not a job-board slug", board)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	client := ats.NewClient()
	if strings.EqualFold(name, "auto") {
		found, err := client.Detect(ctx, board)
		if err != nil {
			return err
		}
		name = found
	}
	p, err := client.Provider(name)
	if err != nil {
		return err
	}
	jobs, err := p.Fetch(ctx, board)
	if err != nil {
		return err
	}
	st, err := open()
	if err != nil {
		return err
	}
	defer st.Close()
	c, err := st.AddCompany(ctx, display, p.Name(), board)
	if err != nil {
		return err
	}
	fmt.Printf("watching %s (%s/%s), %d open roles; run `stackwatch poll` to import them\n", c.Name, c.ATS, c.Board, len(jobs))
	return nil
}
