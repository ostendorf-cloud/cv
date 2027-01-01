// SPDX-License-Identifier: Apache-2.0

package cv

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"text/template"
	"time"
)

// subjectName is the person the document describes. The data model carries no
// name field, so the PDF header takes it from here.
const subjectName = "Simon Ostendorf"

// PhotoFileName is the name the template reads the portrait from, next to the
// generated source in typst's working directory.
const PhotoFileName = "portrait.jpg"

// fontDir is where CompilePDF writes the bundled fonts, inside typst's
// working directory. typst finds them through --font-path.
const fontDir = "fonts"

//go:embed templates/cv.typ.tmpl
var typstTemplate string

// fonts holds the font files the template names. typst embeds only a serif
// and a monospace font, so the sans font ships here. See
// templates/fonts/LICENSE.txt.
//
//go:embed templates/fonts/*.ttf
var fonts embed.FS

// PDFFileName is the release asset name of the PDF for lang, for example
// cv.en.pdf. The two websites pin it, like JSONFileName.
func PDFFileName(lang string) string {
	return "cv." + lang + ".pdf"
}

// SkillLevelsDir is the directory beside the PDFs that holds the same PDFs
// with skill levels. The image build renders both, since the service has no
// typst.
const SkillLevelsDir = "skill-levels"

// labels holds the fixed texts of one language. They are template data, not
// code: the German texts are what the German PDF prints.
type labels struct {
	Document     string
	AsOf         string
	Since        string
	ValidUntil   string
	Expired      string
	Place        string
	Email        string
	Languages    string
	Profiles     string
	Experience   string
	Projects     string
	Education    string
	Grade        string
	Skills       string
	Also         string
	Awards       string
	Volunteering string
	ExamResults  string
	Courses      string
	Publications string
	Patents      string
	Organisation string
	References   string
	PatentNo     string
	// Decimal separates the integer and the fraction of a grade or score.
	Decimal    string
	LangLevels map[Level]string
	// SkillLevels are the words of the skill levels, the same as on the CV page
	// of simon-ostendorf.de.
	SkillLevels map[Level]string
	Months      [12]string
	MonthsLong  [12]string
	Lang        string
}

var pdfLabels = map[string]labels{
	"en": {
		Document: "Curriculum vitae", AsOf: "As of", Since: "since", ValidUntil: "valid until",
		Expired: "expired", Place: "Place", Email: "Email", Languages: "Languages",
		Profiles: "Profiles", Experience: "Experience", Projects: "Projects",
		Education: "Education", Grade: "Grade", Skills: "Skills", Also: "Also",
		Awards: "Awards and certificates", Volunteering: "Volunteering",
		ExamResults: "Exam results", Courses: "Courses", Publications: "Publications",
		Patents: "Patents", Organisation: "Memberships", References: "References", PatentNo: "No.",
		Decimal: ".",
		LangLevels: map[Level]string{
			LevelFamiliar: "basic", LevelWorking: "good working knowledge",
			LevelProficient: "fluent", LevelExpert: "native",
		},
		SkillLevels: map[Level]string{
			LevelFamiliar: "Familiar", LevelWorking: "Working knowledge",
			LevelProficient: "Proficient", LevelExpert: "Expert",
		},
		Months: [12]string{
			"Jan", "Feb", "March", "April", "May", "June", "July", "Aug", "Sep", "Oct", "Nov", "Dec",
		},
		MonthsLong: [12]string{
			"January", "February", "March", "April", "May", "June", "July", "August", "September",
			"October", "November", "December",
		},
		Lang: "en",
	},
	"de": {
		Document: "Lebenslauf", AsOf: "Stand:", Since: "seit", ValidUntil: "gültig bis",
		Expired: "abgelaufen", Place: "Ort", Email: "E-Mail", Languages: "Sprachen",
		Profiles: "Profile", Experience: "Berufserfahrung", Projects: "Projekte",
		Education: "Ausbildung", Grade: "Note", Skills: "Kenntnisse", Also: "Außerdem",
		Awards: "Auszeichnungen und Zertifikate", Volunteering: "Ehrenamt",
		ExamResults: "Prüfungsergebnisse", Courses: "Kurse", Publications: "Veröffentlichungen",
		Patents: "Patente", Organisation: "Mitgliedschaften", References: "Referenzen", PatentNo: "Nr.",
		Decimal: ",",
		LangLevels: map[Level]string{
			LevelFamiliar: "Grundkenntnisse", LevelWorking: "gute Kenntnisse",
			LevelProficient: "fließend", LevelExpert: "Muttersprache",
		},
		SkillLevels: map[Level]string{
			LevelFamiliar: "Grundkenntnisse", LevelWorking: "Gute Kenntnisse",
			LevelProficient: "Vertiefte Kenntnisse", LevelExpert: "Experte",
		},
		Months: [12]string{
			"Jan.", "Feb.", "März", "Apr.", "Mai", "Juni", "Juli", "Aug.", "Sept.", "Okt.", "Nov.", "Dez.",
		},
		MonthsLong: [12]string{
			"Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September",
			"Oktober", "November", "Dezember",
		},
		Lang: "de",
	},
}

