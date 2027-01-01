// SPDX-License-Identifier: Apache-2.0

// Package cv holds the typed data model behind Simon Ostendorf's curriculum
// vitae and the validation every loaded data file goes through before any
// renderer or service reads it.
//
// The model has eight top level sections: experience, education, certificates, skills, projects,
// references, languages and contact, plus seven optional sections that
// hold what a LinkedIn profile holds: volunteering, awards, exam_results,
// courses, publications, patents and organisations, plus engagements, the
// repository-less projects of a position, plus skill_categories, the groups
// every skill names by id. Every entry in every section carries a
// required, hand assigned id, never derived from its own text, which is what
// makes an entry the same entry across data/cv.de.yaml and data/cv.en.yaml.
// See Load, LoadPair and Validate for the checks each file and each pair of
// files goes through.
package cv

import (
	"fmt"

	"github.com/ostendorf-cloud/cv/internal/api/gen"

	"gopkg.in/yaml.v3"
)

// Level is a proficiency level. The model has exactly one
// four-step scale, under the skills section, and does not define a separate
// scale for languages. This package reuses the same scale for skills and
// languages rather than inventing a second one the concept document never
// asked for. The owner decided to keep the four steps, in words, for languages
// too, and not to use a CEFR scale. The validator refuses any other value.
type Level string

// The four levels of the model.
const (
	LevelFamiliar   Level = "familiar"
	LevelWorking    Level = "working"
	LevelProficient Level = "proficient"
	LevelExpert     Level = "expert"
)

// levels is every value Level accepts.
var levels = []Level{LevelFamiliar, LevelWorking, LevelProficient, LevelExpert}

// EvidenceType is what kind of entry a piece of skill evidence points at.
type EvidenceType string

// The three evidence types of the model: a skill's evidence
// links back to a project, an experience or a certificate id.
const (
	EvidenceTypeProject     EvidenceType = "project"
	EvidenceTypeExperience  EvidenceType = "experience"
	EvidenceTypeCertificate EvidenceType = "certificate"
)

// Document is one data file, data/cv.de.yaml or data/cv.en.yaml, decoded
// into the top level sections of the model: the core
// sections, the optional LinkedIn sections, engagements, skill_categories
// and tools. Both files
// decode into the same Go type; nothing here merges the two languages, that
// stays the renderer's job once one exists.
type Document struct {
	TechnologyGroups     []gen.TechnologyGroup `yaml:"-"`
	Technologies         []gen.Technology      `yaml:"-"`
	HostingTechnologyIDs []string              `yaml:"-"`
	Logos                map[string][]byte     `yaml:"-"`
	Experience           []ExperienceEntry     `yaml:"experience"`
	Education            []EducationEntry      `yaml:"education"`
	Certificates         []CertificateEntry    `yaml:"certificates"`
	Skills               []SkillEntry          `yaml:"skills"`
	Projects             []ProjectEntry        `yaml:"projects"`
	References           []ReferenceEntry      `yaml:"references"`
	Languages            []LanguageEntry       `yaml:"languages"`
	Contact              Contact               `yaml:"contact"`

	// The sections below are optional lists. They sit after Contact, in the
	// order the JSON document carries them.
	Volunteering  []VolunteeringEntry `yaml:"volunteering"`
	Awards        []AwardEntry        `yaml:"awards"`
	ExamResults   []ExamResultEntry   `yaml:"exam_results"`
	Courses       []CourseEntry       `yaml:"courses"`
	Publications  []PublicationEntry  `yaml:"publications"`
	Patents       []PatentEntry       `yaml:"patents"`
	Organisations []OrganisationEntry `yaml:"organisations"`
	Engagements   []EngagementEntry   `yaml:"engagements"`

	// SkillCategories groups Skills. Tools sits last, like the JSON key.
	SkillCategories []SkillCategoryEntry `yaml:"skill_categories"`
	Tools           []ToolEntry          `yaml:"tools"`

	// PDF changes how sections print in the PDF. Only RenderTypst reads it.
	PDF PDFLayout `yaml:"pdf"`
}

