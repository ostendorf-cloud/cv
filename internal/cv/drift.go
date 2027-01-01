// SPDX-License-Identifier: Apache-2.0

package cv

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/ostendorf-cloud/cv/internal/github"
)

// Drift compares de (data/cv.de.yaml) and en (data/cv.en.yaml)'s id sets,
// per section, and reports every id present on one side and absent on the
// other. It is a presence check, not a text diff: the two files disagreeing
// in wording is normal; disagreeing in which entries exist is the bug.
//
// Every missing id is reported together; Drift never stops at the first
// one.
func Drift(de, en Document) error {
	var problems []error
	byID := map[string]EngagementEntry{}
	for _, e := range en.Engagements {
		byID[e.ID] = e
	}
	for _, e := range de.Engagements {
		other, ok := byID[e.ID]
		if !ok {
			continue
		}
		if e.Icon != other.Icon || !slices.Equal(e.TechnologyIDs, other.TechnologyIDs) ||
			(e.ShortTitle == "") != (other.ShortTitle == "") || (e.ShortText == "") != (other.ShortText == "") {
			problems = append(problems, fmt.Errorf("engagements %s: technology IDs, icon or short copy presence differ", e.ID))
		}
	}
	deIDs := sectionIDs(de)
	enIDs := sectionIDs(en)

	for _, section := range sectionNames {
		deSet := toSet(deIDs[section])
		enSet := toSet(enIDs[section])

		for _, id := range sortedKeys(deSet) {
			if !enSet[id] {
				problems = append(problems, fmt.Errorf(
					"cv: drift: %s %q is in the German file but not the English one", section, id))
			}
		}
		for _, id := range sortedKeys(enSet) {
			if !deSet[id] {
				problems = append(problems, fmt.Errorf(
					"cv: drift: %s %q is in the English file but not the German one", section, id))
			}
		}
	}
	problems = append(problems, groupingDrift(de, en)...)
	problems = append(problems, toolGroupDrift(de, en)...)
	if !slices.Equal(ids(de.Projects), ids(en.Projects)) {
		problems = append(problems, errors.New("cv: drift: project order differs"))
	}
	problems = append(problems, projectGroupingDrift(de, en)...)
	problems = append(problems, pdfLayoutDrift(de, en)...)
	return errors.Join(problems...)
}

// pdfLayoutDrift reports a section whose PDF rows differ in number, order,
// entries or exam result between the two files. Titles, places and texts are
// prose and may differ.
func pdfLayoutDrift(de, en Document) []error {
	var problems []error
	enSections := en.PDF.sections()
	for i, section := range de.PDF.sections() {
		if !slices.EqualFunc(section.Rows, enSections[i].Rows, func(a, b PDFRow) bool {
			return slices.Equal(a.IDs, b.IDs) && a.ExamResultID == b.ExamResultID
		}) {
			problems = append(problems, fmt.Errorf(
				"cv: drift: pdf.%s has other rows, order or references in the German file than in the English one", section.Name))
		}
	}
	return problems
}

// projectGroupingDrift reports a project whose category or emoji differs
// between the two files, so the grouping cannot depend on the language. Ids
// present on one side only are reported by Drift itself.
func projectGroupingDrift(de, en Document) []error {
	enProjects := make(map[string]ProjectEntry, len(en.Projects))
	for _, p := range en.Projects {
		enProjects[p.ID] = p
	}
	var problems []error
	for _, p := range de.Projects {
		other, ok := enProjects[p.ID]
		if !ok {
			continue
		}
		if p.GithubRepo != other.GithubRepo || p.License != other.License || p.LicenseKind != other.LicenseKind || !slices.Equal(p.TechnologyIDs, other.TechnologyIDs) || !slices.Equal(p.Technologies, other.Technologies) || !reflect.DeepEqual(p.LatestRelease, other.LatestRelease) {
			problems = append(problems, fmt.Errorf("cv: drift: project %q has different repository, technologies, license or release", p.ID))
		}
		if p.CategoryID != other.CategoryID {
			problems = append(problems, fmt.Errorf(
				"cv: drift: projects %q has category %q in the German file but %q in the English one",
				p.ID, p.CategoryID, other.CategoryID))
		}
		if p.Emoji != other.Emoji {
			problems = append(problems, fmt.Errorf(
				"cv: drift: projects %q has emoji %q in the German file but %q in the English one",
				p.ID, p.Emoji, other.Emoji))
		}
	}
	problems = append(problems, projectFieldDrift(de, en)...)
	return problems
}

