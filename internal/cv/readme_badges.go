package cv

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// githubUser is the shape of a GitHub account name: letters, digits and
// hyphens, one to 39 characters, no hyphen at either end. It is checked before
// the name goes into an image URL.
var githubUser = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,37}[A-Za-z0-9])?$`)

// statsTheme is the theme of every stats image, the one the owner's own
// profile README uses.
const statsTheme = "material-palenight"

// badgeSpec is how one skill or platform looks as a shields.io badge: the
// background colour as six hex digits, the simple-icons slug of its logo, and
// the logo colour, "white" when empty. An entry names a logo only when the
// slug is known to exist, so a badge never points at an invented logo.
type badgeSpec struct {
	color     string
	logo      string
	logoColor string
}

// skillBadges maps a skill id to its badge. A skill without an entry is not
// dropped: it becomes a badge in genericBadge.
var skillBadges = map[string]badgeSpec{
	"ansible":         {color: "EE0000", logo: "ansible"},
	"bash":            {color: "4EAA25", logo: "gnubash"},
	"ceph":            {color: "EF5C55", logo: "ceph"},
	"cilium":          {color: "F8C517", logo: "cilium", logoColor: "black"},
	"cloudflare":      {color: "F38020", logo: "cloudflare"},
	"cpp":             {color: "00599C", logo: "cplusplus"},
	"docker":          {color: "2496ED", logo: "docker"},
	"docker-compose":  {color: "2496ED", logo: "docker"},
	"eslint-prettier": {color: "4B32C3", logo: "eslint"},
	"flux":            {color: "5468FF", logo: "flux"},
	"git":             {color: "F05032", logo: "git"},
	"github":          {color: "181717", logo: "github"},
	"github-actions":  {color: "2088FF", logo: "githubactions"},
	"gitlab":          {color: "FC6D26", logo: "gitlab"},
	"go":              {color: "00ADD8", logo: "go"},
	"grafana":         {color: "F46800", logo: "grafana"},
	"harbor":          {color: "60B932", logo: "harbor"},
	"helm-charts":     {color: "0F1689", logo: "helm"},
	"java":            {color: "ED8B00", logo: "openjdk"},
	"json":            {color: "000000", logo: "json"},
	"keycloak":        {color: "4D4D4D", logo: "keycloak"},
	"kubernetes":      {color: "326CE5", logo: "kubernetes"},
	"linux":           {color: "FCC624", logo: "linux", logoColor: "black"},
	"opentofu":        {color: "FFDA18", logo: "opentofu", logoColor: "black"},
	"openstack":       {color: "ED1944", logo: "openstack"},
	"php":             {color: "777BB4", logo: "php"},
	"playwright":      {color: "2EAD33", logo: "playwright"},
	"postgresql":      {color: "4169E1", logo: "postgresql"},
	"powershell":      {color: "5391FE", logo: "powershell"},
	"prometheus":      {color: "E6522C", logo: "prometheus"},
	"proxmox":         {color: "E57000", logo: "proxmox"},
	"python":          {color: "3776AB", logo: "python"},
	"rancher":         {color: "0075A8", logo: "rancher"},
	"renovate":        {color: "308BD0", logo: "renovate"},
	"tailwind-css":    {color: "06B6D4", logo: "tailwindcss"},
	"typescript":      {color: "3178C6", logo: "typescript"},
	"vitest":          {color: "6E9F18", logo: "vitest"},
	"vite":            {color: "646CFF", logo: "vite"},
	"vmware":          {color: "607078", logo: "vmware"},
	"vue-js":          {color: "4FC08D", logo: "vuedotjs"},
	"yaml":            {color: "CB171E", logo: "yaml"},
}

// platformBadges maps a lower case profile platform to its badge. A platform
// without an entry gets a plain grey badge without a logo.
var platformBadges = map[string]badgeSpec{
	"github":   {color: "181717", logo: "github"},
	"linkedin": {color: "0077B5", logo: "linkedin"},
}

// genericBadge is the badge of a platform or skill the table does not know.
var genericBadge = badgeSpec{color: "555555"}

// shieldsEscape escapes label for the path of a shields.io static badge. Its
// own separators come first: a hyphen is written twice and an underscore too.
// Then every byte outside the unreserved set is percent encoded, so the label
// carries no character that ends the path, the Markdown link or the query.
func shieldsEscape(label string) string {
	label = strings.ReplaceAll(label, "-", "--")
	label = strings.ReplaceAll(label, "_", "__")
	return strings.ReplaceAll(url.QueryEscape(label), "+", "%20")
}

// badgeURL is the shields.io URL of a for-the-badge badge with label.
func badgeURL(label string, spec badgeSpec) string {
	u := "https://img.shields.io/badge/" + shieldsEscape(label) + "-%23" + spec.color + ".svg?style=for-the-badge"
	if spec.logo != "" {
		logoColor := spec.logoColor
		if logoColor == "" {
			logoColor = "white"
		}
		u += "&logo=" + spec.logo + "&logoColor=" + logoColor
	}
	return u
}

// badgeImage is the Markdown image of a badge. The label doubles as alt text.
func badgeImage(label string, spec badgeSpec) string {
	return fmt.Sprintf("![%s](%s)", mdText(label), badgeURL(label, spec))
}

// mdText prepares text for one Markdown line: whitespace collapsed to single
// spaces, and the characters that open or close a link or an image escaped, so
// CV text never becomes a link or an image of its own.
func mdText(s string) string {
	return strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`).Replace(oneLine(s))
}