// PDFLayout holds the printed rows of the sections that do not print one row
// per entry. A section without rows prints every entry in file order. A
// section with rows names each of its entries exactly once.
type PDFLayout struct {
	Experience   []PDFRow `yaml:"experience"`
	Engagements  []PDFRow `yaml:"engagements"`
	Education    []PDFRow `yaml:"education"`
	Awards       []PDFRow `yaml:"awards"`
	Volunteering []PDFRow `yaml:"volunteering"`
}

// PDFRow is one printed row for one or more entries of a section. The dates
// span all entries. An unset Title, Place or Text comes from the first entry,
// and a Text set to "" prints none. ExamResultID adds an exam result to the
// text of an education row and takes it out of the exam results.
type PDFRow struct {
	IDs          []string `yaml:"ids"`
	Title        string   `yaml:"title,omitempty"`
	Place        string   `yaml:"place,omitempty"`
	Text         *string  `yaml:"text,omitempty"`
	ExamResultID string   `yaml:"exam_result_id,omitempty"`
}

// pdfLayoutSection is the rows of one section under its name in sectionIDs.
type pdfLayoutSection struct {
	Name string
	Rows []PDFRow
}

func (p PDFLayout) sections() []pdfLayoutSection {
	return []pdfLayoutSection{
		{"experience", p.Experience},
		{"engagements", p.Engagements},
		{"education", p.Education},
		{"awards", p.Awards},
		{"volunteering", p.Volunteering},
	}
}

// ExperienceEntry is one career entry. Required: ID, Employer, Title, Start.
// End and Summary are optional, so that
// an ongoing role has no End. Location and EmploymentType are optional free
// text, such as "Berlin" and "Full-time".
type ExperienceEntry struct {
	ID             string `yaml:"id"`
	Employer       string `yaml:"employer"`
	Title          string `yaml:"title"`
	Start          string `yaml:"start"`
	End            string `yaml:"end,omitempty"`
	Summary        string `yaml:"summary,omitempty"`
	Location       string `yaml:"location,omitempty"`
	EmploymentType string `yaml:"employment_type,omitempty"`
}

func (e ExperienceEntry) identity() string { return e.ID }

// EducationEntry is one degree or program. Required: ID, Institution,
// Degree, Start. End and Summary are optional, for the same reason as
// ExperienceEntry's: a program still in progress has no End. Grade is
// optional free text, such as "1,6".
type EducationEntry struct {
	ID          string `yaml:"id"`
	Institution string `yaml:"institution"`
	Degree      string `yaml:"degree"`
	Start       string `yaml:"start"`
	End         string `yaml:"end,omitempty"`
	Summary     string `yaml:"summary,omitempty"`
	Grade       string `yaml:"grade,omitempty"`
}

func (e EducationEntry) identity() string { return e.ID }

// CertificateEntry is one issued credential. Required: ID, Name, Issuer,
// Issued. ValidUntil is optional: a certificate without one has no expiry.
// Both dates are "YYYY-MM", and ValidUntil is not before Issued. The validity
// window is why this is its own section rather than folded into Skills'
// evidence.
type CertificateEntry struct {
	ID         string `yaml:"id"`
	Name       string `yaml:"name"`
	Issuer     string `yaml:"issuer"`
	Issued     string `yaml:"issued"`
	ValidUntil string `yaml:"valid_until,omitempty"`
}

func (e CertificateEntry) identity() string { return e.ID }

// Evidence links a skill back to the project, experience or certificate id
// that backs it up.
type Evidence struct {
	Type EvidenceType `yaml:"type"`
	Ref  string       `yaml:"ref"`
}

// SkillCategoryEntry is one group of skills. Required: ID, Name. Order is
// optional: a category with an Order sorts by it, ahead of every category
// without one, and equal or missing values keep their file order. A category
// no skill names is valid; consumers omit it.
type SkillCategoryEntry struct {
	ID    string `yaml:"id"`
	Name  string `yaml:"name"`
	Order *int   `yaml:"order,omitempty"`
}

