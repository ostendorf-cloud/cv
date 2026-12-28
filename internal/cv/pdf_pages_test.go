// SPDX-License-Identifier: Apache-2.0

package cv

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
	"time"
)

// The CV is one to three pages long, in both languages. More means the layout or the data grew
// past the page budget.
const (
	minPDFPages = 1
	maxPDFPages = 3
)

var pagesLine = regexp.MustCompile(`(?m)^Pages:\s+(\d+)\s*$`)

// TestRealDataFitsThePageBudget compiles the real data files with the real typst and the real
// portrait, with and without skill levels, and counts the pages with pdfinfo.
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

					source, err := RenderTypst(docs[lang], lang, TypstOptions{Now: time.Now().UTC(), Photo: true, OmitContact: omit, SkillLevels: skillLevels})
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
					if pages < minPDFPages || pages > maxPDFPages {
						t.Errorf("%s has %d pages, want %d to %d", PDFFileName(lang), pages, minPDFPages, maxPDFPages)
					}
				})
			}
		}
	}
}
