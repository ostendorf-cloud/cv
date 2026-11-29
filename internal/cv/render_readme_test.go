package cv

import (
	"bytes"
	"errors"
	"regexp"
	"strings"
	"testing"
)

// readmeUser is the GitHub account the tests render the stats for.
const readmeUser = "example-user"

// readmeDocument fills every section. The sections the block leaves out carry
// a sentinel, so a test can prove the sentinel never reaches the block.
func readmeDocument() Document {
	one := 1
	return Document{
		Experience: []ExperienceEntry{
			{ID: "exp-1", Employer: "Example Employer", Title: "Platform Engineer", Start: "2022-03"},
			{ID: "exp-2", Employer: "Old Employer", Title: "Admin", Start: "2018-01", End: "2022-02"},
		},
		Education: []EducationEntry{
			{ID: "edu-1", Institution: "Example University", Degree: "BSc Computer Science", Start: "2015-10", End: "2018-09"},
		},
		Certificates: []CertificateEntry{
			{ID: "cert-1", Name: "Example Certificate", Issuer: "Example Body", Issued: "2023-01"},
		},
		SkillCategories: []SkillCategoryEntry{
			{ID: "later", Name: "Later Group"},
			{ID: "first", Name: "First Group", Order: &one},
			{ID: "empty", Name: "Empty Group"},
		},
		Skills: []SkillEntry{
			{ID: "kubernetes", Name: "Kubernetes", Level: LevelExpert, Category: "first"},
			{ID: "go", Name: "Go", Level: LevelWorking, Category: "later"},
			{ID: "no-badge", Name: "Plain Skill", Level: LevelProficient, Category: "first"},
		},
		Projects: []ProjectEntry{
			{ID: "p1", GithubRepo: "example/repo", Description: "A folded\n  description.\n"},
		},
		Languages: []LanguageEntry{
			{ID: "l1", Name: "English", Level: LevelProficient},
		},

		// Never in the block.
		References: []ReferenceEntry{
			{ID: "r1", Name: "SENTINEL-REFERENCE-NAME", Role: "SENTINEL-REFERENCE-ROLE"},
		},
		Contact: Contact{
			Email:   "sentinel-email@example.com",
			Address: &Address{Street: "SENTINEL-STREET 1", City: "SENTINEL-CITY"},
			Profiles: []Profile{
				{ID: "gh", Platform: "GitHub", URL: "https://github.com/example-org"},
				{ID: "li", Platform: "LinkedIn", URL: "https://www.linkedin.com/in/example-person"},
			},
		},
		Engagements: []EngagementEntry{
			{ID: "e1", Experience: "exp-1", Title: "SENTINEL-ENGAGEMENT", Summary: "SENTINEL-ENGAGEMENT-SUMMARY"},
		},
		Tools: []ToolEntry{
			{ID: "t1", Name: "SENTINEL-TOOL", Group: GroupCommandLine, Description: "SENTINEL-TOOL-DESCRIPTION"},
		},
		Volunteering: []VolunteeringEntry{
			{ID: "v1", Organisation: "SENTINEL-VOLUNTEERING", Role: "SENTINEL-VOLUNTEERING-ROLE", Start: "2020-01"},
		},
		Awards: []AwardEntry{
			{ID: "a1", Title: "SENTINEL-AWARD", Issuer: "SENTINEL-AWARD-ISSUER", Date: "2021-01", Summary: "SENTINEL-AWARD-SUMMARY"},
		},
		ExamResults: []ExamResultEntry{
			{ID: "x1", Name: "SENTINEL-EXAM", Score: "SENTINEL-SCORE", Date: "2017-01", Summary: "SENTINEL-EXAM-SUMMARY"},
		},
		Courses: []CourseEntry{
			{ID: "c1", Name: "SENTINEL-COURSE", Provider: "SENTINEL-COURSE-PROVIDER", Date: "2019-01"},
		},
		Publications: []PublicationEntry{
			{ID: "pu1", Title: "SENTINEL-PUBLICATION", Publisher: "SENTINEL-PUBLISHER", Date: "2020-01", URL: "https://sentinel-publication.example.org", Summary: "SENTINEL-PUBLICATION-SUMMARY"},
		},
		Patents: []PatentEntry{
			{ID: "pa1", Title: "SENTINEL-PATENT", Number: "SENTINEL-PATENT-NUMBER", Date: "2020-01", URL: "https://sentinel-patent.example.org", Summary: "SENTINEL-PATENT-SUMMARY"},
		},
		Organisations: []OrganisationEntry{
			{ID: "o1", Name: "SENTINEL-ORGANISATION", Role: "SENTINEL-ORGANISATION-ROLE", Start: "2019-01"},
		},
	}
}

