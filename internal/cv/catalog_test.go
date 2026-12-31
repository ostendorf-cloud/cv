// SPDX-License-Identifier: Apache-2.0

package cv

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestTechnologyInventory(t *testing.T) {
	t.Parallel()
	de, en, err := LoadPair("../../data/cv.de.yaml", "../../data/cv.en.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(en.Technologies) != 108 || len(en.Logos) != 58 || len(en.TechnologyGroups) != 5 {
		t.Fatal("incomplete technology import")
	}
	checkImportedCatalog(t, de, en)
	for _, d := range []Document{de, en} {
		names := map[string]string{}
		for _, item := range d.Technologies {
			names[item.Id] = item.Name
		}
		var hosts []string
		for _, id := range d.HostingTechnologyIDs {
			hosts = append(hosts, names[id])
		}
		if !slices.Equal(hosts, []string{"OpenStack", "Hetzner", "AWS", "Cloudflare"}) {
			t.Errorf("hosting = %v", hosts)
		}
		first := d.Technologies[0]
		if first.Id != d.HostingTechnologyIDs[0] || first.Logo.Light != first.Logo.Dark || d.Technologies[10].Logo != nil || d.Technologies[10].Homepage != nil {
			t.Error("shared and absent assets")
		}
	}
	en.Engagements[0].TechnologyIDs = nil
	if err := Drift(de, en); err == nil || !strings.Contains(err.Error(), "openstack-private-cloud-platform") {
		t.Errorf("drift = %v", err)
	}
}

// The fixture records ostendorf.dev at 55e3ddc and the inline CV labels at fd774b2.
func checkImportedCatalog(t *testing.T, de, en Document) {
	t.Helper()
	want, err := os.ReadFile("testdata/catalog.golden")
	if err != nil {
		t.Fatal(err)
	}
	var got strings.Builder
	groups := map[string]string{}
	for i, g := range en.TechnologyGroups {
		groups[g.Id] = g.Name
		fmt.Fprintln(&got, "group", g.Name, "|", de.TechnologyGroups[i].Name)
	}
	names := map[string]string{}
	for i, item := range en.Technologies {
		names[item.Id] = item.Name
		fmt.Fprintln(&got, groups[item.GroupId], item.Placement, item.Name, "|", de.Technologies[i].Name)
	}
	for i, e := range en.Engagements {
		var labels []string
		for _, id := range e.TechnologyIDs {
			labels = append(labels, names[id])
		}
		fmt.Fprintln(&got, "engagement", e.ID, e.Icon, "|", strings.Join(labels, ", "))
		fmt.Fprintln(&got, de.Engagements[i].ShortTitle)
		fmt.Fprintln(&got, de.Engagements[i].ShortText)
		fmt.Fprintln(&got, e.ShortTitle)
		fmt.Fprintln(&got, e.ShortText)
	}
	for i, p := range en.Projects {
		if diff := cmp.Diff(p.Technologies, de.Projects[i].Technologies); diff != "" {
			t.Errorf("%s labels (-en +de)\n%s", p.ID, diff)
		}
		fmt.Fprintln(&got, "project", p.ID, "|", strings.Join(p.Technologies, ", "))
		if len(p.Technologies) != len(p.TechnologyIDs) {
			t.Fatalf("%s incomplete references", p.ID)
		}
		for j, id := range p.TechnologyIDs {
			label := names[id]
			if label == "Vue.js" {
				label = "Vue"
			}
			if label != p.Technologies[j] {
				t.Errorf("%s reference %s resolves to %q", p.ID, id, label)
			}
		}
	}
	for i, s := range en.Skills {
		fmt.Fprintln(&got, "skill", s.ID, "|", de.Skills[i].Name, "|", s.Name)
	}
	if diff := cmp.Diff(strings.Split(string(want), "\n"), strings.Split(got.String(), "\n")); diff != "" {
		t.Errorf("catalog import (-want +got)\n%s", diff)
	}
}

