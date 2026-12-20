// SPDX-License-Identifier: Apache-2.0

// Package document holds the rendered JSON documents of the curriculum vitae and answers the
// operation getCv with them.
package document

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"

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
	pair map[string]cv.Document
	docs atomic.Pointer[map[string]Document]
	// render renders one language. It is cv.RenderJSONEnriched, and a test replaces it.
	render func(doc cv.Document, lang string, enr cv.Enrichment) ([]byte, error)
}

// Load reads and validates the two data files in dir and renders both languages without GitHub
// data. Enrich adds that data later.
func Load(dir string) (*Store, error) {
	de, en, err := cv.LoadPair(filepath.Join(dir, "cv.de.yaml"), filepath.Join(dir, "cv.en.yaml"))
	if err != nil {
		return nil, err
	}
	store := &Store{pair: map[string]cv.Document{"de": de, "en": en}, render: cv.RenderJSONEnriched}
	if err := store.Enrich(nil); err != nil {
		return nil, err
	}
	return store, nil
}

// Enrich renders both languages with the GitHub data in enr, which may be nil, and swaps the
// documents in. It swaps only when both languages rendered. When rendering fails it returns the
// error and the previous documents stay. The entity tag is the hash of the body, so it stays
// the same when the content does not change.
func (s *Store) Enrich(enr cv.Enrichment) error {
	docs := make(map[string]Document, len(cv.Languages))
	for _, lang := range cv.Languages {
		body, err := s.render(s.pair[lang], lang, enr)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(body)
		docs[lang] = Document{Body: body, ETag: `"` + hex.EncodeToString(sum[:16]) + `"`}
	}
	s.docs.Store(&docs)
	return nil
}

// Pair returns the validated data of both languages, keyed by language. The caller must not
// change it.
func (s *Store) Pair() map[string]cv.Document { return s.pair }

// Get returns the document of lang and whether there is one.
func (s *Store) Get(lang string) (Document, bool) {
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
