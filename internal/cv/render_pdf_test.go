// SPDX-License-Identifier: Apache-2.0

package cv

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

// pdfNow is the fixed date every typst test renders at, so expiry and the
// footer's date line are stable.
var pdfNow = time.Date(2026, time.November, 20, 12, 0, 0, 0, time.UTC)

// pdfOpts renders at pdfNow with a photo, as the release does.
var pdfOpts = TypstOptions{Now: pdfNow, Photo: true}

func renderSource(t *testing.T, doc Document, lang string) string {
	t.Helper()
	got, err := RenderTypst(doc, lang, pdfOpts)
	if err != nil {
		t.Fatalf("RenderTypst() error = %v", err)
	}
	return string(got)
}

// TestRenderTypstGolden pins the generated typst source, not the PDF bytes.
// Rewrite the files with:
//
//	go test ./internal/cv -run TestRenderTypstGolden -update
func TestRenderTypstGolden(t *testing.T) {
	t.Parallel()

	for _, lang := range Languages {
		t.Run(lang, func(t *testing.T) {
			t.Parallel()

			got, err := RenderTypst(goldenDocument(lang), lang, pdfOpts)
			if err != nil {
				t.Fatalf("RenderTypst() error = %v", err)
			}

			path := filepath.Join("testdata", "render", "full."+lang+".golden.typ")
			if *update {
				if err := os.WriteFile(path, got, 0o644); err != nil { //nolint:gosec // A golden file of the test.
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path) //nolint:gosec // A golden file of the test.
			if err != nil {
				t.Fatalf("read golden file: %v (run with -update to create it)", err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("output differs from %s, run with -update and review the diff\n--- got\n%s\n--- want\n%s", path, got, want)
			}
		})
	}
}

func TestRenderTypstExpiry(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		validUntil string
		want       string
		notWant    string
	}{
		"past is expired":            {validUntil: "2026-01", want: `marker: "expired Jan 2026"`, notWant: "valid until"},
		"previous month is expired":  {validUntil: "2026-10", want: `marker: "expired Oct 2026"`, notWant: "valid until"},
		"current month is still due": {validUntil: "2026-11", want: `place: "Body · valid until Nov 2026"`, notWant: `marker: "`},
		"future is valid":            {validUntil: "2030-05", want: `place: "Body · valid until May 2030"`, notWant: `marker: "`},
		"none prints no status":      {validUntil: "", want: `place: "Body")`, notWant: "valid until"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			doc := Document{Certificates: []CertificateEntry{
				{ID: "c", Name: "Cert", Issuer: "Body", Issued: "2023-01", ValidUntil: tc.validUntil},
			}}
			src := renderSource(t, doc, "en")
			if !strings.Contains(src, tc.want) {
				t.Errorf("source lacks %q:\n%s", tc.want, src)
			}
			if strings.Contains(src, tc.notWant) {
				t.Errorf("source contains %q:\n%s", tc.notWant, src)
			}
		})
	}

	t.Run("german wording", func(t *testing.T) {
		t.Parallel()

		doc := Document{Certificates: []CertificateEntry{
			{ID: "c", Name: "Zert", Issuer: "Stelle", Issued: "2023-01", ValidUntil: "2026-01"},
		}}
		if src := renderSource(t, doc, "de"); !strings.Contains(src, `marker: "abgelaufen Jan. 2026"`) {
			t.Errorf("source lacks the German expiry marker:\n%s", src)
		}
	})
}

// TestRenderTypstLanguageLevels pins the wording of each language level, in
// both files.
func TestRenderTypstLanguageLevels(t *testing.T) {
	t.Parallel()

	want := map[string]map[Level]string{
		"de": {
			LevelExpert: "Muttersprache", LevelProficient: "fließend",
			LevelWorking: "gute Kenntnisse", LevelFamiliar: "Grundkenntnisse",
		},
		"en": {
			LevelExpert: "native", LevelProficient: "fluent",
			LevelWorking: "good working knowledge", LevelFamiliar: "basic",
		},
	}
	for lang, words := range want {
		for level, word := range words {
			t.Run(lang+"/"+string(level), func(t *testing.T) {
				t.Parallel()

				doc := Document{
					Languages: []LanguageEntry{{ID: "l", Name: "Tongue", Level: level}},
					Contact:   Contact{Email: "a@example.com"},
				}
				if src := renderSource(t, doc, lang); !strings.Contains(src, `"Tongue (`+word+`)"`) {
					t.Errorf("source lacks %q:\n%s", "Tongue ("+word+")", src)
				}
			})
		}
	}

	t.Run("every level has a word in every language", func(t *testing.T) {
		t.Parallel()

		for lang, l := range pdfLabels {
			for _, level := range levels {
				if l.LangLevels[level] == "" {
					t.Errorf("%s: no word for %s", lang, level)
				}
			}
		}
	})

	t.Run("an unknown level fails", func(t *testing.T) {
		t.Parallel()

		doc := Document{Languages: []LanguageEntry{{ID: "l", Name: "Tongue", Level: "guru"}}}
		if _, err := RenderTypst(doc, "en", pdfOpts); err == nil || !strings.Contains(err.Error(), "guru") {
			t.Errorf("error = %v, want one naming the level", err)
		}
	})
}

