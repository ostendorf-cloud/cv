// SPDX-License-Identifier: Apache-2.0

package cv

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// Parse decodes data into a Document and validates it, aggregating every
// problem from both steps into one error rather than stopping at the
// first: a decode error over an unknown field does not hide the entries
// that did decode, so Validate still runs against whatever the decoder
// managed to fill in, and both sets of problems come back together. source
// names where data came from, for the error messages only.
func Parse(source string, data []byte) (Document, error) {
	return parse(source, data, nil, "")
}

func parse(source string, data []byte, c *catalog, lang string) (Document, error) {
	var doc Document
	decodeErr := decodeYAML(source, data, &doc)
	var resolveErr error
	if c != nil {
		resolveErr = c.resolve(&doc, lang, source)
	} else if lang != "" {
		for _, e := range doc.Engagements {
			if e.ShortTitle != "" || e.ShortText != "" {
				resolveErr = fmt.Errorf("cv: %s: engagement %q needs technologies.yaml", source, e.ID)
				break
			}
		}
	}
	return doc, errors.Join(decodeErr, resolveErr, Validate(doc, source))
}

func decodeYAML(source string, data []byte, target any) error {
	var problems []error

	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(target); err != nil {
		problems = append(problems, fmt.Errorf("cv: %s: %w", source, err))
	} else {
		var extra yaml.Node
		if err := dec.Decode(&extra); err == nil {
			problems = append(problems, fmt.Errorf("cv: %s: unexpected second document", source))
		} else if !errors.Is(err, io.EOF) {
			problems = append(problems, fmt.Errorf("cv: %s: %w", source, err))
		}
	}

	return errors.Join(problems...)
}

// Load reads path and parses it into a Document, the same validated model
// Parse returns.
func Load(path string) (Document, error) {
	return load(path, nil, "")
}

func load(path string, c *catalog, lang string) (Document, error) {
	data, err := os.ReadFile(path) //nolint:gosec // The path is the data directory the operator names.
	if err != nil {
		return Document{}, fmt.Errorf("cv: %s: %w", path, err)
	}
	return parse(path, data, c, lang)
}

// LoadPair loads dePath and enPath, validates each on its own, and then
// checks the two for drift. Every problem from all three steps is reported
// together: a mistake in one file never hides a mistake in the other, and a
// drift between the two is only skipped when one of the files failed to
// load at all, since there is then nothing meaningful left to compare.
func LoadPair(dePath, enPath string) (de, en Document, err error) {
	var problems []error

	cat, catErr := readCatalog(filepath.Dir(dePath))
	problems = append(problems, catErr)
	de, deErr := load(dePath, cat, "de")
	if deErr != nil {
		problems = append(problems, deErr)
	}
	en, enErr := load(enPath, cat, "en")
	if enErr != nil {
		problems = append(problems, enErr)
	}

	if deErr == nil && enErr == nil {
		if driftErr := Drift(de, en); driftErr != nil {
			problems = append(problems, driftErr)
		}
	}

	return de, en, errors.Join(problems...)
}
