// SPDX-License-Identifier: Apache-2.0

package document

import (
	"context"
	"log/slog"
	"maps"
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
	// enr is the last good enrichment: every repository that was ever looked up successfully.
	enr cv.Enrichment
}

// NewRefresher returns a refresher of store that looks repositories up through source and
// counts the lookups in rec.
func NewRefresher(store *Store, source SourceFunc, rec github.Recorder, log *slog.Logger) *Refresher {
	return &Refresher{store: store, source: source, rec: rec, log: log}
}

// Refresh looks up the GitHub data of every project once and renders both documents again with
// it. A repository whose lookup failed keeps its last good data, and one never looked up
// successfully renders without the `languages` and `latest_release` keys. A GitHub failure
// never fails the API: Refresh only logs, through cv.Enrich, and the served documents stay as
// they were.
func (r *Refresher) Refresh(ctx context.Context) {
	r.mu.Lock()
	defer r.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, refreshTimeout)
	defer cancel()
	pair := r.store.Pair()
	fresh := cv.Enrich(ctx, r.source(r.rec), r.log, pair["de"], pair["en"])

	merged := make(cv.Enrichment, len(r.enr)+len(fresh))
	maps.Copy(merged, r.enr)
	maps.Copy(merged, fresh)

	if err := r.store.Enrich(merged); err != nil {
		r.log.ErrorContext(ctx, "rendering the github data failed, serving the previous documents", "error", err)
		return
	}
	r.enr = merged
	r.log.InfoContext(ctx, "github data refreshed", "fresh", len(fresh), "kept", len(merged)-len(fresh))
}

// Run calls Refresh at once and then every interval until ctx is done. cmd/cvd runs it in a
// goroutine after the servers listen, so a slow GitHub never delays the start: Get takes no
// lock and serves the documents Load rendered until the first refresh swaps them. It returns
// at once when interval is not positive.
func (r *Refresher) Run(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		return
	}
	r.Refresh(ctx)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.Refresh(ctx)
		}
	}
}