// TestRenderTypstSkillCategories proves the grouping: categories in display
// order, strong skills as chips and the others as text, both in file order
// and without a trailing part in parentheses, and no trace of an empty
// category or an empty group.
func TestRenderTypstSkillCategories(t *testing.T) {
	t.Parallel()

	one := 1
	doc := Document{
		SkillCategories: []SkillCategoryEntry{
			{ID: "cloud", Name: "Cloud"},
			{ID: "empty", Name: "Nobody Here"},
			{ID: "code", Name: "Code", Order: &one},
			{ID: "security", Name: "Security"},
			{ID: "tools", Name: "Tools"},
		},
		Skills: []SkillEntry{
			{ID: "m", Name: "Magnum", Level: LevelFamiliar, Category: "cloud"},
			{ID: "a", Name: "Ansible", Level: LevelWorking, Category: "cloud"},
			{ID: "b", Name: "Bash", Level: LevelFamiliar, Category: "code"},
			{ID: "i", Name: "Infrastructure as Code (IaC)", Level: LevelProficient, Category: "cloud"},
			{ID: "k", Name: "Kubernetes", Level: LevelExpert, Category: "cloud"},
			{ID: "g", Name: "Go", Level: LevelProficient, Category: "code"},
			{ID: "s", Name: "Secret scanning (gitleaks)", Level: LevelWorking, Category: "security"},
			{ID: "t", Name: "Git", Level: LevelProficient, Category: "tools"},
		},
	}
	tests := map[string]struct {
		lang        string
		skillLevels bool
		want        []string
	}{
		"english": {lang: "en", want: []string{
			`skills("Code", ("", true, ("Go", )), ("Also", false, ("Bash", ))),`,
			`skills("Cloud", ("", true, ("Infrastructure as Code", "Kubernetes", )), ("Also", false, ("Magnum", "Ansible", ))),`,
			`skills("Security", ("Also", false, ("Secret scanning", ))),`,
			`skills("Tools", ("", true, ("Git", ))),`,
		}},
		"german": {lang: "de", want: []string{
			`skills("Code", ("", true, ("Go", )), ("Außerdem", false, ("Bash", ))),`,
		}},
		"english with levels": {lang: "en", skillLevels: true, want: []string{
			`skills("Code", ("Proficient", true, ("Go", )), ("Familiar", false, ("Bash", ))),`,
			`skills("Cloud", ("Expert", true, ("Kubernetes", )), ("Proficient", true, ("Infrastructure as Code", )), ("Working knowledge", false, ("Ansible", )), ("Familiar", false, ("Magnum", ))),`,
			`skills("Security", ("Working knowledge", false, ("Secret scanning", ))),`,
			`skills("Tools", ("Proficient", true, ("Git", ))),`,
		}},
		"german with levels": {lang: "de", skillLevels: true, want: []string{
			`skills("Code", ("Vertiefte Kenntnisse", true, ("Go", )), ("Grundkenntnisse", false, ("Bash", ))),`,
			`skills("Security", ("Gute Kenntnisse", false, ("Secret scanning", ))),`,
		}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := RenderTypst(doc, tc.lang, TypstOptions{Now: pdfNow, SkillLevels: tc.skillLevels})
			if err != nil {
				t.Fatalf("RenderTypst() error = %v", err)
			}
			src := string(got)
			last := -1
			for _, want := range tc.want {
				at := strings.Index(src, want)
				if at < 0 {
					t.Errorf("source lacks %s:\n%s", want, src)
				} else if at < last {
					t.Errorf("%s is out of order:\n%s", want, src)
				}
				last = at
			}
			if strings.Contains(src, "Nobody Here") {
				t.Errorf("the empty category is printed:\n%s", src)
			}
			if !tc.skillLevels && strings.Contains(src, pdfLabels[tc.lang].SkillLevels[LevelProficient]) {
				t.Errorf("source prints a skill level:\n%s", src)
			}
		})
	}

	t.Run("no skill at all leaves the section out", func(t *testing.T) {
		t.Parallel()

		doc := Document{SkillCategories: []SkillCategoryEntry{{ID: "empty", Name: "Nobody Here"}}}
		src := renderSource(t, doc, "en")
		if strings.Contains(src, `#section("Skills"`) || strings.Contains(src, `skills("`) || strings.Contains(src, "Nobody") {
			t.Errorf("source prints a skills section without skills:\n%s", src)
		}
	})

	t.Run("an unknown category fails", func(t *testing.T) {
		t.Parallel()

		doc := Document{Skills: []SkillEntry{{ID: "s", Name: "Go", Level: LevelExpert, Category: "missing"}}}
		if _, err := RenderTypst(doc, "en", pdfOpts); err == nil || !strings.Contains(err.Error(), "missing") {
			t.Errorf("error = %v, want one naming the category", err)
		}
	})
}

