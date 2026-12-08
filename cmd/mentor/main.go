// Command mentor runs the Mentor web service: a REST API under /api and a web UI at /.
//
// Configuration comes from flags, each with an environment variable default:
//
//	-addr     MENTOR_ADDR         listen address (default 127.0.0.1:8080, this machine only)
//	-data     MENTOR_DATA         JSON data file (default data/mentor.json)
//	-model    MENTOR_MODEL        Claude model (default claude-opus-5-5)
//	-timeout  MENTOR_LLM_TIMEOUT  deadline for one Mentor call (default 20s)
//	-fault    MENTOR_FAULT        inject a Mentor failure: timeout, error or invalid
//
// The Claude API key is read from ANTHROPIC_API_KEY only. Without it Mentor runs offline and
// every path comes from the skill graph.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/rafaelqueiroz89/mentor"
	"github.com/rafaelqueiroz89/mentor/internal/app"
	mentoradv "github.com/rafaelqueiroz89/mentor/internal/mentor"
	"github.com/rafaelqueiroz89/mentor/internal/plan"
	"github.com/rafaelqueiroz89/mentor/internal/skills"
	"github.com/rafaelqueiroz89/mentor/internal/store"
	"github.com/rafaelqueiroz89/mentor/internal/web"
)

type config struct {
	addr    string
	data    string
	model   string
	timeout time.Duration
	fault   mentoradv.Fault
	apiKey  string
}

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(context.Background(), os.Args[1:], os.Getenv, log); err != nil {
		log.Error("mentor stopped", "err", err)
		os.Exit(1)
	}
}

func parseConfig(args []string, getenv func(string) string) (config, error) {
	env := func(key, def string) string {
		if v := getenv(key); v != "" {
			return v
		}
		return def
	}
	fs := flag.NewFlagSet("mentor", flag.ContinueOnError)
	var c config
	var fault string
	fs.StringVar(&c.addr, "addr", env("MENTOR_ADDR", "127.0.0.1:8080"), "listen address; Mentor has no login, so keep it on loopback")
	fs.StringVar(&c.data, "data", env("MENTOR_DATA", "data/mentor.json"), "JSON data file")
	fs.StringVar(&c.model, "model", env("MENTOR_MODEL", mentoradv.DefaultModel), "Claude model id")
	fs.StringVar(&fault, "fault", env("MENTOR_FAULT", ""), "inject a Mentor failure: timeout, error or invalid")
	timeout := env("MENTOR_LLM_TIMEOUT", "20s")
	fs.Func("timeout", "deadline for one Mentor call (default "+timeout+")", func(s string) error {
		timeout = s
		return nil
	})
	if err := fs.Parse(args); err != nil {
		return config{}, err
	}
	d, err := time.ParseDuration(timeout)
	if err != nil || d <= 0 {
		return config{}, fmt.Errorf("invalid Mentor timeout %q: want a positive duration such as 20s", timeout)
	}
	c.timeout = d
	if c.fault, err = mentoradv.ParseFault(fault); err != nil {
		return config{}, err
	}
	c.apiKey = getenv("ANTHROPIC_API_KEY")
	return c, nil
}

// advisor picks the Mentor implementation and a short description of it for the UI.
func advisor(c config, log *slog.Logger) (mentoradv.Advisor, string) {
	var (
		adv  mentoradv.Advisor = mentoradv.Offline{}
		mode                   = "offline (no ANTHROPIC_API_KEY), graph-based paths only"
	)
	if c.apiKey != "" {
		adv = mentoradv.NewClaude(c.apiKey, c.model, log)
		mode = "Claude (" + c.model + ")"
	}
	if c.fault != mentoradv.FaultNone {
		adv = mentoradv.Faulty{Next: adv, Fault: c.fault}
		mode += ", fault injection: " + string(c.fault)
	}
	return adv, mode
}

func run(ctx context.Context, args []string, getenv func(string) string, log *slog.Logger) error {
	c, err := parseConfig(args, getenv)
	if err != nil {
		return err
	}

	graph, err := skills.Load(bytes.NewReader(mentor.SkillsJSON))
	if err != nil {
		return fmt.Errorf("load skill graph: %w", err)
	}
	planner, err := plan.New(graph)
	if err != nil {
		return fmt.Errorf("build planner: %w", err)
	}
	links, err := skills.LoadLinks(bytes.NewReader(mentor.LinksJSON), graph)
	if err != nil {
		return fmt.Errorf("load links: %w", err)
	}
	st, err := store.Open(c.data)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	adv, mode := advisor(c, log)
	svc := app.New(st, planner, adv, log, app.Config{MentorTimeout: c.timeout, ModelName: c.model, Links: links})
	opts := web.Options{Mode: mode, Live: c.apiKey != "" && c.fault == mentoradv.FaultNone}
	opts.Hosts = allowedHosts(c.addr)
	srv, err := web.New(svc, log, opts)
	if err != nil {
		return err
	}

	httpSrv := &http.Server{
		Addr:              c.addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      c.timeout + 15*time.Second, // a Mentor call plus headroom
		IdleTimeout:       60 * time.Second,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	errc := make(chan error, 1)
	go func() {
		log.Info("mentor listening", "addr", c.addr, "data", c.data, "llm", mode, "llm_timeout", c.timeout)
		errc <- httpSrv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		return fmt.Errorf("listen: %w", err)
	case <-ctx.Done():
	}
	// Give in-flight requests time to finish, including a Mentor call that runs to its deadline
	// and then answers with the fallback.
	grace := c.timeout + 5*time.Second
	log.Info("shutting down", "grace", grace)
	shutdownCtx, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		httpSrv.Close() // grace expired: drop what is left
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}

// allowedHosts returns the Host names to accept. On a loopback address that is the loopback names
// plus the configured host itself (for example 127.0.0.2), which blocks DNS rebinding. On any
// other address (":8080", a LAN IP) it returns nil: every Host is accepted, and the README says to
// put authentication in front.
func allowedHosts(addr string) []string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil
	}
	ip := net.ParseIP(host)
	if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return nil
	}
	hosts := slices.Clone(web.LoopbackHosts)
	if host = strings.ToLower(host); !slices.Contains(hosts, host) {
		hosts = append(hosts, host)
	}
	return hosts
}
