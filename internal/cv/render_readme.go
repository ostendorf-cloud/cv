// SPDX-License-Identifier: Apache-2.0

package cv

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// The markers delimit the generated block inside a profile README that also
// carries hand written text. They are HTML comments, so GitHub does not show
// them.
const (
	ReadmeBeginMarker = "<!-- cv:begin -->"
	ReadmeEndMarker   = "<!-- cv:end -->"
)

// The ways ReplaceReadmeBlock refuses a README.
var (
	// ErrReadmeMarkerMissing means the begin or the end marker is absent.
	ErrReadmeMarkerMissing = errors.New("readme marker missing")
	// ErrReadmeMarkerDuplicate means a marker occurs more than once.
	ErrReadmeMarkerDuplicate = errors.New("readme marker duplicated")
	// ErrReadmeMarkerOrder means the end marker comes before the begin marker.
	ErrReadmeMarkerOrder = errors.New("readme markers out of order")
	// ErrReadmeMarkerInContent means CV text carries a marker, which would
	// split the block on the next replacement.
	ErrReadmeMarkerInContent = errors.New("cv text contains a readme marker")
	// ErrReadmeUnsafeContent means CV text would break the README around the
	// block: an HTML comment opener, or a project repository that is not
	// owner/name.
	ErrReadmeUnsafeContent = errors.New("cv text unsafe in a readme")
	// ErrReadmeInvalidUser means the GitHub user name for the stats images is
	// not a GitHub account name.
	ErrReadmeInvalidUser = errors.New("github user is not a valid account name")
	// ErrReadmeUnknownVariant means the variant is neither skills nor
	// projects.
	ErrReadmeUnknownVariant = errors.New("unknown readme variant")
)

// ReadmeVariant is the layout of the README block.
type ReadmeVariant string

// The layouts RenderReadme knows. The zero value of ReadmeOptions.Variant is
// ReadmeVariantSkills.
const (
	// ReadmeVariantSkills is the owner's own profile: skills as badges, the
	// projects as a list and, with a GitHub user, the stats images.
	ReadmeVariantSkills ReadmeVariant = "skills"
	// ReadmeVariantProjects is a header with the contact badges and the
	// projects grouped by category. It has no skills and no stats.
	ReadmeVariantProjects ReadmeVariant = "projects"
)

// ParseReadmeVariant returns the variant named by s. An empty s is the skills
// variant, anything else but the two names is ErrReadmeUnknownVariant.
func ParseReadmeVariant(s string) (ReadmeVariant, error) {
	switch v := ReadmeVariant(s); v {
	case "", ReadmeVariantSkills:
		return ReadmeVariantSkills, nil
	case ReadmeVariantProjects:
		return v, nil
	}
	return "", fmt.Errorf("cv: render readme: variant %q is not skills or projects: %w", s, ErrReadmeUnknownVariant)
}

// readmeRepoName is the shape of a GitHub repository, owner/name.
var readmeRepoName = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)

// ReadmeOptions are the inputs of RenderReadme that do not come from the data.
type ReadmeOptions struct {
	// GithubUser is the GitHub account the stats images read. The data holds
	// only an organisation, so the caller supplies it. Empty leaves out the
	// stats. The projects variant has no stats and ignores it, but still
	// checks it.
	GithubUser string
	// Variant is the layout. Empty is ReadmeVariantSkills.
	Variant ReadmeVariant
}

