// SPDX-License-Identifier: Apache-2.0

package cv

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// variantDocument is small on purpose, so the tests below can pin the whole
// output of each variant. The projects come in the order Tools, Apps, Tools to
// show the grouping by first appearance, and the second one has no emoji.
func variantDocument() Document {
	return Document{
		Experience: []ExperienceEntry{
			{ID: "old", Employer: "Old Employer", Title: "Old Title", Start: "2018-01", End: "2020-12"},
			{ID: "now", Employer: "Employer", Title: "Platform Engineer", Start: "2021-01"},
		},
		SkillCategories: []SkillCategoryEntry{{ID: "lang", Name: "Programming"}},
		Skills:          []SkillEntry{{ID: "go", Name: "Go", Level: LevelExpert, Category: "lang"}},
		Projects: []ProjectEntry{
			{ID: "p1", GithubRepo: "example/alpha", Description: "First\n  tool.", Category: "Tools", Emoji: "🧩", Name: "One"},
			{ID: "p2", GithubRepo: "example/beta", Description: "An [app].", Category: "Apps", Name: "Two"},
			{ID: "p3", GithubRepo: "example/gamma", Description: "Second tool.", Category: "Tools", Emoji: "🚀", Name: "Three"},
		},
		Contact: Contact{
			Email:   "sentinel-email@example.com",
			Address: &Address{Street: "SENTINEL-STREET 1", City: "Berlin"},
			Profiles: []Profile{
				{ID: "gh", Platform: "GitHub", URL: "https://github.com/example-org"},
			},
		},
	}
}

const (
	variantBegin = "<!-- cv:begin -->\n<!-- Generated from ostendorf-cloud/cv. Edit the data there, not this block. -->\n"
	variantEnd   = "<!-- cv:end -->\n"
	githubBadge  = "[![GitHub](https://img.shields.io/badge/GitHub-%23181717.svg?style=for-the-badge&logo=github&logoColor=white)](https://github.com/example-org)"
)

func TestRenderReadmeProjectsVariant(t *testing.T) {
	t.Parallel()

	want := variantBegin + "\n" +
		"# 👋 Hi, I'm Simon Ostendorf\n\n" +
		"📍 **Berlin** | 💻 **Platform Engineer** | 🏢 **[@ostendorf-cloud](https://github.com/ostendorf-cloud)**\n\n" +
		"My projects live in the [ostendorf-cloud](https://github.com/ostendorf-cloud) organisation on GitHub.\n\n" +
		githubBadge + "\n\n" +
		"## 🚀 Projects\n\n" +
		"### Tools\n\n" +
		"- 🧩 **[One](https://github.com/example/alpha)** - First tool.\n" +
		"- 🚀 **[Three](https://github.com/example/gamma)** - Second tool.\n\n" +
		"### Apps\n\n" +
		"- **[Two](https://github.com/example/beta)** - An \\[app\\].\n" +
		variantEnd

	got, err := RenderReadme(variantDocument(), "en", ReadmeOptions{Variant: ReadmeVariantProjects})
	if err != nil {
		t.Fatalf("RenderReadme() error = %v", err)
	}
	if string(got) != want {
		t.Errorf("projects variant differs\n--- got\n%s\n--- want\n%s", got, want)
	}

	t.Run("a GitHub user changes nothing, there are no stats", func(t *testing.T) {
		t.Parallel()

		withUser, err := RenderReadme(variantDocument(), "en", ReadmeOptions{Variant: ReadmeVariantProjects, GithubUser: readmeUser})
		if err != nil {
			t.Fatalf("RenderReadme() error = %v", err)
		}
		if !bytes.Equal(withUser, got) {
			t.Errorf("a user changed the projects variant:\n%s", withUser)
		}
	})

	t.Run("no skills, tech stack, stats or private data", func(t *testing.T) {
		t.Parallel()

		for _, banned := range []string{
			"Tech Stack", "Programming", "Go", "Stats", "Old Title", "Old Employer", "Employer",
			"sentinel-email", "SENTINEL-STREET", "About Me",
		} {
			if strings.Contains(string(got), banned) {
				t.Errorf("block carries %q:\n%s", banned, got)
			}
		}
	})
}