// UnmarshalYAML decodes the entry and refuses an order that is not a whole
// number: yaml.v3 would cut 1.5 to 1 without a word. A refused order stays
// unset, so Validate reports no second problem for it.
func (e *SkillCategoryEntry) UnmarshalYAML(node *yaml.Node) error {
	var raw struct {
		ID    string    `yaml:"id"`
		Name  string    `yaml:"name"`
		Order yaml.Node `yaml:"order"`
	}
	if err := node.Decode(&raw); err != nil {
		return err
	}
	e.ID, e.Name, e.Order = raw.ID, raw.Name, nil
	if raw.Order.Kind == 0 || raw.Order.Tag == "!!null" {
		return nil
	}
	var n int
	if raw.Order.Tag != "!!int" || raw.Order.Decode(&n) != nil {
		return &yaml.TypeError{Errors: []string{fmt.Sprintf(
			"line %d: skill_categories: order %q is not a whole number", raw.Order.Line, raw.Order.Value)}}
	}
	e.Order = &n
	return nil
}

func (e SkillCategoryEntry) identity() string { return e.ID }

// SkillEntry is one claimed skill. Required: ID, Name, Level, Category (the
// id of an existing skill category). Evidence is optional; when present,
// every entry's Ref is checked against the ids that actually exist in the
// matching section.
type SkillEntry struct {
	ID       string     `yaml:"id"`
	Name     string     `yaml:"name"`
	Level    Level      `yaml:"level"`
	Category string     `yaml:"category"`
	Evidence []Evidence `yaml:"evidence,omitempty"`
}

func (e SkillEntry) identity() string { return e.ID }

// PinnedRelease preserves the last published release for offline builds.
type PinnedRelease struct {
	Tag         string `yaml:"tag"`
	Name        string `yaml:"name"`
	URL         string `yaml:"url"`
	PublishedAt string `yaml:"published_at"`
}

// ProjectEntry holds localized copy and shared facts for one public repository.
type ProjectEntry struct {
	TechnologyIDs []string       `yaml:"-"`
	CategoryID    string         `yaml:"category_id"`
	Audience      string         `yaml:"audience"`
	Technologies  []string       `yaml:"technologies"`
	License       string         `yaml:"license"`
	LicenseKind   string         `yaml:"license_kind"`
	LatestRelease *PinnedRelease `yaml:"latest_release,omitempty"`
	ID            string         `yaml:"id"`
	GithubRepo    string         `yaml:"github_repo"`
	Description   string         `yaml:"description"`
	Category      string         `yaml:"category"`
	Emoji         string         `yaml:"emoji,omitempty"`
	Name          string         `yaml:"name"`
	Summary       string         `yaml:"summary,omitempty"`
	Links         []ProjectLink  `yaml:"links,omitempty"`
	State         ProjectState   `yaml:"state,omitempty"`
}

// ProjectState is how far a project is.
type ProjectState string

// The states of a project.
const (
	StateInDevelopment ProjectState = "in_development"
	StateActive        ProjectState = "active"
	StateMaintained    ProjectState = "maintained"
	StateArchived      ProjectState = "archived"
)

// projectStates is every value ProjectState accepts.
var projectStates = []ProjectState{StateInDevelopment, StateActive, StateMaintained, StateArchived}

// LinkType is what a project link points at.
type LinkType string

// The allowed project links.
const (
	LinkTypeRepository LinkType = "repository"

	LinkTypeDocs    LinkType = "docs"
	LinkTypeWebsite LinkType = "website"
)

// linkTypes is every value LinkType accepts.
var linkTypes = []LinkType{LinkTypeRepository, LinkTypeDocs, LinkTypeWebsite}

// ProjectLink is one typed link of a project. Required: Type, URL. The URL is
// absolute and uses https.
type ProjectLink struct {
	Type LinkType `yaml:"type"`
	URL  string   `yaml:"url"`
}

func (e ProjectEntry) identity() string { return e.ID }

// ReferenceEntry is one person who can vouch. Required: ID, Name, Role.
type ReferenceEntry struct {
	ID   string `yaml:"id"`
	Name string `yaml:"name"`
	Role string `yaml:"role"`
}

func (e ReferenceEntry) identity() string { return e.ID }

// LanguageEntry is one spoken language. Required: ID, Name, Level. Level
// reuses the same four-step scale Skills uses; see Level's own doc comment
// for why.
type LanguageEntry struct {
	ID    string `yaml:"id"`
	Name  string `yaml:"name"`
	Level Level  `yaml:"level"`
}

