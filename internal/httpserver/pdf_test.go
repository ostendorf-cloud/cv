// SPDX-License-Identifier: Apache-2.0

package httpserver_test

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/ostendorf-cloud/cv/internal/api/gen"
)

// pdfBody is a stand-in for a rendered PDF. The handler never reads inside a PDF.
func pdfBody(lang string) []byte { return []byte("%PDF-1.7\n" + lang + "\n%%EOF\n") }

// newPDFFixture is newFixture with the PDFs of the languages in have.
func newPDFFixture(t *testing.T, have ...string) fixture {
	t.Helper()
	f := newFixture(t, nil)
	dir := t.TempDir()
	for _, lang := range have {
		if err := os.WriteFile(filepath.Join(dir, "cv."+lang+".pdf"), pdfBody(lang), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.store.LoadPDFs(dir); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestGetCvPdf(t *testing.T) {
	t.Parallel()
	f := newPDFFixture(t, "de", "en")

	tests := []struct {
		name     string
		target   string
		wantLang string
	}{
		{name: "english", target: "/v1/cv.pdf?lang=en", wantLang: "en"},
		{name: "german", target: "/v1/cv.pdf?lang=de", wantLang: "de"},
		{name: "the default is german", target: "/v1/cv.pdf", wantLang: "de"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := f.do(http.MethodGet, tc.target, nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
			}
			if !bytes.Equal(rec.Body.Bytes(), pdfBody(tc.wantLang)) {
				t.Errorf("the body is not the PDF of %s", tc.wantLang)
			}
			want, _ := f.store.GetPDF(tc.wantLang)
			headers := map[string]string{
				"Content-Type":        "application/pdf",
				"ETag":                want.ETag,
				"Cache-Control":       "private, no-cache",
				"Content-Disposition": `inline; filename="cv.` + tc.wantLang + `.pdf"`,
			}
			for k, v := range headers {
				if got := rec.Header().Get(k); got != v {
					t.Errorf("%s = %q, want %q", k, got, v)
				}
			}
			if got, want := rec.Header().Get("Content-Length"), strconv.Itoa(len(pdfBody(tc.wantLang))); got != want {
				t.Errorf("Content-Length = %q, want %q", got, want)
			}
		})
	}
}

func TestGetCvPdfConditionalRequest(t *testing.T) {
	t.Parallel()
	f := newPDFFixture(t, "de", "en")
	en, _ := f.store.GetPDF("en")

	tests := []struct {
		name   string
		header string
		want   int
	}{
		{name: "the tag matches", header: en.ETag, want: http.StatusNotModified},
		{name: "a list holds the tag", header: `"other", ` + en.ETag, want: http.StatusNotModified},
		{name: "the star matches", header: "*", want: http.StatusNotModified},
		{name: "a weak copy matches", header: "W/" + en.ETag, want: http.StatusNotModified},
		{name: "another tag", header: `"other"`, want: http.StatusOK},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := f.do(http.MethodGet, "/v1/cv.pdf?lang=en", http.Header{"If-None-Match": {tc.header}})
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
			if got := rec.Header().Get("ETag"); got != en.ETag {
				t.Errorf("ETag = %q, want %q", got, en.ETag)
			}
			if tc.want == http.StatusNotModified && rec.Body.Len() != 0 {
				t.Errorf("a 304 has a body of %d bytes", rec.Body.Len())
			}
		})
	}

	de, _ := f.store.GetPDF("de")
	if rec := f.do(http.MethodGet, "/v1/cv.pdf?lang=en", http.Header{"If-None-Match": {de.ETag}}); rec.Code != http.StatusOK {
		t.Errorf("the tag of the other language: status = %d, want 200", rec.Code)
	}
}

// The contract declares HEAD for neither route, so the PDF route answers it as the JSON route does.
func TestHeadCvPdf(t *testing.T) {
	t.Parallel()
	f := newPDFFixture(t, "de", "en")

	pdf := f.do(http.MethodHead, "/v1/cv.pdf?lang=en", nil)
	json := f.do(http.MethodHead, "/v1/cv?lang=en", nil)
	if pdf.Code != json.Code {
		t.Errorf("HEAD of the PDF route = %d, HEAD of the JSON route = %d, want the same", pdf.Code, json.Code)
	}
}

