// SPDX-License-Identifier: Apache-2.0

// Package httpserver builds the HTTP side of cvd: the router, the middleware, the health
// endpoints and the metrics server.
package httpserver

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/ostendorf-cloud/cv/internal/api/gen"
	"github.com/ostendorf-cloud/cv/internal/metrics"
)

const (
	readHeaderTimeout = 10 * time.Second
	idleTimeout       = 2 * time.Minute
	// bodyReadTimeout is how long a request has to send its body. The API takes none.
	bodyReadTimeout = 30 * time.Second
)

// Options are the inputs of the router.
type Options struct {
	Verify  func(string) bool
	Logger  *slog.Logger
	Metrics *metrics.Metrics
	// API answers the operations of the contract. Required.
	API gen.StrictServerInterface
	// Lifecycle tells the readiness about the shutdown. The default never ends.
	Lifecycle *Lifecycle
	// NewID makes a request ID. The default is a UUIDv7.
	NewID func() string
}

// New builds the handler of the API with its middleware.
func New(opts Options) (http.Handler, error) {
	if opts.API == nil {
		return nil, errors.New("httpserver: API is required")
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Metrics == nil {
		opts.Metrics = metrics.New()
	}
	if opts.Lifecycle == nil {
		opts.Lifecycle = NewLifecycle()
	}
	if opts.NewID == nil {
		opts.NewID = NewRequestID
	}

	spec, err := gen.GetSpec()
	if err != nil {
		return nil, fmt.Errorf("load the embedded contract: %w", err)
	}
	validate, err := validationMiddleware(spec)
	if err != nil {
		return nil, fmt.Errorf("build the request validation: %w", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthz)
	mux.HandleFunc("GET /readyz", readyz(opts.Lifecycle))

	// The strict handler maps every error of an operation to a Problem.
	si := gen.NewStrictHandlerWithOptions(opts.API, nil, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  requestError,
		ResponseErrorHandlerFunc: WriteProblem,
	})
	gen.HandlerWithOptions(si, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		ErrorHandlerFunc: requestError,
		// Attached to every operation: it runs for exactly the requests this router serves.
		Middlewares: []gen.MiddlewareFunc{gen.MiddlewareFunc(validate)},
	})

	route := func(r *http.Request) string {
		if _, pattern := mux.Handler(r); pattern != "" {
			return pattern
		}
		return "unmatched"
	}
	router := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := mux.Handler(r); pattern != "" {
			mux.ServeHTTP(w, r)
			return
		}
		notMatched(mux, w, r)
	})

	return chain(router,
		requestIDMiddleware(opts.Logger, opts.NewID),
		observeMiddleware(opts.Metrics, route),
		recoverMiddleware(),
		authorize(opts.Verify),
		bodyLimitMiddleware(bodyReadTimeout),
	), nil
}

// NewServer wraps a handler in an http.Server with the timeouts every server of the process
// uses.
func NewServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: readHeaderTimeout,
		IdleTimeout:       idleTimeout,
	}
}

// NewMetricsServer builds the server of the metrics port. It serves the health endpoints too,
// so a probe never needs the port of the API.
func NewMetricsServer(addr string, m *metrics.Metrics, lc *Lifecycle) *http.Server {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", m.Handler())
	mux.HandleFunc("GET /healthz", healthz)
	mux.HandleFunc("GET /readyz", readyz(lc))
	return &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       idleTimeout,
	}
}

// statusProbe records what a handler would answer, without answering.
type statusProbe struct {
	header http.Header
	status int
}

func (p *statusProbe) Header() http.Header         { return p.header }
func (p *statusProbe) Write(b []byte) (int, error) { return len(b), nil }
func (p *statusProbe) WriteHeader(status int)      { p.status = status }

// notMatched answers a request no route matches: 405 with Allow when the path exists for other
// methods, 404 otherwise.
func notMatched(mux *http.ServeMux, w http.ResponseWriter, r *http.Request) {
	h, _ := mux.Handler(r)
	probe := &statusProbe{header: http.Header{}}
	h.ServeHTTP(probe, r)
	if probe.status == http.StatusMethodNotAllowed {
		e := *ErrMethodNotAllowed
		e.Header = http.Header{"Allow": probe.header.Values("Allow")}
		WriteProblem(w, r, &e)
		return
	}
	WriteProblem(w, r, ErrNotFound)
}

type headersOnly struct{ http.ResponseWriter }

func (headersOnly) Write(p []byte) (int, error) { return len(p), nil }

func authorize(verify func(string) bool) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodHead {
				w = headersOnly{w}
			}
			if r.URL.Path == "/v1" || strings.HasPrefix(r.URL.Path, "/v1/") {
				w.Header().Set("Cache-Control", "private, no-cache")
				w.Header().Add("Vary", "Authorization")
				scheme, value, _ := strings.Cut(r.Header.Get("Authorization"), " ")
				if verify == nil || len(r.Header.Values("Authorization")) != 1 || !strings.EqualFold(scheme, "Bearer") || value == "" || !verify(value) {
					w.Header().Set("WWW-Authenticate", "Bearer")
					WriteProblem(w, r, &Error{Code: gen.Unauthorized, Title: "Unauthorized"})
					return
				}
				if tags := r.Header.Values("If-None-Match"); len(tags) > 1 {
					r.Header.Set("If-None-Match", strings.Join(tags, ", "))
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}