// RenderReadme renders the block for the GitHub profile README from doc, the
// data file of language lang, including both markers and a trailing newline.
// The same input yields the same bytes.
//
// The block is a summary, not the whole CV, in one of two layouts chosen by
// opts.Variant. The skills variant follows the owner's own profile README:
// sections with emoji headings, the public profiles and the skills as
// shields.io badges, the projects as a list and, with a GitHub user, the stats
// images. The projects variant is a header with location, role, the
// organisation and the contact badges, then the projects grouped by category.
// the data model has no visibility field, so
// every committed entry is public, so nothing is filtered by entry. What the
// block leaves out is a choice of the format: experience, education,
// certificates and languages, the contact email and postal address,
// references, engagements and tools never appear, since a profile README is
// read by everyone and these sections add risk or no value there. The public
// profile URLs of the contact section are the one part of it the block shows.
//
// The model has no summary or headline field. The skills variant carries no
// intro sentence. The projects variant takes the name from readmeSubjectName and the role from the current position's title.
//
// RenderReadme does not validate doc; the caller does, through Load or
// LoadPair, before it renders. It does validate opts.GithubUser and every
// profile URL, since both go into a URL.
func RenderReadme(doc Document, lang string, opts ReadmeOptions) ([]byte, error) {
	if !slices.Contains(Languages, lang) {
		return nil, fmt.Errorf("cv: render readme: unknown language %q", lang)
	}
	if opts.GithubUser != "" {
		if err := checkGithubUser(opts.GithubUser); err != nil {
			return nil, err
		}
	}

	variant, err := ParseReadmeVariant(string(opts.Variant))
	if err != nil {
		return nil, err
	}
	var sections []string
	if variant == ReadmeVariantProjects {
		sections, err = projectsSections(doc)
	} else {
		sections, err = skillsSections(doc, opts)
	}
	if err != nil {
		return nil, fmt.Errorf("cv: render readme: %w", err)
	}

	var b strings.Builder
	b.WriteString(ReadmeBeginMarker + "\n")
	b.WriteString("<!-- Generated from ostendorf-cloud/cv. Edit the data there, not this block. -->\n")
	for _, s := range sections {
		b.WriteString("\n" + s)
	}
	b.WriteString(ReadmeEndMarker + "\n")

	out := b.String()
	// The two markers each occur exactly once: the ones written above.
	if strings.Count(out, ReadmeBeginMarker) != 1 || strings.Count(out, ReadmeEndMarker) != 1 {
		return nil, fmt.Errorf("cv: render readme: %w", ErrReadmeMarkerInContent)
	}
	// Besides the two markers the block holds one comment of its own. Any
	// further opener comes from CV text, and an unclosed one hides the rest of
	// the README on GitHub.
	if strings.Count(out, "<!--") != 3 {
		return nil, fmt.Errorf("cv: render readme: text contains an HTML comment opener: %w", ErrReadmeUnsafeContent)
	}
	return []byte(out), nil
}

// section joins a heading and a body, or returns nothing for an empty body.
func section(heading, body string) []string {
	if body == "" {
		return nil
	}
	return []string{heading + "\n\n" + body}
}

// skillsSections is the skills variant: socials, tech stack, the projects as a
// flat list and, with a GitHub user, the stats images.
func skillsSections(doc Document, opts ReadmeOptions) ([]string, error) {
	socials, err := socialsSection(doc.Contact.Profiles)
	if err != nil {
		return nil, err
	}
	sections := section("## 🌐 Socials", socials)
	sections = append(sections, section("## 💻 Tech Stack", techStack(doc))...)

	var lines strings.Builder
	for _, e := range doc.Projects {
		repo, err := projectRepo(e)
		if err != nil {
			return nil, err
		}
		name, err := projectName(e)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&lines, "- [%s](https://github.com/%s): %s\n", name, repo, mdText(e.Description))
	}
	sections = append(sections, section("## 🚀 Projects", lines.String())...)

	if len(sections) > 0 {
		sections = slices.Insert(sections, 0, "# 💫 About Me\n")
	}
	if opts.GithubUser != "" {
		sections = append(sections, statsSection(opts.GithubUser))
	}
	return sections, nil
}

// readmeSubjectName is the person the block describes. The data model carries
// no name field.
const readmeSubjectName = "Simon Ostendorf"

// readmeHeadline is the role in the projects header. The model has no headline
// field, so it is the title of the first ongoing position, in file order, and
// empty when no position is ongoing.
func readmeHeadline(doc Document) string {
	for _, e := range doc.Experience {
		if strings.TrimSpace(e.End) == "" {
			return strings.TrimSpace(e.Title)
		}
	}
	return ""
}

// projectsOrg is the organisation that holds the projects. Every project of
// the data lives there. The link is a constant, not derived from the
// github_repo values, because the header says where the work lives and that
// is a statement about the owner, not about one entry.
const projectsOrg = "ostendorf-cloud"

