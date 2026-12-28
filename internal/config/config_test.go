// SPDX-License-Identifier: Apache-2.0

package config_test

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/ostendorf-cloud/cv/internal/config"
)

func lookup(env map[string]string) config.Lookup {
	return func(name string) (string, bool) {
		v, ok := env[name]
		return v, ok
	}
}

func TestLoad(t *testing.T) {
	t.Parallel()

	defaults := config.Config{
		ListenAddr: ":8080", MetricsAddr: ":9090", DataDir: "/data", PDFDir: "/pdf", LogLevel: slog.LevelInfo,
		GitHubEnabled: true, GitHubRefreshInterval: 2 * time.Hour,
	}

	tests := []struct {
		name    string
		env     map[string]string
		want    config.Config
		wantErr []string
	}{
		{
			name: "defaults",
			want: defaults,
		},
		{
			name: "every setting",
			env: map[string]string{ //nolint:gosec // A path of a file, not a credential.
				"CVD_LISTEN_ADDR":  "127.0.0.1:8081",
				"CVD_METRICS_ADDR": "127.0.0.1:9091",
				"CVD_DATA_DIR":     "data",
				"CVD_PDF_DIR":      "pdf",

				"CVD_SHOW_SKILL_LEVELS": "true",
				"CVD_LOG_LEVEL":         "debug",

				"CVD_GITHUB_ENABLED":          "false",
				"CVD_GITHUB_REFRESH_INTERVAL": "90m",
				"CVD_GITHUB_TOKEN_FILE":       "/var/run/secrets/cv/github/token",
			},
			want: config.Config{ //nolint:gosec // A path of a file, not a credential.
				ListenAddr: "127.0.0.1:8081", MetricsAddr: "127.0.0.1:9091", DataDir: "data", PDFDir: "pdf", LogLevel: slog.LevelDebug,
				ShowSkillLevels: true,
				GitHubEnabled:   false, GitHubRefreshInterval: 90 * time.Minute, GitHubTokenFile: "/var/run/secrets/cv/github/token",
			},
		},
		{
			name:    "skill levels that are neither true nor false",
			env:     map[string]string{"CVD_SHOW_SKILL_LEVELS": "yes"},
			wantErr: []string{"CVD_SHOW_SKILL_LEVELS: must be true or false"},
		},
		{
			name: "the ends of the interval range",
			env:  map[string]string{"CVD_GITHUB_REFRESH_INTERVAL": "1m"},
			want: withInterval(defaults, time.Minute),
		},
		{
			name: "the upper end of the interval range",
			env:  map[string]string{"CVD_GITHUB_REFRESH_INTERVAL": "168h"},
			want: withInterval(defaults, 168*time.Hour),
		},
		{
			name: "github enabled is spelled true",
			env:  map[string]string{"CVD_GITHUB_ENABLED": "true"},
			want: defaults,
		},
		{
			name:    "a boolean that is neither true nor false",
			env:     map[string]string{"CVD_GITHUB_ENABLED": "yes"},
			wantErr: []string{"CVD_GITHUB_ENABLED: must be true or false"},
		},
		{
			name:    "an interval below the range",
			env:     map[string]string{"CVD_GITHUB_REFRESH_INTERVAL": "59s"},
			wantErr: []string{"CVD_GITHUB_REFRESH_INTERVAL: must be from 1m0s to 168h0m0s"},
		},
		{
			name:    "an interval above the range",
			env:     map[string]string{"CVD_GITHUB_REFRESH_INTERVAL": "169h"},
			wantErr: []string{"CVD_GITHUB_REFRESH_INTERVAL: must be from"},
		},
		{
			name:    "an interval that does not parse",
			env:     map[string]string{"CVD_GITHUB_REFRESH_INTERVAL": "hourly"},
			wantErr: []string{"CVD_GITHUB_REFRESH_INTERVAL: must be a duration"},
		},
		{
			name:    "the github problems join the others",
			env:     map[string]string{"CVD_LOG_LEVEL": "loud", "CVD_GITHUB_ENABLED": "1", "CVD_GITHUB_REFRESH_INTERVAL": "0"},
			wantErr: []string{"CVD_LOG_LEVEL", "CVD_GITHUB_ENABLED", "CVD_GITHUB_REFRESH_INTERVAL"},
		},
		{
			name: "blank values fall back",
			env:  map[string]string{"CVD_LISTEN_ADDR": "  ", "CVD_DATA_DIR": ""},
			want: defaults,
		},
		{
			name:    "every problem comes at once",
			env:     map[string]string{"CVD_LISTEN_ADDR": "8080", "CVD_METRICS_ADDR": "nine", "CVD_LOG_LEVEL": "loud"},
			wantErr: []string{"CVD_LISTEN_ADDR", "CVD_METRICS_ADDR", "CVD_LOG_LEVEL"},
		},
		{
			name:    "the ports differ",
			env:     map[string]string{"CVD_LISTEN_ADDR": ":8080", "CVD_METRICS_ADDR": ":8080"},
			wantErr: []string{"CVD_METRICS_ADDR: must differ"},
		},
		{
			name: "the variables of another program are not read",
			env:  map[string]string{"LISTEN_ADDR": "bad", "WINDKRAFT_LISTEN_ADDR": "bad"},
			want: defaults,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := config.Load(lookup(tc.env))
			if len(tc.wantErr) > 0 {
				if err == nil {
					t.Fatal("Load succeeded, want an error")
				}
				for _, want := range tc.wantErr {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("error %q does not hold %q", err, want)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("config mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func withInterval(c config.Config, d time.Duration) config.Config {
	c.GitHubRefreshInterval = d
	return c
}

func TestLoadListenAddr(t *testing.T) {
	t.Parallel()

	got, err := config.LoadListenAddr(lookup(map[string]string{"CVD_LISTEN_ADDR": "127.0.0.1:1"}))
	if err != nil || got != "127.0.0.1:1" {
		t.Errorf("LoadListenAddr = %q, %v", got, err)
	}
	// The health check needs no data directory, and a bad port of the metrics server is not its problem.
	got, err = config.LoadListenAddr(lookup(map[string]string{"CVD_METRICS_ADDR": "bad"}))
	if err != nil || got != ":8080" {
		t.Errorf("LoadListenAddr = %q, %v", got, err)
	}
	if _, err := config.LoadListenAddr(lookup(map[string]string{"CVD_LISTEN_ADDR": "bad"})); err == nil {
		t.Error("a bad address was accepted")
	}
}