func (e LanguageEntry) identity() string { return e.ID }

// Address is the contact section's optional postal address. Street and City
// are both optional; nothing in this package, and no sink that reads its
// output, filters an address out, so a committed address is as public as
// every other field here.
type Address struct {
	Street string `yaml:"street,omitempty"`
	City   string `yaml:"city,omitempty"`
}

// Profile is one entry in Contact's Profiles list: a link to a social or
// professional profile. Required: ID, Platform, URL.
type Profile struct {
	ID       string `yaml:"id"`
	Platform string `yaml:"platform"`
	URL      string `yaml:"url"`
}

func (p Profile) identity() string { return p.ID }

// Contact is the flat set of contact fields plus the Profiles list.
// Required: Email. Address is optional; Profiles may be empty, but every
// entry in it is required to carry its own three fields, checked the same
// way every other section's entries are.
type Contact struct {
	Email    string    `yaml:"email"`
	Address  *Address  `yaml:"address,omitempty"`
	Profiles []Profile `yaml:"profiles,omitempty"`
}

// VolunteeringEntry is one volunteer role. Required: ID, Organisation, Role,
// Start. Cause, End and Summary are optional. Dates are "YYYY-MM".
type VolunteeringEntry struct {
	ID           string `yaml:"id"`
	Organisation string `yaml:"organisation"`
	Role         string `yaml:"role"`
	Cause        string `yaml:"cause,omitempty"`
	Start        string `yaml:"start"`
	End          string `yaml:"end,omitempty"`
	Summary      string `yaml:"summary,omitempty"`
}

func (e VolunteeringEntry) identity() string { return e.ID }

// AwardEntry is one honor or award. Required: ID, Title, Issuer, Date.
// Summary is optional. Date is "YYYY-MM".
type AwardEntry struct {
	ID      string `yaml:"id"`
	Title   string `yaml:"title"`
	Issuer  string `yaml:"issuer"`
	Date    string `yaml:"date"`
	Summary string `yaml:"summary,omitempty"`
}

func (e AwardEntry) identity() string { return e.ID }

// ExamResultEntry is one test score, such as a thesis grade. Required: ID,
// Name, Score, Date. Score is free text, not a number, because grading
// schemes differ. Summary is optional. Date is "YYYY-MM".
type ExamResultEntry struct {
	ID      string `yaml:"id"`
	Name    string `yaml:"name"`
	Score   string `yaml:"score"`
	Date    string `yaml:"date"`
	Summary string `yaml:"summary,omitempty"`
}

func (e ExamResultEntry) identity() string { return e.ID }

// CourseEntry is one course taken. Required: ID, Name. Provider and Date are
// optional. Date is "YYYY-MM".
type CourseEntry struct {
	ID       string `yaml:"id"`
	Name     string `yaml:"name"`
	Provider string `yaml:"provider,omitempty"`
	Date     string `yaml:"date,omitempty"`
}

func (e CourseEntry) identity() string { return e.ID }

// PublicationEntry is one publication. Required: ID, Title, Date. Publisher,
// URL and Summary are optional. Date is "YYYY-MM".
type PublicationEntry struct {
	ID        string `yaml:"id"`
	Title     string `yaml:"title"`
	Publisher string `yaml:"publisher,omitempty"`
	Date      string `yaml:"date"`
	URL       string `yaml:"url,omitempty"`
	Summary   string `yaml:"summary,omitempty"`
}

func (e PublicationEntry) identity() string { return e.ID }

// PatentEntry is one patent. Required: ID, Title, Date. Number, URL and
// Summary are optional. Date is "YYYY-MM".
type PatentEntry struct {
	ID      string `yaml:"id"`
	Title   string `yaml:"title"`
	Number  string `yaml:"number,omitempty"`
	Date    string `yaml:"date"`
	URL     string `yaml:"url,omitempty"`
	Summary string `yaml:"summary,omitempty"`
}

func (e PatentEntry) identity() string { return e.ID }

// OrganisationEntry is one membership. Required: ID, Name, Start. Role and
// End are optional. Dates are "YYYY-MM".
type OrganisationEntry struct {
	ID    string `yaml:"id"`
	Name  string `yaml:"name"`
	Role  string `yaml:"role,omitempty"`
	Start string `yaml:"start"`
	End   string `yaml:"end,omitempty"`
}

