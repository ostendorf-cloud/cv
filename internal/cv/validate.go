// SPDX-License-Identifier: Apache-2.0

package cv

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ostendorf-cloud/cv/internal/github"
)

// validator collects every problem found while checking one Document,
// instead of stopping at the first, the same way the configuration of cvd
// aggregates its errors.
type validator struct {
	source   string
	problems []error
}

// fail records one problem, scoped to the entry or field ref names.
func (v *validator) fail(ref, format string, args ...any) {
	v.problems = append(v.problems, fmt.Errorf("cv: %s: %s: %s", v.source, ref, fmt.Sprintf(format, args...)))
}

// err is every problem found, joined, or nil.
func (v *validator) err() error {
	return errors.Join(v.problems...)
}

// Validate checks doc against every rule of the data model: the
// required fields per section, the four skill levels, a skill's category
// against the skill categories that exist, a duplicate id within
// a section, and a skill's evidence against the project, experience and
// certificate ids that actually exist. source names the file doc came from,
// for the error messages only.
//
// Every problem Validate finds is reported together in the returned error;
// it never stops at the first one.
func Validate(doc Document, source string) error {
	v := &validator{source: source}
	categoryIDs := toSet(ids(doc.SkillCategories))

	for i, e := range doc.Experience {
		ref := entryRef("experience", i, e.ID)
		v.required(ref, "id", e.ID)
		v.required(ref, "employer", e.Employer)
		v.required(ref, "title", e.Title)
		v.required(ref, "start", e.Start)
	}
	for i, e := range doc.Education {
		ref := entryRef("education", i, e.ID)
		v.required(ref, "id", e.ID)
		v.required(ref, "institution", e.Institution)
		v.required(ref, "degree", e.Degree)
		v.required(ref, "start", e.Start)
	}
	for i, e := range doc.Certificates {
		ref := entryRef("certificates", i, e.ID)
		v.required(ref, "id", e.ID)
		v.required(ref, "name", e.Name)
		v.required(ref, "issuer", e.Issuer)
		v.requiredDate(ref, "issued", e.Issued)
		v.date(ref, "valid_until", e.ValidUntil)
		v.notBefore(ref, "valid_until", e.ValidUntil, "issued", e.Issued)
	}
	for i, e := range doc.Skills {
		ref := entryRef("skills", i, e.ID)
		v.required(ref, "id", e.ID)
		v.required(ref, "name", e.Name)
		v.level(ref, e.Level)
		v.required(ref, "category", e.Category)
		if strings.TrimSpace(e.Category) != "" && !categoryIDs[e.Category] {
			v.fail(ref, "category: no skill category with id %q exists", e.Category)
		}
	}
	for i, e := range doc.SkillCategories {
		ref := entryRef("skill_categories", i, e.ID)
		v.required(ref, "id", e.ID)
		v.required(ref, "name", e.Name)
		if e.Order != nil && *e.Order < 1 {
			v.fail(ref, "order: %d is not a positive number", *e.Order)
		}
	}
	for i, e := range doc.Projects {
		ref := entryRef("projects", i, e.ID)
		v.required(ref, "id", e.ID)
		v.required(ref, "github_repo", e.GithubRepo)
		if strings.TrimSpace(e.GithubRepo) != "" && !github.ValidRepo(e.GithubRepo) {
			v.fail(ref, "github_repo: %q is not spelled owner/name", e.GithubRepo)
		}
		v.required(ref, "description", e.Description)
		v.required(ref, "category", e.Category)
		v.project(ref, e)
		// Only ASCII is refused: letters, digits, spaces and punctuation. Whether
		// the rest is one emoji or several is not checked, the standard library
		// has no grapheme segmentation.
		if strings.IndexFunc(e.Emoji, func(r rune) bool { return r < 0x80 }) >= 0 {
			v.fail(ref, "emoji: %q holds an ASCII character, letters, digits, spaces and punctuation are not allowed", e.Emoji)
		}
	}
	for i, e := range doc.References {
		ref := entryRef("references", i, e.ID)
		v.required(ref, "id", e.ID)
		v.required(ref, "name", e.Name)
		v.required(ref, "role", e.Role)
	}
	for i, e := range doc.Languages {
		ref := entryRef("languages", i, e.ID)
		v.required(ref, "id", e.ID)
		v.required(ref, "name", e.Name)
		v.level(ref, e.Level)
	}

	v.required("contact", "email", doc.Contact.Email)
	for i, p := range doc.Contact.Profiles {
		ref := entryRef("contact.profiles", i, p.ID)
		v.required(ref, "id", p.ID)
		v.required(ref, "platform", p.Platform)
		v.required(ref, "url", p.URL)
	}

	v.volunteering(doc.Volunteering)
	v.awards(doc.Awards)
	v.examResults(doc.ExamResults)
	v.courses(doc.Courses)
	v.publications(doc.Publications)
	v.patents(doc.Patents)
	v.organisations(doc.Organisations)
	v.engagements(doc.Engagements, toSet(ids(doc.Experience)))
	v.tools(doc.Tools)

	for _, section := range sectionNames {
		for _, id := range duplicates(sectionIDs(doc)[section]) {
			v.fail(section, "duplicate id %q", id)
		}
	}

	v.skillEvidence(doc)
	v.pdfLayout(doc)

	return v.err()
}

