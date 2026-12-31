// SPDX-License-Identifier: Apache-2.0

package cv

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/ostendorf-cloud/cv/internal/api/gen"
)

// SchemaVersion is the version of the JSON document RenderJSON writes. It is
// a contract with every consumer: a consumer refuses a document whose
// schema_version it does not know. Raise it on any change a consumer reading
// the old shape would get wrong: a removed or renamed key, a changed type or
// a changed meaning. Adding a key a consumer can ignore does not need a
// raise, but it still needs a decision, so nothing else moves it.
const SchemaVersion = 1

// Languages is every language a document is rendered in, one per data file.
var Languages = []string{"de", "en"}

// JSONFileName is the release asset name of the JSON document for lang, for
// example cv.en.json. It is part of the contract with the consumers.
func JSONFileName(lang string) string {
	return "cv." + lang + ".json"
}

// jsonDocument is the public JSON shape. It is a type of its own, not the
// YAML model with tags, so that renaming a YAML key can never change the
// contract by accident. Where a type matches its YAML model field for field,
// it is converted, so a new model field breaks the build until someone
// decides whether it joins the contract. Key order is the field order below.
// Legacy inputs omit the technology catalog and its references.
type jsonDocument struct {
	SchemaVersion int               `json:"schema_version"`
	Language      string            `json:"language"`
	Experience    []jsonExperience  `json:"experience"`
	Education     []jsonEducation   `json:"education"`
	Certificates  []jsonCertificate `json:"certificates"`
	Skills        []jsonSkill       `json:"skills"`
	Projects      []jsonProject     `json:"projects"`
	References    []jsonReference   `json:"references"`
	Languages     []jsonLanguage    `json:"languages"`
	Contact       jsonContact       `json:"contact"`

	// The sections below come after contact, so the keys above keep their
	// order.
	Volunteering  []jsonVolunteering `json:"volunteering"`
	Awards        []jsonAward        `json:"awards"`
	ExamResults   []jsonExamResult   `json:"exam_results"`
	Courses       []jsonCourse       `json:"courses"`
	Publications  []jsonPublication  `json:"publications"`
	Patents       []jsonPatent       `json:"patents"`
	Organisations []jsonOrganisation `json:"organisations"`
	Engagements   []jsonEngagement   `json:"engagements"`

	// SkillCategories comes last, so every key above keeps its place.
	SkillCategories []jsonSkillCategory `json:"skill_categories"`

	// Tools follows skill_categories, again without moving an earlier key.
	Tools                []jsonTool            `json:"tools"`
	TechnologyGroups     []gen.TechnologyGroup `json:"technology_groups,omitempty"`
	Technologies         []gen.Technology      `json:"technologies,omitempty"`
	HostingTechnologyIDs []string              `json:"hosting_technology_ids,omitempty"`
}

type jsonTool struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Group       string `json:"group"`
	Description string `json:"description"`
}

// jsonSkillCategory is one skill group. The list is in display order: by
// order where set, then file order.
type jsonSkillCategory struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Order *int   `json:"order"`
}

type jsonExperience struct {
	ID             string  `json:"id"`
	Employer       string  `json:"employer"`
	Title          string  `json:"title"`
	Start          string  `json:"start"`
	End            *string `json:"end"`
	Summary        *string `json:"summary"`
	Location       *string `json:"location"`
	EmploymentType *string `json:"employment_type"`
}

type jsonEducation struct {
	ID          string  `json:"id"`
	Institution string  `json:"institution"`
	Degree      string  `json:"degree"`
	Start       string  `json:"start"`
	End         *string `json:"end"`
	Summary     *string `json:"summary"`
	Grade       *string `json:"grade"`
}

type jsonVolunteering struct {
	ID           string  `json:"id"`
	Organisation string  `json:"organisation"`
	Role         string  `json:"role"`
	Cause        *string `json:"cause"`
	Start        string  `json:"start"`
	End          *string `json:"end"`
	Summary      *string `json:"summary"`
}

