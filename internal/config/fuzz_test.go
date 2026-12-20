// SPDX-License-Identifier: Apache-2.0

package config_test

import (
	"net"
	"testing"

	"github.com/ostendorf-cloud/cv/internal/config"
)

// FuzzListenAddr checks that an accepted CVD_LISTEN_ADDR always splits into a host and a port.
func FuzzListenAddr(f *testing.F) {
	for _, seed := range []string{":8080", "127.0.0.1:80", "[::1]:80", "8080", "", "a:b:c", ":", "host:"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		cfg, err := config.Load(lookup(map[string]string{"CVD_LISTEN_ADDR": raw}))
		if err != nil {
			return
		}
		if _, port, err := net.SplitHostPort(cfg.ListenAddr); err != nil || port == "" {
			t.Fatalf("%q was accepted as %q", raw, cfg.ListenAddr)
		}
	})
}

// FuzzRefreshInterval checks that an accepted CVD_GITHUB_REFRESH_INTERVAL is inside the range.
func FuzzRefreshInterval(f *testing.F) {
	for _, seed := range []string{"1h", "1m", "168h", "59s", "169h", "", "0", "-1h", "1h30m", "1e9h", "9223372036854775807ns"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		cfg, err := config.Load(lookup(map[string]string{"CVD_GITHUB_REFRESH_INTERVAL": raw}))
		if err != nil {
			return
		}
		if d := cfg.GitHubRefreshInterval; d < config.MinGitHubRefreshInterval || d > config.MaxGitHubRefreshInterval {
			t.Fatalf("%q was accepted as %s", raw, d)
		}
	})
}
