// SPDX-License-Identifier: Apache-2.0

package main

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// suggestFake reports Go and Rust for alpha and Python for beta.
func suggestFake(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/repos/example/alpha/languages":
		_, _ = w.Write([]byte(`{"Go": 900, "Rust": 100}`)) // a short write shows up as a failed assertion
	case "/repos/example/beta/languages":
		_, _ = w.Write([]byte(`{"Python": 500}`)) // as above
	default:
		http.NotFound(w, r)
	}
}

// snapshot returns the content of every file under dir, keyed by path.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path) //nolint:gosec // A file of the test.
		out[path] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// copyDir copies the files of src, one level deep, into a new temp directory.
func copyDir(t *testing.T, src string) string {
	t.Helper()
	dst := t.TempDir()
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(src, e.Name())) //nolint:gosec // A file of the test.
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, e.Name()), data, 0o600); err != nil { //nolint:gosec // A temporary directory.
			t.Fatal(err)
		}
	}
	return dst
}

func noToken(t *testing.T) {
	t.Helper()
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GITHUB_TOKEN_FILE", "")
}

func TestSuggestSkills(t *testing.T) {
	noToken(t)
	srv := httptest.NewServer(http.HandlerFunc(suggestFake))
	t.Cleanup(srv.Close)

	// The copy is the data directory: its files are snapshotted, so any write under it fails
	// the test.
	dir := copyDir(t, "testdata/suggest-pair")
	before := snapshot(t, dir)
	if err := os.Chmod(dir, 0o500); err != nil { //nolint:gosec // a directory needs the execute bit
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // restore so TempDir can remove it

	code, stdout, stderr := run(t, "suggest-skills", "--github-url", srv.URL, "--dir", dir)
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, stderr)
	}
	for _, want := range []string{
		"+ Rust    used by alpha\n",
		"+ Python    used by beta\n",
		"- go: evidence project beta\n",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout lacks %q:\n%s", want, stdout)
		}
	}

	after := snapshot(t, dir)
	if len(after) != len(before) {
		t.Errorf("files under data dir: %d before, %d after", len(before), len(after))
	}
	for path, content := range before {
		if after[path] != content {
			t.Errorf("%s changed", path)
		}
	}
}

func TestSuggestSkillsNothingCompared(t *testing.T) {
	noToken(t)
	// Every repository is missing: nothing is looked up, nothing is suggested, and each warns.
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)

	code, stdout, stderr := run(t, "suggest-skills", "--github-url", srv.URL, "--dir", "testdata/suggest-pair")
	if code != 0 {
		t.Fatalf("code = %d, want 0, stderr = %q", code, stderr)
	}
	if !strings.Contains(stdout, "nothing was compared") || strings.Contains(stdout, "nothing to suggest") {
		t.Errorf("stdout = %q", stdout)
	}
	if !strings.Contains(stderr, "example/alpha") {
		t.Errorf("stderr lacks the warning for the repository: %q", stderr)
	}
}

func TestSuggestSkillsServerDown(t *testing.T) {
	noToken(t)
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()

	code, stdout, stderr := run(t, "suggest-skills", "--github-url", url, "--dir", "testdata/suggest-pair", "--github-timeout", "5s")
	if code != 0 {
		t.Fatalf("code = %d, want 0, stderr = %q", code, stderr)
	}
	if !strings.Contains(stdout, "nothing was compared") {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestSuggestSkillsAllMatch(t *testing.T) {
	noToken(t)
	// Both repositories are read and report only Go, which a skill claims.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/example/alpha/languages", "/repos/example/beta/languages":
			_, _ = w.Write([]byte(`{"Go": 900}`)) // a short write shows up as a failed assertion
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	code, stdout, stderr := run(t, "suggest-skills", "--github-url", srv.URL, "--dir", "testdata/suggest-pair")
	if code != 0 {
		t.Fatalf("code = %d, want 0, stderr = %q", code, stderr)
	}
	if !strings.Contains(stdout, "nothing to suggest") {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestSuggestSkillsToken(t *testing.T) {
	t.Run("an unreadable token file fails and the error has no path", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", "")
		t.Setenv("GITHUB_TOKEN_FILE", "/nonexistent/secret-dir/token")
		code, _, stderr := run(t, "suggest-skills", "--dir", "testdata/suggest-pair")
		if code != 1 {
			t.Errorf("code = %d, want 1", code)
		}
		if strings.Contains(stderr, "secret-dir") || !strings.Contains(stderr, "GITHUB_TOKEN_FILE") {
			t.Errorf("stderr = %q", stderr)
		}
	})
	t.Run("the token goes to the default host only", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", "ghp_faketoken")
		t.Setenv("GITHUB_TOKEN_FILE", "")
		var seen []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen = append(seen, r.Header.Get("Authorization"))
			http.NotFound(w, r)
		}))
		t.Cleanup(srv.Close)
		if code, _, stderr := run(t, "suggest-skills", "--github-url", srv.URL, "--dir", "testdata/suggest-pair"); code != 0 {
			t.Fatalf("code = %d, stderr = %q", code, stderr)
		}
		if len(seen) == 0 {
			t.Fatal("no call reached the server")
		}
		for _, h := range seen {
			if h != "" {
				t.Errorf("Authorization = %q, want none", h)
			}
		}
	})
}

func TestSuggestSkillsRefusals(t *testing.T) {
	noToken(t)
	tests := []struct {
		name string
		args []string
		want int
	}{
		{"invalid data", []string{"suggest-skills", "--dir", "testdata/invalid-pair"}, 1},
		{"unknown flag", []string{"suggest-skills", "--bogus"}, 2},
		{"no github flag", []string{"suggest-skills", "--no-github"}, 2},
		{"an argument", []string{"suggest-skills", "extra"}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if code, _, stderr := run(t, tt.args...); code != tt.want {
				t.Errorf("code = %d, want %d, stderr = %q", code, tt.want, stderr)
			}
		})
	}
}
