// SPDX-License-Identifier: Apache-2.0

package document_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/ostendorf-cloud/cv/internal/api/gen"
	"github.com/ostendorf-cloud/cv/internal/cv"
	"github.com/ostendorf-cloud/cv/internal/document"
	"github.com/ostendorf-cloud/cv/internal/github"
)

const dataDir = "../../data"

func TestLoad(t *testing.T) {
	t.Parallel()

	store, err := document.Load(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, lang := range cv.Languages {
		doc, ok := store.Get(lang)
		if !ok {
			t.Fatalf("no document for %s", lang)
		}
		de, en, err := cv.LoadPair(filepath.Join(dataDir, "cv.de.yaml"), filepath.Join(dataDir, "cv.en.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		want, err := cv.RenderJSON(map[string]cv.Document{"de": de, "en": en}[lang], lang)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(doc.Body, want) {
			t.Errorf("the document for %s is not what cv.RenderJSON writes", lang)
		}
		if !strings.HasPrefix(doc.ETag, `"`) || !strings.HasSuffix(doc.ETag, `"`) || strings.HasPrefix(doc.ETag, "W/") {
			t.Errorf("ETag = %s, want a strong entity tag", doc.ETag)
		}
	}
	de, _ := store.Get("de")
	en, _ := store.Get("en")
	if de.ETag == en.ETag {
		t.Error("both languages have the same entity tag")
	}
	if _, ok := store.Get("fr"); ok {
		t.Error("the store has a document for fr")
	}
}

// TestDocumentsMatchTheContract decodes each document into the type the contract generates,
// refusing a key the contract does not name, and encodes it again. The result must be the same
// JSON, so a key the contract leaves out, or marks as required and the document leaves out, fails here.
// It checks the documents without GitHub data and with it.
func TestDocumentsMatchTheContract(t *testing.T) {
	t.Parallel()

	for name, enr := range map[string]cv.Enrichment{
		"without github data": nil,
		"with github data":    allProjects(t),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store, err := document.Load(dataDir)
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Enrich(enr); err != nil {
				t.Fatal(err)
			}
			for _, lang := range cv.Languages {
				t.Run(lang, func(t *testing.T) {
					t.Parallel()
					doc, _ := store.Get(lang)
					checkContract(t, doc.Body)
				})
			}
		})
	}
}

// allProjects gives every project of the data a language and a release, one with null fields.
func allProjects(t *testing.T) cv.Enrichment {
	t.Helper()
	de, _, err := cv.LoadPair(filepath.Join(dataDir, "cv.de.yaml"), filepath.Join(dataDir, "cv.en.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	enr := cv.Enrichment{}
	for i, p := range de.Projects {
		info := github.Info{Languages: []github.Language{{Name: "Go", Bytes: 900}, {Name: "Shell", Bytes: 100}}}
		if i%2 == 0 {
			info.LatestRelease = &github.Release{Tag: "v1.0.0", Name: "One", URL: "https://example.com/r", PublishedAt: "2026-11-01T10:00:00Z"}
		} else {
			info.LatestRelease = &github.Release{Tag: "v2"} // name, url and published_at are null
		}
		enr[p.GithubRepo] = info
	}
	return enr
}

func checkContract(t *testing.T, body []byte) {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var typed gen.Cv
	if err := dec.Decode(&typed); err != nil {
		t.Fatal(err)
	}
	again, err := json.Marshal(typed)
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	if err := json.Unmarshal(again, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, &want); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("the contract and the document differ (-document +contract):\n%s", diff)
	}
	if typed.SchemaVersion != cv.SchemaVersion {
		t.Errorf("schema_version = %d, want %d", typed.SchemaVersion, cv.SchemaVersion)
	}
}

func TestLoadRefusesInvalidData(t *testing.T) {
	t.Parallel()

	const canary = "CANARY-ASCII-EMOJI"
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(dataDir)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"cv.de.yaml", "cv.en.yaml"} {
		data, err := os.ReadFile(filepath.Join(dataDir, name)) //nolint:gosec // A file of the test.
		if err != nil {
			t.Fatal(err)
		}
		// An emoji that holds ASCII fails validation, and the message quotes it.
		data = bytes.Replace(data, []byte("emoji: "), []byte("emoji: "+canary+"\n    x-removed: "), 1)
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil { //nolint:gosec // A temporary directory.
			t.Fatal(err)
		}
	}
	_, err := document.Load(dir)
	if err == nil {
		t.Fatal("Load accepted invalid data")
	}
	if !strings.Contains(err.Error(), canary) {
		t.Fatalf("the test data does not trigger the quoting: %v", err)
	}

	problems := document.Problems(err)
	if len(problems) == 0 {
		t.Fatal("no problems listed")
	}
	for _, p := range problems {
		if strings.Contains(p, canary) {
			t.Errorf("a problem quotes the data: %q", p)
		}
	}
	invalid := document.Invalid(err)
	if !errors.Is(invalid, document.ErrInvalid) {
		t.Errorf("Invalid(err) = %v, want ErrInvalid", invalid)
	}
	if strings.Contains(invalid.Error(), canary) {
		t.Errorf("the error quotes the data: %v", invalid)
	}
}