func TestRenderReadmeSkillsVariant(t *testing.T) {
	t.Parallel()

	want := variantBegin + "\n" +
		"# 💫 About Me\n\n" +
		"## 🌐 Socials\n\n" +
		githubBadge + "\n\n" +
		"## 💻 Tech Stack\n\n" +
		"**Programming**\n\n" +
		"![Go](https://img.shields.io/badge/Go-%2300ADD8.svg?style=for-the-badge&logo=go&logoColor=white)\n\n" +
		"## 🚀 Projects\n\n" +
		"- [One](https://github.com/example/alpha): First tool.\n" +
		"- [Two](https://github.com/example/beta): An \\[app\\].\n" +
		"- [Three](https://github.com/example/gamma): Second tool.\n" +
		variantEnd

	got, err := RenderReadme(variantDocument(), "en", ReadmeOptions{Variant: ReadmeVariantSkills})
	if err != nil {
		t.Fatalf("RenderReadme() error = %v", err)
	}
	if string(got) != want {
		t.Errorf("skills variant differs\n--- got\n%s\n--- want\n%s", got, want)
	}

	t.Run("an empty variant is the skills variant", func(t *testing.T) {
		t.Parallel()

		def, err := RenderReadme(variantDocument(), "en", ReadmeOptions{})
		if err != nil {
			t.Fatalf("RenderReadme() error = %v", err)
		}
		if !bytes.Equal(def, got) {
			t.Errorf("the default differs from the skills variant:\n%s", def)
		}
	})

	t.Run("the skills variant ignores category and emoji", func(t *testing.T) {
		t.Parallel()

		for _, banned := range []string{"Tools", "Apps", "🧩", "🚀 **"} {
			if strings.Contains(string(got), banned) {
				t.Errorf("block carries %q:\n%s", banned, got)
			}
		}
	})
}

func TestRenderReadmeProjectsVariantEdges(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		mutate  func(*Document)
		want    []string
		notWant []string
	}{
		"no projects leaves out the Projects heading": {
			mutate:  func(d *Document) { d.Projects = nil },
			want:    []string{"# 👋 Hi, I'm Simon Ostendorf\n", githubBadge},
			notWant: []string{"Projects\n\n###", "## 🚀"},
		},
		"no profiles leaves out the badge row": {
			mutate:  func(d *Document) { d.Contact.Profiles = nil },
			want:    []string{"organisation on GitHub.\n\n## 🚀 Projects\n"},
			notWant: []string{"img.shields.io"},
		},
		"no address leaves out the location": {
			mutate:  func(d *Document) { d.Contact.Address = nil },
			want:    []string{"💻 **Platform Engineer** | 🏢 **[@ostendorf-cloud]"},
			notWant: []string{"📍"},
		},
		"no current position leaves out the role": {
			mutate:  func(d *Document) { d.Experience = d.Experience[:1] },
			want:    []string{"📍 **Berlin** | 🏢 **[@ostendorf-cloud]"},
			notWant: []string{"💻 **"},
		},
		"categories keep the order of first appearance": {
			mutate: func(d *Document) {
				d.Projects = []ProjectEntry{
					{ID: "a", Name: "name-a", GithubRepo: "example/a", Description: "a", Category: "Zeta"},
					{ID: "b", Name: "name-b", GithubRepo: "example/b", Description: "b", Category: "Alpha"},
					{ID: "c", Name: "name-c", GithubRepo: "example/c", Description: "c", Category: "Zeta"},
				}
			},
			want: []string{"### Zeta\n\n- **[name-a](https://github.com/example/a)** - a\n- **[name-c](https://github.com/example/c)** - c\n\n### Alpha\n\n- **[name-b](https://github.com/example/b)** - b\n"},
		},
		"a category is escaped like other text": {
			mutate: func(d *Document) { d.Projects[0].Category = "A [b](https://example.org)" },
			want:   []string{`### A \[b\](https://example.org)`},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			doc := variantDocument()
			tc.mutate(&doc)
			got, err := RenderReadme(doc, "en", ReadmeOptions{Variant: ReadmeVariantProjects})
			if err != nil {
				t.Fatalf("RenderReadme() error = %v", err)
			}
			for _, w := range tc.want {
				if !strings.Contains(string(got), w) {
					t.Errorf("block lacks %q:\n%s", w, got)
				}
			}
			for _, nw := range tc.notWant {
				if strings.Contains(string(got), nw) {
					t.Errorf("block carries %q:\n%s", nw, got)
				}
			}
		})
	}
}

