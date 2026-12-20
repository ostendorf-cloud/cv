// SPDX-License-Identifier: Apache-2.0

package github

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
)

func files(m map[string]string) func(string) ([]byte, error) {
	return func(p string) ([]byte, error) {
		s, ok := m[p]
		if !ok {
			return nil, &fs.PathError{Op: "open", Path: p, Err: fs.ErrNotExist}
		}
		return []byte(s), nil
	}
}

func TestReadTokenFile(t *testing.T) {
	t.Parallel()

	const path = "/run/secrets/very-secret-path/token"
	cases := []struct {
		name    string
		files   map[string]string
		want    string
		wantErr bool
	}{
		{name: "set", files: map[string]string{path: " tok\n"}, want: "tok"},
		{name: "empty", files: map[string]string{path: " \n"}, wantErr: true},
		{name: "unreadable", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := ReadTokenFile(path, files(tc.files))
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("token = %q, want %q", got, tc.want)
			}
			if err != nil && strings.Contains(err.Error(), "very-secret-path") {
				t.Errorf("the error carries the path: %v", err)
			}
		})
	}
	t.Run("a reader that returns a path error", func(t *testing.T) {
		t.Parallel()
		_, err := ReadTokenFile(path, files(nil))
		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("err = %v, want the cause kept", err)
		}
	})
}

func TestTokenFromEnv(t *testing.T) {
	t.Parallel()

	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	cases := []struct {
		name    string
		env     map[string]string
		files   map[string]string
		want    string
		wantErr bool
	}{
		{name: "nothing set", want: ""},
		{name: "plain variable", env: map[string]string{"GITHUB_TOKEN": " tok1 \n"}, want: "tok1"},
		{name: "file variable", env: map[string]string{"GITHUB_TOKEN_FILE": "/run/t"}, files: map[string]string{"/run/t": "tok2\n"}, want: "tok2"},
		{name: "file wins over plain", env: map[string]string{"GITHUB_TOKEN": "plain", "GITHUB_TOKEN_FILE": "/run/t"}, files: map[string]string{"/run/t": "fromfile"}, want: "fromfile"},
		{name: "unreadable file", env: map[string]string{"GITHUB_TOKEN_FILE": "/missing"}, wantErr: true},
		{name: "empty file", env: map[string]string{"GITHUB_TOKEN": "plain", "GITHUB_TOKEN_FILE": "/run/t"}, files: map[string]string{"/run/t": " \n"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := TokenFromEnv(env(tc.env), files(tc.files))
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("token = %q, want %q", got, tc.want)
			}
			if err != nil {
				for _, secret := range []string{"/missing", "/run/t", "plain"} {
					if strings.Contains(err.Error(), secret) {
						t.Errorf("the error carries %q: %v", secret, err)
					}
				}
				if !strings.Contains(err.Error(), TokenFileEnv) {
					t.Errorf("the error does not name %s: %v", TokenFileEnv, err)
				}
			}
		})
	}
}
