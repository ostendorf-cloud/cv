// SPDX-License-Identifier: Apache-2.0

package github

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
)

// Environment variable names of the token the command line reads. TokenFileEnv wins over
// TokenEnv. cvd reads a file only, named by CVD_GITHUB_TOKEN_FILE.
const (
	TokenEnv     = "GITHUB_TOKEN"      //nolint:gosec // The name of a variable, not a credential.
	TokenFileEnv = "GITHUB_TOKEN_FILE" //nolint:gosec // The name of a variable, not a credential.
)

var errEmptyTokenFile = errors.New("the token file is empty")

// ReadTokenFile returns the token in the file at path, without the surrounding white space. An
// unreadable or empty file is an error, because the operator asked for a token and would
// otherwise silently get none. The error never carries the path or the token: it says why the
// read failed, and the caller names the setting.
func ReadTokenFile(path string, readFile func(string) ([]byte, error)) (string, error) {
	data, err := readFile(path)
	if err != nil {
		// An *fs.PathError names the path. Keep its cause only.
		if pe, ok := errors.AsType[*fs.PathError](err); ok {
			err = pe.Err
		}
		return "", fmt.Errorf("the token file cannot be read: %w", err)
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return "", errEmptyTokenFile
	}
	return token, nil
}

// TokenFromEnv returns the token for the API calls of the command line, or "" when none is
// set, which is a valid state: public repositories work anonymously at the lower rate limit.
// GITHUB_TOKEN_FILE names a file holding the token and wins over GITHUB_TOKEN. A set but
// unreadable or empty file is an error. No error carries the token or the path.
func TokenFromEnv(getenv func(string) string, readFile func(string) ([]byte, error)) (string, error) {
	if path := getenv(TokenFileEnv); path != "" {
		token, err := ReadTokenFile(path, readFile)
		if err != nil {
			return "", fmt.Errorf("%s: %w", TokenFileEnv, err)
		}
		return token, nil
	}
	return strings.TrimSpace(getenv(TokenEnv)), nil
}
