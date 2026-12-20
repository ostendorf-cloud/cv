// SPDX-License-Identifier: LicenseRef-Proprietary

package cv

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// FuzzParse checks that Parse never panics, and that a document it accepts renders as valid
// JSON in both languages. The seeds are the fixtures and the data of the repository.
func FuzzParse(f *testing.F) {
	for _, pattern := range []string{"testdata/valid/*.yaml", "testdata/invalid/*.yaml", "../../data/*.yaml"} {
		paths, err := filepath.Glob(pattern)
		if err != nil {
			f.Fatal(err)
		}
		for _, path := range paths {
			data, err := os.ReadFile(path) //nolint:gosec // A path of the fixtures.
			if err != nil {
				f.Fatal(err)
			}
			f.Add(data)
		}
	}
	f.Add([]byte(""))
	f.Add([]byte("experience: [{id: a}]\nskill_categories: [{id: c, name: n, order: 1.5}]\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		doc, err := Parse("fuzz.yaml", data)
		if err != nil {
			return
		}
		for _, lang := range Languages {
			out, err := RenderJSON(doc, lang)
			if err != nil {
				t.Fatalf("RenderJSON(%s) of an accepted document: %v", lang, err)
			}
			if !json.Valid(out) {
				t.Fatalf("RenderJSON(%s) wrote invalid JSON", lang)
			}
		}
	})
}
