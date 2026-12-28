// SPDX-License-Identifier: Apache-2.0

package config

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

var readerName = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)

// LoadReaders returns a verifier for the configured file. No file denies all readers.
func LoadReaders(path string) (func(string) bool, error) {
	if path == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(path) //nolint:gosec // Operator-configured verifier file.
	if err != nil {
		return nil, fmt.Errorf("read API verifier file: %w", err)
	}
	names := map[string]bool{}
	readers := map[[sha256.Size]byte]time.Time{}
	for i, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		invalid := fmt.Errorf("invalid API verifier on line %d", i+1)
		if len(f) != 4 || !readerName.MatchString(f[0]) || names[f[0]] || f[1] != "cv:read" {
			return nil, invalid
		}
		expiry, err := time.Parse(time.RFC3339, f[2])
		if err != nil {
			return nil, invalid
		}
		digest, err := hex.DecodeString(f[3])
		if err != nil || len(digest) != sha256.Size {
			return nil, invalid
		}
		key := [sha256.Size]byte(digest)
		if _, ok := readers[key]; ok {
			return nil, invalid
		}
		readers[key] = expiry
		names[f[0]] = true
	}
	if len(readers) == 0 {
		return nil, errors.New("empty API verifier file")
	}
	return func(value string) bool {
		sum := sha256.Sum256([]byte(value))
		now := time.Now()
		match := 0
		for digest, expiry := range readers {
			if now.Before(expiry) {
				match |= subtle.ConstantTimeCompare(digest[:], sum[:])
			}
		}
		return value != "" && match == 1
	}, nil
}
