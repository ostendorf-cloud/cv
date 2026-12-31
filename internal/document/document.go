// SPDX-License-Identifier: Apache-2.0

// Package document holds the rendered JSON documents of the curriculum vitae and answers the
// operation getCv with them.
package document

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ostendorf-cloud/cv/internal/cv"
)

// Document is one rendered language: the bytes of the JSON file and their entity tag.
type Document struct {
	Body []byte
	// ETag is a strong entity tag, with its quotes.
	ETag string
}

// Store holds one document per language. It keeps the validated data of both languages and the
// rendered documents. Get takes no lock: Enrich swaps the documents in as a whole, so a reader
// sees either the old pair or the new one.
type Store struct {
	logos map[string][]byte
	pair  map[string]cv.Document
	docs  atomic.Pointer[map[string]Document]
	// render renders one language. It is cv.RenderJSONEnriched, and a test replaces it.
	render func(doc cv.Document, lang string, enr cv.Enrichment) ([]byte, error)
	// pdfs holds the PDFs that LoadPDFs found. A language without one is missing. LoadPDFs runs
	// before the store is shared, and nothing writes the map afterwards.
	pdfs          map[string]Document
	variants      map[pdfVariant]map[string]Document
	defaultLevels bool
}

// Load reads and validates the two data files in dir and renders both languages without GitHub
// data. Enrich adds that data later.
func Load(dir string) (*Store, error) {
	de, en, err := cv.LoadPair(filepath.Join(dir, "cv.de.yaml"), filepath.Join(dir, "cv.en.yaml"))
	if err != nil {
		return nil, err
	}
	store := &Store{logos: de.Logos, pair: map[string]cv.Document{"de": de, "en": en}, render: cv.RenderJSONEnriched}
	if err := store.Enrich(nil); err != nil {
		return nil, err
	}
	return store, nil
}

func newETag(body []byte) string {
	sum := sha256.Sum256(body)
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

// pdfMagic starts every PDF file.
var pdfMagic = []byte("%PDF-")

// LoadPDFs reads cv.de.pdf and cv.en.pdf, which `cv render pdf` wrote, from dir. It must run
// before the store is shared. A missing file is no error: its language answers 503 on the PDF
// route, and the result names it so the caller can log it. A file that cannot be read, or that
// is not a PDF, is an error and no PDF is kept.
func (s *Store) LoadPDFs(dir string) (missing []string, err error) {
	pdfs := make(map[string]Document, len(cv.Languages))
	for _, lang := range cv.Languages {
		name := cv.PDFFileName(lang)
		body, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // The directory is a setting of the operator.
		if errors.Is(err, os.ErrNotExist) {
			missing = append(missing, name)
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("document: read %s: %w", name, err)
		}
		if !bytes.HasPrefix(body, pdfMagic) {
			return nil, fmt.Errorf("document: %s is not a PDF", name)
		}
		pdfs[lang] = Document{Body: body, ETag: newETag(body)}
	}
	s.pdfs = pdfs
	return missing, nil
}

type pdfVariant struct{ contact, levels bool }

// LoadPDFVariants loads the image layout before the store is shared.
// The returned missing names describe the default download.
func (s *Store) LoadPDFVariants(dir string, defaultLevels bool) ([]string, error) {
	variants := make(map[pdfVariant]map[string]Document)
	var missing []string
	for variant, subdir := range map[pdfVariant]string{
		{true, false}:  "",
		{true, true}:   cv.SkillLevelsDir,
		{false, false}: "no-contact",
		{false, true}:  filepath.Join("no-contact", cv.SkillLevelsDir),
	} {
		var files Store
		absent, err := files.LoadPDFs(filepath.Join(dir, subdir))
		if err != nil {
			return nil, err
		}
		variants[variant] = files.pdfs
		if variant.contact && variant.levels == defaultLevels {
			missing = absent
		}
	}
	s.variants = variants
	s.defaultLevels = defaultLevels
	s.pdfs = variants[pdfVariant{true, defaultLevels}]
	return missing, nil
}

func (s *Store) pdf(lang string, contact, levels *bool) (Document, bool) {
	variant := pdfVariant{true, s.defaultLevels}
	if contact != nil {
		variant.contact = *contact
	}
	if levels != nil {
		variant.levels = *levels
	}
	if variant.contact && variant.levels == s.defaultLevels {
		return s.GetPDF(lang)
	}
	d, ok := s.variants[variant][lang]
	return d, ok
}

// GetPDF returns the PDF of lang and whether the store holds one.
func (s *Store) GetPDF(lang string) (Document, bool) {
	d, ok := s.pdfs[lang]
	return d, ok
}

// Enrich renders both languages with the GitHub data in enr, which may be nil, and swaps the
// documents in. It swaps only when both languages rendered. When rendering fails it returns the
// error and the previous documents stay. The entity tag is the hash of the body, so it stays
// the same when the content does not change.
func (s *Store) Enrich(enr cv.Enrichment) error {
	return s.publish(enr, nil)
}

func (s *Store) publish(enr cv.Enrichment, refreshed *time.Time) error {
	docs := make(map[string]Document, 2*len(cv.Languages))
	for _, lang := range cv.Languages {
		body, err := s.render(s.pair[lang], lang, enr)
		if err != nil {
			return err
		}
		docs[lang] = Document{Body: body, ETag: newETag(body)}
		var data struct {
			Projects json.RawMessage `json:"projects"`
		}
		if err := json.Unmarshal(body, &data); err != nil {
			return fmt.Errorf("read rendered projects: %w", err)
		}
		snapshot, err := json.Marshal(struct {
			Items     json.RawMessage `json:"items"`
			Refreshed *time.Time      `json:"refreshed_at"`
		}{data.Projects, refreshed})
		if err != nil {
			return fmt.Errorf("marshal projects: %w", err)
		}
		docs["projects/"+lang] = Document{Body: snapshot, ETag: newETag(snapshot)}
	}
	s.docs.Store(&docs)
	return nil
}

// Pair returns the validated data of both languages, keyed by language. The caller must not
// change it.
func (s *Store) Pair() map[string]cv.Document { return s.pair }

// Get returns the document of lang and whether there is one.
func (s *Store) Get(lang string) (Document, bool) {
	if lang != "de" && lang != "en" {
		return Document{}, false
	}
	d, ok := (*s.docs.Load())[lang]
	return d, ok
}

// A quoted string of a problem is a value from the data file. The log keeps the positions and
// the ids of the entries and drops the values.
var quoted = regexp.MustCompile("\"(?:[^\"\\\\]|\\\\.)*\"|`[^`]*`")

// Problems lists the problems in err, one text each, with the values of the data file left
// out. A person who needs them runs `cv validate`.
func Problems(err error) []string {
	if err == nil {
		return nil
	}
	var texts []string
	for line := range strings.SplitSeq(err.Error(), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			texts = append(texts, quoted.ReplaceAllString(line, `"…"`))
		}
	}
	return texts
}

// ErrInvalid reports that the data files are not valid.
var ErrInvalid = errors.New("the data files are not valid, run cv validate to see why")

// Invalid wraps the problems of a failed Load into ErrInvalid. The text of err stays out of the
// result, because it quotes the data.
func Invalid(err error) error {
	return fmt.Errorf("%w (%d problems)", ErrInvalid, len(Problems(err)))
}