type jsonAward struct {
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	Issuer  string  `json:"issuer"`
	Date    string  `json:"date"`
	Summary *string `json:"summary"`
}

type jsonExamResult struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Score   string  `json:"score"`
	Date    string  `json:"date"`
	Summary *string `json:"summary"`
}

type jsonCourse struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Provider *string `json:"provider"`
	Date     *string `json:"date"`
}

type jsonPublication struct {
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	Publisher *string `json:"publisher"`
	Date      string  `json:"date"`
	URL       *string `json:"url"`
	Summary   *string `json:"summary"`
}

type jsonPatent struct {
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	Number  *string `json:"number"`
	Date    string  `json:"date"`
	URL     *string `json:"url"`
	Summary *string `json:"summary"`
}

type jsonOrganisation struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Role  *string `json:"role"`
	Start string  `json:"start"`
	End   *string `json:"end"`
}

type jsonEngagement struct {
	ID            string   `json:"id"`
	Experience    string   `json:"experience"`
	Title         string   `json:"title"`
	Industry      *string  `json:"industry"`
	Start         *string  `json:"start"`
	End           *string  `json:"end"`
	Summary       string   `json:"summary"`
	TechnologyIDs []string `json:"technology_ids,omitempty"`
	ShortTitle    string   `json:"short_title,omitempty"`
	ShortText     string   `json:"short_text,omitempty"`
	Icon          string   `json:"icon,omitempty"`
}

type jsonCertificate struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Issuer     string  `json:"issuer"`
	Issued     string  `json:"issued"`
	ValidUntil *string `json:"valid_until"`
}

type jsonEvidence struct {
	Type string `json:"type"`
	Ref  string `json:"ref"`
}

type jsonSkill struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Level    string         `json:"level"`
	Evidence []jsonEvidence `json:"evidence"`
	Category string         `json:"category"`
}

// jsonProject is a project: the hand written fields plus the two keys merged in from GitHub at
// render time. Emoji is optional, so it is null when unset like every other optional scalar.
// The keys languages and latest_release are left out, not null, for a project without GitHub
// data: no Enrichment was passed, the lookup failed, or GitHub reports no language or release.
type jsonProject struct {
	Topics      []string `json:"topics,omitempty"`
	Archived    *bool    `json:"archived,omitempty"`
	PushedAt    string   `json:"pushed_at,omitempty"`
	ID          string   `json:"id"`
	GithubRepo  string   `json:"github_repo"`
	Description string   `json:"description"`
	Category    string   `json:"category"`
	Emoji       *string  `json:"emoji"`

	// The four fields below are optional and left out of the document when unset.
	Name    string            `json:"name,omitempty"`
	Summary string            `json:"summary,omitempty"`
	Links   []jsonProjectLink `json:"links,omitempty"`
	State   string            `json:"state,omitempty"`

	// The two keys below come from GitHub and are left out when there is no data.
	Languages     []jsonProjectLanguage `json:"languages,omitempty"`
	LatestRelease *jsonProjectRelease   `json:"latest_release,omitempty"`
	CategoryID    string                `json:"category_id,omitempty"`
	Audience      string                `json:"audience,omitempty"`
	Technologies  []string              `json:"technologies,omitempty"`
	License       string                `json:"license,omitempty"`
	LicenseKind   string                `json:"license_kind,omitempty"`
	TechnologyIDs []string              `json:"technology_ids,omitempty"`
}

type jsonProjectLanguage struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

type jsonProjectRelease struct {
	Tag         string  `json:"tag"`
	Name        *string `json:"name"`
	URL         *string `json:"url"`
	PublishedAt *string `json:"published_at"`
}

type jsonProjectLink struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

type jsonReference struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

type jsonLanguage struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Level string `json:"level"`
}

type jsonAddress struct {
	Street *string `json:"street"`
	City   *string `json:"city"`
}