func TestGetCvPdfInvalidRequests(t *testing.T) {
	t.Parallel()
	f := newPDFFixture(t, "de", "en")

	tests := []struct {
		name     string
		target   string
		wantCode gen.ErrorCode
	}{
		{name: "an empty language", target: "/v1/cv.pdf?lang=", wantCode: gen.InvalidLanguage},
		{name: "an unknown language", target: "/v1/cv.pdf?lang=fr", wantCode: gen.InvalidLanguage},
		{name: "a language in capitals", target: "/v1/cv.pdf?lang=EN", wantCode: gen.InvalidLanguage},
		{name: "a repeated language", target: "/v1/cv.pdf?lang=de&lang=en", wantCode: gen.InvalidQuery},
		{name: "malformed contact", target: "/v1/cv.pdf?contact=%zz", wantCode: gen.InvalidQuery},
		{name: "numeric levels", target: "/v1/cv.pdf?skill_levels=1", wantCode: gen.InvalidQuery},
		{name: "repeated contact", target: "/v1/cv.pdf?contact=true&contact=false", wantCode: gen.InvalidQuery},
		{name: "an unknown parameter", target: "/v1/cv.pdf?lang=de&format=json", wantCode: gen.InvalidQuery},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := f.do(http.MethodGet, tc.target, nil)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
			}
			if p := decodeProblem(t, rec); p.Code != tc.wantCode {
				t.Errorf("code = %s, want %s", p.Code, tc.wantCode)
			}
		})
	}
}

func TestCvPdfWrongMethod(t *testing.T) {
	t.Parallel()
	f := newPDFFixture(t, "de", "en")

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		rec := f.do(method, "/v1/cv.pdf", nil)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s: status = %d, want 405", method, rec.Code)
		}
		if p := decodeProblem(t, rec); p.Code != gen.MethodNotAllowed {
			t.Errorf("%s: code = %s", method, p.Code)
		}
		if got := rec.Header().Get("Allow"); got == "" {
			t.Errorf("%s: no Allow header", method)
		}
	}
}

func TestCvPdfUnavailable(t *testing.T) {
	t.Parallel()
	f := newPDFFixture(t, "en")

	// The language without a file answers 503 with its own code, the other one works.
	rec := f.do(http.MethodGet, "/v1/cv.pdf?lang=de", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503, body %s", rec.Code, rec.Body)
	}
	p := decodeProblem(t, rec)
	if p.Code != gen.PdfUnavailable || p.Status != http.StatusServiceUnavailable {
		t.Errorf("problem = %+v, want pdf_unavailable and 503", p)
	}
	if rec := f.do(http.MethodGet, "/v1/cv.pdf?lang=en", nil); rec.Code != http.StatusOK {
		t.Errorf("the language with a file: status = %d", rec.Code)
	}
	// A request with a matching tag cannot match a PDF that is not there.
	if rec := f.do(http.MethodGet, "/v1/cv.pdf?lang=de", http.Header{"If-None-Match": {"*"}}); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("If-None-Match *: status = %d, want 503", rec.Code)
	}
	// The other routes still work.
	for _, target := range []string{"/v1/cv?lang=de", "/healthz", "/readyz"} {
		if rec := f.do(http.MethodGet, target, nil); rec.Code != http.StatusOK {
			t.Errorf("%s: status = %d, want 200", target, rec.Code)
		}
	}
}

func TestCvPdfWithoutAnyFile(t *testing.T) {
	t.Parallel()
	f := newPDFFixture(t)

	for _, target := range []string{"/v1/cv.pdf", "/v1/cv.pdf?lang=en"} {
		rec := f.do(http.MethodGet, target, nil)
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: status = %d, want 503", target, rec.Code)
		}
	}
	// A store that never called LoadPDFs answers the same.
	bare := newFixture(t, nil)
	if rec := bare.do(http.MethodGet, "/v1/cv.pdf", nil); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("without LoadPDFs: status = %d, want 503", rec.Code)
	}
}

func TestPDFMetrics(t *testing.T) {
	t.Parallel()
	f := newPDFFixture(t, "en")
	en, _ := f.store.GetPDF("en")

	f.do(http.MethodGet, "/v1/cv.pdf?lang=en", nil)
	f.do(http.MethodGet, "/v1/cv.pdf?lang=en", http.Header{"If-None-Match": {en.ETag}})
	f.do(http.MethodGet, "/v1/cv.pdf?lang=de", nil)
	f.do(http.MethodGet, "/v1/cv.pdf?lang=fr", nil)

	families, err := f.metrics.Registry().Gather()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, family := range families {
		if family.GetName() != "cvd_pdf_requests_total" {
			continue
		}
		for _, m := range family.GetMetric() {
			key := ""
			for _, l := range m.GetLabel() {
				key += l.GetName() + "=" + l.GetValue() + " "
			}
			got[key] = m.GetCounter().GetValue()
		}
	}
	want := map[string]float64{
		"lang=de result=not_modified ": 0, "lang=de result=ok ": 0, "lang=de result=unavailable ": 1,
		"lang=en result=not_modified ": 1, "lang=en result=ok ": 1, "lang=en result=unavailable ": 0,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("metrics mismatch (-want +got):\n%s", diff)
	}
	if n := testutil.CollectAndCount(f.metrics.Registry(), "cvd_http_requests_total"); n == 0 {
		t.Error("no request metric")
	}
}

func TestPdfSplitETags(t *testing.T) {
	t.Parallel()
	checkSplitETags(t, newPDFFixture(t, "en"), "/v1/cv.pdf?lang=en")
}