func TestLoadMissingDirectory(t *testing.T) {
	t.Parallel()

	if _, err := document.Load(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("Load accepted a missing directory")
	}
}

func TestProblems(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want []string
	}{
		{name: "no error", want: nil},
		{
			name: "values are dropped, positions stay",
			err:  errors.Join(errors.New(`cv: f.yaml: projects[1] (id=a): emoji: "x" holds ASCII`), errors.New("yaml: cannot unmarshal `secret` into int")),
			want: []string{`cv: f.yaml: projects[1] (id=a): emoji: "…" holds ASCII`, `yaml: cannot unmarshal "…" into int`},
		},
		{name: "an escaped quote does not end the value", err: errors.New(`a: "x\"y secret" b`), want: []string{`a: "…" b`}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if diff := cmp.Diff(tc.want, document.Problems(tc.err)); diff != "" {
				t.Errorf("problems mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func writePDFs(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil { //nolint:gosec // A temporary directory.
			t.Fatal(err)
		}
	}
}

func TestLoadPDFs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		files       map[string]string
		wantMissing []string
		wantLangs   []string
		wantErr     string
	}{
		{
			name:      "both files",
			files:     map[string]string{"cv.de.pdf": "%PDF-1.7 de", "cv.en.pdf": "%PDF-1.7 en"},
			wantLangs: []string{"de", "en"},
		},
		{
			name:        "one file is missing",
			files:       map[string]string{"cv.en.pdf": "%PDF-1.7 en"},
			wantMissing: []string{"cv.de.pdf"},
			wantLangs:   []string{"en"},
		},
		{name: "no file", wantMissing: []string{"cv.de.pdf", "cv.en.pdf"}},
		{
			name:    "a file that is not a PDF",
			files:   map[string]string{"cv.de.pdf": "<html>", "cv.en.pdf": "%PDF-1.7 en"},
			wantErr: "cv.de.pdf is not a PDF",
		},
		{name: "an empty file", files: map[string]string{"cv.en.pdf": ""}, wantErr: "cv.en.pdf is not a PDF"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			store, err := document.Load(dataDir)
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			writePDFs(t, dir, tc.files)
			missing, err := store.LoadPDFs(dir)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("LoadPDFs() error = %v, want %q", err, tc.wantErr)
				}
				if _, ok := store.GetPDF("en"); ok {
					t.Error("a PDF is kept after an error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tc.wantMissing, missing); diff != "" {
				t.Errorf("missing mismatch (-want +got):\n%s", diff)
			}
			for _, lang := range cv.Languages {
				doc, ok := store.GetPDF(lang)
				want := slices.Contains(tc.wantLangs, lang)
				if ok != want {
					t.Fatalf("GetPDF(%s) = %v, want %v", lang, ok, want)
				}
				if !ok {
					continue
				}
				if string(doc.Body) != tc.files[cv.PDFFileName(lang)] {
					t.Errorf("the body of %s is not the file", lang)
				}
				if !strings.HasPrefix(doc.ETag, `"`) || !strings.HasSuffix(doc.ETag, `"`) || strings.HasPrefix(doc.ETag, "W/") {
					t.Errorf("ETag = %s, want a strong entity tag", doc.ETag)
				}
			}
		})
	}
}

func TestLoadPDFsMissingDirectory(t *testing.T) {
	t.Parallel()

	store, err := document.Load(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	missing, err := store.LoadPDFs(filepath.Join(t.TempDir(), "missing"))
	if err != nil || len(missing) != 2 {
		t.Errorf("LoadPDFs() = %v, %v, want both files missing and no error", missing, err)
	}
}

func TestLoadPDFsEntityTags(t *testing.T) {
	t.Parallel()

	store, err := document.Load(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writePDFs(t, dir, map[string]string{"cv.de.pdf": "%PDF-1.7 de", "cv.en.pdf": "%PDF-1.7 en"})
	if _, err := store.LoadPDFs(dir); err != nil {
		t.Fatal(err)
	}
	de, _ := store.GetPDF("de")
	en, _ := store.GetPDF("en")
	json, _ := store.Get("de")
	if de.ETag == en.ETag || de.ETag == json.ETag {
		t.Error("the entity tags of different bodies are equal")
	}
}
