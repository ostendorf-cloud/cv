// SPDX-License-Identifier: Apache-2.0

package document

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/ostendorf-cloud/cv/internal/cv"
	"github.com/ostendorf-cloud/cv/internal/github"
)

// refreshTimeout bounds all GitHub calls of one refresh, the same budget one `cv suggest-skills`
// run has by default.
const refreshTimeout = time.Minute

// SourceFunc returns the source one refresh asks GitHub through. Refresh calls it once per
// cycle, so a source's own cache and call budget never outlive the cycle: *github.Client keeps
// a result for its whole life. The recorder counts the lookups, a source passes it on as
// github.Config.Recorder.
type SourceFunc func(rec github.Recorder) cv.RepoSource

// Refresher keeps the GitHub data of a Store current. A failed lookup never fails the API: the
// Store keeps serving what it has.
type Refresher struct {
	store  *Store
	source SourceFunc
	rec    github.Recorder
	log    *slog.Logger

	mu sync.Mutex
	// A rate-limited round keeps completed lookups private until it can finish.
	pending     cv.Enrichment
	last, retry time.Time
}

// NewRefresher returns a refresher of store that looks repositories up through source and
// counts the lookups in rec.
func NewRefresher(store *Store, source SourceFunc, rec github.Recorder, log *slog.Logger) *Refresher {
	return &Refresher{store: store, source: source, rec: rec, log: log}
}

// Refresh publishes only complete rounds. A partial failure changes neither
// language, its entity tags nor the age reported for the last success.
func (r *Refresher) Refresh(ctx context.Context) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if time.Now().Before(r.retry) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, refreshTimeout)
	defer cancel()
	defer func() {
		age := -1.0
		if !r.last.IsZero() {
			age = time.Since(r.last).Seconds()
		}
		r.log.InfoContext(ctx, "github snapshot age", "seconds", age)
	}()
	src := r.source(r.rec)
	live, online := src.(*github.Client)
	r.retry = time.Time{}
	if online {
		if _, err := live.Inventory(ctx); err != nil {
			r.retry = live.RetryAt()
			r.log.WarnContext(ctx, "github inventory incomplete", "error", err)
			return
		}
		live.Resume(r.pending)
	}
	pair := r.store.Pair()
	fresh := cv.Enrich(ctx, src, r.log, pair["de"], pair["en"])
	for _, doc := range pair {
		for _, p := range doc.Projects {
			if _, ok := fresh.For(p); !ok {
				if online {
					r.retry = live.RetryAt()
					if !r.retry.IsZero() {
						r.pending = fresh
					} else {
						r.pending = nil
					}
				}
				r.log.WarnContext(ctx, "github refresh incomplete", "fresh", len(fresh))
				return
			}
		}
	}
	if ctx.Err() != nil {
		return
	}
	now := time.Now().UTC()
	if err := r.store.publish(fresh, &now); err != nil {
		r.log.ErrorContext(ctx, "rendering the github data failed", "error", err)
		return
	}
	r.pending = nil
	r.last = now
	if m, ok := r.rec.(interface{ Refreshed(time.Time) }); ok {
		m.Refreshed(now)
	}
	r.log.InfoContext(ctx, "github data refreshed", "fresh", len(fresh))
}

// Run calls Refresh at once and then every interval until ctx is done. cmd/cvd runs it in a
// goroutine after the servers listen, so a slow GitHub never delays the start: Get takes no
// lock and serves the documents Load rendered until the first refresh swaps them. It returns
// at once when interval is not positive.
func (r *Refresher) Run(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		return
	}
	for ctx.Err() == nil {
		r.Refresh(ctx)
		r.mu.Lock()
		delay := interval
		if !r.retry.IsZero() {
			delay = max(time.Minute, time.Until(r.retry)+time.Second)
		}
		r.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}
