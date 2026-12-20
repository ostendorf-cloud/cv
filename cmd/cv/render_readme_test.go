// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunRenderReadme(t *testing.T) {
	t.Parallel()

	t.Run("the block comes from the English data and has the markers", func(t *testing.T) {
		t.Parallel()

		var stdout, stderr bytes.Buffer
		code := execute([]string{"render", "readme", "--dir", "testdata/render-pair", "--github-user", "example-user"}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("code = %d, stderr = %q", code, stderr.String())
		}
		got := stdout.String()
		if !strings.HasPrefix(got, "<!-- cv:begin -->\n") || !strings.HasSuffix(got, "<!-- cv:end -->\n") {
			t.Errorf("block is not delimited:\n%s", got)
		}
		if !strings.Contains(got, "username=example-user&") {
			t.Errorf("block lacks the stats of the user:\n%s", got)
		}
		if !strings.Contains(got, "Kubernetes English") || strings.Contains(got, "Kubernetes Deutsch") {
			t.Errorf("block is not the English data:\n%s", got)
		}
		if strings.Contains(got, "contact@example.com") || strings.Contains(got, "Neovim") {
			t.Errorf("block carries a section it must leave out:\n%s", got)
		}
	})

	t.Run("no stats, or an empty user, leaves out the stats", func(t *testing.T) {
		t.Parallel()

		for _, args := range [][]string{
			{"--no-stats"},
			{"--no-stats", "--github-user", "example-user"},
			{"--github-user", ""},
		} {
			var stdout, stderr bytes.Buffer
			code := execute(append([]string{"render", "readme", "--dir", "testdata/render-pair"}, args...), &stdout, &stderr)
			if code != 0 {
				t.Fatalf("%v: code = %d, stderr = %q", args, code, stderr.String())
			}
			got := stdout.String()
			if strings.Contains(got, "GitHub Stats") || strings.Contains(got, "example-user") {
				t.Errorf("%v: block carries the stats:\n%s", args, got)
			}
			if !strings.Contains(got, "Kubernetes English") {
				t.Errorf("%v: the other sections are gone:\n%s", args, got)
			}
		}
	})

	t.Run("the projects variant needs neither a user nor no-stats", func(t *testing.T) {
		t.Parallel()

		var stdout, stderr bytes.Buffer
		code := execute([]string{"render", "readme", "--dir", "testdata/projects-pair", "--variant", "projects"}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("code = %d, stderr = %q", code, stderr.String())
		}
		got := stdout.String()
		if !strings.HasPrefix(got, "<!-- cv:begin -->\n") || !strings.HasSuffix(got, "<!-- cv:end -->\n") {
			t.Errorf("block is not delimited:\n%s", got)
		}
		for _, want := range []string{"# 👋 Hi, I'm Simon Ostendorf\n", "## 🚀 Projects\n\n### Examples\n"} {
			if !strings.Contains(got, want) {
				t.Errorf("block lacks %q:\n%s", want, got)
			}
		}
		if strings.Contains(got, "Tech Stack") || strings.Contains(got, "GitHub Stats") {
			t.Errorf("block carries the skills layout:\n%s", got)
		}
	})

	t.Run("an explicit skills variant is the default", func(t *testing.T) {
		t.Parallel()

		var def, explicit, stderr bytes.Buffer
		base := []string{"render", "readme", "--dir", "testdata/render-pair", "--no-stats"}
		if code := execute(base, &def, &stderr); code != 0 {
			t.Fatalf("default: code = %d, stderr = %q", code, stderr.String())
		}
		if code := execute(append(base, "--variant", "skills"), &explicit, &stderr); code != 0 {
			t.Fatalf("skills: code = %d, stderr = %q", code, stderr.String())
		}
		if def.String() != explicit.String() {
			t.Errorf("--variant skills differs from the default:\n%s\n---\n%s", explicit.String(), def.String())
		}
	})

	t.Run("an unknown variant fails with a clear error", func(t *testing.T) {
		t.Parallel()

		for _, variant := range []string{"nope", "Projects", "skills,projects"} {
			var stdout, stderr bytes.Buffer
			code := execute([]string{"render", "readme", "--dir", "testdata/render-pair", "--no-stats", "--variant", variant}, &stdout, &stderr)
			if code != 2 {
				t.Errorf("variant %q: code = %d, want 2", variant, code)
			}
			if !strings.Contains(stderr.String(), `variant "`+variant+`" is not skills or projects`) {
				t.Errorf("variant %q: stderr = %q", variant, stderr.String())
			}
			if stdout.Len() != 0 {
				t.Errorf("variant %q: stdout = %q, want empty", variant, stdout.String())
			}
		}
	})

	t.Run("into replaces the block and keeps the text around it", func(t *testing.T) {
		t.Parallel()

		readme := filepath.Join(t.TempDir(), "README.md")
		before := "hello\n\n<!-- cv:begin -->\nold\n<!-- cv:end -->\n\nbye\n"
		if err := os.WriteFile(readme, []byte(before), 0o600); err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		code := execute([]string{"render", "readme", "--dir", "testdata/render-pair", "--no-stats", "--into", readme}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("code = %d, stderr = %q", code, stderr.String())
		}
		got := stdout.String()
		if !strings.HasPrefix(got, "hello\n\n<!-- cv:begin -->\n") || !strings.HasSuffix(got, "<!-- cv:end -->\n\nbye\n") {
			t.Errorf("text around the block changed:\n%s", got)
		}
		if strings.Contains(got, "old") {
			t.Errorf("the old block is still there:\n%s", got)
		}
		if after, err := os.ReadFile(readme); err != nil || string(after) != before { //nolint:gosec // a path of this test
			t.Errorf("the README on disk changed, the command must only write stdout")
		}
	})

	t.Run("refusals write nothing on stdout", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		noMarker := filepath.Join(dir, "none.md")
		if err := os.WriteFile(noMarker, []byte("no markers\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		tests := []struct {
			name string
			args []string
			want int
		}{
			{"invalid data", []string{"render", "readme", "--no-stats", "--dir", "testdata/invalid-pair"}, 1},
			{"missing marker", []string{"render", "readme", "--no-stats", "--dir", "testdata/render-pair", "--into", noMarker}, 1},
			{"missing readme file", []string{"render", "readme", "--no-stats", "--dir", "testdata/render-pair", "--into", filepath.Join(dir, "absent.md")}, 1},
			{"unknown flag", []string{"render", "readme", "--nope"}, 2},
			{"neither a user nor no-stats", []string{"render", "readme", "--dir", "testdata/render-pair"}, 2},
			{"a user that is not an account name", []string{"render", "readme", "--dir", "testdata/render-pair", "--github-user", "me&x=1"}, 1},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				var stdout, stderr bytes.Buffer
				if code := execute(tt.args, &stdout, &stderr); code != tt.want {
					t.Errorf("code = %d, want %d, stderr = %q", code, tt.want, stderr.String())
				}
				if stdout.Len() != 0 {
					t.Errorf("stdout = %q, want empty", stdout.String())
				}
			})
		}
	})
}