type jsonProfile struct {
	ID       string `json:"id"`
	Platform string `json:"platform"`
	URL      string `json:"url"`
}

type jsonContact struct {
	Email    string        `json:"email"`
	Address  *jsonAddress  `json:"address"`
	Profiles []jsonProfile `json:"profiles"`
}

// RenderJSON renders doc, the data file of language lang, as the public JSON
// document: two space indentation, a trailing newline, no timestamp and no
// map anywhere, so the same input always yields the same bytes.
//
// The repository holds only publishable data, with no visibility
// setting, so nothing is filtered here: every entry in doc
// reaches the output. RenderJSON does not validate doc; the caller does,
// through Load or LoadPair, before it renders.
func RenderJSON(doc Document, lang string) ([]byte, error) {
	return RenderJSONEnriched(doc, lang, nil)
}

// RenderJSONEnriched is RenderJSON with the GitHub facts of enr merged into the projects. A
// project without an entry in enr renders exactly as RenderJSON renders it. A nil enr is
// valid.
func RenderJSONEnriched(doc Document, lang string, enr Enrichment) ([]byte, error) {
	known := false
	for _, l := range Languages {
		known = known || l == lang
	}
	if !known {
		return nil, fmt.Errorf("cv: render json: unknown language %q", lang)
	}

	out := jsonDocument{
		SchemaVersion: SchemaVersion,
		Language:      lang,
		Experience:    make([]jsonExperience, 0, len(doc.Experience)),
		Education:     make([]jsonEducation, 0, len(doc.Education)),
		Certificates:  make([]jsonCertificate, 0, len(doc.Certificates)),
		Skills:        make([]jsonSkill, 0, len(doc.Skills)),
		Projects:      make([]jsonProject, 0, len(doc.Projects)),
		References:    make([]jsonReference, 0, len(doc.References)),
		Languages:     make([]jsonLanguage, 0, len(doc.Languages)),
		Contact: jsonContact{
			Email:    doc.Contact.Email,
			Profiles: make([]jsonProfile, 0, len(doc.Contact.Profiles)),
		},
		Volunteering:  make([]jsonVolunteering, 0, len(doc.Volunteering)),
		Awards:        make([]jsonAward, 0, len(doc.Awards)),
		ExamResults:   make([]jsonExamResult, 0, len(doc.ExamResults)),
		Courses:       make([]jsonCourse, 0, len(doc.Courses)),
		Publications:  make([]jsonPublication, 0, len(doc.Publications)),
		Patents:       make([]jsonPatent, 0, len(doc.Patents)),
		Organisations: make([]jsonOrganisation, 0, len(doc.Organisations)),
		Engagements:   make([]jsonEngagement, 0, len(doc.Engagements)),

		SkillCategories: make([]jsonSkillCategory, 0, len(doc.SkillCategories)),
		Tools:           make([]jsonTool, 0, len(doc.Tools)),
	}

	for _, e := range doc.Tools {
		out.Tools = append(out.Tools, jsonTool{ID: e.ID, Name: e.Name, Group: string(e.Group), Description: e.Description})
	}

	for _, e := range sortedCategories(doc.SkillCategories) {
		out.SkillCategories = append(out.SkillCategories, jsonSkillCategory(e))
	}

	for _, e := range doc.Experience {
		out.Experience = append(out.Experience, jsonExperience{
			ID: e.ID, Employer: e.Employer, Title: e.Title, Start: e.Start,
			End: optional(e.End), Summary: optional(e.Summary),
			Location: optional(e.Location), EmploymentType: optional(e.EmploymentType),
		})
	}
	for _, e := range doc.Education {
		out.Education = append(out.Education, jsonEducation{
			ID: e.ID, Institution: e.Institution, Degree: e.Degree, Start: e.Start,
			End: optional(e.End), Summary: optional(e.Summary), Grade: optional(e.Grade),
		})
	}
	for _, e := range doc.Volunteering {
		out.Volunteering = append(out.Volunteering, jsonVolunteering{
			ID: e.ID, Organisation: e.Organisation, Role: e.Role, Cause: optional(e.Cause),
			Start: e.Start, End: optional(e.End), Summary: optional(e.Summary),
		})
	}
	for _, e := range doc.Awards {
		out.Awards = append(out.Awards, jsonAward{
			ID: e.ID, Title: e.Title, Issuer: e.Issuer, Date: e.Date, Summary: optional(e.Summary),
		})
	}
	for _, e := range doc.ExamResults {
		out.ExamResults = append(out.ExamResults, jsonExamResult{
			ID: e.ID, Name: e.Name, Score: e.Score, Date: e.Date, Summary: optional(e.Summary),
		})
	}
	for _, e := range doc.Courses {
		out.Courses = append(out.Courses, jsonCourse{
			ID: e.ID, Name: e.Name, Provider: optional(e.Provider), Date: optional(e.Date),
		})
	}
	for _, e := range doc.Publications {
		out.Publications = append(out.Publications, jsonPublication{
			ID: e.ID, Title: e.Title, Publisher: optional(e.Publisher), Date: e.Date,
			URL: optional(e.URL), Summary: optional(e.Summary),
		})
	}
	for _, e := range doc.Patents {
		out.Patents = append(out.Patents, jsonPatent{
			ID: e.ID, Title: e.Title, Number: optional(e.Number), Date: e.Date,
			URL: optional(e.URL), Summary: optional(e.Summary),
		})
	}
	for _, e := range doc.Organisations {
		out.Organisations = append(out.Organisations, jsonOrganisation{
			ID: e.ID, Name: e.Name, Role: optional(e.Role), Start: e.Start, End: optional(e.End),
		})
	}
	for _, e := range doc.Engagements {
		out.Engagements = append(out.Engagements, jsonEngagement{
			TechnologyIDs: slices.Clone(e.TechnologyIDs), ShortTitle: e.ShortTitle, ShortText: e.ShortText, Icon: e.Icon,
			ID: e.ID, Experience: e.Experience, Title: e.Title, Industry: optional(e.Industry),
			Start: optional(e.Start), End: optional(e.End), Summary: e.Summary,
		})
	}
	for _, e := range doc.Certificates {
		out.Certificates = append(out.Certificates, jsonCertificate{
			ID: e.ID, Name: e.Name, Issuer: e.Issuer, Issued: e.Issued, ValidUntil: optional(e.ValidUntil),
		})
	}
	for _, e := range doc.Skills {
		evidence := make([]jsonEvidence, 0, len(e.Evidence))
		for _, ev := range e.Evidence {
			evidence = append(evidence, jsonEvidence{Type: string(ev.Type), Ref: ev.Ref})
		}
		out.Skills = append(out.Skills, jsonSkill{
			ID: e.ID, Name: e.Name, Level: string(e.Level), Evidence: evidence,
			Category: e.Category,
		})
	}
	for _, e := range doc.Projects {
		p := jsonProject{
			CategoryID: e.CategoryID, Audience: e.Audience, TechnologyIDs: slices.Clone(e.TechnologyIDs), Technologies: slices.Clone(e.Technologies), License: e.License, LicenseKind: e.LicenseKind,
			ID: e.ID, GithubRepo: e.GithubRepo, Description: e.Description,
			Category: e.Category, Emoji: optional(e.Emoji),
			Name: e.Name, Summary: e.Summary, State: string(e.State),
		}
		for _, l := range e.Links {
			p.Links = append(p.Links, jsonProjectLink{Type: string(l.Type), URL: l.URL})
		}
		if r := e.LatestRelease; r != nil {
			p.LatestRelease = &jsonProjectRelease{Tag: r.Tag, Name: optional(r.Name), URL: optional(r.URL), PublishedAt: optional(r.PublishedAt)}
		}
		if info, ok := enr.For(e); ok {
			if info.Omit {
				continue
			}
			if meta := info.Metadata; meta != nil {
				p.Topics = slices.Clone(meta.Topics)
				p.Archived = meta.Archived
				p.PushedAt = meta.PushedAt.UTC().Format(time.RFC3339)
				if meta.License != nil {
					switch meta.License.SPDX {
					case "Apache-2.0":
						p.License, p.LicenseKind = "Apache-2.0", "open_source"
					case "Elastic-2.0":
						p.License, p.LicenseKind = "Elastic-2.0", "source_available"
					}
				}
			}
			p.LatestRelease = nil
			for _, l := range info.Languages {
				p.Languages = append(p.Languages, jsonProjectLanguage{Name: l.Name, Bytes: l.Bytes})
			}
			if r := info.LatestRelease; r != nil {
				p.LatestRelease = &jsonProjectRelease{
					Tag: r.Tag, Name: optional(r.Name), URL: optional(r.URL), PublishedAt: optional(r.PublishedAt),
				}
			}
		}
		out.Projects = append(out.Projects, p)
	}
	for _, e := range doc.References {
		out.References = append(out.References, jsonReference(e))
	}
	for _, e := range doc.Languages {
		out.Languages = append(out.Languages, jsonLanguage{ID: e.ID, Name: e.Name, Level: string(e.Level)})
	}
	if a := doc.Contact.Address; a != nil {
		out.Contact.Address = &jsonAddress{Street: optional(a.Street), City: optional(a.City)}
	}
	for _, p := range doc.Contact.Profiles {
		out.Contact.Profiles = append(out.Contact.Profiles, jsonProfile(p))
	}

	out.TechnologyGroups = slices.Clone(doc.TechnologyGroups)
	out.Technologies = slices.Clone(doc.Technologies)
	for i, t := range out.Technologies {
		if t.Logo != nil {
			out.Technologies[i].Logo = new(*t.Logo)
		}
	}
	out.HostingTechnologyIDs = slices.Clone(doc.HostingTechnologyIDs)
	trimStrings(reflect.ValueOf(&out).Elem())

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		return nil, fmt.Errorf("cv: render json: %w", err)
	}
	return buf.Bytes(), nil
}