// profileLink returns raw as a URL that is safe inside a Markdown link
// destination, or reports why it is not. Only a public https URL passes: no
// user information, no other scheme, and no character that closes the link.
func profileLink(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	// The parser would encode a space or a quote and carry on, so the raw text
	// is refused: a URL with such a character is a mistake in the data.
	if strings.ContainsAny(raw, "() \t\r\n<>\"`\\") {
		return "", fmt.Errorf("profile url holds a character that breaks a link: %w", ErrReadmeUnsafeContent)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return "", fmt.Errorf("profile url is not a public https url: %w", ErrReadmeUnsafeContent)
	}
	return u.String(), nil
}

// socialsSection returns the badges of the contact profiles, one link each, in
// file order. It returns "" without profiles. Only the public profile URLs are
// used, never the contact email.
func socialsSection(profiles []Profile) (string, error) {
	if len(profiles) == 0 {
		return "", nil
	}
	links := make([]string, 0, len(profiles))
	for _, p := range profiles {
		link, err := profileLink(p.URL)
		if err != nil {
			return "", fmt.Errorf("profile %q: %w", p.ID, err)
		}
		spec, ok := platformBadges[strings.ToLower(oneLine(p.Platform))]
		if !ok {
			spec = genericBadge
		}
		links = append(links, fmt.Sprintf("[%s](%s)", badgeImage(oneLine(p.Platform), spec), link))
	}
	return strings.Join(links, " ") + "\n", nil
}

// techStack returns the skills by category in display order, every skill as a
// badge in the order of the data. A skill with an entry in skillBadges gets
// its own colour and logo, every other skill gets genericBadge, so no skill is
// dropped. A category without skills is omitted.
func techStack(doc Document) string {
	var b strings.Builder
	for _, c := range sortedCategories(doc.SkillCategories) {
		var badges []string
		for _, s := range doc.Skills {
			if s.Category != c.ID {
				continue
			}
			spec, ok := skillBadges[s.ID]
			if !ok {
				spec = genericBadge
			}
			badges = append(badges, badgeImage(oneLine(s.Name), spec))
		}
		if len(badges) == 0 {
			continue
		}
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "**%s**\n\n%s\n", mdText(c.Name), strings.Join(badges, " "))
	}
	return b.String()
}

// statsSection returns the GitHub stats images of user and, below them, the
// pin cards of repos. Without a repository it has no pin heading. The caller
// has checked user with checkGithubUser and every repository with repoName.
func statsSection(user string, repos []string) string {
	u := url.QueryEscape(user)
	const readme = "https://github-readme-stats.vercel.app/api"
	common := "&theme=" + statsTheme + "&hide_border=false"
	all := "&include_all_commits=true&count_private=true"
	lines := []string{
		"## 📊 GitHub Stats\n",
		"![GitHub stats](" + readme + "?username=" + u + common + all + ")",
		"![GitHub streak](https://github-readme-streak-stats.herokuapp.com/?user=" + u + common + ")",
		"![Top languages](" + readme + "/top-langs/?username=" + u + common + all + "&layout=compact)",
	}
	if pins := pinCards(repos); len(pins) > 0 {
		lines = append(lines, "\n### Featured Repos\n")
		lines = append(lines, pins...)
	}
	return strings.Join(lines, "\n") + "\n"
}

// maxPinCards is the number of pin cards the block shows at most.
const maxPinCards = 4

// pinCards returns the github-readme-stats pin card image of each of the first
// maxPinCards repositories, in the given order. Every repository is a name
// checked against repoName, so it holds no character that ends the URL or the
// Markdown image.
func pinCards(repos []string) []string {
	var cards []string
	for _, repo := range repos {
		if len(cards) == maxPinCards {
			break
		}
		owner, name, ok := strings.Cut(repo, "/")
		if !ok || !repoName.MatchString(repo) {
			continue
		}
		cards = append(cards, "!["+repo+"](https://github-readme-stats.vercel.app/api/pin/?username="+
			url.QueryEscape(owner)+"&repo="+url.QueryEscape(name)+"&theme="+statsTheme+"&hide_border=false)")
	}
	return cards
}

// visitCounter returns the footer image of user, the profile views counter of
// komarev.com in the for-the-badge style.
func visitCounter(user string) string {
	return "![Visitor count](https://komarev.com/ghpvc/?username=" + url.QueryEscape(user) +
		"&label=VISITS&color=blueviolet&style=for-the-badge)\n"
}

// checkGithubUser refuses a name that is not a GitHub account name.
func checkGithubUser(user string) error {
	if !githubUser.MatchString(user) {
		return fmt.Errorf("cv: render readme: github user %q: %w", user, ErrReadmeInvalidUser)
	}
	return nil
}