// TestRenderTypstLevelWords proves that every level has a word in every language and that the
// level of a language prints with and without skill levels.
func TestRenderTypstLevelWords(t *testing.T) {
	t.Parallel()

	for _, lang := range Languages {
		for _, level := range levels {
			if pdfLabels[lang].SkillLevels[level] == "" {
				t.Errorf("%s: skill level %q has no word", lang, level)
			}
		}
		for _, skillLevels := range []bool{false, true} {
			doc := Document{Languages: []LanguageEntry{{ID: "l", Name: "German", Level: LevelExpert}}}
			got, err := RenderTypst(doc, lang, TypstOptions{Now: pdfNow, SkillLevels: skillLevels})
			if err != nil {
				t.Fatalf("RenderTypst(%s) error = %v", lang, err)
			}
			want := "German (" + pdfLabels[lang].LangLevels[LevelExpert] + ")"
			if !strings.Contains(string(got), want) {
				t.Errorf("%s with skill levels %t: source lacks %q", lang, skillLevels, want)
			}
		}
	}
}

func TestRenderTypstOmitsEmptySections(t *testing.T) {
	t.Parallel()

	doc := Document{
		Experience: []ExperienceEntry{{ID: "e", Employer: "Acme", Title: "Engineer", Start: "2020-01"}},
		Contact:    Contact{Email: "a@example.com"},
	}
	src := renderSource(t, doc, "en")
	if n := strings.Count(src, "#section("); n != 1 {
		t.Errorf("sections = %d, want 1 (experience only):\n%s", n, src)
	}
	if !strings.Contains(src, `#section("Experience")`) {
		t.Errorf("experience section missing:\n%s", src)
	}
}

