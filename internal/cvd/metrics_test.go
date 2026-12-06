package cvd

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// allowedLabels is the closed set of label names the cv_ metrics may carry,
// each with the values it may take. It is written out here on purpose: a new
// label or value must be added to this list in the same change.
var allowedLabels = map[string][]string{
	"format": {"json", "pdf"},
	"lang":   {"de", "en", "other"},
	"result": {"served", "not_modified", "unavailable", "ok", "error"},
}

var (
	sampleLine = regexp.MustCompile(`^(cv_[a-z_]+)\{([^}]*)\} (\S+)$`)
	labelPair  = regexp.MustCompile(`([a-z_]+)="([^"]*)"`)
)

// scrape reads /metrics of the metrics handler and returns every cv_ sample,
// keyed by its name and labels as the exposition writes them.
func scrape(t *testing.T, app *App) map[string]float64 {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil)
	rec := httptest.NewRecorder()
	app.MetricsHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /metrics status = %d, want 200", rec.Code)
	}
	out := map[string]float64{}
	for _, line := range strings.Split(rec.Body.String(), "\n") {
		m := sampleLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		v, err := strconv.ParseFloat(m[3], 64)
		if err != nil {
			t.Fatalf("sample %q has no number: %v", line, err)
		}
		out[m[1]+"{"+m[2]+"}"] = v
	}
	return out
}

func docSeries(format, lang, result string) string {
	return `cv_documents_served_total{format="` + format + `",lang="` + lang + `",result="` + result + `"}`
}

func lookupSeries(result string) string {
	return `cv_github_lookups_total{result="` + result + `"}`
}

// request is one call of a metrics test. revalidate sends the ETag of the
// previous answer as If-None-Match.
type request struct {
	method     string
	target     string
	revalidate bool
}

