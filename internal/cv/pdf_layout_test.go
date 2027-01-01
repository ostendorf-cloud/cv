// SPDX-License-Identifier: Apache-2.0

package cv

import (
	"strings"
	"testing"
)

// layoutDocument has two entries in each section a PDF row can name.
func layoutDocument(layout PDFLayout) Document {
	return Document{
		Experience: []ExperienceEntry{
			{ID: "job-1", Employer: "Acme", Title: "Engineer", Start: "2022-01"},
			{ID: "job-2", Employer: "Acme", Title: "Intern", Start: "2021-01", End: "2021-06"},
		},
		Engagements: []EngagementEntry{
			{ID: "project-1", Experience: "job-1", Title: "Cloud", Summary: "Text.", Start: "2023"},
			{ID: "project-2", Experience: "job-2", Title: "Shop", Summary: "Text.", Start: "2021"},
		},
		Education: []EducationEntry{
			{ID: "msc", Institution: "University", Degree: "M.Sc.", Start: "2020-10", End: "2022-09"},
			{ID: "bsc", Institution: "University", Degree: "B.Sc.", Start: "2017-10", End: "2020-09"},
		},
		ExamResults: []ExamResultEntry{
			{ID: "thesis-1", Name: "Thesis one", Score: "1,0", Date: "2022-09"},
			{ID: "thesis-2", Name: "Thesis two", Score: "1,3", Date: "2020-09"},
		},
		Awards: []AwardEntry{
			{ID: "award-1", Title: "Grant", Issuer: "Foundation", Date: "2021-10"},
			{ID: "award-2", Title: "Grant", Issuer: "Foundation", Date: "2020-10"},
		},
		Volunteering: []VolunteeringEntry{
			{ID: "club-1", Organisation: "Club", Role: "Chair", Start: "2021-01"},
			{ID: "club-2", Organisation: "Club", Role: "Member", Start: "2020-01", End: "2020-12"},
		},
		Contact: Contact{Email: "contact@example.com"},
		PDF:     layout,
	}
}

func TestValidatePDFLayout(t *testing.T) {
	t.Parallel()

	both := []PDFRow{{IDs: []string{"msc"}}, {IDs: []string{"bsc"}}}
	tests := map[string]struct {
		layout  PDFLayout
		wantErr string
	}{
		"no rows": {},
		"every section with one grouped row": {layout: PDFLayout{
			Experience:   []PDFRow{{IDs: []string{"job-2", "job-1"}}},
			Engagements:  []PDFRow{{IDs: []string{"project-1", "project-2"}}},
			Education:    []PDFRow{{IDs: []string{"msc", "bsc"}, ExamResultID: "thesis-1"}},
			Awards:       []PDFRow{{IDs: []string{"award-1", "award-2"}, Title: "Grants", Place: "twice", Text: new("")}},
			Volunteering: []PDFRow{{IDs: []string{"club-1", "club-2"}, Text: new("Chair and member.")}},
		}},
		"no ids":             {layout: PDFLayout{Education: append([]PDFRow{{Title: "Empty"}}, both...)}, wantErr: "pdf.education[0]: ids: is required"},
		"an unknown id":      {layout: PDFLayout{Education: append([]PDFRow{{IDs: []string{"phd"}}}, both...)}, wantErr: `pdf.education[0]: ids: no entry with id "phd" exists in education`},
		"an id of a section": {layout: PDFLayout{Education: append([]PDFRow{{IDs: []string{"job-1"}}}, both...)}, wantErr: `no entry with id "job-1" exists in education`},
		"an id used twice":   {layout: PDFLayout{Education: append([]PDFRow{{IDs: []string{"msc"}}}, both...)}, wantErr: `pdf.education[1]: ids: "msc" is already used`},
		"an id twice in a row": {
			layout:  PDFLayout{Education: []PDFRow{{IDs: []string{"msc", "bsc", "msc"}}}},
			wantErr: `pdf.education[0]: ids: "msc" is already used`,
		},
		"an entry without a row": {layout: PDFLayout{Education: both[:1]}, wantErr: `pdf.education: no row names "bsc"`},
		"an unknown exam result": {
			layout:  PDFLayout{Education: []PDFRow{{IDs: []string{"msc", "bsc"}, ExamResultID: "thesis-3"}}},
			wantErr: `exam_result_id: no exam result with id "thesis-3" exists`,
		},
		"an exam result used twice": {
			layout: PDFLayout{Education: []PDFRow{
				{IDs: []string{"msc"}, ExamResultID: "thesis-1"}, {IDs: []string{"bsc"}, ExamResultID: "thesis-1"},
			}},
			wantErr: `pdf.education[1]: exam_result_id: "thesis-1" is already used`,
		},
		"an exam result outside education": {
			layout:  PDFLayout{Awards: []PDFRow{{IDs: []string{"award-1", "award-2"}, ExamResultID: "thesis-1"}}},
			wantErr: "pdf.awards[0]: exam_result_id: only an education row can name an exam result",
		},
		"a blank title": {
			layout:  PDFLayout{Awards: []PDFRow{{IDs: []string{"award-1", "award-2"}, Title: " "}}},
			wantErr: "pdf.awards[0]: title: is required",
		},
		"a blank place": {
			layout:  PDFLayout{Awards: []PDFRow{{IDs: []string{"award-1", "award-2"}, Place: " "}}},
			wantErr: "pdf.awards[0]: place: is required",
		},
		"a text with an address": {
			layout:  PDFLayout{Awards: []PDFRow{{IDs: []string{"award-1", "award-2"}, Text: new("Ask contact@example.com")}}},
			wantErr: "pdf.awards[0]: text: an e-mail address is not allowed",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := Validate(layoutDocument(tc.layout), "test")
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() error = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("Validate() error = %v, want one with %q", err, tc.wantErr)
			}
		})
	}
}

