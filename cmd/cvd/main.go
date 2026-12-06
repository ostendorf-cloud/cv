// Command cvd serves the data cmd/cv renders from, over HTTP, reached only
// from inside the cluster. It answers GET /api/v1/cv and GET /api/v1/cv.pdf on
// its public listener and health, readiness and metrics on govue's metrics
// port. See
// AGENTS.md's "Scope of this milestone" for what it does not do yet.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/ostendorf-cloud/govue/httpserver"
	"github.com/ostendorf-cloud/govue/logging"

	"github.com/ostendorf-cloud/cv/internal/cv"
	"github.com/ostendorf-cloud/cv/internal/cvd"
	"github.com/ostendorf-cloud/cv/internal/cvdconfig"
	"github.com/ostendorf-cloud/cv/internal/github"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := cvdconfig.Load(os.Getenv)
	if err != nil {
		return err
	}

	logger := logging.New(os.Stdout, cfg.LogLevel)

	// The token goes to api.github.com only: the client's base URL is its
	// default and nothing here changes it.
	app := cvd.New(logger, cvd.WithGitHub(func(rec github.Recorder) cv.RepoSource {
		return github.New(github.Config{Token: cfg.GitHubToken, Recorder: rec})
	}, cfg.GitHubCacheTTL))

	// Read once, before anything listens: invalid data stops the start, so
	// a half document is never served. The problems are logged one by one,
	// with positions, ids and enumerated values, and free text excerpts
	// redacted on a best effort basis; see cvd.Problems.
	if err := app.Load(cfg.DataDir); err != nil {
		for _, problem := range cvd.Problems(err) {
			logger.Error("cv data is invalid", "problem", problem)
		}
		return errors.New("cvd: refusing to start: the cv data is invalid")
	}

	// The PDFs are rendered at build time, never here. Without them only the
	// PDF route answers 503, so a local run without typst still works.
	if cfg.PDFDir == "" {
		logger.Info("PDF_DIR is not set, the PDF route answers 503")
	} else {
		missing, err := app.LoadPDFs(cfg.PDFDir)
		if err != nil {
			return fmt.Errorf("cvd: refusing to start: %w", err)
		}
		for _, name := range missing {
			logger.Warn("a PDF is missing, its language answers 503", "file", name, "dir", cfg.PDFDir)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// The first lookup runs in the background, so the server listens at once
	// and a slow GitHub never trips the liveness probe. Until it finishes
	// the documents carry no GitHub keys. It is bounded and never fails the
	// service: a GitHub outage serves the documents without those keys until
	// a later refresh succeeds.
	logger.Info("loading the github data in the background", "cache_ttl", cfg.GitHubCacheTTL.String())
	go app.RefreshEvery(ctx)

	return httpserver.RunMetrics(ctx, httpserver.Config{
		Addr:    cfg.Addr,
		Handler: app.Handler(),
		Logger:  logger,
		// Failing the readiness probe before the drain delay starts is what
		// lets a load balancer stop sending new requests before the server
		// stops accepting connections at all.
		BeforeShutdown: app.Health().Drain,
	}, httpserver.MetricsConfig{
		Addr:    cfg.MetricsAddr,
		Handler: app.MetricsHandler(),
	})
}