// sortedCategories returns a copy of entries in display order: entries with
// an order first, ascending, then the rest, each group in file order.
func sortedCategories(entries []SkillCategoryEntry) []SkillCategoryEntry {
	out := slices.Clone(entries)
	slices.SortStableFunc(out, func(a, b SkillCategoryEntry) int {
		switch {
		case a.Order != nil && b.Order != nil:
			return cmp.Compare(*a.Order, *b.Order)
		case a.Order != nil:
			return -1
		case b.Order != nil:
			return 1
		}
		return 0
	})
	return out
}

// trimStrings removes leading and trailing whitespace from every string in
// the output value v, at any depth, and sets an optional (*string) value that
// ends up empty to nil, so it encodes as null. YAML's folded `>` style keeps a
// trailing newline, which is formatting of the data file, not content. Walking
// the output, not the model, means a field added later is covered without
// anyone remembering to list it. Inner whitespace stays.
func trimStrings(v reflect.Value) {
	switch v.Kind() { //nolint:exhaustive // Only these kinds hold strings.
	case reflect.String:
		v.SetString(strings.TrimSpace(v.String()))
	case reflect.Pointer:
		if v.IsNil() {
			return
		}
		if v.Elem().Kind() == reflect.String {
			trimmed := strings.TrimSpace(v.Elem().String())
			if trimmed == "" {
				v.Set(reflect.Zero(v.Type()))
				return
			}
			s := trimmed
			v.Set(reflect.ValueOf(&s))
			return
		}
		trimStrings(v.Elem())
	case reflect.Struct:
		for i := range v.NumField() {
			trimStrings(v.Field(i))
		}
	case reflect.Slice:
		for i := range v.Len() {
			trimStrings(v.Index(i))
		}
	}
}

// optional maps an unset optional string to nil, which encodes as null.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
