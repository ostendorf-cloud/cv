// SPDX-License-Identifier: Apache-2.0

package cv

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

// pdfPages is the page budget of the CV in every variant. More pages mean that the layout or the
// data grew, fewer that something is missing.
const pdfPages = 2

var pagesLine = regexp.MustCompile(`(?m)^Pages:\s+(\d+)\s*$`)

// TestRealDataFitsThePageBudget compiles the real data files with the real typst and the real
// portrait in every variant that cvd serves. Each fills two A4 pages, the second one starts with the
// education, and every date, title and skill is in the text layer.
func TestRealDataFitsThePageBudget(t *testing.T) {
	t.Parallel()

	typst := realTool(t, "typst")
	pdfinfo := realTool(t, "pdfinfo")
	de, en, err := LoadPair(filepath.Join("..", "..", "data", "cv.de.yaml"), filepath.Join("..", "..", "data", "cv.en.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	photo, err := LoadPhoto(filepath.Join("..", "..", "assets", "portrait.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	docs := map[string]Document{"de": de, "en": en}
	for _, lang := range Languages {
		for variant, omit := range map[string]bool{"full": false, "redacted": true} {
			for name, skillLevels := range map[string]bool{"without skill levels": false, "with skill levels": true} {
				t.Run(lang+" "+variant+" "+name, func(t *testing.T) {
					t.Parallel()

					opts := TypstOptions{Now: time.Now().UTC(), Photo: true, OmitContact: omit, SkillLevels: skillLevels}
					source, err := RenderTypst(docs[lang], lang, opts)
					if err != nil {
						t.Fatal(err)
					}
					ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
					defer cancel()
					pdf, err := CompilePDF(ctx, typst, source, photo)
					if err != nil {
						t.Fatal(err)
					}
					path := filepath.Join(t.TempDir(), PDFFileName(lang))
					if err := os.WriteFile(path, pdf, 0o600); err != nil {
						t.Fatal(err)
					}
					out, err := exec.CommandContext(ctx, pdfinfo, path).Output() //nolint:gosec // A tool that realTool found.
					if err != nil {
						t.Fatalf("pdfinfo: %v", err)
					}
					if !regexp.MustCompile(`(?m)^Tagged:\s+yes`).Match(out) {
						t.Error("PDF is not tagged")
					}
					links, err := exec.CommandContext(ctx, pdfinfo, "-url", path).Output() //nolint:gosec // A tool that realTool found.
					if err != nil {
						t.Fatal(err)
					}
					text, err := exec.CommandContext(ctx, realTool(t, "pdftotext"), path, "-").Output() //nolint:gosec // A tool that realTool found.
					if err != nil {
						t.Fatal(err)
					}
					email := []byte(docs[lang].Contact.Email)
					if bytes.Contains(text, email) == omit || bytes.Contains(links, []byte("mailto:")) == omit || bytes.Contains(out, email) {
						t.Error("unexpected contact data in text, annotations or metadata")
					}
					m := pagesLine.FindSubmatch(out)
					if m == nil {
						t.Fatalf("pdfinfo names no page count:\n%s", out)
					}
					pages, err := strconv.Atoi(string(m[1]))
					if err != nil {
						t.Fatal(err)
					}
					if pages != pdfPages {
						t.Errorf("%s has %d pages, want %d", PDFFileName(lang), pages, pdfPages)
					}
					if !regexp.MustCompile(`(?m)^Page size:.*\(A4\)`).Match(out) {
						t.Errorf("the pages are not A4:\n%s", out)
					}
					checkPageText(t, path, docs[lang], lang, opts)
				})
			}
		}
	}
}

// checkPageText compares the text layer of the PDF at path with what buildPDFData lays out for doc.
func checkPageText(t *testing.T, path string, doc Document, lang string, opts TypstOptions) {
	t.Helper()

	page := func(n string, flags ...string) string {
		args := append([]string{"-enc", "UTF-8", "-f", n, "-l", n}, flags...)
		out, err := exec.CommandContext(t.Context(), realTool(t, "pdftotext"), append(args, path, "-")...).Output() //nolint:gosec // A tool that realTool found.
		if err != nil {
			t.Fatalf("pdftotext: %v", err)
		}
		return string(out)
	}
	second := strings.TrimSpace(page("2"))
	if !strings.HasPrefix(second, pdfLabels[lang].Education+"\n") {
		t.Errorf("page two does not start with the education:\n%s", second)
	}

	data, err := buildPDFData(doc, pdfLabels[lang], opts)
	if err != nil {
		t.Fatal(err)
	}
	// -layout keeps a printed line on one line, so a wrapped date is not found.
	lines := page("1", "-layout") + page("2", "-layout")
	for _, section := range slices.Concat(data.Before, data.After) {
		for _, item := range section.Items {
			if !regexp.MustCompile(`(?m)^ *` + regexp.QuoteMeta(item.Dates) + ` +` + regexp.QuoteMeta(item.Title)).MatchString(lines) {
				t.Errorf("no line starts with %q and %q", item.Dates, item.Title)
			}
		}
	}
	// pdftotext joins a word that breaks at its hyphen and drops the hyphen.
	plain := func(s string) string { return strings.ReplaceAll(noSpace(s), "-", "") }
	bare := plain(second)
	for _, category := range data.Skills {
		for _, group := range category.Groups {
			for _, skill := range group.Skills {
				if !strings.Contains(bare, plain(skill)) {
					t.Errorf("page two lacks the skill %q", skill)
				}
			}
			if !strings.Contains(second, group.Label) {
				t.Errorf("page two lacks the label %q", group.Label)
			}
		}
	}
}

// TestRealDataPDFRows pins what the PDF layout of the real data groups and orders.
func TestRealDataPDFRows(t *testing.T) {
	t.Parallel()

	de, en, err := LoadPair(filepath.Join("..", "..", "data", "cv.de.yaml"), filepath.Join("..", "..", "data", "cv.en.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	docs := map[string]Document{"de": de, "en": en}
	wantDates := map[string][][]string{
		"de": {
			{"seit März 2026", "seit Juni 2023", "Juli 2023 – Feb. 2026", "März 2023 – Juli 2023", "Okt. 2022 – Feb. 2023", "Sept. 2021 – Sept. 2022"},
			{"seit 2026", "2026", "2026", "2026", "2023 – 2026", "2024 – 2025", "2025"},
			{"März 2024 – Feb. 2026", "Sept. 2020 – Feb. 2024", "Juni 2020"},
			{"Dez. 2025", "Aug. 2022", "Dez. 2024", "2021 – 2024", "Jan. 2019"},
			{"seit Dez. 2025", "Mai 2023 – Feb. 2026", "Mai 2021 – Feb. 2026", "Dez. 2021 – Dez. 2023", "seit Jan. 2013"},
		},
		"en": {
			{"since March 2026", "since June 2023", "July 2023 – Feb 2026", "March 2023 – July 2023", "Oct 2022 – Feb 2023", "Sep 2021 – Sep 2022"},
			{"since 2026", "2026", "2026", "2026", "2023 – 2026", "2024 – 2025", "2025"},
			{"March 2024 – Feb 2026", "Sep 2020 – Feb 2024", "June 2020"},
			{"Dec 2025", "Aug 2022", "Dec 2024", "2021 – 2024", "Jan 2019"},
			{"since Dec 2025", "May 2023 – Feb 2026", "May 2021 – Feb 2026", "Dec 2021 – Dec 2023", "since Jan 2013"},
		},
	}
	for lang, doc := range docs {
		t.Run(lang, func(t *testing.T) {
			t.Parallel()

			l := pdfLabels[lang]
			data, err := buildPDFData(doc, l, TypstOptions{Now: pdfNow})
			if err != nil {
				t.Fatal(err)
			}
			var titles []string
			var dates [][]string
			for _, section := range slices.Concat(data.Before, data.After) {
				titles = append(titles, section.Title)
				var column []string
				for _, item := range section.Items {
					column = append(column, item.Dates)
				}
				dates = append(dates, column)
			}
			// No exam results: each thesis prints with its degree.
			if want := []string{l.Experience, l.Projects, l.Education, l.Awards, l.Volunteering}; !slices.Equal(titles, want) {
				t.Errorf("sections = %q, want %q", titles, want)
			}
			if diff := cmp.Diff(wantDates[lang], dates); diff != "" {
				t.Errorf("dates (-want +got):\n%s", diff)
			}
			for i, project := range data.Before[1].Items {
				if e := doc.Engagements[i]; project.Title != e.ShortTitle || project.Body != e.ShortText {
					t.Errorf("project %d prints %q, want the short title and text of %s", i, project.Title, e.ID)
				}
			}
			for i, exam := range doc.ExamResults {
				if body := data.Before[2].Items[i].Body; body != exam.Name+" ("+l.Grade+" "+l.number(exam.Score)+")" {
					t.Errorf("degree %d prints %q, want the thesis %s", i, body, exam.ID)
				}
			}
		})
	}
}