// TestRenderTypstHeader covers the top of page one: the headline, the facts,
// the photo, and the footer's date line.
func TestRenderTypstHeader(t *testing.T) {
	t.Parallel()

	doc := Document{
		Experience: []ExperienceEntry{
			{ID: "old", Employer: "Old", Title: "Past Role", Start: "2018-01", End: "2019-01"},
			{ID: "now", Employer: "Acme", Title: "Platform Engineer", Start: "2020-01"},
			{ID: "side", Employer: "Self", Title: "Side Role", Start: "2021-01"},
		},
		Languages: []LanguageEntry{{ID: "l", Name: "German", Level: LevelExpert}},
		Contact: Contact{
			Email: "a@example.com", Address: &Address{City: "Aachen"},
			Profiles: []Profile{{ID: "p", Platform: "GitHub", URL: "https://example.com/handle"}},
		},
	}

	t.Run("the facts", func(t *testing.T) {
		t.Parallel()

		place := `fact("Place", ("Aachen", )),`
		email := `fact("Email", (link("mailto:a@example.com", "a@example.com"), )),`
		languages := `fact("Languages", ("German (native)", )),`
		profiles := `fact("Profiles", (link("https://example.com/handle", "GitHub: handle"), )),`
		tests := map[string]struct {
			change  func(*Document)
			omit    bool
			columns string
			want    []string
		}{
			"all":              {columns: "0.55fr, 1fr, 1fr, 1.1fr, ", want: []string{place, email, languages, profiles}},
			"no address":       {change: func(d *Document) { d.Contact.Address = nil }, columns: "1fr, 1fr, 1.1fr, ", want: []string{email, languages, profiles}},
			"no profiles":      {change: func(d *Document) { d.Contact.Profiles = nil }, columns: "0.55fr, 1fr, 1fr, ", want: []string{place, email, languages}},
			"no languages":     {change: func(d *Document) { d.Languages = nil }, columns: "0.55fr, 1fr, 1.1fr, ", want: []string{place, email, profiles}},
			"contact left out": {omit: true, columns: "1fr, ", want: []string{languages}},
			"nothing":          {change: func(d *Document) { d.Languages = nil }, omit: true},
		}
		for name, tc := range tests {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				changed := doc
				if tc.change != nil {
					tc.change(&changed)
				}
				got, err := RenderTypst(changed, "en", TypstOptions{Now: pdfNow, OmitContact: tc.omit})
				if err != nil {
					t.Fatal(err)
				}
				src := string(got)
				if n := strings.Count(src, "  fact("); n != len(tc.want) {
					t.Errorf("facts = %d, want %d:\n%s", n, len(tc.want), src)
				}
				for _, want := range tc.want {
					if !strings.Contains(src, want) {
						t.Errorf("source lacks %s:\n%s", want, src)
					}
				}
				if tc.columns != "" && !strings.Contains(src, "columns: ("+tc.columns+")") {
					t.Errorf("source lacks the columns %q:\n%s", tc.columns, src)
				}
				if tc.omit {
					for _, value := range []string{"mailto:", "example.com", "Aachen", "handle"} {
						if strings.Contains(src, value) {
							t.Errorf("source still contains %q:\n%s", value, src)
						}
					}
				}
			})
		}
	})

	t.Run("the headline", func(t *testing.T) {
		t.Parallel()

		msc := EducationEntry{ID: "m", Degree: "M.Sc. Physics (part-time)", Start: "2021-01", End: "2023-02"}
		bsc := EducationEntry{ID: "b", Degree: "B.Sc. Physics", Start: "2017-01", End: "2020-02"}
		phd := EducationEntry{ID: "d", Degree: "Ph.D.", Start: "2016-01"}
		tests := map[string]struct {
			jobs    []ExperienceEntry
			degrees []EducationEntry
			want    string
		}{
			"the first ongoing job and the latest degree": {doc.Experience, []EducationEntry{bsc, msc}, "Platform Engineer, M.Sc. Physics"},
			"an open degree is the latest":                {doc.Experience, []EducationEntry{msc, phd, bsc}, "Platform Engineer, Ph.D."},
			"no ongoing job":                              {doc.Experience[:1], []EducationEntry{bsc}, "B.Sc. Physics"},
			"no degree":                                   {doc.Experience, nil, "Platform Engineer"},
			"neither":                                     {doc.Experience[:1], nil, ""},
		}
		for name, tc := range tests {
			if got := headline(Document{Experience: tc.jobs, Education: tc.degrees}); got != tc.want {
				t.Errorf("%s: headline() = %q, want %q", name, got, tc.want)
			}
		}
	})

	t.Run("the footer carries the render month", func(t *testing.T) {
		t.Parallel()

		for lang, want := range map[string]string{"de": `"Stand: November 2026"`, "en": `"As of November 2026"`} {
			if src := renderSource(t, doc, lang); !strings.Contains(src, want) {
				t.Errorf("%s: source lacks %s", lang, want)
			}
		}
		march := TypstOptions{Now: time.Date(2027, time.March, 1, 0, 0, 0, 0, time.UTC)}
		got, err := RenderTypst(doc, "de", march)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(got), `"Stand: März 2027"`) {
			t.Errorf("source lacks the March date line:\n%s", got)
		}
	})

	t.Run("without a photo the header places none", func(t *testing.T) {
		t.Parallel()

		got, err := RenderTypst(doc, "en", TypstOptions{Now: pdfNow})
		if err != nil {
			t.Fatal(err)
		}
		if src := string(got); strings.Contains(src, "image(") {
			t.Errorf("source without a photo still places one:\n%s", src)
		}
	})
}