// pdfLink is one link of a fact: its text and its target.
type pdfLink struct {
	Text string
	URL  string
}

// pdfFact is one labelled column of the row under the header. Values holds
// plain texts, Links links; one of the two is set. Width is the share of the
// row the column gets.
type pdfFact struct {
	Label  string
	Width  float64
	Values []string
	Links  []pdfLink
}

// pdfItem is one printed entry, every field already final text. Marker prints
// as a small outlined badge after the place, such as an expired certificate's
// note.
type pdfItem struct {
	Dates  string
	Title  string
	Place  string
	Marker string
	Body   string
	URL    string
}

// pdfCategory is one skill category with its groups.
type pdfCategory struct {
	Name   string
	Groups []pdfSkillGroup
}

// pdfSkillGroup is skills that print together, as chips or as one line of
// text after the label.
type pdfSkillGroup struct {
	Label  string
	Chips  bool
	Skills []string
}

// pdfSection is one section: a title and its entries. Together moves the whole
// section to the next page when it does not fit on the current one.
type pdfSection struct {
	Title    string
	Items    []pdfItem
	Together bool
}

// pdfData is what the template places: the header, the facts, the sections
// Before the skills, the skills, then the sections After them.
type pdfData struct {
	Lang        string
	Name        string
	Document    string
	Headline    string
	AsOf        string
	Photo       bool
	PhotoFile   string
	Facts       []pdfFact
	Before      []pdfSection
	SkillsTitle string
	SkillLevels bool
	Skills      []pdfCategory
	After       []pdfSection
}

// TypstOptions is what a typst render needs besides the data.
type TypstOptions struct {
	// Now is the render date. It decides which certificates print as
	// expired and is the month of the footer's date line.
	Now time.Time
	// Photo places PhotoFileName in the header. CompilePDF writes the file
	// next to the source; without it the header has no photo column.
	Photo bool
	// SkillLevels prints the level of every skill. The levels of languages
	// print without it too.
	SkillLevels bool
	// OmitContact removes the whole contact block before template execution.
	OmitContact bool
}

// RenderTypst renders doc, the data file of language lang, as typst source.
// A certificate whose valid_until month is before the month of opts.Now
// prints as expired. Sections and skill categories without entries are left
// out. It fails when the template names something the model does not hold,
// or when a required text is blank, rather than printing a blank field. Like
// RenderJSON it does not validate doc; the caller does, through Load or
// LoadPair. The repository projects are not printed: the PDF has a page
// budget. Every other printed text comes from doc unfiltered.
func RenderTypst(doc Document, lang string, opts TypstOptions) ([]byte, error) {
	return renderTypst(typstTemplate, doc, lang, opts)
}

