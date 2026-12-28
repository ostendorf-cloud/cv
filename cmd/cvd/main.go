// SPDX-License-Identifier: Apache-2.0

// Command cvd serves the curriculum vitae as JSON: `serve`, `healthcheck` and `version`.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/ostendorf-cloud/cv/internal/config"
	"github.com/ostendorf-cloud/cv/internal/cv"
	"github.com/ostendorf-cloud/cv/internal/document"
	"github.com/ostendorf-cloud/cv/internal/github"
	"github.com/ostendorf-cloud/cv/internal/httpserver"
	"github.com/ostendorf-cloud/cv/internal/metrics"
)

// Set by the linker: -X main.version=... -X main.revision=...
var (
	version  = "dev"
	revision = "unknown"
)

const usage = "usage: cvd <serve|healthcheck|version|--version>"

// versionLine is what `version` and `--version` print.
func versionLine() string { return fmt.Sprintf("cvd %s (%s)", version, revision) }

func main() {
	// The first signal starts a clean shutdown. After it the default action is back, so a
	// second signal ends the process at once.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	go func() {
		<-ctx.Done()
		stop()
	}()
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr, os.LookupEnv)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer, lookup config.Lookup) int {
	if len(args) != 1 {
		_, _ = fmt.Fprintln(stderr, usage)
		return 2
	}
	command := args[0]
	if command == "--version" {
		command = "version"
	}
	switch command {
	case "serve", "healthcheck":
	case "version":
		_, _ = fmt.Fprintln(stdout, versionLine())
		return 0
	default:
		_, _ = fmt.Fprintln(stderr, usage)
		return 2
	}

	logger := slog.New(slog.NewJSONHandler(stdout, nil))
	if err := execute(ctx, command, stdout, lookup); err != nil {
		logger.ErrorContext(ctx, "command failed", "command", command, "error", err)
		return 1
	}
	return 0
}

func execute(ctx context.Context, command string, stdout io.Writer, lookup config.Lookup) error {
	if command == "healthcheck" {
		addr, err := config.LoadListenAddr(lookup)
		if err != nil {
			return err
		}
		return httpserver.Healthcheck(ctx, addr)
	}

	cfg, err := config.Load(lookup)
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	logger.InfoContext(ctx, "starting", "command", command, "version", version, "revision", revision)
	return serve(ctx, logger, cfg)
}

func serve(ctx context.Context, logger *slog.Logger, cfg config.Config) error {
	store, err := document.Load(cfg.DataDir)
	if err != nil {
		// The text of err quotes the data. The log keeps positions and ids only.
		for _, problem := range document.Problems(err) {
			logger.ErrorContext(ctx, "invalid data", "problem", problem)
		}
		return document.Invalid(err)
	}
	logger.InfoContext(ctx, "documents rendered", "data_dir", cfg.DataDir)
	pdfDir := cfg.PDFDir
	missing, err := store.LoadPDFVariants(pdfDir, cfg.ShowSkillLevels)
	if err != nil {
		return err
	}
	for _, name := range missing {
		logger.WarnContext(ctx, "pdf missing, its route answers 503", "file", name, "pdf_dir", pdfDir)
	}

	// The token is read before anything listens, so a file that cannot be read stops the start.
	token := ""
	if cfg.GitHubEnabled {
		if token, err = readToken(cfg.GitHubTokenFile); err != nil {
			return err
		}
	}

	lifecycle := httpserver.NewLifecycle()
	m := metrics.New()
	verify, err := config.LoadReaders(cfg.APITokensFile)
	if err != nil {
		return err
	}
	handler, err := httpserver.New(httpserver.Options{
		Verify:    verify,
		Logger:    logger,
		Metrics:   m,
		API:       document.NewHandlers(store, m),
		Lifecycle: lifecycle,
	})
	if err != nil {
		return err
	}

	api, err := httpserver.Listen(ctx, httpserver.NewServer(cfg.ListenAddr, handler))
	if err != nil {
		return err
	}
	metricsServer, err := httpserver.Listen(ctx, httpserver.NewMetricsServer(cfg.MetricsAddr, m, lifecycle))
	if err != nil {
		_ = api.Listener.Close()
		return err
	}

	// The refresh starts after both servers listen, so a slow GitHub never delays the start or
	// the probes. Until its first result the store serves the documents without GitHub data.
	refreshCtx, stopRefresh := context.WithCancel(ctx)
	defer stopRefresh()
	var refreshing sync.WaitGroup
	if cfg.GitHubEnabled {
		source := func(rec github.Recorder) cv.RepoSource {
			return github.New(github.Config{Token: token, Recorder: rec})
		}
		refresher := document.NewRefresher(store, source, m, logger)
		refreshing.Go(func() { refresher.Run(refreshCtx, cfg.GitHubRefreshInterval) })
	}

	err = httpserver.Run(ctx, logger, httpserver.ShutdownTimeout, lifecycle, api, metricsServer)
	stopRefresh()
	refreshing.Wait()
	if err != nil && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("run servers: %w", err)
	}
	return nil
}

// readToken reads the token of GitHub from the file named by CVD_GITHUB_TOKEN_FILE. Without the
// setting the calls are anonymous. A file that cannot be read or is empty is an error, which
// names the setting and never the path.
func readToken(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	token, err := github.ReadTokenFile(path, os.ReadFile)
	if err != nil {
		return "", fmt.Errorf("%sGITHUB_TOKEN_FILE: %w", config.Prefix, err)
	}
	return token, nil
}