// TestRenderTypstFormatsNumbersPerLanguage covers a grade or score that is a
// plain decimal number: it prints with the decimal separator of the PDF's
// language, whatever the data file wrote. Anything else prints as written.
func TestRenderTypstFormatsNumbersPerLanguage(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		lang  string
		input string
		want  string
	}{
		{name: "comma in english", lang: "en", input: "1,6", want: "1.6"},
		{name: "point in english", lang: "en", input: "1.6", want: "1.6"},
		{name: "point in german", lang: "de", input: "1.6", want: "1,6"},
		{name: "comma in german", lang: "de", input: "1,6", want: "1,6"},
		{name: "whole number", lang: "en", input: "1", want: "1"},
		{name: "text with a number", lang: "en", input: "sehr gut (1,3)", want: "sehr gut (1,3)"},
		{name: "two separators", lang: "en", input: "1,2,3", want: "1,2,3"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := Document{
				Education:   []EducationEntry{{ID: "u", Institution: "Uni", Degree: "BSc", Start: "2015-10", Grade: tc.input}},
				ExamResults: []ExamResultEntry{{ID: "x", Name: "Exam", Score: tc.input, Date: "2019-01"}},
			}
			src := renderSource(t, doc, tc.lang)
			grade := pdfLabels[tc.lang].Grade
			for _, want := range []string{
				`place: "Uni · ` + grade + ` ` + tc.want + `"`,
				`place: "` + tc.want + `"`,
			} {
				if !strings.Contains(src, want) {
					t.Errorf("source lacks %s:\n%s", want, src)
				}
			}
		})
	}
}

func TestRenderTypstEscapesData(t *testing.T) {
	t.Parallel()

	doc := Document{Experience: []ExperienceEntry{{
		ID: "e", Employer: "A", Title: `Say "hi" \ #set page(width: 1pt) $x$`, Start: "2020-01",
		Summary: "line one\n\n  line two",
	}}}
	src := renderSource(t, doc, "en")
	for _, want := range []string{
		`"Say \"hi\" \\ #set page(width: 1pt) $x$"`,
		`body: "line one line two"`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("source lacks %s:\n%s", want, src)
		}
	}
}

func TestRenderTypstFailsLoudly(t *testing.T) {
	t.Parallel()

	good := Document{Experience: []ExperienceEntry{{ID: "e", Employer: "A", Title: "T", Start: "2020-01"}}}

	t.Run("a blank required text", func(t *testing.T) {
		t.Parallel()

		doc := good
		doc.Experience = []ExperienceEntry{{ID: "e", Employer: "A", Title: " \n", Start: "2020-01"}}
		if _, err := RenderTypst(doc, "en", pdfOpts); err == nil || !strings.Contains(err.Error(), "blank") {
			t.Errorf("error = %v, want a blank text error", err)
		}
	})

	t.Run("a template field the model does not hold", func(t *testing.T) {
		t.Parallel()

		_, err := renderTypst(`{{s .Name}}{{s .NoSuchField}}`, good, "en", pdfOpts)
		if err == nil || !strings.Contains(err.Error(), "NoSuchField") {
			t.Errorf("error = %v, want one naming NoSuchField", err)
		}
	})

	t.Run("a template syntax error", func(t *testing.T) {
		t.Parallel()

		if _, err := renderTypst(`{{if}}`, good, "en", pdfOpts); err == nil {
			t.Error("error = nil, want a parse error")
		}
	})

	t.Run("an unknown language", func(t *testing.T) {
		t.Parallel()

		if _, err := RenderTypst(good, "fr", pdfOpts); err == nil {
			t.Error("error = nil, want an unknown language error")
		}
	})

	t.Run("an engagement of an unknown experience", func(t *testing.T) {
		t.Parallel()

		doc := good
		doc.Engagements = []EngagementEntry{{ID: "g", Experience: "missing", Title: "T", Summary: "S"}}
		if _, err := RenderTypst(doc, "en", pdfOpts); err == nil || !strings.Contains(err.Error(), "missing") {
			t.Errorf("error = %v, want one naming the experience", err)
		}
	})

	t.Run("a pdf row with an unknown id", func(t *testing.T) {
		t.Parallel()

		doc := good
		doc.PDF.Experience = []PDFRow{{IDs: []string{"missing"}}}
		if _, err := RenderTypst(doc, "en", pdfOpts); err == nil || !strings.Contains(err.Error(), `unknown entry "missing"`) {
			t.Errorf("error = %v, want one naming the entry", err)
		}
	})

	t.Run("an unknown skill level", func(t *testing.T) {
		t.Parallel()

		doc := good
		doc.SkillCategories = []SkillCategoryEntry{{ID: "c", Name: "C"}}
		doc.Skills = []SkillEntry{{ID: "s", Name: "Go", Level: "guru", Category: "c"}}
		if _, err := RenderTypst(doc, "en", pdfOpts); err == nil || !strings.Contains(err.Error(), "guru") {
			t.Errorf("error = %v, want one naming the level", err)
		}
	})
}