// pdfLayout checks that the rows of every section with rows name each entry
// of that section exactly once, so no entry silently drops out of the PDF.
func (v *validator) pdfLayout(doc Document) {
	sources := sectionIDs(doc)
	exams := toSet(ids(doc.ExamResults))
	usedExams := map[string]bool{}
	for _, section := range doc.PDF.sections() {
		if len(section.Rows) == 0 {
			continue
		}
		known := toSet(sources[section.Name])
		used := map[string]bool{}
		for i, row := range section.Rows {
			ref := fmt.Sprintf("pdf.%s[%d]", section.Name, i)
			if len(row.IDs) == 0 {
				v.fail(ref, "ids: is required")
			}
			for _, id := range row.IDs {
				switch {
				case !known[id]:
					v.fail(ref, "ids: no entry with id %q exists in %s", id, section.Name)
				case used[id]:
					v.fail(ref, "ids: %q is already used", id)
				}
				used[id] = true
			}
			if row.Title != "" {
				v.publicText(ref, "title", row.Title)
			}
			if row.Place != "" {
				v.publicText(ref, "place", row.Place)
			}
			if row.Text != nil && *row.Text != "" {
				v.publicText(ref, "text", *row.Text)
			}
			v.pdfExamResult(ref, section.Name, row.ExamResultID, exams, usedExams)
		}
		for _, id := range sources[section.Name] {
			if !used[id] {
				v.fail("pdf."+section.Name, "no row names %q", id)
			}
		}
	}
}

func (v *validator) pdfExamResult(ref, section, id string, exams, used map[string]bool) {
	switch {
	case id == "":
		return
	case section != "education":
		v.fail(ref, "exam_result_id: only an education row can name an exam result")
	case !exams[id]:
		v.fail(ref, "exam_result_id: no exam result with id %q exists", id)
	case used[id]:
		v.fail(ref, "exam_result_id: %q is already used", id)
	}
	used[id] = true
}

// project checks the optional fields of a project when they are set.
func (v *validator) project(ref string, e ProjectEntry) {
	v.required(ref, "name", e.Name)
	if e.Summary != "" {
		v.required(ref, "summary", e.Summary)
	}
	v.required(ref, "category_id", e.CategoryID)
	v.required(ref, "audience", e.Audience)
	if len(e.Technologies) == 0 {
		v.fail(ref, "technologies: is required")
	}
	seen := map[string]bool{}
	for _, tech := range e.Technologies {
		key := strings.ToLower(strings.TrimSpace(tech))
		if key == "" || seen[key] {
			v.fail(ref, "technologies: blank or repeated technology")
		}
		seen[key] = true
	}
	kind := map[string]string{"Apache-2.0": "open_source", "Elastic-2.0": "source_available"}[e.License]
	if kind == "" || kind != e.LicenseKind {
		v.fail(ref, "license and license_kind: unsupported combination")
	}
	if r := e.LatestRelease; r != nil {
		v.required(ref, "latest_release.tag", r.Tag)
		if _, err := time.Parse(time.RFC3339, r.PublishedAt); err != nil || !strings.HasSuffix(r.PublishedAt, "Z") {
			v.fail(ref, "latest_release.published_at: expected UTC RFC 3339")
		}
		if r.URL != "https://github.com/"+e.GithubRepo+"/releases/tag/"+r.Tag {
			v.fail(ref, "latest_release.url: does not match the repository and tag")
		}
	}
	if !slices.Contains(projectStates, e.State) {
		v.fail(ref, "state: %q is not one of active, maintained, in_development, archived", e.State)
	}
	for i, l := range e.Links {
		if !slices.Contains(linkTypes, l.Type) {
			v.fail(ref, "links[%d].type: %q is not one of repository, docs, website", i, l.Type)
		}
		if u, err := url.Parse(l.URL); err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.HasPrefix(strings.ToLower(u.Hostname()), "app.") || strings.HasPrefix(strings.ToLower(u.Hostname()), "demo.") {
			v.fail(ref, "links[%d].url: %q is not an absolute https URL", i, l.URL)
		}
	}
}

// required fails ref when value is empty or only whitespace: the JSON
// renderer trims every text field, so a blank value would render as "".
func (v *validator) required(ref, field, value string) {
	if strings.TrimSpace(value) == "" {
		v.fail(ref, "%s: is required", field)
	}
}

