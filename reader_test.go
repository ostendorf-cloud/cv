// SPDX-License-Identifier: Apache-2.0

package cv_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	model "github.com/ostendorf-cloud/cv/internal/cv"
	"github.com/ostendorf-cloud/cv/internal/document"
	"github.com/ostendorf-cloud/cv/internal/github"
	"github.com/ostendorf-cloud/cv/internal/httpserver"

	"github.com/ostendorf-cloud/cv"
)

func ExampleReader_Handler() {
	reader, err := cv.NewReader(cv.Config{
		BaseURL: "https://cvd.example.test", TokenFile: "/run/secrets/reader", RefreshInterval: time.Hour,
		Sections: []string{"language", "experience", "skills"}, PDF: true,
	})
	if err != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go reader.Run(ctx, nil)
	mux := http.NewServeMux()
	mux.Handle("/portfolio/", http.StripPrefix("/portfolio", reader.Handler()))
}

func testConfig(t *testing.T, base string) cv.Config {
	t.Helper()
	file := filepath.Join(t.TempDir(), "reader")
	if err := os.WriteFile(file, []byte("fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return cv.Config{BaseURL: base, TokenFile: file, RefreshInterval: time.Hour, Sections: []string{"language", "skills"}, PDF: true, SkillLevels: new(true)}
}

func TestReader(t *testing.T) {
	t.Parallel()
	var fail, contact atomic.Bool
	var requests, conditional atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Authorization") != "Bearer fixture" {
			w.WriteHeader(401)
			return
		}
		q := r.URL.Query()
		if r.URL.Path == "/v1/cv.pdf" {
			if q.Get("contact") != fmt.Sprint(contact.Load()) || q.Get("skill_levels") != "true" {
				t.Error("wrong PDF selection")
			}
			if fail.Load() {
				w.WriteHeader(503)
				return
			}
		}
		if r.Header.Get("If-None-Match") == `"origin"` {
			conditional.Add(1)
			w.WriteHeader(304)
			return
		}
		w.Header().Set("ETag", `"origin"`)
		switch r.URL.Path {
		case "/v1/cv":
			lang := "de"
			if q.Get("lang") == "en" {
				lang = "en"
			}
			_, _ = fmt.Fprintf(w, `{"language":%q,"schema_version":1,"contact":{"email":"private@example.test"},"skills":[],"projects":[{"id":"wishlist","unknown":"hidden"}],"unknown":"hidden"}`, lang)
		case "/v1/projects":
			_, _ = fmt.Fprint(w, `{"items":[{"id":"wishlist","unknown":"hidden"}],"refreshed_at":"2026-01-03T00:00:00Z"}`)
		case "/v1/cv.pdf":
			_, _ = fmt.Fprint(w, "%PDF-1.7")
		default:
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	cfg := testConfig(t, upstream.URL)
	r, err := cv.NewReader(cfg)
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, tag string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), method, path, nil)
		req.Header.Set("If-None-Match", tag)
		r.Handler().ServeHTTP(rec, req)
		return rec
	}
	fail.Store(true)
	if r.Refresh(t.Context()) == nil || request("GET", "/cv.pdf", "").Code != 503 {
		t.Fatal("missing safe PDF must fail closed")
	}
	fail.Store(false)
	if err := r.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	before := requests.Load()
	for _, path := range []string{"/cv", "/projects", "/cv.pdf?lang=en"} {
		rec := request("GET", path, "")
		tag := rec.Header().Get("ETag")
		if rec.Code != 200 || tag == "" || tag == `"origin"` || strings.Contains(rec.Body.String(), "hidden") || strings.Contains(rec.Body.String(), "private") {
			t.Errorf("filter or tag for %s", path)
		}
		if head := request("HEAD", path, ""); head.Code != 200 || head.Body.Len() != 0 || head.Header().Get("ETag") != tag {
			t.Errorf("HEAD %s", path)
		}
		if cached := request("GET", path, "W/"+tag); cached.Code != 304 || cached.Body.Len() != 0 {
			t.Errorf("conditional %s", path)
		}
	}
	for _, path := range []string{"/cv?contact=true", "/cv.pdf?skill_levels=false", "/cv.pdf?contact=true", "/projects?lang=fr"} {
		if request("GET", path, "").Code != 400 {
			t.Errorf("accepted %s", path)
		}
	}
	if before != requests.Load() {
		t.Fatal("handler made upstream calls")
	}
	var group sync.WaitGroup
	for _, lang := range []string{"en", "de"} {
		group.Go(func() {
			for range 20 {
				s, ok := r.Snapshot(lang)
				if !ok || s.Projects.RefreshedAt == nil || s.Projects.Items[0].Id != "wishlist" || string(s.CV.Language) != lang {
					t.Error("bad snapshot")
					return
				}
				s.Projects.Items[0].Id = "changed"
			}
		})
	}
	if err := r.Refresh(t.Context()); err != nil || conditional.Load() != 6 {
		t.Errorf("revalidation: %v", err)
	}
	group.Wait()
	fail.Store(true)
	if r.Refresh(t.Context()) == nil || request("GET", "/cv.pdf", "").Code != 200 {
		t.Error("lost last good PDF")
	}
	fail.Store(false)
	contact.Store(true)
	cfg.Contact = true
	cfg.Sections = []string{"contact"}
	r, err = cv.NewReader(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Refresh(t.Context()); err != nil || !strings.Contains(request("GET", "/cv", "").Body.String(), "private@example.test") {
		t.Errorf("contact opt-in: %v", err)
	}
}

