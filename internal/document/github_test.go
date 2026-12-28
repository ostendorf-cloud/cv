// SPDX-License-Identifier: Apache-2.0

package document_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ostendorf-cloud/cv/internal/cv"
	"github.com/ostendorf-cloud/cv/internal/document"
	"github.com/ostendorf-cloud/cv/internal/github"
	"github.com/ostendorf-cloud/cv/internal/metrics"
)

// projectsDir holds a pair with two projects, example/alpha and example/beta.
const projectsDir = "../../cmd/cv/testdata/suggest-pair"

// fakeSource answers from a table. A repository without an entry fails. It records the recorder
// it was made with and the repositories it was asked for.
type fakeSource struct {
	mu    sync.Mutex
	info  map[string]github.Info
	asked []string
}

func (f *fakeSource) Repo(_ context.Context, repo string) (github.Info, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, repo)
	info, ok := f.info[repo]
	if !ok {
		return github.Info{}, github.ErrNotFound
	}
	return info, nil
}

func (f *fakeSource) set(repo string, info github.Info) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if info.Languages == nil && info.LatestRelease == nil {
		delete(f.info, repo)
		return
	}
	f.info[repo] = info
}

func goInfo(bytes int64) github.Info {
	return github.Info{
		Languages:     []github.Language{{Name: "Go", Bytes: bytes}},
		LatestRelease: &github.Release{Tag: "v1.0.0", Name: "One", URL: "https://example.com/r", PublishedAt: "2026-11-01T10:00:00Z"},
	}
}

func quiet() *slog.Logger { return slog.New(slog.DiscardHandler) }

