// SPDX-License-Identifier: Apache-2.0

package httpserver_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/ostendorf-cloud/cv/internal/api/gen"
	"github.com/ostendorf-cloud/cv/internal/httpserver"
	"github.com/ostendorf-cloud/cv/internal/metrics"
)

func TestGetCv(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)

	tests := []struct {
		name     string
		target   string
		wantLang string
	}{
		{name: "english", target: "/v1/cv?lang=en", wantLang: "en"},
		{name: "german", target: "/v1/cv?lang=de", wantLang: "de"},
		{name: "the default is german", target: "/v1/cv", wantLang: "de"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := f.do(http.MethodGet, tc.target, nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
			}
			want, _ := f.store.Get(tc.wantLang)
			if !bytes.Equal(rec.Body.Bytes(), want.Body) {
				t.Errorf("the body is not the document of %s", tc.wantLang)
			}
			if got := rec.Header().Get("Content-Type"); got != "application/json" {
				t.Errorf("Content-Type = %q", got)
			}
			if got := rec.Header().Get("ETag"); got != want.ETag {
				t.Errorf("ETag = %q, want %q", got, want.ETag)
			}
			if got := rec.Header().Get("X-Request-ID"); got != "generated-id" {
				t.Errorf("X-Request-ID = %q", got)
			}
		})
	}
}

func TestGetCvETag(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)
	de, _ := f.store.Get("de")
	en, _ := f.store.Get("en")

	tests := []struct {
		name        string
		target      string
		ifNoneMatch string
		wantStatus  int
	}{
		{name: "the same tag", target: "/v1/cv?lang=en", ifNoneMatch: en.ETag, wantStatus: http.StatusNotModified},
		{name: "a weak copy of the tag", target: "/v1/cv?lang=en", ifNoneMatch: "W/" + en.ETag, wantStatus: http.StatusNotModified},
		{name: "a list with the tag", target: "/v1/cv?lang=en", ifNoneMatch: `"other", ` + en.ETag, wantStatus: http.StatusNotModified},
		{name: "any tag", target: "/v1/cv?lang=en", ifNoneMatch: "*", wantStatus: http.StatusNotModified},
		{name: "the tag of the other language", target: "/v1/cv?lang=en", ifNoneMatch: de.ETag, wantStatus: http.StatusOK},
		{name: "another tag", target: "/v1/cv?lang=en", ifNoneMatch: `"nope"`, wantStatus: http.StatusOK},
		{name: "the default language", target: "/v1/cv", ifNoneMatch: de.ETag, wantStatus: http.StatusNotModified},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := f.do(http.MethodGet, tc.target, http.Header{"If-None-Match": {tc.ifNoneMatch}})
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if tc.wantStatus == http.StatusNotModified {
				if rec.Body.Len() != 0 {
					t.Errorf("a 304 has a body of %d bytes", rec.Body.Len())
				}
				if rec.Header().Get("ETag") == "" {
					t.Error("a 304 has no ETag")
				}
			}
		})
	}
}

func TestGetCvInvalidRequests(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)

	tests := []struct {
		name     string
		target   string
		wantCode gen.ErrorCode
	}{
		{name: "an empty language", target: "/v1/cv?lang=", wantCode: gen.InvalidLanguage},
		{name: "an unknown language", target: "/v1/cv?lang=fr", wantCode: gen.InvalidLanguage},
		{name: "a language in capitals", target: "/v1/cv?lang=EN", wantCode: gen.InvalidLanguage},
		{name: "a language with a path in it", target: "/v1/cv?lang=../../etc", wantCode: gen.InvalidLanguage},
		{name: "a repeated language", target: "/v1/cv?lang=de&lang=en", wantCode: gen.InvalidQuery},
		{name: "a repeated language with the same value", target: "/v1/cv?lang=de&lang=de", wantCode: gen.InvalidQuery},
		{name: "an unknown parameter", target: "/v1/cv?lang=de&format=pdf", wantCode: gen.InvalidQuery},
		{name: "an unknown parameter alone", target: "/v1/cv?x=1", wantCode: gen.InvalidQuery},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := f.do(http.MethodGet, tc.target, nil)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
			}
			p := decodeProblem(t, rec)
			if p.Code != tc.wantCode || p.Status != http.StatusBadRequest {
				t.Errorf("problem = %+v, want the code %s", p, tc.wantCode)
			}
			if strings.Contains(rec.Body.String(), "etc") {
				t.Error("the answer quotes the request")
			}
		})
	}
}

