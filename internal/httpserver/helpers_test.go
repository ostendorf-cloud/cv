// SPDX-License-Identifier: Apache-2.0

package httpserver_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ostendorf-cloud/cv/internal/api/gen"
	"github.com/ostendorf-cloud/cv/internal/document"
	"github.com/ostendorf-cloud/cv/internal/httpserver"
	"github.com/ostendorf-cloud/cv/internal/metrics"
)

// logBuffer collects the JSON log lines of a handler.
type logBuffer struct{ bytes.Buffer }

func (b *logBuffer) lines(t *testing.T) []map[string]any {
	t.Helper()
	var out []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(b.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("log line is not JSON: %q: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

type fixture struct {
	handler   http.Handler
	logs      *logBuffer
	metrics   *metrics.Metrics
	lifecycle *httpserver.Lifecycle
	store     *document.Store
}

func newFixture(t *testing.T, mutate func(*httpserver.Options)) fixture {
	t.Helper()
	store, err := document.Load("../../data")
	if err != nil {
		t.Fatal(err)
	}
	f := fixture{logs: &logBuffer{}, metrics: metrics.New(), lifecycle: httpserver.NewLifecycle(), store: store}
	opts := httpserver.Options{
		Verify:    func(v string) bool { return v == "fixture" },
		Logger:    slog.New(slog.NewJSONHandler(f.logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Metrics:   f.metrics,
		API:       document.NewHandlers(store, f.metrics),
		Lifecycle: f.lifecycle,
		NewID:     func() string { return "generated-id" },
	}
	if mutate != nil {
		mutate(&opts)
	}
	h, err := httpserver.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	f.handler = h
	return f
}

func (f fixture) do(method, target string, header http.Header) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), method, target, nil)
	req.Header.Set("Authorization", "Bearer fixture")
	for k, v := range header {
		req.Header[k] = v
	}
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec
}

func decodeProblem(t *testing.T, rec *httptest.ResponseRecorder) gen.Problem {
	t.Helper()
	if got := rec.Header().Get("Content-Type"); got != "application/problem+json" {
		t.Errorf("Content-Type = %q, want application/problem+json", got)
	}
	var p gen.Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("the answer is not a problem: %v: %s", err, rec.Body)
	}
	return p
}