func (e OrganisationEntry) identity() string { return e.ID }

// EngagementEntry is one client or internal project of a position, described
// without a repository. Required: ID, Experience (the id of an existing
// experience entry), Title, Summary. Industry, Start and End are optional.
// Start and End are "YYYY-MM" or "YYYY".
//
// An engagement is public once committed. It holds an anonymized description
// only: never a customer or client name, an internal project or product name,
// or any detail an NDA covers. Industry names the sector instead.
type EngagementEntry struct {
	TechnologyIDs []string `yaml:"-"`
	ShortTitle    string   `yaml:"short_title"`
	ShortText     string   `yaml:"short_text"`
	Icon          string   `yaml:"-"`
	ID            string   `yaml:"id"`
	Experience    string   `yaml:"experience"`
	Title         string   `yaml:"title"`
	Industry      string   `yaml:"industry,omitempty"`
	Start         string   `yaml:"start,omitempty"`
	End           string   `yaml:"end,omitempty"`
	Summary       string   `yaml:"summary"`
}

func (e EngagementEntry) identity() string { return e.ID }

// Group is the part of the uses page a tool belongs to.
type Group string

// The five groups of the tools section.
const (
	GroupWorkstation     Group = "workstation"
	GroupEditorShell     Group = "editor-shell"
	GroupCommandLine     Group = "command-line"
	GroupHomelabHardware Group = "homelab-hardware"
	GroupHomelabPlatform Group = "homelab-platform"
)

// groups is every value Group accepts, in the order a uses page shows them.
var groups = []Group{
	GroupWorkstation, GroupEditorShell, GroupCommandLine, GroupHomelabHardware, GroupHomelabPlatform,
}

// ToolEntry is one tool the owner uses. Required: ID, Name, Group and
// Description (what it is used for, prose in the file's language). Name and
// Description are public and are checked for content that must never be
// published: an address, a hostname, a port, a URL. See forbiddenContent.
type ToolEntry struct {
	ID          string `yaml:"id"`
	Name        string `yaml:"name"`
	Group       Group  `yaml:"group"`
	Description string `yaml:"description"`
}

func (e ToolEntry) identity() string { return e.ID }

// sectionNames is every top level section of the model, in
// a fixed order, used wherever a section is iterated by name:
// the duplicate id check, the cross reference check and the two-file drift
// check.
var sectionNames = []string{
	"experience",
	"education",
	"certificates",
	"skills",
	"projects",
	"references",
	"languages",
	"contact",
	"volunteering",
	"awards",
	"exam_results",
	"courses",
	"publications",
	"patents",
	"organisations",
	"engagements",
	"skill_categories",
	"tools",
}

// identified is implemented by every entry type, so one generic helper can
// collect a section's ids regardless of what else the entry carries.
type identified interface {
	identity() string
}

// ids returns entries's own ids, in file order, duplicates included: the
// caller decides what a duplicate means.
func ids[T identified](entries []T) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.identity()
	}
	return out
}

// sectionIDs maps every section name to the ids its entries carry, in file
// order. Contact has no ids of its own; it maps to its Profiles' ids, the
// only id-bearing list the section holds.
func sectionIDs(doc Document) map[string][]string {
	return map[string][]string{
		"experience":   ids(doc.Experience),
		"education":    ids(doc.Education),
		"certificates": ids(doc.Certificates),
		"skills":       ids(doc.Skills),
		"projects":     ids(doc.Projects),
		"references":   ids(doc.References),
		"languages":    ids(doc.Languages),
		"contact":      ids(doc.Contact.Profiles),

		"volunteering":  ids(doc.Volunteering),
		"awards":        ids(doc.Awards),
		"exam_results":  ids(doc.ExamResults),
		"courses":       ids(doc.Courses),
		"publications":  ids(doc.Publications),
		"patents":       ids(doc.Patents),
		"organisations": ids(doc.Organisations),
		"engagements":   ids(doc.Engagements),

		"skill_categories": ids(doc.SkillCategories),
		"tools":            ids(doc.Tools),
	}
}
