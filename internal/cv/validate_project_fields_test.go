// SPDX-License-Identifier: Apache-2.0

package cv

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestValidateProjectOptionalFields proves the name and the optional project
// fields pass when valid, and fail with a message that names them.
func TestValidateProjectOptionalFields(t *testing.T) {
	t.Parallel()

	link := func(typ LinkType, url string) []ProjectLink { return []ProjectLink{{Type: typ, URL: url}} }
	tests := []struct {
		name    string
		edit    func(*ProjectEntry)
		wantErr string
	}{
		{name: "no optional fields", edit: func(*ProjectEntry) {}},
		{name: "all fields", edit: func(p *ProjectEntry) {
			p.Name, p.Summary, p.State = "cv", "A text.", StateMaintained
			p.Links = []ProjectLink{{Type: LinkTypeRepository, URL: "https://github.com/a/b"}, {Type: LinkTypeDocs, URL: "https://example.org/docs"}}
		}},
		{name: "website link", edit: func(p *ProjectEntry) { p.Links = link(LinkTypeWebsite, "https://example.org") }},
		{name: "no name", edit: func(p *ProjectEntry) { p.Name = "" }, wantErr: "name: is required"},
		{name: "blank name", edit: func(p *ProjectEntry) { p.Name = "  " }, wantErr: "name: is required"},
		{name: "blank summary", edit: func(p *ProjectEntry) { p.Summary = "\t" }, wantErr: "summary: is required"},
		{name: "empty audience", edit: func(p *ProjectEntry) { p.Audience = "" }, wantErr: "audience"},
		{name: "wrong license kind", edit: func(p *ProjectEntry) { p.License = "Elastic-2.0" }, wantErr: "license_kind"},
		{name: "demo", edit: func(p *ProjectEntry) { p.Links = link("demo", "https://example.org") }, wantErr: "links[0].type"},
		{name: "app host", edit: func(p *ProjectEntry) { p.Links = link(LinkTypeWebsite, "https://app.example.org") }, wantErr: "links[0].url"},
		{name: "unknown state", edit: func(p *ProjectEntry) { p.State = "idea" }, wantErr: "state:"},
		{name: "unknown link type", edit: func(p *ProjectEntry) { p.Links = link("blog", "https://example.org") }, wantErr: "links[0].type"},
		{name: "http url", edit: func(p *ProjectEntry) { p.Links = link(LinkTypeDocs, "http://example.org") }, wantErr: "links[0].url"},
		{name: "relative url", edit: func(p *ProjectEntry) { p.Links = link(LinkTypeDocs, "/demo") }, wantErr: "links[0].url"},
		{name: "url without host", edit: func(p *ProjectEntry) { p.Links = link(LinkTypeDocs, "https://") }, wantErr: "links[0].url"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := validDocument()
			tc.edit(&doc.Projects[0])
			err := Validate(doc, "test")
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("Validate() error = %v, want nil", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("Validate() error = %v, want it to name %q", err, tc.wantErr)
			}
		})
	}
}

// TestDriftProjectOptionalFields proves name, state and links agree between
// the files, and that a summary is in both files or in neither.
func TestDriftProjectOptionalFields(t *testing.T) {
	t.Parallel()

	repo := []ProjectLink{{Type: LinkTypeRepository, URL: "https://github.com/a/b"}}
	docs := []ProjectLink{{Type: LinkTypeDocs, URL: "https://example.org"}}
	project := func(p ProjectEntry) Document {
		p.ID, p.GithubRepo, p.Description, p.Category = "p", "a/b", "d", "Tools"
		return Document{Projects: []ProjectEntry{p}}
	}
	tests := []struct {
		name    string
		de, en  ProjectEntry
		wantErr string
	}{
		{name: "none set"},
		{name: "all matching", de: ProjectEntry{Name: "cv", Summary: "Text", State: StateActive, Links: repo}, en: ProjectEntry{Name: "cv", Summary: "Text", State: StateActive, Links: repo}},
		{name: "differing summaries pass", de: ProjectEntry{Summary: "Text"}, en: ProjectEntry{Summary: "Other"}},
		{name: "differing name", de: ProjectEntry{Name: "a"}, en: ProjectEntry{Name: "b"}, wantErr: `projects "p" has name "a" in the German file but "b"`},
		{name: "name in one file", de: ProjectEntry{Name: "a"}, wantErr: `projects "p" has name "a" in the German file but unset`},
		{name: "differing state", de: ProjectEntry{State: StateActive}, en: ProjectEntry{State: StateArchived}, wantErr: `projects "p" has state`},
		{name: "state in one file", en: ProjectEntry{State: StateActive}, wantErr: `projects "p" has state unset in the German file`},
		{name: "differing links", de: ProjectEntry{Links: repo}, en: ProjectEntry{Links: docs}, wantErr: `projects "p" has links`},
		{name: "links in one file", de: ProjectEntry{Links: repo}, wantErr: `projects "p" has links`},
		{name: "links in another order", de: ProjectEntry{Links: append(append([]ProjectLink{}, repo...), docs...)}, en: ProjectEntry{Links: append(append([]ProjectLink{}, docs...), repo...)}, wantErr: `projects "p" has links`},
		{name: "summary in German only", de: ProjectEntry{Summary: "Text"}, wantErr: "has a summary in the German file but not the English one"},
		{name: "summary in English only", en: ProjectEntry{Summary: "Text"}, wantErr: "has a summary in the English file but not the German one"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := Drift(project(tc.de), project(tc.en))
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("Drift() error = %v, want nil", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("Drift() error = %v, want it to hold %q", err, tc.wantErr)
			}
		})
	}
}

// TestRenderJSONProjectOptionalFields proves the four fields are left out of
// the document when unset and carried under their names when set.
func TestRenderJSONProjectOptionalFields(t *testing.T) {
	t.Parallel()

	encode := func(p ProjectEntry) map[string]any {
		t.Helper()
		doc := validDocument()
		p.ID, p.GithubRepo, p.Description, p.Category = "p", "a/b", "d", "Tools"
		doc.Projects = []ProjectEntry{p}
		raw, err := RenderJSON(doc, "en")
		if err != nil {
			t.Fatalf("RenderJSON() error = %v", err)
		}
		var out struct{ Projects []map[string]any }
		if err := json.Unmarshal(raw, &out); err != nil || len(out.Projects) != 1 {
			t.Fatalf("decode: %v, projects %d", err, len(out.Projects))
		}
		return out.Projects[0]
	}

	got := encode(ProjectEntry{})
	for _, key := range []string{"name", "summary", "links", "state"} {
		if _, ok := got[key]; ok {
			t.Errorf("unset project carries key %q", key)
		}
	}

	got = encode(ProjectEntry{Name: "cv", Summary: "Text", State: StateActive, Links: []ProjectLink{{Type: LinkTypeRepository, URL: "https://github.com/a/b"}}})
	if got["name"] != "cv" || got["summary"] != "Text" || got["state"] != "active" {
		t.Errorf("project = %v", got)
	}
	links, _ := got["links"].([]any)
	first, _ := links[0].(map[string]any)
	if len(links) != 1 || first["type"] != "repository" || first["url"] != "https://github.com/a/b" {
		t.Errorf("links = %v", got["links"])
	}
}