// projectFieldDrift reports a project whose name, state or links differ
// between the two files, and one that has a summary in one file only. Name,
// state and links are the same in both languages. The summary is prose, so
// only its presence is compared. Ids present on one side only are reported
// by Drift itself.
func projectFieldDrift(de, en Document) []error {
	enProjects := make(map[string]ProjectEntry, len(en.Projects))
	for _, p := range en.Projects {
		enProjects[p.ID] = p
	}
	var problems []error
	for _, p := range de.Projects {
		other, ok := enProjects[p.ID]
		if !ok {
			continue
		}
		if p.Name != other.Name {
			problems = append(problems, fmt.Errorf(
				"cv: drift: projects %q has name %s in the German file but %s in the English one",
				p.ID, setText(p.Name), setText(other.Name)))
		}
		if p.State != other.State {
			problems = append(problems, fmt.Errorf(
				"cv: drift: projects %q has state %s in the German file but %s in the English one",
				p.ID, setText(string(p.State)), setText(string(other.State))))
		}
		if !slices.Equal(p.Links, other.Links) {
			problems = append(problems, fmt.Errorf(
				"cv: drift: projects %q has links %s in the German file but %s in the English one",
				p.ID, linksText(p.Links), linksText(other.Links)))
		}
		switch {
		case p.Summary != "" && other.Summary == "":
			problems = append(problems, fmt.Errorf(
				"cv: drift: projects %q has a summary in the German file but not the English one", p.ID))
		case p.Summary == "" && other.Summary != "":
			problems = append(problems, fmt.Errorf(
				"cv: drift: projects %q has a summary in the English file but not the German one", p.ID))
		}
	}
	return problems
}

// setText quotes a value for a message, or says it is unset.
func setText(v string) string {
	if v == "" {
		return "unset"
	}
	return strconv.Quote(v)
}

// linksText names a list of links for a message.
func linksText(links []ProjectLink) string {
	if len(links) == 0 {
		return "unset"
	}
	parts := make([]string, len(links))
	for i, l := range links {
		parts[i] = string(l.Type) + " " + l.URL
	}
	return strconv.Quote(strings.Join(parts, ", "))
}

// groupingDrift reports a skill whose category differs, and a category whose
// order differs, between the two files, so the grouping cannot depend on the
// language. Ids present on one side only are reported by Drift itself.
func groupingDrift(de, en Document) []error {
	var problems []error

	enSkills := make(map[string]SkillEntry, len(en.Skills))
	for _, s := range en.Skills {
		enSkills[s.ID] = s
	}
	for _, s := range de.Skills {
		if other, ok := enSkills[s.ID]; ok && s.Category != other.Category {
			problems = append(problems, fmt.Errorf(
				"cv: drift: skills %q has category %q in the German file but %q in the English one",
				s.ID, s.Category, other.Category))
		}
	}

	enCategories := make(map[string]SkillCategoryEntry, len(en.SkillCategories))
	for _, c := range en.SkillCategories {
		enCategories[c.ID] = c
	}
	for _, c := range de.SkillCategories {
		if other, ok := enCategories[c.ID]; ok && orderText(c.Order) != orderText(other.Order) {
			problems = append(problems, fmt.Errorf(
				"cv: drift: skill_categories %q has order %s in the German file but %s in the English one",
				c.ID, orderText(c.Order), orderText(other.Order)))
		}
	}
	return problems
}

// toolGroupDrift reports every tool present in both files whose group differs.
// The group is not text, it is an enumerated value, so the two files must agree.
func toolGroupDrift(de, en Document) []error {
	enGroups := make(map[string]Group, len(en.Tools))
	for _, t := range en.Tools {
		enGroups[t.ID] = t.Group
	}
	var problems []error
	for _, t := range de.Tools {
		if g, ok := enGroups[t.ID]; ok && g != t.Group {
			problems = append(problems, fmt.Errorf(
				"cv: drift: tools %q has group %q in the German file but %q in the English one",
				t.ID, t.Group, g))
		}
	}
	return problems
}

// orderText names an optional order for a message and for comparison.
func orderText(order *int) string {
	if order == nil {
		return "unset"
	}
	return strconv.Itoa(*order)
}

// sortedKeys returns set's keys in a stable order, so Drift's error
// messages do not depend on map iteration order.
func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// InventoryDrift compares public repository names with each language separately.
func InventoryDrift(repos map[string]github.Repository, de, en Document) error {
	var problems []string
	for lang, doc := range map[string]Document{"de": de, "en": en} {
		seen := map[string]bool{}
		for _, p := range doc.Projects {
			seen[p.GithubRepo] = true
			if _, ok := repos[p.GithubRepo]; !ok {
				problems = append(problems, lang+" stale project "+p.ID)
			}
		}
		for name := range repos {
			if !seen[name] {
				problems = append(problems, lang+" missing "+name)
			}
		}
	}
	if len(problems) == 0 {
		return nil
	}
	slices.Sort(problems)
	return errors.New(strings.Join(problems, "\n"))
}
