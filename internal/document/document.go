// SPDX-License-Identifier: LicenseRef-Proprietary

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

	"github.com/ostendorf-cloud/cv/internal/cv"
)

// Document is one rendered language: the bytes of the JSON file and their entity tag.
type Document struct {
	Body []byte
	// ETag is a strong entity tag, with its quotes.
	ETag string
}

// Store holds one document per language. It is read only after Load returns.
type Store struct {
	docs map[string]Document
}

// Load reads and validates the two data files in dir and renders both languages. The
// documents stay as they are until the process ends: a new release brings new data.
func Load(dir string) (*Store, error) {
	de, en, err := cv.LoadPair(filepath.Join(dir, "cv.de.yaml"), filepath.Join(dir, "cv.en.yaml"))
	if err != nil {
		return nil, err
	}
	return render(map[string]cv.Document{"de": de, "en": en})
}

func render(docs map[string]cv.Document) (*Store, error) {
	store := &Store{docs: make(map[string]Document, len(cv.Languages))}
	for _, lang := range cv.Languages {
		body, err := cv.RenderJSON(docs[lang], lang)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(body)
		store.docs[lang] = Document{Body: body, ETag: `"` + hex.EncodeToString(sum[:16]) + `"`}
	}
	return store, nil
}

// Get returns the document of lang and whether there is one.
func (s *Store) Get(lang string) (Document, bool) {
	d, ok := s.docs[lang]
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
