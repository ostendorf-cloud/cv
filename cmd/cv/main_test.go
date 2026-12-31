// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func run(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = execute(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestVersion(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{{"version"}, {"--version"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			code, stdout, stderr := run(t, args...)
			if code != 0 || stderr != "" {
				t.Fatalf("code = %d, stderr = %q, want 0 and nothing", code, stderr)
			}
			if want := "cv dev (unknown)\n"; stdout != want {
				t.Errorf("stdout = %q, want %q", stdout, want)
			}
		})
	}
}

func TestUsageErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		args []string
	}{
		{name: "an unknown command", args: []string{"bogus"}},
		{name: "an unknown flag", args: []string{"validate", "--bogus"}},
		{name: "an extra argument", args: []string{"validate", "extra"}},
		{name: "an unknown artifact", args: []string{"render", "bogus"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			code, _, stderr := run(t, tc.args...)
			if code != 2 {
				t.Errorf("code = %d, want 2, stderr = %q", code, stderr)
			}
		})
	}
}

func TestValidate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		dir        string
		wantCode   int
		wantStdout []string
		wantStderr []string
	}{
		{name: "a valid pair", dir: "testdata/valid-pair", wantStdout: []string{"cv.de.yaml", "cv.en.yaml"}},
		{name: "a pair with drift names the drifted id", dir: "testdata/invalid-pair", wantCode: 1, wantStderr: []string{"terraform"}},
		{name: "a missing directory", dir: "testdata/does-not-exist", wantCode: 1, wantStderr: []string{"does-not-exist"}},
		{name: "the data of the repository", dir: "../../data", wantStdout: []string{"are valid"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			code, stdout, stderr := run(t, "validate", "--dir", tc.dir)
			if code != tc.wantCode {
				t.Fatalf("code = %d, want %d, stderr = %q", code, tc.wantCode, stderr)
			}
			for _, want := range tc.wantStdout {
				if !strings.Contains(stdout, want) {
					t.Errorf("stdout = %q, want it to hold %q", stdout, want)
				}
			}
			for _, want := range tc.wantStderr {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr = %q, want it to hold %q", stderr, want)
				}
			}
		})
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // A path of the test.
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRenderJSON(t *testing.T) {
	t.Parallel()

	t.Run("a valid pair writes one document per language", func(t *testing.T) {
		t.Parallel()
		out := filepath.Join(t.TempDir(), "out")
		code, stdout, stderr := run(t, "render", "json", "--dir", "testdata/render-pair", "--out", out)
		if code != 0 {
			t.Fatalf("code = %d, stderr = %q", code, stderr)
		}
		entries, err := os.ReadDir(out)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		if got := strings.Join(names, ","); got != "cv.de.json,cv.en.json" {
			t.Fatalf("files = %s, want cv.de.json and cv.en.json", got)
		}
		if want := filepath.Join(out, "cv.de.json") + "\n" + filepath.Join(out, "cv.en.json") + "\n"; stdout != want {
			t.Errorf("stdout = %q, want %q", stdout, want)
		}
		de, en := read(t, filepath.Join(out, "cv.de.json")), read(t, filepath.Join(out, "cv.en.json"))
		if !strings.Contains(de, "Kubernetes Deutsch") || strings.Contains(de, "Kubernetes English") {
			t.Errorf("cv.de.json mixes languages:\n%s", de)
		}
		if !strings.Contains(en, "Kubernetes English") || strings.Contains(en, "Kubernetes Deutsch") {
			t.Errorf("cv.en.json mixes languages:\n%s", en)
		}
		if !strings.Contains(de, `"language": "de"`) || !strings.Contains(en, `"language": "en"`) {
			t.Error("a document names the wrong language")
		}
	})

	t.Run("two runs write the same bytes", func(t *testing.T) {
		t.Parallel()
		a, b := t.TempDir(), t.TempDir()
		for _, out := range []string{a, b} {
			if code, _, stderr := run(t, "render", "json", "--dir", "testdata/render-pair", "--out", out); code != 0 {
				t.Fatalf("code = %d, stderr = %q", code, stderr)
			}
		}
		for _, name := range []string{"cv.de.json", "cv.en.json"} {
			if read(t, filepath.Join(a, name)) != read(t, filepath.Join(b, name)) {
				t.Errorf("%s differs between two runs", name)
			}
		}
	})

	t.Run("invalid data fails and writes nothing", func(t *testing.T) {
		t.Parallel()
		out := filepath.Join(t.TempDir(), "out")
		code, stdout, stderr := run(t, "render", "json", "--dir", "testdata/invalid-pair", "--out", out)
		if code != 1 {
			t.Errorf("code = %d, want 1", code)
		}
		if stdout != "" {
			t.Errorf("stdout = %q, want nothing", stdout)
		}
		if !strings.Contains(stderr, "terraform") {
			t.Errorf("stderr = %q, want it to name the drifted id", stderr)
		}
		if _, err := os.Stat(out); !os.IsNotExist(err) {
			t.Errorf("the output directory exists after a failed render: %v", err)
		}
	})
}