func TestRenderReadme(t *testing.T) {
	t.Parallel()

	got, err := RenderReadme(readmeDocument(), "en", ReadmeOptions{GithubUser: readmeUser})
	if err != nil {
		t.Fatalf("RenderReadme() error = %v", err)
	}
	text := string(got)

	t.Run("the block is delimited by both markers, once each", func(t *testing.T) {
		t.Parallel()

		if !strings.HasPrefix(text, ReadmeBeginMarker+"\n") || !strings.HasSuffix(text, ReadmeEndMarker+"\n") {
			t.Errorf("block does not start and end with the markers:\n%s", text)
		}
		if strings.Count(text, ReadmeBeginMarker) != 1 || strings.Count(text, ReadmeEndMarker) != 1 {
			t.Errorf("a marker does not occur exactly once:\n%s", text)
		}
	})

	t.Run("the sections the block carries", func(t *testing.T) {
		t.Parallel()

		for _, want := range []string{
			"# 💫 About Me\n",
			"## 🚀 Projects\n\n- [example/repo](https://github.com/example/repo): A folded description.\n",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("block lacks %q:\n%s", want, text)
			}
		}
	})

	t.Run("experience, education, certificates and languages are left out", func(t *testing.T) {
		t.Parallel()

		for _, banned := range []string{
			"Experience", "Education", "Certificates", "Languages",
			"Platform Engineer", "Example Employer", "Old Employer", "BSc Computer Science",
			"Example University", "Example Certificate", "Example Body", "English",
		} {
			if strings.Contains(text, banned) {
				t.Errorf("block carries %q:\n%s", banned, text)
			}
		}
	})

	t.Run("the sections come in the owner's order", func(t *testing.T) {
		t.Parallel()

		last := -1
		for _, heading := range []string{
			"# 💫 About Me", "## 🌐 Socials", "## 💻 Tech Stack", "## 🚀 Projects", "## 📊 GitHub Stats", "### Featured Repos",
			"![Visitor count]",
		} {
			at := strings.Index(text, heading)
			if at <= last {
				t.Errorf("%q at %d, not after the previous section at %d:\n%s", heading, at, last, text)
			}
			last = at
		}
	})

	t.Run("the profiles are shield badges linking the public URL", func(t *testing.T) {
		t.Parallel()

		for _, want := range []string{
			"[![GitHub](https://img.shields.io/badge/GitHub-%23181717.svg?style=for-the-badge&logo=github&logoColor=white)](https://github.com/example-org)",
			"[![LinkedIn](https://img.shields.io/badge/LinkedIn-%230077B5.svg?style=for-the-badge&logo=linkedin&logoColor=white)](https://www.linkedin.com/in/example-person)",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("block lacks %q:\n%s", want, text)
			}
		}
	})

	t.Run("skills follow the category display order and omit an empty category", func(t *testing.T) {
		t.Parallel()

		first := strings.Index(text, "**First Group**\n")
		later := strings.Index(text, "**Later Group**\n")
		if first < 0 || later < 0 || first > later {
			t.Errorf("category headings wrong or out of order:\n%s", text)
		}
		if strings.Contains(text, "Empty Group") {
			t.Errorf("an empty category is listed:\n%s", text)
		}
	})

	t.Run("a known skill and an unknown one are both badges, in data order", func(t *testing.T) {
		t.Parallel()

		want := "**First Group**\n\n" +
			"![Kubernetes](https://img.shields.io/badge/Kubernetes-%23326CE5.svg?style=for-the-badge&logo=kubernetes&logoColor=white) " +
			"![Plain Skill](https://img.shields.io/badge/Plain%20Skill-%23555555.svg?style=for-the-badge)\n"
		if !strings.Contains(text, want) {
			t.Errorf("block lacks %q:\n%s", want, text)
		}
		if strings.Contains(text, "Also:") {
			t.Errorf("a skill is listed as text:\n%s", text)
		}
	})

	t.Run("unknown and known skills keep the file order without grouping", func(t *testing.T) {
		t.Parallel()

		doc := Document{
			SkillCategories: []SkillCategoryEntry{{ID: "c", Name: "C"}},
			Skills: []SkillEntry{
				{ID: "u1", Name: "Alpha", Category: "c"},
				{ID: "go", Name: "Go", Category: "c"},
				{ID: "u2", Name: "Beta", Category: "c"},
			},
		}
		out, err := RenderReadme(doc, "en", ReadmeOptions{})
		if err != nil {
			t.Fatal(err)
		}
		want := "**C**\n\n" +
			"![Alpha](https://img.shields.io/badge/Alpha-%23555555.svg?style=for-the-badge) " +
			"![Go](https://img.shields.io/badge/Go-%2300ADD8.svg?style=for-the-badge&logo=go&logoColor=white) " +
			"![Beta](https://img.shields.io/badge/Beta-%23555555.svg?style=for-the-badge)\n"
		if !strings.Contains(string(out), want) {
			t.Errorf("block lacks %q:\n%s", want, out)
		}
	})

	t.Run("the stats images and the visit counter name the user", func(t *testing.T) {
		t.Parallel()

		for _, want := range []string{
			"![GitHub stats](https://github-readme-stats.vercel.app/api?username=example-user&theme=material-palenight&hide_border=false&include_all_commits=true&count_private=true)\n",
			"![GitHub streak](https://github-readme-streak-stats.herokuapp.com/?user=example-user&theme=material-palenight&hide_border=false)\n",
			"![Top languages](https://github-readme-stats.vercel.app/api/top-langs/?username=example-user&theme=material-palenight&hide_border=false&include_all_commits=true&count_private=true&layout=compact)\n",
			"### Featured Repos\n\n![example/repo](https://github-readme-stats.vercel.app/api/pin/?username=example&repo=repo&theme=material-palenight&hide_border=false)\n",
			"![Visitor count](https://komarev.com/ghpvc/?username=example-user&label=VISITS&color=blueviolet&style=for-the-badge)\n",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("block lacks %q:\n%s", want, text)
			}
		}
		for _, banned := range []string{"github-contributor-stats", "visitcount.itsvg.in", "Top Contributed"} {
			if strings.Contains(text, banned) {
				t.Errorf("block still carries %q:\n%s", banned, text)
			}
		}
	})

	t.Run("pin cards follow the project order, at most four", func(t *testing.T) {
		t.Parallel()

		doc := Document{}
		for _, repo := range []string{"o1/a", "o2/b.c", "o3/d_e", "o4/f-g", "o5/h"} {
			doc.Projects = append(doc.Projects, ProjectEntry{ID: strings.ReplaceAll(repo, "/", "-"), GithubRepo: repo, Description: "d"})
		}
		out, err := RenderReadme(doc, "en", ReadmeOptions{GithubUser: readmeUser})
		if err != nil {
			t.Fatal(err)
		}
		const pin = "https://github-readme-stats.vercel.app/api/pin/?username="
		const tail = "&theme=material-palenight&hide_border=false)"
		want := "### Featured Repos\n\n" +
			"![o1/a](" + pin + "o1&repo=a" + tail + "\n" +
			"![o2/b.c](" + pin + "o2&repo=b.c" + tail + "\n" +
			"![o3/d_e](" + pin + "o3&repo=d_e" + tail + "\n" +
			"![o4/f-g](" + pin + "o4&repo=f-g" + tail + "\n"
		if !strings.Contains(string(out), want) {
			t.Errorf("block lacks %q:\n%s", want, out)
		}
		if strings.Count(string(out), "/api/pin/") != 4 || strings.Contains(string(out), "o5") && strings.Contains(string(out), "username=o5") {
			t.Errorf("block does not cap the pin cards at four:\n%s", out)
		}
	})

	t.Run("without a project the stats carry no featured heading", func(t *testing.T) {
		t.Parallel()

		doc := readmeDocument()
		doc.Projects = nil
		out, err := RenderReadme(doc, "en", ReadmeOptions{GithubUser: readmeUser})
		if err != nil {
			t.Fatal(err)
		}
		for _, banned := range []string{"Featured Repos", "/api/pin/"} {
			if strings.Contains(string(out), banned) {
				t.Errorf("block without a project carries %q:\n%s", banned, out)
			}
		}
		if !strings.Contains(string(out), "![Top languages]") || !strings.Contains(string(out), "![Visitor count]") {
			t.Errorf("the other stats are gone:\n%s", out)
		}
	})

	t.Run("without a user the stats and the visit counter are left out", func(t *testing.T) {
		t.Parallel()

		out, err := RenderReadme(readmeDocument(), "en", ReadmeOptions{})
		if err != nil {
			t.Fatal(err)
		}
		for _, banned := range []string{"GitHub Stats", "vercel.app", "herokuapp.com", "komarev", "Featured Repos"} {
			if strings.Contains(string(out), banned) {
				t.Errorf("block without a user carries %q:\n%s", banned, out)
			}
		}
		if !strings.Contains(string(out), "## 💻 Tech Stack") {
			t.Errorf("the other sections are gone:\n%s", out)
		}
	})

	t.Run("an empty document writes no heading", func(t *testing.T) {
		t.Parallel()

		out, err := RenderReadme(Document{}, "en", ReadmeOptions{})
		if err != nil {
			t.Fatal(err)
		}
		want := ReadmeBeginMarker + "\n" +
			"<!-- Generated from ostendorf-cloud/cv. Edit the data there, not this block. -->\n" +
			ReadmeEndMarker + "\n"
		if string(out) != want {
			t.Errorf("empty document block = %q, want %q", out, want)
		}
	})

	t.Run("an empty document with a user carries the stats only", func(t *testing.T) {
		t.Parallel()

		out, err := RenderReadme(Document{}, "en", ReadmeOptions{GithubUser: readmeUser})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(out), "About Me") || !strings.Contains(string(out), "## 📊 GitHub Stats") {
			t.Errorf("block = %q", out)
		}
	})
}