func TestRenderReadmeProjectsVariantRefusals(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		mutate  func(*Document)
		wantErr error
	}{
		"a repository that is not owner/name": {
			mutate:  func(d *Document) { d.Projects[0].GithubRepo = "example/repo/../x" },
			wantErr: ErrReadmeUnsafeContent,
		},
		"a repository with a closing bracket": {
			mutate:  func(d *Document) { d.Projects[1].GithubRepo = "example/b)x" },
			wantErr: ErrReadmeUnsafeContent,
		},
		"a comment opener in a description": {
			mutate:  func(d *Document) { d.Projects[0].Description = "Fine <!-- hides the rest" },
			wantErr: ErrReadmeUnsafeContent,
		},
		"a comment opener in a category": {
			mutate:  func(d *Document) { d.Projects[0].Category = "<!--" },
			wantErr: ErrReadmeUnsafeContent,
		},
		"a marker in a category": {
			mutate:  func(d *Document) { d.Projects[0].Category = ReadmeEndMarker },
			wantErr: ErrReadmeMarkerInContent,
		},
		"a profile url that is not https": {
			mutate:  func(d *Document) { d.Contact.Profiles[0].URL = "http://github.com/example-org" },
			wantErr: ErrReadmeUnsafeContent,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			doc := variantDocument()
			tc.mutate(&doc)
			got, err := RenderReadme(doc, "en", ReadmeOptions{Variant: ReadmeVariantProjects})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("RenderReadme() error = %v, want %v", err, tc.wantErr)
			}
			if got != nil {
				t.Errorf("output on error = %q, want none", got)
			}
		})
	}
}

// TestRenderReadmeBlankProjectName proves that neither variant puts the repository where a name
// is missing.
func TestRenderReadmeBlankProjectName(t *testing.T) {
	t.Parallel()

	for _, variant := range []ReadmeVariant{ReadmeVariantSkills, ReadmeVariantProjects} {
		t.Run(string(variant), func(t *testing.T) {
			t.Parallel()

			doc := variantDocument()
			doc.Projects[1].Name = " \n"
			got, err := RenderReadme(doc, "en", ReadmeOptions{Variant: variant})
			if err == nil || !strings.Contains(err.Error(), `project "p2": name is blank`) {
				t.Fatalf("RenderReadme() error = %v, want one naming the project p2", err)
			}
			if got != nil {
				t.Errorf("output on error = %q, want none", got)
			}
		})
	}
}

func TestParseReadmeVariant(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in      string
		want    ReadmeVariant
		wantErr bool
	}{
		{in: "", want: ReadmeVariantSkills},
		{in: "skills", want: ReadmeVariantSkills},
		{in: "projects", want: ReadmeVariantProjects},
		{in: "Projects", wantErr: true},
		{in: "both", wantErr: true},
		{in: " skills", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			t.Parallel()

			got, err := ParseReadmeVariant(tc.in)
			if tc.wantErr {
				if !errors.Is(err, ErrReadmeUnknownVariant) {
					t.Fatalf("ParseReadmeVariant(%q) error = %v, want ErrReadmeUnknownVariant", tc.in, err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Errorf("ParseReadmeVariant(%q) = %q, %v, want %q", tc.in, got, err, tc.want)
			}
		})
	}
}

func TestRenderReadmeUnknownVariant(t *testing.T) {
	t.Parallel()

	got, err := RenderReadme(variantDocument(), "en", ReadmeOptions{Variant: "other"})
	if !errors.Is(err, ErrReadmeUnknownVariant) {
		t.Fatalf("RenderReadme() error = %v, want ErrReadmeUnknownVariant", err)
	}
	if got != nil {
		t.Errorf("output on error = %q, want none", got)
	}
}