func TestValidateSecondDocument(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, name := range []string{"cv.de.yaml", "cv.en.yaml"} {
		data := read(t, filepath.Join("testdata/valid-pair", name))
		if name == "cv.en.yaml" {
			data += "\n---\nunknown_second_document: true\n"
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	code, _, stderr := run(t, "validate", "--dir", dir)
	if code != 1 || !strings.Contains(stderr, "cv.en.yaml") || !strings.Contains(stderr, "second document") {
		t.Fatalf("code %d, stderr %q", code, stderr)
	}
}

func TestRenderJSONOpenFailure(t *testing.T) {
	t.Parallel()
	checkRenderOpenFailure(t, "json")
}

func checkRenderOpenFailure(t *testing.T, format string, extra ...string) {
	t.Helper()
	for _, state := range []string{"absent", "existing"} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			out := t.TempDir()
			de, en := filepath.Join(out, "cv.de."+format), filepath.Join(out, "cv.en."+format)
			args := append([]string{"render", format, "--dir", "testdata/render-pair", "--out", out}, extra...)
			if err := os.Mkdir(en, 0o700); err != nil {
				t.Fatal(err)
			}
			mode := os.FileMode(0o600)
			if state == "existing" {
				mode = 0o700
				if err := os.WriteFile(de, []byte("original"), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(de, mode); err != nil {
					t.Fatal(err)
				}
			}
			code, stdout, stderr := run(t, args...)
			if code != 1 || stdout != "" || !strings.Contains(stderr, en) {
				t.Errorf("code %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			if state == "absent" {
				if _, err := os.Stat(de); !os.IsNotExist(err) {
					t.Errorf("German file left behind: %v", err)
				}
			} else if read(t, de) != "original" {
				t.Error("German file overwritten")
			}
			if err := os.Remove(en); err != nil {
				t.Fatal(err)
			}
			want := map[string]string{}
			for round := range 2 {
				code, stdout, stderr = run(t, args...)
				if code != 0 || stdout != de+"\n"+en+"\n" || stderr != "" {
					t.Fatalf("retry code %d, stdout %q, stderr %q", code, stdout, stderr)
				}
				for path, perm := range map[string]os.FileMode{de: mode, en: 0o600} {
					info, err := os.Stat(path)
					if err != nil {
						t.Fatal(err)
					}
					if info.Mode().Perm() != perm {
						t.Errorf("%s mode %o, want %o", path, info.Mode().Perm(), perm)
					}
					got := read(t, path)
					if round == 0 {
						want[path] = got
						if err := os.WriteFile(path, []byte(got+"trailing bytes"), 0o600); err != nil {
							t.Fatal(err)
						}
					} else if got == "" || got != want[path] {
						t.Errorf("incorrect overwrite of %s", path)
					}
				}
			}
		})
	}
}

func TestRenderLateFailure(t *testing.T) {
	t.Parallel()
	if _, err := os.Stat("/dev/full"); err != nil {
		return
	}
	out := t.TempDir()
	en := filepath.Join(out, "cv.en.json")
	if err := os.Symlink("/dev/full", en); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := run(t, "render", "json", "--dir", "testdata/render-pair", "--out", out)
	if code != 1 || stdout != "" || !strings.Contains(stderr, en) {
		t.Fatalf("code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestWritePairKeepsReplacement(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	first := filepath.Join(dir, "de")
	second := filepath.Join(dir, "en")
	if err := os.Mkdir(second, 0o700); err != nil {
		t.Fatal(err)
	}
	filename := func(lang string) string {
		if lang == "en" {
			if err := os.Rename(first, first+".old"); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(first, []byte("replacement"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return lang
	}
	var stdout bytes.Buffer
	if err := writePair(&stdout, dir, filename, nil); err == nil || !strings.Contains(err.Error(), second) {
		t.Fatalf("expected open failure for %s, got %v", second, err)
	}
	if got := read(t, first); got != "replacement" {
		t.Fatalf("replacement = %q", got)
	}
}

func TestMissingCatalogStopsRender(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../data")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "technologies.yaml")); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out")
	for _, args := range [][]string{{"validate", "--dir", dir}, {"render", "json", "--dir", dir, "--out", out}} {
		code, stdout, stderr := run(t, args...)
		if code != 1 || stdout != "" || !strings.Contains(stderr, "technologies.yaml") {
			t.Fatalf("%v: exit %d: %s", args, code, stderr)
		}
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("render produced output: %v", err)
	}
}