func TestRenderReadmeBadges(t *testing.T) {
	t.Parallel()

	doc := Document{
		SkillCategories: []SkillCategoryEntry{{ID: "c", Name: "Category [one]"}},
		Skills: []SkillEntry{
			// A known id with a name that needs every kind of escaping.
			{ID: "go", Name: "C++ A_B-C & x/y?#", Category: "c"},
			// An unknown id is a grey badge. The name is hostile: it must not
			// become a link or an image of its own.
			{ID: "unknown", Name: "[click](https://evil.invalid) ![i](x)", Category: "c"},
			// An unknown id with every character shields.io treats specially.
			{ID: "unknown-2", Name: "A-B_C D)", Category: "c"},
		},
		Contact: Contact{Profiles: []Profile{
			{ID: "m", Platform: "Mastodon [fedi]", URL: "https://social.invalid/@me"},
		}},
	}
	got, err := RenderReadme(doc, "en", ReadmeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	text := string(got)

	for _, want := range []string{
		// The label is escaped for the path: "-" and "_" doubled, the rest percent encoded.
		"![C++ A_B-C & x/y?#](https://img.shields.io/badge/C%2B%2B%20A__B--C%20%26%20x%2Fy%3F%23-%2300ADD8.svg?style=for-the-badge&logo=go&logoColor=white)",
		// The hostile name: brackets escaped in the alt text, every reserved
		// byte percent encoded in the path.
		`![\[click\](https://evil.invalid) !\[i\](x)](https://img.shields.io/badge/%5Bclick%5D%28https%3A%2F%2Fevil.invalid%29%20%21%5Bi%5D%28x%29-%23555555.svg?style=for-the-badge)`,
		// "-" and "_" doubled, the space and the closing parenthesis encoded.
		"![A-B_C D)](https://img.shields.io/badge/A--B__C%20D%29-%23555555.svg?style=for-the-badge)",
		`**Category \[one\]**`,
		// An unknown platform gets a plain badge without a logo.
		`[![Mastodon \[fedi\]](https://img.shields.io/badge/Mastodon%20%5Bfedi%5D-%23555555.svg?style=for-the-badge)](https://social.invalid/@me)`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("block lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "logo=&") || strings.HasSuffix(strings.TrimSpace(text), "logo=") {
		t.Errorf("a badge names an empty logo:\n%s", text)
	}
	// A link or an image opens with an unescaped "](". The hostile name carries
	// one only escaped, so none points at the name's own URL.
	if regexp.MustCompile(`[^\\]\]\(https://evil\.invalid`).MatchString(text) {
		t.Errorf("a skill name became a link or an image:\n%s", text)
	}
	if strings.Contains(text, "Also:") {
		t.Errorf("a skill is listed as text:\n%s", text)
	}
}

func TestBadgeTable(t *testing.T) {
	t.Parallel()

	// Every entry is a six digit hex colour and a plain slug, so a typo cannot
	// break a URL, and a logo colour is one shields.io knows.
	hex := regexp.MustCompile(`^[0-9A-F]{6}$`)
	slug := regexp.MustCompile(`^[a-z0-9]+$`)
	check := func(t *testing.T, name string, spec badgeSpec) {
		t.Helper()
		if !hex.MatchString(spec.color) || (spec.logo != "" && !slug.MatchString(spec.logo)) ||
			(spec.logoColor != "" && spec.logoColor != "black") {
			t.Errorf("%s: bad badge spec %+v", name, spec)
		}
	}
	for id, spec := range skillBadges {
		check(t, id, spec)
	}
	for platform, spec := range platformBadges {
		check(t, platform, spec)
		if platform != strings.ToLower(platform) {
			t.Errorf("platform key %q is not lower case", platform)
		}
	}
}

// TestRenderReadmeKeepsPrivateSectionsOut proves a profile README, the most
// public sink there is, carries none of the sections the block leaves out. The
// model has no visibility field (docs/concepts/cv.md, "No visibility"), so the
// gate is the section list of the renderer.
func TestRenderReadmeKeepsPrivateSectionsOut(t *testing.T) {
	t.Parallel()

	// The block with and without the stats: the stats add URLs, and none of
	// them may carry anything but the user name.
	for _, opts := range []ReadmeOptions{{}, {GithubUser: readmeUser}} {
		got, err := RenderReadme(readmeDocument(), "en", opts)
		if err != nil {
			t.Fatalf("RenderReadme() error = %v", err)
		}
		for _, banned := range []string{
			"SENTINEL", "sentinel", "example.com", "Example Street", "@",
			// The sections the block leaves out since the owner's decision of 2026-11-29.
			"Example Employer", "Old Employer", "Example University", "Example Certificate", "English",
		} {
			if strings.Contains(string(got), banned) {
				t.Errorf("block %+v contains %q:\n%s", opts, banned, got)
			}
		}
	}
}

// TestRenderReadmeProfilesAreTheOnlyContactData proves the public profile URLs
// reach the block and the rest of the contact section stays out of it: the
// email, the address and every profile field that is not a public URL.
func TestRenderReadmeProfilesAreTheOnlyContactData(t *testing.T) {
	t.Parallel()

	doc := readmeDocument()
	doc.Contact.Email = "SENTINEL-EMAIL@mail.invalid"
	doc.Contact.Address = &Address{Street: "SENTINEL-STREET", City: "SENTINEL-CITY"}
	got, err := RenderReadme(doc, "en", ReadmeOptions{GithubUser: readmeUser})
	if err != nil {
		t.Fatal(err)
	}
	text := string(got)
	for _, want := range []string{"https://github.com/example-org", "https://www.linkedin.com/in/example-person"} {
		if !strings.Contains(text, want) {
			t.Errorf("block lacks the profile %q:\n%s", want, text)
		}
	}
	for _, banned := range []string{"SENTINEL", "mail.invalid", "@"} {
		if strings.Contains(text, banned) {
			t.Errorf("block contains %q:\n%s", banned, text)
		}
	}
}

func TestRenderReadmeIsDeterministic(t *testing.T) {
	t.Parallel()

	a, errA := RenderReadme(readmeDocument(), "en", ReadmeOptions{GithubUser: readmeUser})
	b, errB := RenderReadme(readmeDocument(), "en", ReadmeOptions{GithubUser: readmeUser})
	if errA != nil || errB != nil {
		t.Fatalf("errors: %v, %v", errA, errB)
	}
	if !bytes.Equal(a, b) {
		t.Errorf("two renders differ")
	}
}

// profileDoc is a document whose only content is one contact profile.
func profileDoc(rawURL string) Document {
	return Document{Contact: Contact{Profiles: []Profile{{ID: "p", Platform: "Site", URL: rawURL}}}}
}

func TestRenderReadmeRefusals(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		doc     Document
		lang    string
		opts    ReadmeOptions
		wantErr error
	}{
		{name: "unknown language", doc: Document{}, lang: "fr"},
		{
			name:    "text carrying the end marker",
			doc:     Document{Projects: []ProjectEntry{{ID: "p", GithubRepo: "example/repo", Description: "A " + ReadmeEndMarker}}},
			lang:    "en",
			wantErr: ErrReadmeMarkerInContent,
		},
		{
			name:    "text carrying the begin marker",
			doc:     Document{Skills: []SkillEntry{{ID: "x", Name: ReadmeBeginMarker, Category: "c"}}, SkillCategories: []SkillCategoryEntry{{ID: "c", Name: "C"}}},
			lang:    "en",
			wantErr: ErrReadmeMarkerInContent,
		},
		{
			name:    "an unclosed comment opener in a project description",
			doc:     Document{Projects: []ProjectEntry{{ID: "p", GithubRepo: "example/repo", Description: "Fine <!-- hides the rest"}}},
			lang:    "en",
			wantErr: ErrReadmeUnsafeContent,
		},
		{
			name:    "a comment opener in a skill name",
			doc:     Document{Skills: []SkillEntry{{ID: "x", Name: "<!--", Category: "c"}}, SkillCategories: []SkillCategoryEntry{{ID: "c", Name: "C"}}},
			lang:    "en",
			wantErr: ErrReadmeUnsafeContent,
		},
		{
			name:    "a repository that is not owner/name",
			doc:     Document{Projects: []ProjectEntry{{ID: "p", GithubRepo: "example/repo/../x", Description: "d"}}},
			lang:    "en",
			wantErr: ErrReadmeUnsafeContent,
		},
		{
			name:    "a repository with a link closing character",
			doc:     Document{Projects: []ProjectEntry{{ID: "p", GithubRepo: "example/repo)x", Description: "d"}}},
			lang:    "en",
			wantErr: ErrReadmeUnsafeContent,
		},
		{
			name:    "a comment opener in the name of a skill that gets a badge",
			doc:     Document{Skills: []SkillEntry{{ID: "go", Name: "Go <!--", Category: "c"}}, SkillCategories: []SkillCategoryEntry{{ID: "c", Name: "C"}}},
			lang:    "en",
			wantErr: ErrReadmeUnsafeContent,
		},
		{
			name:    "the end marker in the name of a skill that gets a badge",
			doc:     Document{Skills: []SkillEntry{{ID: "go", Name: ReadmeEndMarker, Category: "c"}}, SkillCategories: []SkillCategoryEntry{{ID: "c", Name: "C"}}},
			lang:    "en",
			wantErr: ErrReadmeMarkerInContent,
		},
		{
			name:    "a comment opener in a profile platform",
			doc:     Document{Contact: Contact{Profiles: []Profile{{ID: "p", Platform: "<!--", URL: "https://example.org/me"}}}},
			lang:    "en",
			wantErr: ErrReadmeUnsafeContent,
		},
		{
			name:    "an unknown language with a user",
			doc:     Document{},
			lang:    "fr",
			opts:    ReadmeOptions{GithubUser: readmeUser},
			wantErr: nil,
		},
		{name: "a user with a space", opts: ReadmeOptions{GithubUser: "a b"}, wantErr: ErrReadmeInvalidUser},
		{name: "a user with a query separator", opts: ReadmeOptions{GithubUser: "me&theme=x"}, wantErr: ErrReadmeInvalidUser},
		{name: "a user with a path", opts: ReadmeOptions{GithubUser: "me/../x"}, wantErr: ErrReadmeInvalidUser},
		{name: "a user with a link closing character", opts: ReadmeOptions{GithubUser: "me)"}, wantErr: ErrReadmeInvalidUser},
		{name: "a user with a leading hyphen", opts: ReadmeOptions{GithubUser: "-me"}, wantErr: ErrReadmeInvalidUser},
		{name: "a user with a trailing hyphen", opts: ReadmeOptions{GithubUser: "me-"}, wantErr: ErrReadmeInvalidUser},
		{name: "a user with a newline", opts: ReadmeOptions{GithubUser: "me\nx"}, wantErr: ErrReadmeInvalidUser},
		{name: "a user of 40 characters", opts: ReadmeOptions{GithubUser: strings.Repeat("a", 40)}, wantErr: ErrReadmeInvalidUser},
		{name: "a profile over http", doc: profileDoc("http://example.org/me"), wantErr: ErrReadmeUnsafeContent},
		{name: "a profile that is a mail address", doc: profileDoc("mailto:me@example.org"), wantErr: ErrReadmeUnsafeContent},
		{name: "a profile with a script scheme", doc: profileDoc("javascript:alert(1)"), wantErr: ErrReadmeUnsafeContent},
		{name: "a profile with user information", doc: profileDoc("https://me:secret@example.org/me"), wantErr: ErrReadmeUnsafeContent},
		{name: "a profile without a host", doc: profileDoc("https:///me"), wantErr: ErrReadmeUnsafeContent},
		{name: "a profile with a link closing character", doc: profileDoc("https://example.org/me)x"), wantErr: ErrReadmeUnsafeContent},
		{name: "a profile with a space", doc: profileDoc("https://example.org/m e"), wantErr: ErrReadmeUnsafeContent},
		{name: "an empty profile url", doc: profileDoc(""), wantErr: ErrReadmeUnsafeContent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			lang := tt.lang
			if lang == "" {
				lang = "en"
			}
			out, err := RenderReadme(tt.doc, lang, tt.opts)
			if err == nil {
				t.Fatalf("RenderReadme() = %q, want an error", out)
			}
			if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
				t.Errorf("error = %v, want %v", err, tt.wantErr)
			}
			if out != nil {
				t.Errorf("output = %q, want none on error", out)
			}
		})
	}
}