// monthPattern is the one date format the optional sections accept: a year
// and a month, "YYYY-MM", month 01 to 12.
var monthPattern = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)

// date fails ref when value is set but is not a "YYYY-MM" month. An empty
// value passes: whether it is required is required's decision.
func (v *validator) date(ref, field, value string) {
	value = strings.TrimSpace(value)
	if value != "" && !monthPattern.MatchString(value) {
		v.fail(ref, "%s: %q is not a YYYY-MM date", field, value)
	}
}

// notBefore fails ref when both values are valid "YYYY-MM" months and later
// is earlier than earlier. A missing or malformed value is reported by
// required and date, not here. "YYYY-MM" strings compare in date order.
func (v *validator) notBefore(ref, laterField, later, earlierField, earlier string) {
	later, earlier = strings.TrimSpace(later), strings.TrimSpace(earlier)
	if !monthPattern.MatchString(later) || !monthPattern.MatchString(earlier) {
		return
	}
	if later < earlier {
		v.fail(ref, "%s: %q is before %s %q", laterField, later, earlierField, earlier)
	}
}

// requiredDate is required plus date.
func (v *validator) requiredDate(ref, field, value string) {
	v.required(ref, field, value)
	v.date(ref, field, value)
}

func (v *validator) volunteering(entries []VolunteeringEntry) {
	for i, e := range entries {
		ref := entryRef("volunteering", i, e.ID)
		v.required(ref, "id", e.ID)
		v.required(ref, "organisation", e.Organisation)
		v.required(ref, "role", e.Role)
		v.requiredDate(ref, "start", e.Start)
		v.date(ref, "end", e.End)
		v.notBefore(ref, "end", e.End, "start", e.Start)
	}
}

func (v *validator) awards(entries []AwardEntry) {
	for i, e := range entries {
		ref := entryRef("awards", i, e.ID)
		v.required(ref, "id", e.ID)
		v.required(ref, "title", e.Title)
		v.required(ref, "issuer", e.Issuer)
		v.requiredDate(ref, "date", e.Date)
	}
}

func (v *validator) examResults(entries []ExamResultEntry) {
	for i, e := range entries {
		ref := entryRef("exam_results", i, e.ID)
		v.required(ref, "id", e.ID)
		v.required(ref, "name", e.Name)
		v.required(ref, "score", e.Score)
		v.requiredDate(ref, "date", e.Date)
	}
}

func (v *validator) courses(entries []CourseEntry) {
	for i, e := range entries {
		ref := entryRef("courses", i, e.ID)
		v.required(ref, "id", e.ID)
		v.required(ref, "name", e.Name)
		v.date(ref, "date", e.Date)
	}
}

func (v *validator) publications(entries []PublicationEntry) {
	for i, e := range entries {
		ref := entryRef("publications", i, e.ID)
		v.required(ref, "id", e.ID)
		v.required(ref, "title", e.Title)
		v.requiredDate(ref, "date", e.Date)
	}
}

func (v *validator) patents(entries []PatentEntry) {
	for i, e := range entries {
		ref := entryRef("patents", i, e.ID)
		v.required(ref, "id", e.ID)
		v.required(ref, "title", e.Title)
		v.requiredDate(ref, "date", e.Date)
	}
}

func (v *validator) organisations(entries []OrganisationEntry) {
	for i, e := range entries {
		ref := entryRef("organisations", i, e.ID)
		v.required(ref, "id", e.ID)
		v.required(ref, "name", e.Name)
		v.requiredDate(ref, "start", e.Start)
		v.date(ref, "end", e.End)
		v.notBefore(ref, "end", e.End, "start", e.Start)
	}
}

// yearOrMonthPattern is the date format of an engagement: "YYYY-MM" or "YYYY".
var yearOrMonthPattern = regexp.MustCompile(`^[0-9]{4}(-(0[1-9]|1[0-2]))?$`)

// yearOrMonth fails ref when value is set but is neither "YYYY-MM" nor "YYYY".
func (v *validator) yearOrMonth(ref, field, value string) {
	value = strings.TrimSpace(value)
	if value != "" && !yearOrMonthPattern.MatchString(value) {
		v.fail(ref, "%s: %q is not a YYYY-MM or YYYY date", field, value)
	}
}

// engagementEndNotBeforeStart fails ref when end is clearly before start. A
// bare year spans its whole year: as a start it means January, as an end it
// means December, so "2020-06" to "2020" is in order and "2020" to "2019-12"
// is not. A missing or malformed value is reported by yearOrMonth, not here.
func (v *validator) engagementEndNotBeforeStart(ref, start, end string) {
	start, end = strings.TrimSpace(start), strings.TrimSpace(end)
	if !yearOrMonthPattern.MatchString(start) || !yearOrMonthPattern.MatchString(end) {
		return
	}
	earliest, latest := start, end
	if len(earliest) == 4 {
		earliest += "-01"
	}
	if len(latest) == 4 {
		latest += "-12"
	}
	if latest < earliest {
		v.fail(ref, "end: %q is before start %q", end, start)
	}
}

