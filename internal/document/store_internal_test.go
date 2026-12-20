// SPDX-License-Identifier: Apache-2.0

package document

import (
	"errors"
	"testing"

	"github.com/ostendorf-cloud/cv/internal/cv"
	"github.com/ostendorf-cloud/cv/internal/github"
)

// TestEnrichKeepsTheOldDocumentsWhenRenderingFails makes the render of the second language fail
// and checks that the first one is not swapped in alone.
func TestEnrichKeepsTheOldDocumentsWhenRenderingFails(t *testing.T) {
	t.Parallel()

	store, err := Load("../../cmd/cv/testdata/suggest-pair")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Document{}
	for _, lang := range cv.Languages {
		want[lang], _ = store.Get(lang)
	}

	failure := errors.New("render failed")
	store.render = func(doc cv.Document, lang string, enr cv.Enrichment) ([]byte, error) {
		if lang == cv.Languages[len(cv.Languages)-1] {
			return nil, failure
		}
		return cv.RenderJSONEnriched(doc, lang, enr)
	}
	enr := cv.Enrichment{"example/alpha": {Languages: []github.Language{{Name: "Go", Bytes: 1}}}}
	if err := store.Enrich(enr); !errors.Is(err, failure) {
		t.Fatalf("Enrich = %v, want the render error", err)
	}
	for _, lang := range cv.Languages {
		got, _ := store.Get(lang)
		if got.ETag != want[lang].ETag {
			t.Errorf("%s: the document changed after a failed Enrich", lang)
		}
	}
}
