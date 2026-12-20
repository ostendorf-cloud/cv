// SPDX-License-Identifier: Apache-2.0

package github

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"testing"
)

// fakeRecorder keeps the results it is told about, in order.
type fakeRecorder struct {
	mu      sync.Mutex
	results []string
}

func (f *fakeRecorder) Lookup(result string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.results = append(f.results, result)
}

func (f *fakeRecorder) got() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.results)
}

func TestClient_Recorder(t *testing.T) {
	t.Parallel()

	noRelease := okRoutes()
	delete(noRelease, releasePath)

	tests := []struct {
		name   string
		routes map[string]http.HandlerFunc
		repos  []string
		want   []string
	}{
		{"a lookup that succeeds", okRoutes(), []string{"example/alpha"}, []string{ResultOK}},
		{"a repository without a release", noRelease, []string{"example/alpha"}, []string{ResultOK}},
		{"a missing repository", map[string]http.HandlerFunc{}, []string{"example/alpha"}, []string{ResultError}},
		{
			"an unexpected status",
			map[string]http.HandlerFunc{languagesPath: body(500, ``)},
			[]string{"example/alpha"},
			[]string{ResultError},
		},
		{
			"a malformed answer",
			map[string]http.HandlerFunc{languagesPath: body(200, `not json`)},
			[]string{"example/alpha"},
			[]string{ResultError},
		},
		{
			"a rate limit ends the following lookups too",
			map[string]http.HandlerFunc{languagesPath: body(429, ``)},
			[]string{"example/alpha", "example/beta"},
			[]string{ResultError, ResultError},
		},
		{"an invalid repository name", okRoutes(), []string{"not a repository"}, []string{ResultError}},
		{
			"an answer from the cache is not a lookup",
			okRoutes(),
			[]string{"example/alpha", "example/alpha", "example/alpha"},
			[]string{ResultOK},
		},
		{
			"a cached failure is not a lookup",
			map[string]http.HandlerFunc{},
			[]string{"example/alpha", "example/alpha"},
			[]string{ResultError},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rec := &fakeRecorder{}
			c, _ := newClient(t, tt.routes, Config{Recorder: rec})
			for _, repo := range tt.repos {
				_, _ = c.Repo(context.Background(), repo) // the outcome is asserted through the recorder
			}
			if got := rec.got(); !slices.Equal(got, tt.want) {
				t.Errorf("recorded results = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestClient_RecorderIsOptional(t *testing.T) {
	t.Parallel()

	c, _ := newClient(t, okRoutes(), Config{})
	if _, err := c.Repo(context.Background(), "example/alpha"); err != nil {
		t.Fatalf("Repo() error = %v, want nil without a recorder", err)
	}
}