func (v *validator) engagements(entries []EngagementEntry, experienceIDs map[string]bool) {
	for i, e := range entries {
		ref := entryRef("engagements", i, e.ID)
		v.required(ref, "id", e.ID)
		v.required(ref, "experience", e.Experience)
		if e.ShortTitle != "" || e.ShortText != "" || e.Icon != "" {
			v.publicText(ref, "short_title", e.ShortTitle)
			v.publicText(ref, "short_text", e.ShortText)
			v.required(ref, "icon", e.Icon)
		}
		v.required(ref, "title", e.Title)
		v.required(ref, "summary", e.Summary)
		if strings.TrimSpace(e.Experience) != "" && !experienceIDs[e.Experience] {
			v.fail(ref, "experience: no experience with id %q exists", e.Experience)
		}
		v.yearOrMonth(ref, "start", e.Start)
		v.yearOrMonth(ref, "end", e.End)
		v.engagementEndNotBeforeStart(ref, e.Start, e.End)
	}
}

// tools checks the tools section: the required fields, the enumerated group
// and the forbidden content rule on every public text field.
func (v *validator) tools(entries []ToolEntry) {
	for i, e := range entries {
		ref := entryRef("tools", i, e.ID)
		v.required(ref, "id", e.ID)
		v.required(ref, "name", e.Name)
		v.required(ref, "description", e.Description)
		v.group(ref, e.Group)
		for _, f := range []struct{ field, value string }{
			{"name", e.Name},
			{"description", e.Description},
		} {
			for _, reason := range forbiddenContent(f.value) {
				v.fail(ref, "%s: %s", f.field, reason)
			}
		}
	}
}

// group fails ref when value is empty or none of the five groups.
func (v *validator) group(ref string, value Group) {
	if strings.TrimSpace(string(value)) == "" {
		v.fail(ref, "group: is required")
		return
	}
	if !slices.Contains(groups, value) {
		v.fail(ref, "group: unknown value %q", value)
	}
}

// level fails ref when value is set but is none of the four levels
// of the model.
func (v *validator) level(ref string, value Level) {
	if strings.TrimSpace(string(value)) == "" {
		v.fail(ref, "level: is required")
		return
	}
	for _, allowed := range levels {
		if value == allowed {
			return
		}
	}
	v.fail(ref, "level: unknown value %q", value)
}

// skillEvidence checks every skill's evidence against the project,
// experience and certificate ids that actually exist in doc.
func (v *validator) skillEvidence(doc Document) {
	existing := map[EvidenceType]map[string]bool{
		EvidenceTypeProject:     toSet(ids(doc.Projects)),
		EvidenceTypeExperience:  toSet(ids(doc.Experience)),
		EvidenceTypeCertificate: toSet(ids(doc.Certificates)),
	}

	for i, s := range doc.Skills {
		for j, e := range s.Evidence {
			ref := fmt.Sprintf("%s.evidence[%d]", entryRef("skills", i, s.ID), j)
			set, known := existing[e.Type]
			if !known {
				v.fail(ref, "type: unknown value %q", e.Type)
				continue
			}
			if strings.TrimSpace(e.Ref) == "" {
				v.fail(ref, "ref: is required")
				continue
			}
			if !set[e.Ref] {
				v.fail(ref, "ref: no %s with id %q exists", e.Type, e.Ref)
			}
		}
	}
}

// entryRef names one entry for an error message: its id when it has one,
// its position in the file otherwise, since a missing id is itself reported
// separately.
func entryRef(section string, index int, id string) string {
	if strings.TrimSpace(id) == "" {
		return fmt.Sprintf("%s[%d]", section, index)
	}
	return fmt.Sprintf("%s[%d] (id=%s)", section, index, id)
}

// duplicates returns every value that appears more than once in values,
// each named once, in the order its second occurrence appears.
func duplicates(values []string) []string {
	seen := make(map[string]bool, len(values))
	reported := make(map[string]bool, len(values))
	var out []string
	for _, v := range values {
		if strings.TrimSpace(v) == "" {
			// A missing id is reported by required; it is not this
			// function's duplicate to report, or every entry missing an
			// id would also be flagged as a duplicate of the others.
			continue
		}
		if seen[v] && !reported[v] {
			out = append(out, v)
			reported[v] = true
		}
		seen[v] = true
	}
	return out
}

// toSet turns values into a membership set.
func toSet(values []string) map[string]bool {
	set := make(map[string]bool, len(values))
	for _, v := range values {
		set[v] = true
	}
	return set
}