func TestUnknownRoutesAndMethods(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)

	rec := f.do(http.MethodGet, "/v1/nothing", nil)
	if rec.Code != http.StatusNotFound || decodeProblem(t, rec).Code != gen.NotFound {
		t.Errorf("unknown path = %d %s", rec.Code, rec.Body)
	}
	// The public prefix is the business of the proxy, the service does not serve it.
	if rec := f.do(http.MethodGet, "/api/v1/cv", nil); rec.Code != http.StatusNotFound {
		t.Errorf("/api/v1/cv = %d, want 404", rec.Code)
	}

	rec = f.do(http.MethodPost, "/v1/cv", nil)
	if rec.Code != http.StatusMethodNotAllowed || decodeProblem(t, rec).Code != gen.MethodNotAllowed {
		t.Errorf("POST = %d %s", rec.Code, rec.Body)
	}
	if allow := rec.Header().Get("Allow"); !strings.Contains(allow, "GET") {
		t.Errorf("Allow = %q, want GET", allow)
	}
}

func TestRequestID(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)

	tests := []struct {
		name string
		sent string
		want string
	}{
		{name: "a plausible ID is kept", sent: "abc-123_x.y", want: "abc-123_x.y"},
		{name: "none is made", sent: "", want: "generated-id"},
		{name: "a bad character is replaced", sent: "a b\n", want: "generated-id"},
		{name: "a long one is replaced", sent: strings.Repeat("a", 65), want: "generated-id"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			header := http.Header{}
			if tc.sent != "" {
				header["X-Request-Id"] = []string{tc.sent}
			}
			rec := f.do(http.MethodGet, "/v1/cv", header)
			if got := rec.Header().Get("X-Request-ID"); got != tc.want {
				t.Errorf("X-Request-ID = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRequestLog(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)
	f.do(http.MethodGet, "/v1/cv?lang=fr&secret=hunter2", nil)

	lines := f.logs.lines(t)
	if len(lines) != 1 {
		t.Fatalf("%d log lines, want 1: %s", len(lines), f.logs)
	}
	got := lines[0]
	for key, want := range map[string]any{
		"msg": "request", "request_id": "generated-id", "method": "GET", "path": "/v1/cv",
		"route": "GET /v1/cv", "status": float64(400),
	} {
		if got[key] != want {
			t.Errorf("log %s = %v, want %v", key, got[key], want)
		}
	}
	if strings.Contains(f.logs.String(), "hunter2") || strings.Contains(f.logs.String(), "lang=fr") {
		t.Errorf("the log holds the query: %s", f.logs)
	}
	if got["error"] == nil {
		t.Error("the log line has no cause of the error answer")
	}
}

type panicAPI struct{ gen.StrictServerInterface }

func (panicAPI) GetCv(context.Context, gen.GetCvRequestObject) (gen.GetCvResponseObject, error) {
	panic("boom")
}

type errorAPI struct{ gen.StrictServerInterface }

func (errorAPI) GetCv(context.Context, gen.GetCvRequestObject) (gen.GetCvResponseObject, error) {
	return nil, errors.New("secret internal detail")
}

func TestRecoverAndInternalErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		api  gen.StrictServerInterface
	}{
		{name: "a panic", api: panicAPI{}},
		{name: "an error that is no problem", api: errorAPI{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, func(o *httpserver.Options) { o.API = tc.api })
			rec := f.do(http.MethodGet, "/v1/cv", nil)
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d", rec.Code)
			}
			if p := decodeProblem(t, rec); p.Code != gen.Internal {
				t.Errorf("code = %s", p.Code)
			}
			if strings.Contains(rec.Body.String(), "boom") || strings.Contains(rec.Body.String(), "secret internal detail") {
				t.Errorf("the answer leaks the cause: %s", rec.Body)
			}
		})
	}
}

func TestHealth(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)

	for _, path := range []string{"/healthz", "/readyz"} {
		rec := f.do(http.MethodGet, path, nil)
		if rec.Code != http.StatusOK {
			t.Errorf("%s = %d", path, rec.Code)
		}
	}

	f.lifecycle.Begin()
	f.lifecycle.Begin() // A second call does nothing.
	if rec := f.do(http.MethodGet, "/healthz", nil); rec.Code != http.StatusOK {
		t.Errorf("healthz during the shutdown = %d, want 200: the process lives", rec.Code)
	}
	rec := f.do(http.MethodGet, "/readyz", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("readyz during the shutdown = %d, want 503", rec.Code)
	}
	if p := decodeProblem(t, rec); p.Code != gen.Internal || p.Status != http.StatusServiceUnavailable {
		t.Errorf("problem = %+v", p)
	}
}

