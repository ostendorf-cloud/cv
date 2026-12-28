// SPDX-License-Identifier: Apache-2.0

package config_test

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostendorf-cloud/cv/internal/config"
)

func TestLoadReaders(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "readers")
	load := func(text string) (func(string) bool, error) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return config.LoadReaders(path)
	}
	first := fmt.Sprintf("one cv:read 2099-01-01T00:00:00Z %x\n", sha256.Sum256([]byte("first")))
	second := fmt.Sprintf("two cv:read 2099-01-01T00:00:00Z %x\n", sha256.Sum256([]byte("second")))
	both, err := load(first + second)
	if err != nil || !both("first") || !both("second") || both("wrong") {
		t.Fatalf("two readers: %v", err)
	}
	for _, revoked := range []string{"", strings.Replace(first, "2099", "2000", 1)} {
		verify, err := load(revoked + second)
		if err != nil || verify("first") || !verify("second") {
			t.Errorf("revocation: %v", err)
		}
	}
	for _, bad := range []string{"", "sensitive", first + first, first + strings.Replace(first, "one", "other", 1), first + strings.Replace(second, "two", "one", 1), strings.Replace(first, "cv:read", "write", 1), strings.Replace(first, "2099", "bad", 1), first[:len(first)-2]} {
		if _, err := load(bad); err == nil || strings.Contains(err.Error(), "sensitive") {
			t.Error("expected a safe configuration error")
		}
	}
}