func renderTypst(text string, doc Document, lang string, opts TypstOptions) ([]byte, error) {
	l, ok := pdfLabels[lang]
	if !ok {
		return nil, fmt.Errorf("cv: render pdf: unknown language %q", lang)
	}
	data, err := buildPDFData(doc, l, opts)
	if err != nil {
		return nil, err
	}

	tmpl, err := template.New("cv.typ").Option("missingkey=error").Funcs(template.FuncMap{
		"s": typstRequired,
		"q": typstString,
	}).Parse(text)
	if err != nil {
		return nil, fmt.Errorf("cv: render pdf: parse template: %w", err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return nil, fmt.Errorf("cv: render pdf (%s): %w", lang, err)
	}
	return buf.Bytes(), nil
}

// typstString writes s as a typst string literal. Whitespace runs, newlines
// included, collapse to one space, so a folded YAML value cannot break the
// source. Inside a string literal nothing but the backslash and the double
// quote is special, so no markup in the data can reach typst.
func typstString(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '\\':
			b.WriteString(`\\`)
		case r == '"':
			b.WriteString(`\"`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\u{%x}`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// typstRequired is typstString for a text the layout cannot do without: a
// blank value is an error, which fails the whole render.
func typstRequired(s string) (string, error) {
	if strings.TrimSpace(s) == "" {
		return "", errors.New("a required text is blank")
	}
	return typstString(s), nil
}

func buildPDFData(doc Document, l labels, opts TypstOptions) (pdfData, error) {
	d := pdfData{
		Lang:      l.Lang,
		Name:      subjectName,
		Document:  l.Document,
		Headline:  headline(doc),
		AsOf:      l.AsOf + " " + l.MonthsLong[opts.Now.Month()-1] + " " + opts.Now.Format("2006"),
		Photo:     opts.Photo,
		PhotoFile: PhotoFileName,
	}

	if opts.OmitContact {
		doc.Contact = Contact{}
	}
	facts, err := factsRow(doc, l)
	if err != nil {
		return pdfData{}, err
	}
	d.Facts = facts

	categories, err := skillCategories(doc, l, opts.SkillLevels)
	if err != nil {
		return pdfData{}, err
	}
	d.SkillsTitle = l.Skills
	d.SkillLevels = opts.SkillLevels
	d.Skills = categories

	experience, err := experienceItems(doc, l)
	if err != nil {
		return pdfData{}, err
	}
	projects, err := engagementItems(doc, l)
	if err != nil {
		return pdfData{}, err
	}
	education, exams, err := educationItems(doc, l)
	if err != nil {
		return pdfData{}, err
	}
	awards, err := awardItems(doc, l)
	if err != nil {
		return pdfData{}, err
	}
	volunteering, err := volunteeringItems(doc, l)
	if err != nil {
		return pdfData{}, err
	}

	// The repository projects are not printed: the websites show them with
	// their GitHub data, and the PDF has a page budget. Projects are the
	// engagements, the projects of the positions.
	d.Before = filledSections(
		pdfSection{Title: l.Experience, Items: experience},
		pdfSection{Title: l.Projects, Items: projects},
		pdfSection{Title: l.Education, Items: education, Together: true},
	)
	d.After = filledSections(append([]pdfSection{
		{Title: l.Awards, Items: append(certificateItems(doc, l, opts.Now), awards...)},
		{Title: l.Volunteering, Items: volunteering},
		{Title: l.ExamResults, Items: exams},
	}, otherSections(doc, l)...)...)
	return d, nil
}

// filledSections returns the sections that have entries.
func filledSections(sections ...pdfSection) []pdfSection {
	var filled []pdfSection
	for _, s := range sections {
		if len(s.Items) > 0 {
			filled = append(filled, s)
		}
	}
	return filled
}

// pdfSource is one entry of a section as it prints on a row of its own.
type pdfSource struct {
	ID    string
	Start string
	End   string
	Title string
	Place string
	Text  string
}

// pdfRow is one row to print: the facts of its entries with the texts of the
// PDFRow already applied.
type pdfRow struct {
	pdfSource

	Grouped      bool
	ExamResultID string
}

// layoutRows applies the rows of a section to its entries. Without rows every
// entry is a row.
func layoutRows(section string, rows []PDFRow, sources []pdfSource) ([]pdfRow, error) {
	if len(rows) == 0 {
		out := make([]pdfRow, len(sources))
		for i, s := range sources {
			out[i].pdfSource = s
		}
		return out, nil
	}

	byID := make(map[string]pdfSource, len(sources))
	for _, s := range sources {
		byID[strings.TrimSpace(s.ID)] = s
	}
	out := make([]pdfRow, 0, len(rows))
	for i, row := range rows {
		if len(row.IDs) == 0 {
			return nil, fmt.Errorf("cv: render pdf: pdf.%s[%d] names no entry", section, i)
		}
		entries := make([]pdfSource, len(row.IDs))
		for j, id := range row.IDs {
			s, ok := byID[strings.TrimSpace(id)]
			if !ok {
				return nil, fmt.Errorf("cv: render pdf: pdf.%s[%d] names the unknown entry %q", section, i, id)
			}
			entries[j] = s
		}
		r := pdfRow{pdfSource: entries[0], Grouped: len(entries) > 1, ExamResultID: strings.TrimSpace(row.ExamResultID)}
		r.Start, r.End = span(entries)
		if strings.TrimSpace(row.Title) != "" {
			r.Title = row.Title
		}
		if strings.TrimSpace(row.Place) != "" {
			r.Place = row.Place
		}
		if row.Text != nil {
			r.Text = *row.Text
		}
		out = append(out, r)
	}
	return out, nil
}

// span returns the earliest start and the latest end of entries. The end is
// empty when an entry is still open. An entry without dates does not count.
func span(entries []pdfSource) (start, end string) {
	open := false
	for _, e := range entries {
		s, t := strings.TrimSpace(e.Start), strings.TrimSpace(e.End)
		if s != "" && (start == "" || s < start) {
			start = s
		}
		if t == "" {
			open = open || s != ""
		} else if end == "" || lastMonth(t) > lastMonth(end) {
			end = t
		}
	}
	if open {
		end = ""
	}
	return start, end
}

// lastMonth makes end dates comparable: a bare year ends in December.
func lastMonth(date string) string {
	if len(date) == 4 {
		return date + "-12"
	}
	return date
}

// item is the row as it prints with the given dates.
func (r pdfRow) item(dates string) pdfItem {
	return pdfItem{Dates: dates, Title: r.Title, Place: r.Place, Body: strings.TrimSpace(r.Text)}
}

func experienceItems(doc Document, l labels) ([]pdfItem, error) {
	sources := make([]pdfSource, len(doc.Experience))
	for i, e := range doc.Experience {
		sources[i] = pdfSource{
			ID: e.ID, Start: e.Start, End: e.End, Title: e.Title, Text: e.Summary,
			Place: joinNonBlank(e.Employer, shortLocation(e.Location)),
		}
	}
	return l.periodItems("experience", doc.PDF.Experience, sources)
}

// engagementItems prints the short title and text of an engagement and falls
// back to the full ones.
func engagementItems(doc Document, l labels) ([]pdfItem, error) {
	employers := make(map[string]string, len(doc.Experience))
	for _, e := range doc.Experience {
		employers[strings.TrimSpace(e.ID)] = e.Employer
	}
	sources := make([]pdfSource, len(doc.Engagements))
	for i, e := range doc.Engagements {
		employer, ok := employers[strings.TrimSpace(e.Experience)]
		if !ok {
			return nil, fmt.Errorf("cv: render pdf: engagement %q names the unknown experience %q", e.ID, e.Experience)
		}
		sources[i] = pdfSource{
			ID: e.ID, Start: e.Start, End: e.End,
			Title: firstNonBlank(e.ShortTitle, e.Title),
			Text:  firstNonBlank(e.ShortText, e.Summary),
			Place: joinNonBlank(employer, e.Industry),
		}
	}
	return l.periodItems("engagements", doc.PDF.Engagements, sources)
}

func volunteeringItems(doc Document, l labels) ([]pdfItem, error) {
	sources := make([]pdfSource, len(doc.Volunteering))
	for i, e := range doc.Volunteering {
		sources[i] = pdfSource{
			ID: e.ID, Start: e.Start, End: e.End, Title: e.Role, Place: e.Organisation, Text: e.Summary,
		}
	}
	return l.periodItems("volunteering", doc.PDF.Volunteering, sources)
}

// periodItems lays out a section whose rows print a period.
func (l labels) periodItems(section string, rows []PDFRow, sources []pdfSource) ([]pdfItem, error) {
	layout, err := layoutRows(section, rows, sources)
	if err != nil {
		return nil, err
	}
	items := make([]pdfItem, len(layout))
	for i, r := range layout {
		items[i] = r.item(l.period(r.Start, r.End))
	}
	return items, nil
}

// educationItems returns the degrees and the exam results no degree names.
func educationItems(doc Document, l labels) (education, exams []pdfItem, err error) {
	sources := make([]pdfSource, len(doc.Education))
	for i, e := range doc.Education {
		sources[i] = pdfSource{
			ID: e.ID, Start: e.Start, End: e.End, Title: e.Degree, Text: e.Summary,
			Place: joinNonBlank(e.Institution, labelled(l.Grade, l.number(e.Grade))),
		}
	}
	rows, err := layoutRows("education", doc.PDF.Education, sources)
	if err != nil {
		return nil, nil, err
	}

	results := make(map[string]ExamResultEntry, len(doc.ExamResults))
	for _, e := range doc.ExamResults {
		results[strings.TrimSpace(e.ID)] = e
	}
	used := map[string]bool{}
	for _, r := range rows {
		item := r.item(l.period(r.Start, r.End))
		if r.ExamResultID != "" {
			e, ok := results[r.ExamResultID]
			if !ok {
				return nil, nil, fmt.Errorf("cv: render pdf: education row %q names the unknown exam result %q", r.ID, r.ExamResultID)
			}
			used[r.ExamResultID] = true
			thesis := strings.TrimSpace(e.Name) + " (" + labelled(l.Grade, l.number(e.Score)) + ")"
			item.Body = joinWith(" ", item.Body, thesis)
		}
		education = append(education, item)
	}
	for _, e := range doc.ExamResults {
		if !used[strings.TrimSpace(e.ID)] {
			exams = append(exams, pdfItem{
				Dates: l.month(e.Date), Title: e.Name, Place: l.number(e.Score), Body: e.Summary,
			})
		}
	}
	return education, exams, nil
}

// awardItems prints the month of an award and the years of a group of them.
func awardItems(doc Document, l labels) ([]pdfItem, error) {
	sources := make([]pdfSource, len(doc.Awards))
	for i, e := range doc.Awards {
		sources[i] = pdfSource{
			ID: e.ID, Start: e.Date, End: e.Date, Title: e.Title, Place: e.Issuer, Text: e.Summary,
		}
	}
	rows, err := layoutRows("awards", doc.PDF.Awards, sources)
	if err != nil {
		return nil, err
	}
	items := make([]pdfItem, len(rows))
	for i, r := range rows {
		if r.Grouped {
			r.Start, _, _ = strings.Cut(r.Start, "-")
			r.End, _, _ = strings.Cut(r.End, "-")
		}
		items[i] = r.item(l.period(r.Start, r.End))
	}
	return items, nil
}

func certificateItems(doc Document, l labels, now time.Time) []pdfItem {
	currentMonth := now.Format("2006-01")
	var items []pdfItem
	for _, e := range doc.Certificates {
		item := pdfItem{Dates: l.month(e.Issued), Title: e.Name, Place: e.Issuer}
		if v := strings.TrimSpace(e.ValidUntil); v != "" {
			if v < currentMonth {
				item.Marker = l.Expired + " " + l.month(v)
			} else {
				item.Place = joinNonBlank(e.Issuer, l.ValidUntil+" "+l.month(v))
			}
		}
		items = append(items, item)
	}
	return items
}

// otherSections are the optional sections that print last, one row per entry.
func otherSections(doc Document, l labels) []pdfSection {
	var courses, publications, patents, organisations, references []pdfItem
	for _, e := range doc.Courses {
		courses = append(courses, pdfItem{Dates: l.month(e.Date), Title: e.Name, Place: e.Provider})
	}
	for _, e := range doc.Publications {
		publications = append(publications, pdfItem{
			Dates: l.month(e.Date), Title: e.Title, Place: e.Publisher, Body: e.Summary, URL: e.URL,
		})
	}
	for _, e := range doc.Patents {
		patents = append(patents, pdfItem{
			Dates: l.month(e.Date), Title: e.Title, Place: labelled(l.PatentNo, e.Number), Body: e.Summary, URL: e.URL,
		})
	}
	for _, e := range doc.Organisations {
		organisations = append(organisations, pdfItem{Dates: l.period(e.Start, e.End), Title: e.Name, Place: e.Role})
	}
	for _, e := range doc.References {
		references = append(references, pdfItem{Title: e.Name, Place: e.Role})
	}
	return []pdfSection{
		{Title: l.Courses, Items: courses},
		{Title: l.Publications, Items: publications},
		{Title: l.Patents, Items: patents},
		{Title: l.Organisation, Items: organisations},
		{Title: l.References, Items: references},
	}
}

// headline is the line under the name: the title of the first ongoing
// position in file order and the latest degree, each left out when there is
// none. The model has no headline field.
func headline(doc Document) string {
	var job string
	for _, e := range doc.Experience {
		if strings.TrimSpace(e.End) == "" {
			job = e.Title
			break
		}
	}
	var degree, latest string
	for _, e := range doc.Education {
		end := lastMonth(strings.TrimSpace(e.End))
		if end == "" {
			end = "9999-12"
		}
		if end > latest {
			degree, latest = e.Degree, end
		}
	}
	return joinWith(", ", job, withoutExpansion(degree))
}

// trailingExpansion is a last part in parentheses, such as " (ISMS)".
var trailingExpansion = regexp.MustCompile(`\s*\([^()]*\)\s*$`)

// withoutExpansion cuts a trailing part in parentheses, unless nothing else
// would be left.
func withoutExpansion(s string) string {
	if short := strings.TrimSpace(trailingExpansion.ReplaceAllString(s, "")); short != "" {
		return short
	}
	return strings.TrimSpace(s)
}

// factsRow is the labelled columns under the header, each left out when the
// data holds nothing for it. The model has no phone number, so there is none.
func factsRow(doc Document, l labels) ([]pdfFact, error) {
	var row []pdfFact
	if a := doc.Contact.Address; a != nil {
		if place := joinWith(", ", a.Street, a.City); place != "" {
			row = append(row, pdfFact{Label: l.Place, Width: 0.55, Values: []string{place}})
		}
	}
	if email := strings.TrimSpace(doc.Contact.Email); email != "" {
		row = append(row, pdfFact{Label: l.Email, Width: 1, Links: []pdfLink{{Text: email, URL: "mailto:" + email}}})
	}
	var languages []string
	for _, e := range doc.Languages {
		level, ok := l.LangLevels[Level(strings.TrimSpace(string(e.Level)))]
		if !ok {
			return nil, fmt.Errorf("cv: render pdf: language %q has the unknown level %q", e.ID, e.Level)
		}
		languages = append(languages, strings.TrimSpace(e.Name)+" ("+level+")")
	}
	if len(languages) > 0 {
		row = append(row, pdfFact{Label: l.Languages, Width: 1, Values: languages})
	}
	var links []pdfLink
	for _, p := range doc.Contact.Profiles {
		links = append(links, pdfLink{Text: joinWith(": ", p.Platform, profileHandle(p.URL)), URL: p.URL})
	}
	if len(links) > 0 {
		row = append(row, pdfFact{Label: l.Profiles, Width: 1.1, Links: links})
	}
	return row, nil
}

// profileHandle is the last path segment of a profile URL that is not blank,
// such as the account name, or "" when there is none.
func profileHandle(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	segments := strings.Split(u.EscapedPath(), "/")
	for _, segment := range slices.Backward(segments) {
		name, err := url.PathUnescape(segment)
		if err != nil {
			return ""
		}
		if name = strings.TrimSpace(name); name != "" {
			return name
		}
	}
	return ""
}

// skillCategories groups the skills under their categories in display order,
// the order the JSON uses, and leaves out a category without skills. Within a
// group the skills keep their file order.
func skillCategories(doc Document, l labels, skillLevels bool) ([]pdfCategory, error) {
	known := make(map[string]bool, len(doc.SkillCategories))
	for _, c := range doc.SkillCategories {
		known[strings.TrimSpace(c.ID)] = true
	}
	byCategory := make(map[string][]SkillEntry, len(doc.SkillCategories))
	for _, s := range doc.Skills {
		s.Level = Level(strings.TrimSpace(string(s.Level)))
		if !slices.Contains(levels, s.Level) {
			return nil, fmt.Errorf("cv: render pdf: skill %q has the unknown level %q", s.ID, s.Level)
		}
		category := strings.TrimSpace(s.Category)
		if !known[category] {
			return nil, fmt.Errorf("cv: render pdf: skill %q names the unknown category %q", s.ID, s.Category)
		}
		byCategory[category] = append(byCategory[category], s)
	}

	var out []pdfCategory
	for _, c := range sortedCategories(doc.SkillCategories) {
		var groups []pdfSkillGroup
		for _, g := range skillGroups(l, skillLevels) {
			for _, s := range byCategory[strings.TrimSpace(c.ID)] {
				if slices.Contains(g.levels, s.Level) {
					g.Skills = append(g.Skills, withoutExpansion(s.Name))
				}
			}
			if len(g.Skills) > 0 {
				groups = append(groups, g.pdfSkillGroup)
			}
		}
		if len(groups) > 0 {
			out = append(out, pdfCategory{Name: c.Name, Groups: groups})
		}
	}
	return out, nil
}

// skillGroup is a group without skills yet and the levels it takes.
type skillGroup struct {
	pdfSkillGroup

	levels []Level
}

// skillGroups returns the groups of a category in print order: the strong
// skills as chips and the others as text, or one group per level under the
// word of l.
func skillGroups(l labels, skillLevels bool) []skillGroup {
	if !skillLevels {
		return []skillGroup{
			{pdfSkillGroup{Chips: true}, []Level{LevelExpert, LevelProficient}},
			{pdfSkillGroup{Label: l.Also}, []Level{LevelWorking, LevelFamiliar}},
		}
	}
	return []skillGroup{
		{pdfSkillGroup{Label: l.SkillLevels[LevelExpert], Chips: true}, []Level{LevelExpert}},
		{pdfSkillGroup{Label: l.SkillLevels[LevelProficient], Chips: true}, []Level{LevelProficient}},
		{pdfSkillGroup{Label: l.SkillLevels[LevelWorking]}, []Level{LevelWorking}},
		{pdfSkillGroup{Label: l.SkillLevels[LevelFamiliar]}, []Level{LevelFamiliar}},
	}
}

// month turns "2020-03" into "March 2020" or "März 2020". A "YYYY" value and
// an empty one pass through. Anything else is returned as it is: validation
// owns the date format, not the layout.
func (l labels) month(s string) string {
	s = strings.TrimSpace(s)
	if len(s) != 7 || s[4] != '-' {
		return s
	}
	var m int
	if _, err := fmt.Sscanf(s[5:], "%02d", &m); err != nil || m < 1 || m > 12 {
		return s
	}
	return l.Months[m-1] + " " + s[:4]
}

// period joins start and end with an en dash. An end equal to the start
// prints the start alone, and an open end prints "since" before the start.
func (l labels) period(start, end string) string {
	start, end = strings.TrimSpace(start), strings.TrimSpace(end)
	switch {
	case start == "":
		return l.month(end)
	case end == start:
		return l.month(start)
	case end == "":
		return l.Since + " " + l.month(start)
	default:
		return l.month(start) + " – " + l.month(end)
	}
}

// decimalNumber is a whole value that is a decimal number with one
// separator, a point or a comma, such as the grade "1,6".
var decimalNumber = regexp.MustCompile(`^([0-9]+)[.,]([0-9]+)$`)

// number prints a grade or score that is a plain decimal number with the
// language's decimal separator: "1,6" prints as "1.6" in English. Anything
// else, a whole number or a text, is returned as it is.
func (l labels) number(s string) string {
	s = strings.TrimSpace(s)
	m := decimalNumber.FindStringSubmatch(s)
	if m == nil {
		return s
	}
	return m[1] + l.Decimal + m[2]
}

func labelled(label, value string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	return label + " " + strings.TrimSpace(value)
}

// shortLocation is the part of a location before its first comma, so
// "Städteregion Aachen, Nordrhein-Westfalen, Deutschland, Hybrid" prints as
// "Städteregion Aachen". The full value stays in the JSON.
func shortLocation(location string) string {
	head, _, _ := strings.Cut(location, ",")
	return strings.TrimSpace(head)
}

func firstNonBlank(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// joinNonBlank joins the non blank parts with a middle dot, the separator
// the template uses between a title and its place.
func joinNonBlank(parts ...string) string {
	return joinWith(" · ", parts...)
}

func joinWith(sep string, parts ...string) string {
	var kept []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, sep)
}

// LoadPhoto reads the portrait at path. It fails with an error that names
// the path when the file is missing or is not a JPEG, so a render never
// prints an empty photo frame.
func LoadPhoto(path string) ([]byte, error) {
	data, err := os.ReadFile(path) //nolint:gosec // The path is the portrait the operator names.
	if err != nil {
		return nil, fmt.Errorf("cv: render pdf: read the portrait: %w (pass --photo \"\" to render without one)", err)
	}
	if !bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}) {
		return nil, fmt.Errorf("cv: render pdf: the portrait %s is not a JPEG", path)
	}
	return data, nil
}

// CompilePDF compiles typst source to PDF bytes with the typst binary at
// typstBin, which is "typst" resolved through PATH when empty. The binary
// comes from mise (see mise.toml). It writes the source, the bundled fonts
// and, when photo is not nil, the portrait as PhotoFileName into a temporary
// directory, passes the fonts with --font-path and ignores the system fonts.
func CompilePDF(ctx context.Context, typstBin string, source, photo []byte) ([]byte, error) {
	if typstBin == "" {
		typstBin = "typst"
	}
	bin, err := exec.LookPath(typstBin)
	if err != nil {
		return nil, fmt.Errorf("cv: render pdf: typst not found (run mise install): %w", err)
	}

	dir, err := os.MkdirTemp("", "cv-pdf-")
	if err != nil {
		return nil, fmt.Errorf("cv: render pdf: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	fontPath := filepath.Join(dir, fontDir)
	if err := writeFonts(fontPath); err != nil {
		return nil, fmt.Errorf("cv: render pdf: write the fonts: %w", err)
	}
	if photo != nil {
		if err := os.WriteFile(filepath.Join(dir, PhotoFileName), photo, 0o600); err != nil {
			return nil, fmt.Errorf("cv: render pdf: %w", err)
		}
	}

	in := filepath.Join(dir, "cv.typ")
	out := filepath.Join(dir, "cv.pdf")
	if err := os.WriteFile(in, source, 0o600); err != nil {
		return nil, fmt.Errorf("cv: render pdf: %w", err)
	}

	var stderr bytes.Buffer
	// --ignore-system-fonts: only the bundled fonts and the ones typst embeds
	// are candidates, so no text can fall back to a font the machine happens
	// to have, such as a runner's Liberation Sans.
	cmd := exec.CommandContext(ctx, bin, "compile", "--font-path", fontPath, in, out, "--ignore-system-fonts") //nolint:gosec // The binary is the typst the operator names.
	cmd.Stderr = &stderr
	cmd.Env = typstEnv(os.Environ())
	// When ctx ends, the process is killed. A child it started could still
	// hold stderr open; WaitDelay bounds how long Wait waits for it.
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("cv: render pdf: typst compile stopped: %w", ctxErr)
		}
		return nil, fmt.Errorf("cv: render pdf: typst compile: %w\n%s", err, strings.TrimSpace(stderr.String()))
	}
	pdf, err := os.ReadFile(out) //nolint:gosec // The path is in the temporary directory of this call.
	if err != nil {
		return nil, fmt.Errorf("cv: render pdf: %w", err)
	}
	return pdf, nil
}

// typstEnvKeys are the variables typst gets: the search path, the home and
// cache directories, the temporary directory and the locale. Everything else,
// such as GITHUB_TOKEN, stays out of the child. The fonts come from
// --font-path, so no font variable is needed.
var typstEnvKeys = map[string]bool{
	"PATH": true, "HOME": true, "TMPDIR": true, "TEMP": true, "TMP": true,
	"XDG_CACHE_HOME": true, "XDG_DATA_HOME": true, "XDG_CONFIG_HOME": true,
	"LANG": true, "LANGUAGE": true, "LC_ALL": true, "LC_CTYPE": true,
	"SYSTEMROOT": true,
}

// typstEnv returns the entries of environ that typst may see.
func typstEnv(environ []string) []string {
	var env []string
	for _, kv := range environ {
		key, _, _ := strings.Cut(kv, "=")
		if typstEnvKeys[key] {
			env = append(env, kv)
		}
	}
	return env
}

// writeFonts copies the embedded font files into dir.
func writeFonts(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	entries, err := fs.ReadDir(fonts, "templates/fonts")
	if err != nil {
		return err
	}
	for _, e := range entries {
		data, err := fonts.ReadFile("templates/fonts/" + e.Name())
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, e.Name()), data, 0o600); err != nil {
			return err
		}
	}
	return nil
}