func TestParsePDFLayout(t *testing.T) {
	t.Parallel()

	const base = `
contact: {email: contact@example.com}
awards:
  - {id: a, title: Grant, issuer: Foundation, date: "2021-10", summary: Long.}
  - {id: b, title: Prize, issuer: Foundation, date: "2020-10", summary: Long.}
pdf:
  awards:
    - ids: [b]
      text: ""
    - ids: [a]
`
	doc, err := Parse("test", []byte(base))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	rows := doc.PDF.Awards
	if len(rows) != 2 || rows[0].Text == nil || *rows[0].Text != "" || rows[1].Text != nil {
		t.Errorf("rows = %+v, want an empty text on the first row and none on the second", rows)
	}

	for name, extra := range map[string]string{
		"an unknown section": "  skills:\n    - ids: [x]\n",
		"an unknown field":   "      date: \"2020\"\n",
	} {
		if _, err := Parse("test", []byte(base+extra)); err == nil || !strings.Contains(err.Error(), "not found in type") {
			t.Errorf("%s: error = %v, want an unknown field error", name, err)
		}
	}
}

func TestDriftPDFLayout(t *testing.T) {
	t.Parallel()

	rows := []PDFRow{{IDs: []string{"msc"}, ExamResultID: "thesis-1"}, {IDs: []string{"bsc"}}}
	tests := map[string]struct {
		en      []PDFRow
		wantErr bool
	}{
		"other words":          {en: []PDFRow{{IDs: []string{"msc"}, ExamResultID: "thesis-1", Title: "Master", Text: new("")}, {IDs: []string{"bsc"}}}},
		"other grouping":       {en: []PDFRow{{IDs: []string{"msc", "bsc"}, ExamResultID: "thesis-1"}}, wantErr: true},
		"other order":          {en: []PDFRow{rows[1], rows[0]}, wantErr: true},
		"other exam result":    {en: []PDFRow{{IDs: []string{"msc"}, ExamResultID: "thesis-2"}, {IDs: []string{"bsc"}}}, wantErr: true},
		"rows in one language": {wantErr: true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := Drift(layoutDocument(PDFLayout{Education: rows}), layoutDocument(PDFLayout{Education: tc.en}))
			if !tc.wantErr {
				if err != nil {
					t.Errorf("Drift() error = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "pdf.education") {
				t.Errorf("Drift() error = %v, want one naming pdf.education", err)
			}
		})
	}
}