// TestRenderTypstPrintsEverySection proves each printed section reaches the
// source in its place, by a marker text unique to its entries, and that what
// the page budget leaves out stays out.
func TestRenderTypstPrintsEverySection(t *testing.T) {
	t.Parallel()

	src := renderSource(t, goldenDocument("en"), "en")
	last := -1
	for _, want := range []string{
		"English en (fluent)", `#section("Experience")`, "Summary one en.",
		`#section("Projects")`, `"Cloud en", place: "Example Employer en · Example Industry en", body: "Deployment en"`, "Other engagement text en.",
		`#section("Education")`, "Grade 0,0 en", "Degree summary en.",
		`#section("Skills")`, "Kubernetes en",
		`#section("Awards and certificates")`, "Certificate en", "Award text en.",
		`#section("Volunteering")`, "Volunteer text en.",
		`#section("Exam results")`, "Exam text en.", `#section("Courses")`, `"Course en", place: "Example Academy en"`,
		`#section("Publications")`, "Article text en.", `#section("Patents")`, "Patent text en.",
		`#section("Memberships")`, "Example Society en", `#section("References")`, "Example Person",
	} {
		at := strings.Index(src, want)
		if at < 0 {
			t.Errorf("source lacks %q", want)
		} else if at < last {
			t.Errorf("%q is out of order", want)
		}
		last = at
	}
	for _, notWant := range []string{
		"example/repo", "Project text en.", // the repository projects
		"Education en",          // the cause of a volunteering entry
		"Full-time en",          // the employment type
		"Engagement text en.\"", // the long text of an engagement with a short one
		"Example Engagement en", // the long title of an engagement with a short one
	} {
		if strings.Contains(src, notWant) {
			t.Errorf("source prints %q", notWant)
		}
	}
}