func TestCatalogFailures(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../data")); err != nil {
		t.Fatal(err)
	}
	de, en := filepath.Join(dir, "cv.de.yaml"), filepath.Join(dir, "cv.en.yaml")
	for _, tc := range []struct{ name, from, to, want string }{
		{"unknown field", "groups:", "other: 1\ngroups:", "field other"},
		{"extra document", "groups:", "---\n{}\n---\ngroups:", "second document"},
		{"bad ID", "- id: ", "- id: bad", "UUIDv7"},
		{"duplicate ID", "- id: 01a2c9a8-fa01-7226-ab5b-a201d6ab2e08", "- id: 01a2c9a8-fa01-7226-ab5b-a200db3932d5", "duplicate UUIDv7"},
		{"order", "order: 2", "order: 1", "order must"},
		{"group", "group_id: ", "group_id: bad", "unknown group_id"},
		{"placement", "placement: featured", "placement: missing", "invalid placement"},
		{"translation", "de: Infrastruktur", "de: ' '", "de: is required"},
		{"homepage", "homepage: https", "homepage: http", "HTTPS"},
		{"theme", "    dark:", "    missing:", "missing theme"},
		{"digest", "original_sha256: ", "original_sha256: X", "invalid logo digest"},
		{"duplicate reference", "hosting_technology_ids:", "hosting_technology_ids:\n- 01a2c9a8-fa01-7226-ab5b-a201d6ab2e08", "duplicate technology ID"},
		{"unknown reference", "  bash: ", "  bash: missing", "unknown or duplicate technology ID"},
		{"assignment", "  bash: ", "  gone: ", "unknown record"},
		{"icon", "icon: Cloud", "icon: ''", "invalid icon"},
		{"forbidden", "name: Infrastructure", "name: 192.168.1.1", "IPv4"},
		{"project", "  cv:", "  missing:", "missing technology IDs"},
		{"override", "label: Vue", "label: ' '", "label: is required"},
		{"copy", "short_text: ", "short_text: 192.168.1.1 #", "IPv4"},
		{"incomplete", "short_title: ", "short_title: ' ' #", "short_title: is required"},
		{"conflict", "  - id: go\n", "  - id: go\n    name: Go\n", "conflicts with catalog"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, "technologies.yaml")
			if tc.name == "copy" || tc.name == "incomplete" || tc.name == "conflict" {
				path = en
			}
			orig, err := os.ReadFile(path) //nolint:gosec // Fixed fixture in the test directory.
			if err != nil {
				t.Fatal(err)
			}
			write := func(data []byte) {
				t.Helper()
				if err := os.WriteFile(path, data, 0o600); err != nil { //nolint:gosec // Fixed fixture in the test directory.
					t.Fatal(err)
				}
			}
			t.Cleanup(func() { write(orig) })
			write([]byte(strings.Replace(string(orig), tc.from, tc.to, 1)))
			_, _, err = LoadPair(de, en)
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), filepath.Base(path)) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

func TestLogoBytes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "logos"), 0o700); err != nil {
		t.Fatal(err)
	}
	de, _, err := LoadPair("../../data/cv.de.yaml", "../../data/cv.en.yaml")
	if err != nil {
		t.Fatal(err)
	}
	asset := de.Technologies[0].Logo.Light
	b := de.Logos[asset.Sha256]
	for _, tc := range []struct {
		name string
		body []byte
		want string
	}{
		{"missing", nil, "open PNG"}, {"svg", []byte("<svg/>"), "PNG header"}, {"truncated", b[:len(b)/2], "decode PNG"}, {"changed", de.Logos[de.Technologies[1].Logo.Light.Sha256], "checksum mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			digest := asset.Sha256
			if tc.name == "svg" || tc.name == "truncated" {
				digest = fmt.Sprintf("%x", sha256.Sum256(tc.body))
			}
			if tc.body != nil {
				if err := os.WriteFile(filepath.Join(dir, "logos", digest+".png"), tc.body, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := readLogo(dir, digest); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %s, got %v", tc.want, err)
			}
		})
	}
}

func TestCatalogOverrides(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, from, to, wantDE, wantErr string }{
		{"localized skill", "de: Valkey und Redis", "de: Valkey mit Redis", "Valkey mit Redis", ""},
		{"homepage port", "homepage: https://www.openstack.org/", "homepage: https://www.openstack.org:99999/", "", "invalid HTTPS port"},
		{"source port", "source: https://www.openstack.org/", "source: https://www.openstack.org:65536/", "", "invalid HTTPS port"},
		{"zero port", "homepage: https://www.openstack.org/", "homepage: https://www.openstack.org:0/", "", "invalid HTTPS port"},
		{"valid port", "homepage: https://www.openstack.org/", "homepage: https://www.openstack.org:65535/", "Valkey und Redis", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if err := os.CopyFS(dir, os.DirFS("../../data")); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "technologies.yaml")
			b, err := os.ReadFile("../../data/technologies.yaml")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(b), tc.from) {
				t.Fatalf("missing fixture value %q", tc.from)
			}
			if err := os.WriteFile(path, []byte(strings.Replace(string(b), tc.from, tc.to, 1)), 0o600); err != nil { //nolint:gosec // Fixed filename in the test directory.
				t.Fatal(err)
			}
			de, en, err := LoadPair(filepath.Join(dir, "cv.de.yaml"), filepath.Join(dir, "cv.en.yaml"))
			if tc.wantErr != "" {
				for _, part := range []string{"technologies.yaml", "01a2c9a8-fa01-7226-ab5b-a201d6ab2e08", tc.wantErr} {
					if err == nil || !strings.Contains(err.Error(), part) {
						t.Fatalf("want %q in %v", part, err)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, check := range []struct {
				doc  Document
				want string
			}{{de, tc.wantDE}, {en, "Valkey and Redis"}} {
				i := slices.IndexFunc(check.doc.Skills, func(s SkillEntry) bool { return s.ID == "valkey-redis" })
				if i < 0 || check.doc.Skills[i].Name != check.want {
					t.Errorf("expected valkey-redis skill %q", check.want)
				}
			}
		})
	}
}