func TestOriginAndCancellation(t *testing.T) {
	t.Parallel()
	dst := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("followed redirect") }))
	defer dst.Close()
	src := httptest.NewServer(http.RedirectHandler(dst.URL, http.StatusFound))
	defer src.Close()
	cfg := testConfig(t, src.URL)
	r, err := cv.NewReader(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Refresh(t.Context()); err == nil {
		t.Error("accepted redirect")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r.Run(ctx, nil)
	if err := r.Refresh(ctx); err == nil {
		t.Error("expected cancellation")
	}
	cfg.Sections = []string{"contact"}
	if _, err := cv.NewReader(cfg); err == nil {
		t.Error("expected explicit contact opt-in")
	}
}

func TestRunRecoversBeforeFirstInterval(t *testing.T) {
	t.Parallel()
	var ready atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ready.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		switch r.URL.Path {
		case "/v1/cv":
			switch r.URL.Query().Get("lang") {
			case "de":
				_, _ = fmt.Fprint(w, `{"language":"de","schema_version":1,"projects":[]}`)
			case "en":
				_, _ = fmt.Fprint(w, `{"language":"en","schema_version":1,"projects":[]}`)
			default:
				w.WriteHeader(http.StatusBadRequest)
			}
		case "/v1/projects":
			_, _ = fmt.Fprint(w, `{"items":[],"refreshed_at":null}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(upstream.Close)
	cfg := testConfig(t, upstream.URL)
	cfg.PDF = false
	reader, err := cv.NewReader(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		reader.Run(ctx, func(err error) {
			if ready.Swap(true) {
				t.Errorf("retry failed: %v", err)
			}
		})
	}()
	defer func() { cancel(); <-done }()
	poll := time.NewTicker(10 * time.Millisecond)
	defer poll.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatal("no snapshot after upstream recovery")
		case <-poll.C:
			if _, ok := reader.Snapshot("en"); ok && ready.Load() {
				return
			}
		}
	}
}

type observedTransport struct {
	reading chan struct{}
	cause   error
}

func (tr observedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err == nil && resp.Header.Get("X-Stall") == "yes" {
		resp.Body = &observedBody{ReadCloser: resp.Body, reading: tr.reading, cause: tr.cause}
	}
	return resp, err
}

type observedBody struct {
	io.ReadCloser
	reading chan struct{}
	cause   error
}

func (b *observedBody) Read(p []byte) (int, error) {
	if b.reading != nil {
		close(b.reading)
		b.reading = nil
	}
	if b.cause != nil {
		return 0, fmt.Errorf("private details: %w", b.cause)
	}
	return b.ReadCloser.Read(p)
}

func TestRefreshBodyFailure(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		cause   error
		message string
	}{
		{"wrapped cancel", context.Canceled, ""},
		{"wrapped deadline", context.DeadlineExceeded, ""},
		{"cancel", context.Canceled, ""},
		{"deadline", context.DeadlineExceeded, ""},
		{"disconnect", nil, "cv: upstream response read failed"},
		{"empty", nil, "cv: invalid response size"},
		{"oversize", nil, "cv: invalid response size"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var fail atomic.Bool
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if fail.Load() {
					switch tc.name {
					case "wrapped cancel", "wrapped deadline":
						w.Header().Set("X-Stall", "yes")
						w.WriteHeader(200)
					case "cancel", "deadline":
						w.Header().Set("Content-Length", "100")
						w.Header().Set("X-Stall", "yes")
						w.WriteHeader(200)
						if err := http.NewResponseController(w).Flush(); err != nil {
							t.Error(err)
							return
						}
						<-r.Context().Done()
					case "disconnect":
						w.Header().Set("Content-Length", "100")
						_, _ = io.WriteString(w, "private details")
					case "oversize":
						_, _ = io.WriteString(w, strings.Repeat("x", 16<<20+1))
					case "empty":
						w.WriteHeader(200)
					}
					return
				}
				switch r.URL.Path {
				case "/v1/cv":
					lang := "de"
					if r.URL.Query().Get("lang") == "en" {
						lang = "en"
					}
					_, _ = fmt.Fprintf(w, `{"language":%q,"schema_version":1,"projects":[]}`, lang)
				case "/v1/projects":
					_, _ = io.WriteString(w, `{"items":[],"refreshed_at":null}`)
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(upstream.Close)
			cfg := testConfig(t, upstream.URL)
			cfg.PDF = false
			reader, err := cv.NewReader(cfg)
			if err != nil {
				t.Fatal(err)
			}
			reading := make(chan struct{})
			tr := observedTransport{reading: reading}
			if strings.HasPrefix(tc.name, "wrapped") {
				tr.cause = tc.cause
			}
			cv.SetTestTransport(reader, tr)
			if err := reader.Refresh(t.Context()); err != nil {
				t.Fatal(err)
			}
			before, ok := reader.Snapshot("de")
			if !ok {
				t.Fatal("missing initial snapshot")
			}
			fail.Store(true)
			ctx := t.Context()
			var cancel context.CancelFunc
			if tc.cause != nil && tr.cause == nil {
				ctx, cancel = context.WithTimeout(ctx, time.Second)
				defer cancel()
			}
			result := make(chan error, 1)
			go func() { result <- reader.Refresh(ctx) }()
			if cancel != nil {
				select {
				case <-reading:
					if ctx.Err() != nil {
						t.Fatal("deadline before body read")
					}
					if errors.Is(tc.cause, context.Canceled) {
						cancel()
					}
				case err := <-result:
					t.Fatalf("returned before body read: %v", err)
				}
			}
			err = <-result
			if tc.cause != nil {
				if tr.cause != nil && ctx.Err() != nil {
					t.Fatal(ctx.Err())
				}
				if !errors.Is(err, tc.cause) || err.Error() != "/cv?lang=de: "+tc.cause.Error() {
					t.Errorf("want %v, got %v", tc.cause, err)
				}
			} else if err == nil || err.Error() != "/cv?lang=de: "+tc.message {
				t.Errorf("want %q, got %v", tc.message, err)
			}
			after, ok := reader.Snapshot("de")
			if !ok || !reflect.DeepEqual(before, after) {
				t.Error("failed refresh changed snapshot")
			}
			fail.Store(false)
			if err := reader.Refresh(t.Context()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestReaderTechnologyJoins(t *testing.T) {
	t.Parallel()
	store, err := document.Load("data")
	if err != nil {
		t.Fatal(err)
	}
	handler, err := httpserver.New(httpserver.Options{API: document.NewHandlers(store, nil), Verify: func(s string) bool { return s == "fixture" }})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	cfg := testConfig(t, server.URL)
	cfg.PDF = false
	cfg.SkillLevels = nil
	reader, err := cv.NewReader(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, enrich := range []model.Enrichment{nil, {store.Pair()["en"].Projects[0].GithubRepo: github.Info{Languages: []github.Language{{Name: "Go", Bytes: 100}}}}} {
		if err := store.Enrich(enrich); err != nil {
			t.Fatal(err)
		}
		if err := reader.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
		for _, lang := range []string{"de", "en"} {
			s, ok := reader.Snapshot(lang)
			if !ok || s.CV.Technologies == nil || !reflect.DeepEqual(s.CV.Projects, s.Projects.Items) {
				t.Fatalf("%s snapshots disagree", lang)
			}
			ids := map[string]bool{}
			for _, item := range *s.CV.Technologies {
				ids[item.Id] = true
			}
			for _, p := range s.Projects.Items {
				if p.TechnologyIds == nil || len(*p.TechnologyIds) != len(p.Technologies) {
					t.Fatal("incomplete project")
				}
				for _, id := range *p.TechnologyIds {
					if !ids[id] {
						t.Fatalf("missing technology %s", id)
					}
				}
			}
			var legacy struct {
				Projects []struct {
					Technologies []string `json:"technologies"`
				} `json:"projects"`
			}
			d, _ := store.Get(lang)
			if err := json.Unmarshal(d.Body, &legacy); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(legacy.Projects[0].Technologies, []string{"Go", "Typst"}) {
				t.Error("legacy labels changed")
			}
		}
	}
	var old cv.CV
	if err := json.Unmarshal([]byte(`{"schema_version":1,"language":"en","projects":[{"technologies":["Go"]}]}`), &old); err != nil || old.Technologies != nil || old.Projects[0].TechnologyIds != nil || old.Projects[0].Technologies[0] != "Go" {
		t.Fatalf("legacy input: %v", err)
	}
}