// projectsSections is the projects variant: a header with name, location,
// role and the organisation, the contact badges, and the projects grouped by
// category in order of first appearance. It has no skills and no stats.
func projectsSections(doc Document) ([]string, error) {
	orgURL := "https://github.com/" + projectsOrg

	var facts []string
	if a := doc.Contact.Address; a != nil && oneLine(a.City) != "" {
		facts = append(facts, "📍 **"+mdText(a.City)+"**")
	}
	if role := oneLine(readmeHeadline(doc)); role != "" {
		facts = append(facts, "💻 **"+mdText(role)+"**")
	}
	facts = append(facts, fmt.Sprintf("🏢 **[@%s](%s)**", projectsOrg, orgURL))

	socials, err := socialsSection(doc.Contact.Profiles)
	if err != nil {
		return nil, err
	}
	head := "# 👋 Hi, I'm " + readmeSubjectName + "\n\n" +
		strings.Join(facts, " | ") + "\n\n" +
		fmt.Sprintf("My projects live in the [%s](%s) organisation on GitHub.\n", projectsOrg, orgURL)
	if socials != "" {
		head += "\n" + socials
	}
	sections := []string{head}

	var order []string
	byCategory := map[string]*strings.Builder{}
	for _, e := range doc.Projects {
		repo, err := projectRepo(e)
		if err != nil {
			return nil, err
		}
		category := mdText(e.Category)
		b, ok := byCategory[category]
		if !ok {
			b = &strings.Builder{}
			byCategory[category] = b
			order = append(order, category)
		}
		emoji := ""
		if em := oneLine(e.Emoji); em != "" {
			emoji = em + " "
		}
		name, err := projectName(e)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(b, "- %s**[%s](https://github.com/%s)** - %s\n", emoji, name, repo, mdText(e.Description))
	}
	if len(order) > 0 {
		sections = append(sections, "## 🚀 Projects\n")
	}
	for _, category := range order {
		sections = append(sections, "### "+category+"\n\n"+byCategory[category].String())
	}
	return sections, nil
}

// projectRepo returns the repository of e, or refuses one that is not
// owner/name, since it goes into a URL.
func projectRepo(e ProjectEntry) (string, error) {
	repo := oneLine(e.GithubRepo)
	if !readmeRepoName.MatchString(repo) {
		return "", fmt.Errorf("project %q: github_repo is not owner/name: %w", e.ID, ErrReadmeUnsafeContent)
	}
	return repo, nil
}

// projectName returns the name of e as the text of its link. A blank name is
// an error: the repository path never stands in for it.
func projectName(e ProjectEntry) (string, error) {
	name := mdText(e.Name)
	if name == "" {
		return "", fmt.Errorf("project %q: name is blank", e.ID)
	}
	return name, nil
}

// oneLine collapses every run of whitespace, newlines included, to one space,
// so a folded YAML text stays on one Markdown line.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// ReplaceReadmeBlock returns readme with the delimited block replaced by
// block, which RenderReadme produced. Every byte outside the two markers
// stays as it was. It refuses a README with a missing, duplicated or
// misordered marker and writes nothing in that case.
func ReplaceReadmeBlock(readme, block []byte) ([]byte, error) {
	begin, end := []byte(ReadmeBeginMarker), []byte(ReadmeEndMarker)

	for _, m := range []struct {
		name string
		text []byte
	}{{"begin", begin}, {"end", end}} {
		switch n := bytes.Count(readme, m.text); {
		case n == 0:
			return nil, fmt.Errorf("cv: readme %s marker %q: %w", m.name, m.text, ErrReadmeMarkerMissing)
		case n > 1:
			return nil, fmt.Errorf("cv: readme %s marker %q occurs %d times: %w", m.name, m.text, n, ErrReadmeMarkerDuplicate)
		}
	}

	from := bytes.Index(readme, begin)
	to := bytes.Index(readme, end)
	if to < from {
		return nil, fmt.Errorf("cv: readme end marker comes before the begin marker: %w", ErrReadmeMarkerOrder)
	}
	to += len(end)

	// The block ends in a newline of its own. The README keeps its own bytes
	// after the end marker, so that newline is not written twice.
	body := bytes.TrimSuffix(block, []byte("\n"))

	// The block has LF endings. A README whose marker lines end in CRLF gets
	// a CRLF block, so the file keeps one style.
	crlf := bytes.HasPrefix(readme[from+len(begin):], []byte("\r\n")) ||
		bytes.HasPrefix(readme[to:], []byte("\r\n"))
	if crlf {
		body = bytes.ReplaceAll(body, []byte("\n"), []byte("\r\n"))
	}

	out := make([]byte, 0, len(readme)-(to-from)+len(body))
	out = append(out, readme[:from]...)
	out = append(out, body...)
	out = append(out, readme[to:]...)
	return out, nil
}
