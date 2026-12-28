// SPDX-License-Identifier: Apache-2.0

package cv

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ostendorf-cloud/cv/internal/github"
)

// expectedPublicLinks lists the public docs and website links expected in data/cv.{de,en}.yaml.
var expectedPublicLinks = map[string][]ProjectLink{
	"windkraft": {
		{Type: LinkTypeDocs, URL: "https://docs.windkraft.dev"},
		{Type: LinkTypeWebsite, URL: "https://windkraft.dev"},
	},
	"static-server": {
		{Type: LinkTypeDocs, URL: "https://docs.static-server.dev"},
		{Type: LinkTypeWebsite, URL: "https://static-server.dev"},
	},
	"release-me": {
		{Type: LinkTypeDocs, URL: "https://docs.release-me.dev"},
		{Type: LinkTypeWebsite, URL: "https://release-me.dev"},
	},
	"gitcd": {
		{Type: LinkTypeDocs, URL: "https://docs.gitcd.dev"},
		{Type: LinkTypeWebsite, URL: "https://gitcd.dev"},
	},
	"skills": {
		{Type: LinkTypeDocs, URL: "https://skills.ostendorf.cloud/docs/"},
		{Type: LinkTypeWebsite, URL: "https://skills.ostendorf.cloud"},
	},
	"burnlink": {
		{Type: LinkTypeDocs, URL: "https://docs.burnlink.de"},
	},
	"wishlist": {
		{Type: LinkTypeDocs, URL: "https://docs.my-wishes.de"},
		{Type: LinkTypeWebsite, URL: "https://my-wishes.de"},
	},
	"calbridge": {
		{Type: LinkTypeDocs, URL: "https://docs.calbridge.de"},
		{Type: LinkTypeWebsite, URL: "https://calbridge.de"},
	},
	"solobill": {
		{Type: LinkTypeDocs, URL: "https://docs.solobill.de"},
		{Type: LinkTypeWebsite, URL: "https://solobill.de"},
	},
	"ostendorf-dev": {
		{Type: LinkTypeWebsite, URL: "https://ostendorf.dev"},
	},
	"ostendorf-tech": {
		{Type: LinkTypeWebsite, URL: "https://ostendorf.tech"},
	},
	"simon-ostendorf-de": {
		{Type: LinkTypeWebsite, URL: "https://simon-ostendorf.de"},
	},
	"alert-board": {
		{Type: LinkTypeDocs, URL: "https://docs.alert-board.dev"},
		{Type: LinkTypeWebsite, URL: "https://alert-board.dev"},
	},
	"inbox-agent": {
		{Type: LinkTypeDocs, URL: "https://docs.inbox-agent.de"},
		{Type: LinkTypeWebsite, URL: "https://inbox-agent.de"},
	},
	"cve-notifier": {
		{Type: LinkTypeDocs, URL: "https://docs.cve-notifier.de"},
		{Type: LinkTypeWebsite, URL: "https://cve-notifier.de"},
	},
	"cashflut": {
		{Type: LinkTypeDocs, URL: "https://docs.cashflut.de"},
		{Type: LinkTypeWebsite, URL: "https://cashflut.de"},
	},
	"audio-router": {
		{Type: LinkTypeDocs, URL: "https://docs.audio-router.de"},
		{Type: LinkTypeWebsite, URL: "https://audio-router.de"},
	},
	"me-ostendorf-link": {
		{Type: LinkTypeWebsite, URL: "https://me.ostendorf.link"},
	},
	"skills-ostendorf-cloud": {
		{Type: LinkTypeDocs, URL: "https://my-skills.ostendorf.cloud"},
	},
}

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
				want := append([]ProjectLink{{Type: LinkTypeRepository, URL: "https://github.com/" + p.GithubRepo}}, expectedPublicLinks[p.ID]...)
				if !slices.Equal(p.Links, want) {
					t.Errorf("project %q: links %v, want %v", p.ID, p.Links, want)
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