func loadProjects(t *testing.T) *document.Store {
	t.Helper()
	store, err := document.Load(projectsDir)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func projectsIn(t *testing.T, body []byte) map[string]map[string]any {
	t.Helper()
	var doc struct {
		Projects []map[string]any `json:"projects"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]any{}
	for _, p := range doc.Projects {
		out[p["id"].(string)] = p
	}
	return out
}

func TestStoreEnrich(t *testing.T) {
	t.Parallel()

	store := loadProjects(t)
	before := map[string]document.Document{}
	for _, lang := range cv.Languages {
		before[lang], _ = store.Get(lang)
		for id, p := range projectsIn(t, before[lang].Body) {
			if _, ok := p["languages"]; ok {
				t.Errorf("%s/%s has languages before any enrichment", lang, id)
			}
		}
	}

	enr := cv.Enrichment{"example/alpha": goInfo(900)}
	if err := store.Enrich(enr); err != nil {
		t.Fatal(err)
	}
	after := map[string]document.Document{}
	for _, lang := range cv.Languages {
		after[lang], _ = store.Get(lang)
		projects := projectsIn(t, after[lang].Body)
		if _, ok := projects["alpha"]["languages"]; !ok {
			t.Errorf("%s: alpha has no languages after Enrich", lang)
		}
		if _, ok := projects["alpha"]["latest_release"]; !ok {
			t.Errorf("%s: alpha has no latest_release after Enrich", lang)
		}
		for _, key := range []string{"languages", "latest_release"} {
			if _, ok := projects["beta"][key]; ok {
				t.Errorf("%s: beta has %s without data", lang, key)
			}
		}
		if after[lang].ETag == before[lang].ETag {
			t.Errorf("%s: the ETag did not change with the body", lang)
		}
	}

	// The same content again keeps the ETag.
	if err := store.Enrich(cv.Enrichment{"example/alpha": goInfo(900)}); err != nil {
		t.Fatal(err)
	}
	for _, lang := range cv.Languages {
		again, _ := store.Get(lang)
		if again.ETag != after[lang].ETag || !bytes.Equal(again.Body, after[lang].Body) {
			t.Errorf("%s: the same content changed the document", lang)
		}
	}

	// Other content changes it.
	if err := store.Enrich(cv.Enrichment{"example/alpha": goInfo(901)}); err != nil {
		t.Fatal(err)
	}
	for _, lang := range cv.Languages {
		changed, _ := store.Get(lang)
		if changed.ETag == after[lang].ETag {
			t.Errorf("%s: other content kept the ETag", lang)
		}
	}
}

func TestStoreGetDuringSwaps(t *testing.T) {
	t.Parallel()

	store := loadProjects(t)
	ctx, cancel := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for ctx.Err() == nil {
				for _, lang := range cv.Languages {
					doc, ok := store.Get(lang)
					if !ok || len(doc.Body) == 0 || doc.ETag == "" {
						t.Error("Get returned a torn document")
						return
					}
				}
			}
		})
	}
	for i := range 50 {
		if err := store.Enrich(cv.Enrichment{"example/alpha": goInfo(int64(i))}); err != nil {
			t.Error(err)
		}
	}
	cancel()
	wg.Wait()
}

func TestRefreshKeepsTheLastGoodDataOfAFailedRepository(t *testing.T) {
	t.Parallel()

	store := loadProjects(t)
	src := &fakeSource{info: map[string]github.Info{"example/alpha": goInfo(900), "example/beta": goInfo(500)}}
	var made atomic.Int32
	source := func(github.Recorder) cv.RepoSource { made.Add(1); return src }
	r := document.NewRefresher(store, source, nil, quiet())

	r.Refresh(t.Context())
	doc, _ := store.Get("en")
	projects := projectsIn(t, doc.Body)
	for _, id := range []string{"alpha", "beta"} {
		if _, ok := projects[id]["languages"]; !ok {
			t.Fatalf("%s has no languages after the first refresh", id)
		}
	}

	// beta fails now, alpha changes.
	src.set("example/beta", github.Info{})
	src.set("example/alpha", goInfo(901))
	r.Refresh(t.Context())
	doc, _ = store.Get("en")
	projects = projectsIn(t, doc.Body)
	if _, ok := projects["beta"]["languages"]; !ok {
		t.Error("beta lost its data when its lookup failed")
	}
	langs := projects["alpha"]["languages"].([]any)
	if got := langs[0].(map[string]any)["bytes"]; got != float64(900) {
		t.Errorf("alpha bytes = %v, want the previous 900", got)
	}
	if made.Load() != 2 {
		t.Errorf("the source was made %d times, want once per refresh", made.Load())
	}
}

func TestRefreshWithoutAnyDataKeepsTheDocuments(t *testing.T) {
	t.Parallel()

	store := loadProjects(t)
	before, _ := store.Get("en")
	src := &fakeSource{info: map[string]github.Info{}}
	document.NewRefresher(store, func(github.Recorder) cv.RepoSource { return src }, nil, quiet()).Refresh(t.Context())
	after, _ := store.Get("en")
	if after.ETag != before.ETag {
		t.Error("a refresh that found nothing changed the document")
	}
	if len(src.asked) != 2 {
		t.Errorf("asked %v, want each repository once", src.asked)
	}
}

type recordingHandler struct {
	slog.Handler
	mu   *sync.Mutex
	msgs *[]slog.Record
}

func (recordingHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h recordingHandler) Handle(ctx context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	*h.msgs = append(*h.msgs, r)
	return h.Handler.Handle(ctx, r)
}

func TestRefreshLogsFreshAndKept(t *testing.T) {
	t.Parallel()

	var mu sync.Mutex
	var records []slog.Record
	log := slog.New(recordingHandler{Handler: slog.DiscardHandler, mu: &mu, msgs: &records})
	store := loadProjects(t)
	src := &fakeSource{info: map[string]github.Info{"example/alpha": goInfo(1), "example/beta": goInfo(1)}}
	r := document.NewRefresher(store, func(github.Recorder) cv.RepoSource { return src }, nil, log)
	r.Refresh(t.Context())
	src.set("example/beta", github.Info{})
	r.Refresh(t.Context())

	mu.Lock()
	defer mu.Unlock()
	var counts [][2]int64
	for _, rec := range records {
		if rec.Message != "github data refreshed" {
			continue
		}
		var c [2]int64
		rec.Attrs(func(a slog.Attr) bool {
			switch a.Key {
			case "fresh":
				c[0] = a.Value.Int64()
			case "kept":
				c[1] = a.Value.Int64()
			}
			return true
		})
		counts = append(counts, c)
	}
	if len(counts) != 1 || counts[0] != [2]int64{2, 0} {
		t.Errorf("fresh and kept = %v, want only the complete refresh [[2 0]]", counts)
	}
}

// ticker is a source that counts the refreshes through its made calls.
func TestRunRefreshesAtOnceThenOnEveryTickUntilTheContextEnds(t *testing.T) {
	t.Parallel()

	store := loadProjects(t)
	src := &fakeSource{info: map[string]github.Info{"example/alpha": goInfo(1)}}
	made := make(chan struct{}, 100)
	source := func(github.Recorder) cv.RepoSource { made <- struct{}{}; return src }
	r := document.NewRefresher(store, source, nil, quiet())

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { r.Run(ctx, 20*time.Millisecond); close(done) }()

	for range 3 {
		select {
		case <-made:
		case <-time.After(5 * time.Second):
			t.Fatal("Run did not refresh again")
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop when ctx was done")
	}
}

func TestRunWithoutAnInterval(t *testing.T) {
	t.Parallel()

	store := loadProjects(t)
	var made atomic.Int32
	source := func(github.Recorder) cv.RepoSource { made.Add(1); return &fakeSource{} }
	document.NewRefresher(store, source, nil, quiet()).Run(t.Context(), 0)
	if made.Load() != 0 {
		t.Error("Run refreshed without an interval")
	}
}

func TestRefreshPassesTheRecorderOn(t *testing.T) {
	t.Parallel()

	store := loadProjects(t)
	rec := &countingRecorder{}
	var got github.Recorder
	source := func(r github.Recorder) cv.RepoSource { got = r; return &fakeSource{} }
	document.NewRefresher(store, source, rec, quiet()).Refresh(t.Context())
	if got != github.Recorder(rec) {
		t.Error("the source did not get the recorder")
	}
}

type countingRecorder struct{ n atomic.Int32 }

func (c *countingRecorder) Lookup(string) { c.n.Add(1) }

func TestRefreshAgeAndRecovery(t *testing.T) {
	t.Parallel()
	store := loadProjects(t)
	m := metrics.New()
	age := func() float64 {
		t.Helper()
		families, err := m.Registry().Gather()
		if err != nil {
			t.Fatal(err)
		}
		for _, family := range families {
			if family.GetName() == "cvd_github_refresh_age_seconds" {
				return family.Metric[0].GetGauge().GetValue()
			}
		}
		t.Fatal("missing age")
		return 0
	}
	src := &fakeSource{info: map[string]github.Info{"example/alpha": goInfo(1), "example/beta": goInfo(2)}}
	r := document.NewRefresher(store, func(github.Recorder) cv.RepoSource { return src }, m, quiet())
	if age() != -1 {
		t.Error("expected no prior success")
	}
	r.Refresh(t.Context())
	first, _ := store.Get("de")
	before := age()
	src.set("example/alpha", github.Info{})
	src.set("example/beta", goInfo(3))
	r.Refresh(t.Context())
	stale, _ := store.Get("de")
	if before < 0 || age() < before || first.ETag != stale.ETag {
		t.Error("failed round changed age or data")
	}
	src.set("example/alpha", goInfo(4))
	r.Refresh(t.Context())
	fresh, _ := store.Get("de")
	if fresh.ETag == first.ETag {
		t.Error("did not recover")
	}
}
