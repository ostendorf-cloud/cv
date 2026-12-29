// SPDX-License-Identifier: Apache-2.0

package httpserver_test

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/ostendorf-cloud/cv/internal/api/gen"
	"github.com/ostendorf-cloud/cv/internal/cv"
	"github.com/ostendorf-cloud/cv/internal/document"
	"github.com/ostendorf-cloud/cv/internal/github"
)

func TestPublishedInventory(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	var outage, archived atomic.Bool
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/orgs/ostendorf-cloud/repos":
			_, _ = fmt.Fprintf(w, `[{"full_name":"ostendorf-cloud/windkraft","size":1,"private":false,"archived":%t,"topics":["tasks"],"pushed_at":"2026-01-01T00:00:00Z","language":"Go","license":{"spdx_id":"NOASSERTION"}}]`, archived.Load())
		case "/repos/ostendorf-cloud/windkraft/languages":
			_, _ = io.WriteString(w, `{"Go":123}`)
		case "/repos/ostendorf-cloud/windkraft/releases/latest":
			if outage.Load() {
				w.WriteHeader(503)
				return
			}
			w.WriteHeader(404)
		default:
			t.Errorf("unexpected GitHub request %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer api.Close()
	f := newFixture(t, nil)
	refresh := document.NewRefresher(f.store, func(rec github.Recorder) cv.RepoSource {
		return github.New(github.Config{BaseURL: api.URL, Recorder: rec, HTTPClient: api.Client()})
	}, f.metrics, slog.New(slog.DiscardHandler))
	refresh.Refresh(t.Context())
	tags := map[string]string{}
	for _, lang := range []string{"en", "de"} {
		path := "/v1/projects?lang=" + lang
		rec := f.do("GET", path, nil)
		var snapshot gen.ProjectSnapshot
		if err := json.Unmarshal(rec.Body.Bytes(), &snapshot); err != nil || len(snapshot.Items) != 1 || snapshot.RefreshedAt == nil {
			t.Fatalf("invalid refresh: %v, %d items", err, len(snapshot.Items))
		}
		p := snapshot.Items[0]
		if p.Id != "windkraft" || p.License != "Elastic-2.0" || p.LicenseKind != "source_available" || p.LatestRelease != nil || p.Topics == nil || p.PushedAt == nil || p.Archived == nil || *p.Archived {
			t.Error("wrong license fallback, metadata or release")
		}
		tags[path] = rec.Header().Get("ETag")
	}
	if calls.Load() != 3 {
		t.Errorf("%d upstream calls, want 3", calls.Load())
	}
	outage.Store(true)
	refresh.Refresh(t.Context())
	for path, tag := range tags {
		if rec := f.do("HEAD", path, http.Header{"If-None-Match": {tag}}); rec.Code != 304 {
			t.Error("failed refresh changed snapshot")
		}
	}
	outage.Store(false)
	archived.Store(true)
	refresh.Refresh(t.Context())
	var snapshot gen.ProjectSnapshot
	if err := json.Unmarshal(f.do("GET", "/v1/projects", nil).Body.Bytes(), &snapshot); err != nil || snapshot.Items == nil || len(snapshot.Items) != 0 {
		t.Error("archived project still present")
	}
	if calls.Load() != 7 {
		t.Errorf("%d upstream calls, want 7", calls.Load())
	}
}

func TestProjectsSplitETags(t *testing.T) {
	t.Parallel()
	checkSplitETags(t, newFixture(t, nil), "/v1/projects?lang=en")
}