// TestRenderTypstLayout covers the rows of the PDF layout: without rows every
// entry prints from its own fields, with rows entries group, move and take
// other texts.
func TestRenderTypstLayout(t *testing.T) {
	t.Parallel()

	doc := Document{
		Experience: []ExperienceEntry{
			{ID: "job", Employer: "Acme", Title: "Engineer", Start: "2022-01", Location: "Aachen, Germany, hybrid", Summary: "Long text."},
			{ID: "tutor-2", Employer: "University", Title: "Tutor two", Start: "2021-04", End: "2021-07"},
			{ID: "tutor-1", Employer: "University", Title: "Tutor one", Start: "2020-10", End: "2021-09"},
		},
		Engagements: []EngagementEntry{
			{ID: "cloud", Experience: "job", Title: "Long cloud", Summary: "Long.", ShortTitle: "Cloud", ShortText: "Short.", Industry: "Public sector", Start: "2026"},
			{ID: "shop", Experience: "job", Title: "Shop", Summary: "Whole text.", Start: "2025", End: "2025"},
		},
		Education: []EducationEntry{
			{ID: "msc", Institution: "University", Degree: "M.Sc.", Start: "2020-10", End: "2022-09", Grade: "1,6"},
			{ID: "bsc", Institution: "University", Degree: "B.Sc.", Start: "2017-10", End: "2020-09", Summary: "Summary."},
		},
		ExamResults: []ExamResultEntry{
			{ID: "master", Name: "Thesis: Clouds", Score: "1,0", Date: "2022-09", Summary: "University"},
			{ID: "test", Name: "Entrance test", Score: "passed", Date: "2017-08"},
		},
		Awards: []AwardEntry{
			{ID: "grant-2", Title: "Grant", Issuer: "Fund", Date: "2023-10", Summary: "Reason."},
			{ID: "grant-1", Title: "Grant", Issuer: "Fund", Date: "2021-10"},
		},
		Volunteering: []VolunteeringEntry{
			{ID: "chair", Organisation: "Club", Role: "Chair", Start: "2024-01", Summary: "Runs it."},
			{ID: "member", Organisation: "Club", Role: "Member", Start: "2020-03", End: "2023-12"},
			{ID: "helper", Organisation: "Shelter", Role: "Helper", Start: "2019-05", End: "2019-06", Summary: "Long."},
		},
	}
	grouped := doc
	grouped.PDF = PDFLayout{
		Experience: []PDFRow{
			{IDs: []string{"tutor-2", "tutor-1"}, Title: "Tutor", Text: new("Two courses.")},
			{IDs: []string{"job"}, Place: "Acme only"},
		},
		Education: []PDFRow{{IDs: []string{"bsc"}}, {IDs: []string{"msc"}, ExamResultID: "master"}},
		Awards:    []PDFRow{{IDs: []string{"grant-2", "grant-1"}, Place: "twice", Text: new("")}},
		Volunteering: []PDFRow{
			{IDs: []string{"helper"}, Text: new("")},
			{IDs: []string{"chair", "member"}},
		},
	}

	tests := map[string]struct {
		doc  Document
		lang string
		want []string
	}{
		"without rows": {doc: doc, lang: "en", want: []string{
			`#entry("since Jan 2022", "Engineer", place: "Acme · Aachen", body: "Long text.")`,
			`#entry("April 2021 – July 2021", "Tutor two", place: "University")`,
			`#entry("Oct 2020 – Sep 2021", "Tutor one", place: "University")`,
			`#entry("since 2026", "Cloud", place: "Acme · Public sector", body: "Short.")`,
			`#entry("2025", "Shop", place: "Acme", body: "Whole text.")`,
			`#entry("Oct 2020 – Sep 2022", "M.Sc.", place: "University · Grade 1.6")`,
			`#entry("Oct 2017 – Sep 2020", "B.Sc.", place: "University", body: "Summary.")`,
			`#entry("Oct 2023", "Grant", place: "Fund", body: "Reason.")`,
			`#entry("Oct 2021", "Grant", place: "Fund")`,
			`#entry("since Jan 2024", "Chair", place: "Club", body: "Runs it.")`,
			`#entry("March 2020 – Dec 2023", "Member", place: "Club")`,
			`#entry("May 2019 – June 2019", "Helper", place: "Shelter", body: "Long.")`,
			`#entry("Sep 2022", "Thesis: Clouds", place: "1.0", body: "University")`,
			`#entry("Aug 2017", "Entrance test", place: "passed")`,
		}},
		"with rows": {doc: grouped, lang: "de", want: []string{
			`#entry("Okt. 2020 – Sept. 2021", "Tutor", place: "University", body: "Two courses.")`,
			`#entry("seit Jan. 2022", "Engineer", place: "Acme only", body: "Long text.")`,
			`#entry("seit 2026", "Cloud", place: "Acme · Public sector", body: "Short.")`,
			`#entry("2025", "Shop", place: "Acme", body: "Whole text.")`,
			`#entry("Okt. 2017 – Sept. 2020", "B.Sc.", place: "University", body: "Summary.")`,
			`#entry("Okt. 2020 – Sept. 2022", "M.Sc.", place: "University · Note 1,6", body: "Thesis: Clouds (Note 1,0)")`,
			`#entry("2021 – 2023", "Grant", place: "twice")`,
			`#entry("Mai 2019 – Juni 2019", "Helper", place: "Shelter")`,
			`#entry("seit März 2020", "Chair", place: "Club", body: "Runs it.")`,
			`#entry("Aug. 2017", "Entrance test", place: "passed")`,
		}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var got []string
			for line := range strings.Lines(renderSource(t, tc.doc, tc.lang)) {
				if strings.HasPrefix(line, "#entry(") {
					got = append(got, strings.TrimSpace(line))
				}
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("entries (-want +got):\n%s", diff)
			}
		})
	}
}

func TestSpan(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		entries    []pdfSource
		start, end string
	}{
		"earliest start and latest end": {[]pdfSource{{Start: "2022-05", End: "2023-05"}, {Start: "2021-05", End: "2022-05"}}, "2021-05", "2023-05"},
		"an open entry keeps it open":   {[]pdfSource{{Start: "2022-05"}, {Start: "2021-05", End: "2023-05"}}, "2021-05", ""},
		"a year ends in December":       {[]pdfSource{{Start: "2022-02", End: "2022-11"}, {Start: "2022", End: "2022"}}, "2022", "2022"},
		"an entry without dates":        {[]pdfSource{{}, {Start: "2022-02", End: "2022-11"}}, "2022-02", "2022-11"},
		"no dates":                      {[]pdfSource{{}, {}}, "", ""},
	}
	for name, tc := range tests {
		if start, end := span(tc.entries); start != tc.start || end != tc.end {
			t.Errorf("%s: span() = %q, %q, want %q, %q", name, start, end, tc.start, tc.end)
		}
	}
}

