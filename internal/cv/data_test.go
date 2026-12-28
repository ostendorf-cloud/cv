// SPDX-License-Identifier: Apache-2.0

package cv

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ostendorf-cloud/cv/internal/github"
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

			i := slices.IndexFunc(doc.Projects, func(p ProjectEntry) bool { return p.ID == "wishlist" })
			if i < 0 {
				t.Fatal("missing stable project ID wishlist")
			}
			if p := doc.Projects[i]; p.GithubRepo != "ostendorf-cloud/my-wishes" || p.Name != "My Wishes" {
				t.Errorf("wishlist points to %q as %q, want ostendorf-cloud/my-wishes as My Wishes", p.GithubRepo, p.Name)
			}

			for _, p := range doc.Projects {
				if strings.TrimSpace(p.Description) == strings.TrimSpace(p.Summary) {
					t.Errorf("project %q repeats its summary as the description", p.ID)
				}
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

func TestInventoryDrift(t *testing.T) {
	t.Parallel()
	repos := map[string]github.Repository{"ostendorf-cloud/tool": {}}
	doc := Document{Projects: []ProjectEntry{{ID: "tool", GithubRepo: "ostendorf-cloud/tool"}}}
	if err := InventoryDrift(repos, doc, doc); err != nil {
		t.Fatal(err)
	}
	stale := Document{Projects: []ProjectEntry{{ID: "old", GithubRepo: "ostendorf-cloud/old"}}}
	err := InventoryDrift(repos, doc, stale)
	if err == nil || !strings.Contains(err.Error(), "en missing ostendorf-cloud/tool") || !strings.Contains(err.Error(), "en stale project old") {
		t.Errorf("drift: %v", err)
	}
}
