// SPDX-License-Identifier: Apache-2.0

package cv

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/ostendorf-cloud/cv/internal/api/gen"
)

type catalog struct {
	Groups       []catalogName
	Technologies []catalogTechnology
	Hosting      []string `yaml:"hosting_technology_ids"`
	Projects     map[string][]technologyRef
	Skills       map[string]string
	Engagements  map[string]engagementRefs
	images       map[string][]byte
}

type catalogName struct {
	ID, Name string
	DE       *string
	Order    int
}

type catalogTechnology struct {
	catalogName `yaml:",inline"`
	GroupID     string `yaml:"group_id"`
	Placement   gen.TechnologyPlacement
	Homepage    *string
	Logo        *struct{ Light, Dark logoFile }
}

type logoFile struct {
	SHA256, Source string
	Original       string `yaml:"original_sha256"`
}

type technologyRef struct {
	ID    string
	Label *string
}

type engagementRefs struct {
	Icon string
	IDs  []string `yaml:"technology_ids"`
}

var (
	catalogID     = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")
	digestPattern = regexp.MustCompile("^[0-9a-f]{64}$")
	iconPattern   = regexp.MustCompile("^[A-Z][A-Za-z0-9]*$")
)

func (n catalogName) localized(lang string) string {
	if lang == "de" && n.DE != nil {
		return *n.DE
	}
	return n.Name
}

func (v *validator) catalogName(n catalogName, order int, seen map[string]bool) {
	if !catalogID.MatchString(n.ID) || seen[n.ID] {
		v.fail(n.ID, "invalid or duplicate UUIDv7")
	}
	seen[n.ID] = true
	if n.Order != order {
		v.fail(n.ID, "order must be %d", order)
	}
	v.publicText(n.ID, "name", n.Name)
	if n.DE != nil {
		v.publicText(n.ID, "de", *n.DE)
	}
}

func readCatalog(dir string) (*catalog, error) {
	path := filepath.Join(dir, "technologies.yaml")
	data, err := os.ReadFile(path) //nolint:gosec // The operator selects the data directory.
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read catalog: %w", err)
	}
	c := &catalog{images: map[string][]byte{}}
	v := validator{source: path}
	if err := decodeYAML(path, data, c); err != nil {
		v.problems = append(v.problems, err)
	}
	groups, seen := map[string]bool{}, map[string]bool{}
	if len(c.Groups) == 0 || len(c.Technologies) == 0 {
		v.fail("catalog", "groups and technologies are required")
	}
	for i, g := range c.Groups {
		v.catalogName(g, i+1, seen)
		groups[g.ID] = true
	}
	for i, t := range c.Technologies {
		v.catalogName(t.catalogName, i+1, seen)
		if !groups[t.GroupID] {
			v.fail(t.ID, "unknown group_id %q", t.GroupID)
		}
		if !t.Placement.Valid() {
			v.fail(t.ID, "invalid placement")
		}
		if t.Homepage != nil {
			v.link(t.ID, *t.Homepage)
		}
		if t.Logo != nil {
			for _, file := range []logoFile{t.Logo.Light, t.Logo.Dark} {
				v.link(t.ID, file.Source)
				if !digestPattern.MatchString(file.Original) || !digestPattern.MatchString(file.SHA256) {
					v.fail(t.ID, "invalid logo digest or missing theme")
					continue
				}
				if _, ok := c.images[file.SHA256]; ok {
					continue
				}
				b, err := readLogo(dir, file.SHA256)
				if err != nil {
					v.fail(t.ID, "logo %s: %v", file.SHA256, err)
					continue
				}
				c.images[file.SHA256] = b
			}
		}
	}
	return c, v.err()
}

func (v *validator) link(ref, link string) {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(link, " \t\n") {
		v.fail(ref, "expected absolute HTTPS link without credentials")
		return
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			v.fail(ref, "invalid HTTPS port")
		}
	}
}