func TestProfileHandle(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"https://github.com/example":          "example",
		"https://www.linkedin.com/in/someone": "someone",
		"https://github.com/example/":         "example",
		"https://example.com/a%20b?tab=x#top": "a b",
		"https://example.com/name/%20/":       "name",
		"https://example.com":                 "",
		"https://example.com/":                "",
		"https://example.com/\x00":            "",
		"":                                    "",
	} {
		if got := profileHandle(in); got != want {
			t.Errorf("profileHandle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWithoutExpansion(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"Infrastructure as Code (IaC)": "Infrastructure as Code",
		"Web (CSP, HSTS, CSRF) ":       "Web",
		"C (ISO) compilers":            "C (ISO) compilers",
		"(only)":                       "(only)",
		"Go":                           "Go",
	} {
		if got := withoutExpansion(in); got != want {
			t.Errorf("withoutExpansion(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"Städteregion Aachen, Nordrhein-Westfalen, Deutschland, Hybrid": "Städteregion Aachen",
		"Remote": "Remote",
		"":       "",
	} {
		if got := shortLocation(in); got != want {
			t.Errorf("shortLocation(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPeriod(t *testing.T) {
	t.Parallel()

	tests := []struct {
		lang, start, end string
		want             string
	}{
		{"en", "2020-01", "2021-03", "Jan 2020 – March 2021"},
		{"de", "2020-01", "2021-03", "Jan. 2020 – März 2021"},
		{"en", "2020-04", "", "since April 2020"},
		{"de", "2020-04", "", "seit Apr. 2020"},
		{"en", "2021-09", "2021-09", "Sep 2021"},
		{"en", "2026", "2026", "2026"},
		{"en", "2026", "", "since 2026"},
		{"en", "", "2022-06", "June 2022"},
		{"en", "", "", ""},
	}
	for _, tt := range tests {
		if got := pdfLabels[tt.lang].period(tt.start, tt.end); got != tt.want {
			t.Errorf("%s: period(%q, %q) = %q, want %q", tt.lang, tt.start, tt.end, got, tt.want)
		}
	}
}

func TestLoadPhoto(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	t.Run("the repository portrait loads", func(t *testing.T) {
		t.Parallel()

		data, err := LoadPhoto("../../assets/portrait.jpg")
		if err != nil || len(data) == 0 {
			t.Errorf("LoadPhoto() = %d bytes, %v", len(data), err)
		}
	})

	t.Run("a missing file names the path", func(t *testing.T) {
		t.Parallel()

		missing := filepath.Join(dir, "missing.jpg")
		_, err := LoadPhoto(missing)
		if err == nil || !strings.Contains(err.Error(), missing) || !strings.Contains(err.Error(), "portrait") {
			t.Errorf("error = %v, want one naming the portrait and %s", err, missing)
		}
	})

	t.Run("a file that is not a JPEG", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(dir, "text.jpg")
		if err := os.WriteFile(path, []byte("not an image"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadPhoto(path); err == nil || !strings.Contains(err.Error(), "not a JPEG") {
			t.Errorf("error = %v, want a not a JPEG error", err)
		}
	})
}

// TestBundledFonts proves the font the template names ships with the binary.
func TestBundledFonts(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"Inter-Regular.ttf", "Inter-Medium.ttf", "Inter-SemiBold.ttf", "Inter-Bold.ttf"} {
		data, err := fonts.ReadFile("templates/fonts/" + name)
		if err != nil || len(data) == 0 {
			t.Errorf("%s: %d bytes, %v", name, len(data), err)
		}
	}
	if !strings.Contains(typstTemplate, `font: "Inter"`) {
		t.Error(`the template does not name the bundled font "Inter"`)
	}
	if _, err := os.Stat(filepath.Join("templates", "fonts", "LICENSE.txt")); err != nil {
		t.Errorf("the font licence is missing: %v", err)
	}
}

func TestPDFFileName(t *testing.T) {
	t.Parallel()

	if got := PDFFileName("de"); got != "cv.de.pdf" {
		t.Errorf("PDFFileName(de) = %q", got)
	}
}
