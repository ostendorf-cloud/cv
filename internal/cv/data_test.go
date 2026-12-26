// SPDX-License-Identifier: Apache-2.0

package cv

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestRealDataProjects proves what the sites rely on in data/: every project has a name without
// the owner and a link to its repository, and no archived project is listed.
func TestRealDataProjects(t *testing.T) {
	t.Parallel()

	de, en, err := LoadPair(filepath.Join("..", "..", "data", "cv.de.yaml"), filepath.Join("..", "..", "data", "cv.en.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for lang, doc := range map[string]Document{"de": de, "en": en} {
		t.Run(lang, func(t *testing.T) {
			t.Parallel()

			for _, p := range doc.Projects {
				if strings.TrimSpace(p.Name) == "" || strings.Contains(p.Name, "/") {
					t.Errorf("project %q: name %q is empty or holds a slash", p.ID, p.Name)
				}
				repository := ProjectLink{Type: LinkTypeRepository, URL: "https://github.com/" + p.GithubRepo}
				if !slices.Contains(p.Links, repository) {
					t.Errorf("project %q: links %v lack the repository %s", p.ID, p.Links, repository.URL)
				}
				if p.State == StateArchived {
					t.Errorf("project %q is archived", p.ID)
				}
			}
		})
	}
}