func readLogo(dir, digest string) ([]byte, error) {
	const limit = 2 << 20
	f, err := os.Open(filepath.Join(dir, "logos", digest+".png")) //nolint:gosec // The filename is a validated hexadecimal digest.
	if err != nil {
		return nil, fmt.Errorf("open PNG: %w", err)
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read PNG: %w", err)
	}
	if len(b) > limit {
		return nil, errors.New("PNG exceeds 2 MiB")
	}
	if fmt.Sprintf("%x", sha256.Sum256(b)) != digest {
		return nil, errors.New("PNG checksum mismatch")
	}
	config, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("PNG header: %w", err)
	}
	if config.Width > 2048 || config.Height > 2048 {
		return nil, errors.New("PNG dimensions exceed 2048 pixels")
	}
	if _, err := png.Decode(bytes.NewReader(b)); err != nil {
		return nil, fmt.Errorf("decode PNG: %w", err)
	}
	return b, nil
}

func (f logoFile) asset() gen.LogoAsset {
	return gen.LogoAsset{Url: "/v1/technology-logos/" + f.SHA256, Sha256: f.SHA256, OriginalSha256: f.Original, Source: f.Source}
}

func (v *validator) refs(ref string, ids []string, names map[string]string) {
	seen := map[string]bool{}
	if len(ids) == 0 {
		v.fail(ref, "missing technology IDs")
	}
	for _, id := range ids {
		if _, ok := names[id]; !ok || seen[id] {
			v.fail(ref, "unknown or duplicate technology ID %q", id)
		}
		seen[id] = true
	}
}

func (c *catalog) resolve(doc *Document, lang, source string) error {
	v := validator{source: source + " with technologies.yaml"}
	names := map[string]string{}
	doc.Logos = c.images
	for _, g := range c.Groups {
		doc.TechnologyGroups = append(doc.TechnologyGroups, gen.TechnologyGroup{Id: g.ID, Name: g.localized(lang), Order: g.Order})
	}
	for _, t := range c.Technologies {
		names[t.ID] = t.localized(lang)
		item := gen.Technology{Id: t.ID, Name: names[t.ID], Order: t.Order, GroupId: t.GroupID, Placement: t.Placement, Homepage: t.Homepage}
		if t.Logo != nil {
			item.Logo = &gen.TechnologyLogo{Light: t.Logo.Light.asset(), Dark: t.Logo.Dark.asset()}
		}
		doc.Technologies = append(doc.Technologies, item)
	}
	v.refs("hosting_technology_ids", c.Hosting, names)
	doc.HostingTechnologyIDs = c.Hosting
	checkAssignments(&v, "projects", c.Projects, doc.Projects)
	checkAssignments(&v, "skills", c.Skills, doc.Skills)
	checkAssignments(&v, "engagements", c.Engagements, doc.Engagements)
	for i := range doc.Projects {
		p := &doc.Projects[i]
		if p.Technologies != nil {
			v.fail(p.ID, "inline technologies conflict with catalog")
		}
		for _, r := range c.Projects[p.ID] {
			p.TechnologyIDs = append(p.TechnologyIDs, r.ID)
			label := names[r.ID]
			if r.Label != nil {
				label = *r.Label
				v.publicText(p.ID, "label", label)
			}
			p.Technologies = append(p.Technologies, label)
		}
		v.refs(p.ID, p.TechnologyIDs, names)
	}
	for i := range doc.Skills {
		s := &doc.Skills[i]
		if id, ok := c.Skills[s.ID]; ok {
			if s.Name != "" {
				v.fail(s.ID, "inline skill name conflicts with catalog")
			}
			v.refs(s.ID, []string{id}, names)
			s.Name = names[id]
		}
	}
	for i := range doc.Engagements {
		e := &doc.Engagements[i]
		r := c.Engagements[e.ID]
		v.refs(e.ID, r.IDs, names)
		if !iconPattern.MatchString(r.Icon) {
			v.fail(e.ID, "invalid icon")
		}
		e.TechnologyIDs = r.IDs
		e.Icon = r.Icon
	}
	return v.err()
}

func checkAssignments[T any, E identified](v *validator, section string, assignments map[string]T, entries []E) {
	known := toSet(ids(entries))
	for id := range assignments {
		if !known[id] {
			v.fail(section, "unknown record %q", id)
		}
	}
}