func TestDocumentMetrics(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		app      func(t *testing.T) *App
		requests []request
		want     map[string]float64
	}{
		{
			name:     "json german",
			app:      loaded,
			requests: []request{{http.MethodGet, "/api/v1/cv?lang=de", false}},
			want:     map[string]float64{docSeries("json", "de", "served"): 1},
		},
		{
			name:     "json english",
			app:      loaded,
			requests: []request{{http.MethodGet, "/api/v1/cv?lang=en", false}},
			want:     map[string]float64{docSeries("json", "en", "served"): 1},
		},
		{
			name:     "json default language",
			app:      loaded,
			requests: []request{{http.MethodGet, "/api/v1/cv", false}},
			want:     map[string]float64{docSeries("json", "en", "served"): 1},
		},
		{
			name:     "json head",
			app:      loaded,
			requests: []request{{http.MethodHead, "/api/v1/cv?lang=de", false}},
			want:     map[string]float64{docSeries("json", "de", "served"): 1},
		},
		{
			name: "json not modified",
			app:  loaded,
			requests: []request{
				{http.MethodGet, "/api/v1/cv?lang=de", false},
				{http.MethodGet, "/api/v1/cv?lang=de", true},
			},
			want: map[string]float64{
				docSeries("json", "de", "served"):       1,
				docSeries("json", "de", "not_modified"): 1,
			},
		},
		{
			name:     "json before load",
			app:      func(*testing.T) *App { return New(discardLogger()) },
			requests: []request{{http.MethodGet, "/api/v1/cv?lang=de", false}},
			want:     map[string]float64{docSeries("json", "de", "unavailable"): 1},
		},
		{
			name:     "json unknown language",
			app:      loaded,
			requests: []request{{http.MethodGet, "/api/v1/cv?lang=zz", false}},
			want:     map[string]float64{docSeries("json", "other", "unavailable"): 1},
		},
		{
			name: "json unknown languages share one series",
			app:  loaded,
			requests: []request{
				{http.MethodGet, "/api/v1/cv?lang=zz", false},
				{http.MethodGet, "/api/v1/cv?lang=DE", false},
				{http.MethodGet, "/api/v1/cv?lang=%00", false},
			},
			want: map[string]float64{docSeries("json", "other", "unavailable"): 3},
		},
		{
			name:     "pdf german",
			app:      func(t *testing.T) *App { return withPDFs(t, "de", "en") },
			requests: []request{{http.MethodGet, "/api/v1/cv.pdf?lang=de", false}},
			want:     map[string]float64{docSeries("pdf", "de", "served"): 1},
		},
		{
			name:     "pdf english",
			app:      func(t *testing.T) *App { return withPDFs(t, "de", "en") },
			requests: []request{{http.MethodGet, "/api/v1/cv.pdf?lang=en", false}},
			want:     map[string]float64{docSeries("pdf", "en", "served"): 1},
		},
		{
			name: "pdf not modified",
			app:  func(t *testing.T) *App { return withPDFs(t, "de", "en") },
			requests: []request{
				{http.MethodGet, "/api/v1/cv.pdf?lang=en", false},
				{http.MethodGet, "/api/v1/cv.pdf?lang=en", true},
			},
			want: map[string]float64{
				docSeries("pdf", "en", "served"):       1,
				docSeries("pdf", "en", "not_modified"): 1,
			},
		},
		{
			name:     "pdf language without a file",
			app:      func(t *testing.T) *App { return withPDFs(t, "de") },
			requests: []request{{http.MethodGet, "/api/v1/cv.pdf?lang=en", false}},
			want:     map[string]float64{docSeries("pdf", "en", "unavailable"): 1},
		},
		{
			name:     "pdf without any file",
			app:      loaded,
			requests: []request{{http.MethodGet, "/api/v1/cv.pdf?lang=de", false}},
			want:     map[string]float64{docSeries("pdf", "de", "unavailable"): 1},
		},
		{
			name:     "pdf unknown language",
			app:      func(t *testing.T) *App { return withPDFs(t, "de", "en") },
			requests: []request{{http.MethodGet, "/api/v1/cv.pdf?lang=zz", false}},
			want:     map[string]float64{docSeries("pdf", "other", "unavailable"): 1},
		},
		{
			name: "refused requests are not counted",
			app:  loaded,
			requests: []request{
				{http.MethodPost, "/api/v1/cv?lang=de", false},
				{http.MethodDelete, "/api/v1/cv.pdf?lang=de", false},
				{http.MethodGet, "/api/v1/cv?lang=de&lang=en", false},
				{http.MethodGet, "/api/v1/cv?lang=%zz", false},
				{http.MethodGet, "/api/v1/cv.pdf?lang=de&lang=en", false},
				{http.MethodGet, "/other", false},
			},
			want: map[string]float64{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			app := tt.app(t)
			etag := ""
			for _, r := range tt.requests {
				header := http.Header{}
				if r.revalidate {
					header.Set("If-None-Match", etag)
				}
				rec := get(t, app, r.method, r.target, header)
				etag = rec.Header().Get("ETag")
			}

			got := scrape(t, app)
			if !maps.Equal(got, tt.want) {
				t.Errorf("cv_ samples = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGitHubLookupMetrics(t *testing.T) {
	t.Parallel()

	t.Run("ok and error", func(t *testing.T) {
		t.Parallel()

		// example/alpha exists, example/beta does not.
		_, srv := newFakeGitHub(t)
		app := githubApp(t, srv, "", discardLogger())
		app.Refresh(t.Context())

		want := map[string]float64{lookupSeries("ok"): 1, lookupSeries("error"): 1}
		if got := scrape(t, app); !maps.Equal(got, want) {
			t.Errorf("cv_ samples = %v, want %v", got, want)
		}
	})

	t.Run("an outage counts errors only", func(t *testing.T) {
		t.Parallel()

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "boom", http.StatusInternalServerError)
		}))
		t.Cleanup(srv.Close)
		app := githubApp(t, srv, "", discardLogger())
		app.Refresh(t.Context())

		got := scrape(t, app)
		if got[lookupSeries("ok")] != 0 || got[lookupSeries("error")] == 0 {
			t.Errorf("cv_ samples = %v, want errors and no ok", got)
		}
	})

	t.Run("each refresh looks up again", func(t *testing.T) {
		t.Parallel()

		_, srv := newFakeGitHub(t)
		app := githubApp(t, srv, "", discardLogger())
		app.Refresh(t.Context())
		app.Refresh(t.Context())

		want := map[string]float64{lookupSeries("ok"): 2, lookupSeries("error"): 2}
		if got := scrape(t, app); !maps.Equal(got, want) {
			t.Errorf("cv_ samples = %v, want %v", got, want)
		}
	})

	t.Run("no lookup without a source", func(t *testing.T) {
		t.Parallel()

		app := loaded(t)
		app.Refresh(t.Context())

		if got := scrape(t, app); len(got) != 0 {
			t.Errorf("cv_ samples = %v, want none", got)
		}
	})
}

// TestMetricLabelsStayInsideTheEnum drives every route and every outcome,
// then checks that no exported cv_ series carries a label name or a label
// value outside allowedLabels.
func TestMetricLabelsStayInsideTheEnum(t *testing.T) {
	t.Parallel()

	_, srv := newFakeGitHub(t)
	app := githubApp(t, srv, "", discardLogger())
	if _, err := app.LoadPDFs(pdfDir(t, "de")); err != nil {
		t.Fatal(err)
	}
	app.Refresh(t.Context())
	for _, target := range []string{
		"/api/v1/cv?lang=de", "/api/v1/cv?lang=en", "/api/v1/cv?lang=zz",
		"/api/v1/cv.pdf?lang=de", "/api/v1/cv.pdf?lang=en", "/api/v1/cv.pdf?lang=zz",
	} {
		rec := get(t, app, http.MethodGet, target, nil)
		get(t, app, http.MethodGet, target, http.Header{"If-None-Match": {rec.Header().Get("ETag")}})
	}

	exposition := scrape(t, app)
	if len(exposition) == 0 {
		t.Fatal("no cv_ series exported")
	}
	for series := range exposition {
		m := sampleLine.FindStringSubmatch(series + " 0")
		for _, pair := range labelPair.FindAllStringSubmatch(m[2], -1) {
			name, value := pair[1], pair[2]
			values, ok := allowedLabels[name]
			if !ok {
				t.Errorf("series %s has the label %q, which is not in the allowed enum names", series, name)
				continue
			}
			if !slices.Contains(values, value) {
				t.Errorf("series %s has %s=%q, which is not an allowed value", series, name, value)
			}
		}
	}
}