func TestMetricsServer(t *testing.T) {
	t.Parallel()
	m := metrics.New()
	lc := httpserver.NewLifecycle()
	srv := httpserver.NewMetricsServer("127.0.0.1:0", m, lc)

	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		srv.Handler.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, nil))
		return rec
	}
	for _, path := range []string{"/healthz", "/readyz"} {
		if rec := get(path); rec.Code != http.StatusOK {
			t.Errorf("%s on the metrics port = %d", path, rec.Code)
		}
	}
	rec := get("/metrics")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "cvd_document_requests_total") {
		t.Errorf("/metrics = %d %.200s", rec.Code, rec.Body)
	}
	if rec := get("/v1/cv"); rec.Code != http.StatusNotFound {
		t.Errorf("the API on the metrics port = %d, want 404", rec.Code)
	}
	lc.Begin()
	if rec := get("/readyz"); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("readyz on the metrics port during the shutdown = %d", rec.Code)
	}
}

func TestMetrics(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)
	en, _ := f.store.Get("en")

	f.do(http.MethodGet, "/v1/cv?lang=en", nil)
	f.do(http.MethodGet, "/v1/cv?lang=en", nil)
	f.do(http.MethodGet, "/v1/cv?lang=en", http.Header{"If-None-Match": {en.ETag}})
	f.do(http.MethodGet, "/v1/cv", nil)
	f.do(http.MethodGet, "/v1/cv?lang=fr", nil)
	f.do(http.MethodGet, "/v1/cv/bad/path/with/id/12345", nil)

	reg := f.metrics.Registry()
	families, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, family := range families {
		if family.GetName() != "cvd_document_requests_total" && family.GetName() != "cvd_http_requests_total" {
			continue
		}
		for _, m := range family.GetMetric() {
			key := family.GetName()
			for _, l := range m.GetLabel() {
				key += " " + l.GetName() + "=" + l.GetValue()
			}
			got[key] = m.GetCounter().GetValue()
		}
	}
	want := map[string]float64{
		"cvd_document_requests_total lang=de result=not_modified":        0,
		"cvd_document_requests_total lang=de result=ok":                  1,
		"cvd_document_requests_total lang=en result=not_modified":        1,
		"cvd_document_requests_total lang=en result=ok":                  2,
		"cvd_http_requests_total method=GET route=GET /v1/cv status=200": 3,
		"cvd_http_requests_total method=GET route=GET /v1/cv status=304": 1,
		"cvd_http_requests_total method=GET route=GET /v1/cv status=400": 1,
		"cvd_http_requests_total method=GET route=unmatched status=404":  1,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("metrics mismatch (-want +got):\n%s", diff)
	}
	if n := testutil.CollectAndCount(reg, "cvd_http_request_duration_seconds"); n == 0 {
		t.Error("no duration histogram")
	}
}

func TestBodyIsLimited(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/v1/cv", strings.NewReader(strings.Repeat("x", 4096)))
	req.Header.Set("Authorization", "Bearer fixture")
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 for a body that is too large", rec.Code)
	}
}

func TestNewNeedsAnAPI(t *testing.T) {
	t.Parallel()
	if _, err := httpserver.New(httpserver.Options{}); err == nil {
		t.Error("New accepted options without an API")
	}
}

func TestServerTimeouts(t *testing.T) {
	t.Parallel()
	srv := httpserver.NewServer(":0", http.NotFoundHandler())
	if srv.ReadHeaderTimeout != 10*time.Second || srv.IdleTimeout != 2*time.Minute {
		t.Errorf("timeouts = %s and %s, want 10s and 2m", srv.ReadHeaderTimeout, srv.IdleTimeout)
	}
}