func TestReplaceReadmeBlock(t *testing.T) {
	t.Parallel()

	block := []byte(ReadmeBeginMarker + "\nNEW\n" + ReadmeEndMarker + "\n")

	tests := []struct {
		name    string
		readme  string
		want    string
		wantErr error
	}{
		{
			name:   "text around the block stays byte for byte",
			readme: "# Hi \r\n\ttabs  and trailing  \n\n" + ReadmeBeginMarker + "\nOLD\n" + ReadmeEndMarker + "\n\nBye \xff\n",
			want:   "# Hi \r\n\ttabs  and trailing  \n\n" + ReadmeBeginMarker + "\nNEW\n" + ReadmeEndMarker + "\n\nBye \xff\n",
		},
		{
			name:   "an empty block between the markers",
			readme: ReadmeBeginMarker + ReadmeEndMarker,
			want:   ReadmeBeginMarker + "\nNEW\n" + ReadmeEndMarker,
		},
		{
			name:   "no newline after the end marker",
			readme: "a\n" + ReadmeBeginMarker + "\nOLD\n" + ReadmeEndMarker,
			want:   "a\n" + ReadmeBeginMarker + "\nNEW\n" + ReadmeEndMarker,
		},
		{
			name:   "a CRLF README gets a CRLF block",
			readme: "a\r\n" + ReadmeBeginMarker + "\r\nOLD\r\n" + ReadmeEndMarker + "\r\nb\r\n",
			want:   "a\r\n" + ReadmeBeginMarker + "\r\nNEW\r\n" + ReadmeEndMarker + "\r\nb\r\n",
		},
		{
			name:   "a CRLF after the end marker only",
			readme: ReadmeBeginMarker + "OLD" + ReadmeEndMarker + "\r\n",
			want:   ReadmeBeginMarker + "\r\nNEW\r\n" + ReadmeEndMarker + "\r\n",
		},
		{name: "no marker at all", readme: "# Hi\n", wantErr: ErrReadmeMarkerMissing},
		{name: "empty readme", readme: "", wantErr: ErrReadmeMarkerMissing},
		{name: "begin marker only", readme: ReadmeBeginMarker + "\n", wantErr: ErrReadmeMarkerMissing},
		{name: "end marker only", readme: ReadmeEndMarker + "\n", wantErr: ErrReadmeMarkerMissing},
		{
			name:    "two blocks",
			readme:  ReadmeBeginMarker + ReadmeEndMarker + "\n" + ReadmeBeginMarker + ReadmeEndMarker,
			wantErr: ErrReadmeMarkerDuplicate,
		},
		{
			name:    "a second begin marker",
			readme:  ReadmeBeginMarker + ReadmeBeginMarker + ReadmeEndMarker,
			wantErr: ErrReadmeMarkerDuplicate,
		},
		{
			name:    "a second end marker",
			readme:  ReadmeBeginMarker + ReadmeEndMarker + ReadmeEndMarker,
			wantErr: ErrReadmeMarkerDuplicate,
		},
		{
			name:    "end before begin",
			readme:  ReadmeEndMarker + "\n" + ReadmeBeginMarker + "\n",
			wantErr: ErrReadmeMarkerOrder,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := ReplaceReadmeBlock([]byte(tt.readme), block)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("error = %v, want %v", err, tt.wantErr)
				}
				if got != nil {
					t.Errorf("output = %q, want none on error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ReplaceReadmeBlock() error = %v", err)
			}
			if string(got) != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestReplaceReadmeBlockIsIdempotent(t *testing.T) {
	t.Parallel()

	block, err := RenderReadme(readmeDocument(), "en", ReadmeOptions{GithubUser: readmeUser})
	if err != nil {
		t.Fatal(err)
	}
	readme := []byte("intro\n\n" + ReadmeBeginMarker + "\nstale\n" + ReadmeEndMarker + "\n\noutro\n")

	once, err := ReplaceReadmeBlock(readme, block)
	if err != nil {
		t.Fatal(err)
	}
	twice, err := ReplaceReadmeBlock(once, block)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(once, twice) {
		t.Errorf("second replacement changed the README:\n%s\n---\n%s", once, twice)
	}
	if !bytes.HasPrefix(once, []byte("intro\n\n")) || !bytes.HasSuffix(once, []byte("\n\noutro\n")) {
		t.Errorf("text around the block changed:\n%s", once)
	}

	crlf := []byte("intro\r\n" + ReadmeBeginMarker + "\r\nstale\r\n" + ReadmeEndMarker + "\r\noutro\r\n")
	first, err := ReplaceReadmeBlock(crlf, block)
	if err != nil {
		t.Fatal(err)
	}
	second, err := ReplaceReadmeBlock(first, block)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Errorf("second replacement changed the CRLF README")
	}
	if bytes.Contains(bytes.ReplaceAll(first, []byte("\r\n"), nil), []byte("\n")) {
		t.Errorf("a bare LF is left in the CRLF README:\n%q", first)
	}
}