func TestReaderAccess(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)
	for _, path := range []string{"/v1", "/v1/unknown", "/v1/cv", "/v1/cv.pdf", "/v1/projects"} {
		for _, method := range []string{"GET", "HEAD", "POST"} {
			rec := f.do(method, path, http.Header{"Authorization": nil, "If-None-Match": {"*"}})
			if rec.Code != 401 || rec.Header().Get("WWW-Authenticate") != "Bearer" || rec.Header().Get("ETag") != "" || method == "HEAD" && rec.Body.Len() != 0 {
				t.Errorf("%s %s: %d", method, path, rec.Code)
			}
		}
	}
	off := newFixture(t, func(o *httpserver.Options) { o.Verify = nil })
	if rec := off.do("GET", "/v1/cv", nil); rec.Code != 401 || decodeProblem(t, rec).Code != gen.Unauthorized {
		t.Error("expected unauthorized without verifier")
	}
	pdf := newPDFFixture(t, "de")
	for _, path := range []string{"/v1/cv", "/v1/cv.pdf?skill_levels=false"} {
		rec := pdf.do("HEAD", path, nil)
		tag := rec.Header().Get("ETag")
		if rec.Code != 200 || rec.Body.Len() != 0 || tag == "" || rec.Header().Get("Cache-Control") != "private, no-cache" {
			t.Errorf("HEAD %s: %d", path, rec.Code)
		}
		rec = pdf.do("HEAD", path, http.Header{"If-None-Match": {tag}})
		if rec.Code != 304 || rec.Body.Len() != 0 || rec.Header().Get("ETag") != tag {
			t.Errorf("conditional HEAD %s: %d", path, rec.Code)
		}
	}
}

func TestProjectSnapshot(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)
	for _, lang := range []string{"de", "en"} {
		path := "/v1/projects?lang=" + lang
		rec := f.do("GET", path, nil)
		var snapshot gen.ProjectSnapshot
		if err := json.Unmarshal(rec.Body.Bytes(), &snapshot); err != nil || len(snapshot.Items) == 0 || snapshot.RefreshedAt != nil {
			t.Fatalf("pinned %s snapshot: %v, status %d", lang, err, rec.Code)
		}
		var doc gen.Cv
		if err := json.Unmarshal(f.do("GET", "/v1/cv?lang="+lang, nil).Body.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(snapshot.Items, doc.Projects) || snapshot.Items[0].LatestRelease == nil || snapshot.Items[0].Audience == "" {
			t.Error("pinned project metadata missing or different")
		}
		tag := rec.Header().Get("ETag")
		for _, method := range []string{"GET", "HEAD"} {
			matched := f.do(method, path, http.Header{"If-None-Match": {tag}})
			if matched.Code != 304 || matched.Body.Len() != 0 || matched.Header().Get("ETag") != tag {
				t.Errorf("%s %s: %d", method, path, matched.Code)
			}
		}
	}
}

func TestCvSplitETags(t *testing.T) {
	t.Parallel()
	checkSplitETags(t, newFixture(t, nil), "/v1/cv?lang=en")
}

func checkSplitETags(t *testing.T, f fixture, path string) {
	t.Helper()
	first := f.do("GET", path, nil)
	tag := first.Header().Get("ETag")
	if first.Code != 200 || tag == "" {
		t.Fatalf("GET %s: %d, ETag %q", path, first.Code, tag)
	}
	for _, method := range []string{"GET", "HEAD"} {
		t.Run(method, func(t *testing.T) {
			single := f.do(method, path, http.Header{"If-None-Match": {tag}})
			if single.Code != 304 || single.Body.Len() != 0 {
				t.Fatal("expected 304 for single tag")
			}
			for _, match := range []string{tag, "W/" + tag} {
				rec := f.do(method, path, http.Header{"If-None-Match": {`"miss"`, match}})
				if rec.Code != 304 || rec.Body.Len() != 0 {
					t.Errorf("split match %s: status %d, body length %d", match, rec.Code, rec.Body.Len())
					continue
				}
				for _, key := range []string{"ETag", "Cache-Control", "Vary"} {
					if got, want := rec.Header().Get(key), single.Header().Get(key); got != want || got == "" {
						t.Errorf("%s = %q, want %q", key, got, want)
					}
				}
			}
			miss := f.do(method, path, http.Header{"If-None-Match": {`"miss"`, `"other"`}})
			if miss.Code != 200 || (miss.Body.Len() == 0) != (method == "HEAD") {
				t.Errorf("two misses: %d, body length %d", miss.Code, miss.Body.Len())
			}
			denied := f.do(method, path, http.Header{"Authorization": nil, "If-None-Match": {`"miss"`, tag}})
			if denied.Code != 401 || denied.Header().Get("WWW-Authenticate") != "Bearer" || method == "HEAD" && denied.Body.Len() != 0 {
				t.Errorf("unauthorized: %d", denied.Code)
			}
		})
	}
}
