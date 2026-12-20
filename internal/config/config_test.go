// SPDX-License-Identifier: Apache-2.0

package config_test

import (
	"log/slog"
	"strings"
	"testing"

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

	tests := []struct {
		name    string
		env     map[string]string
		want    config.Config
		wantErr []string
	}{
		{
			name: "defaults",
			want: config.Config{ListenAddr: ":8080", MetricsAddr: ":9090", DataDir: "/data", PDFDir: "/pdf", LogLevel: slog.LevelInfo},
		},
		{
			name: "every setting",
			env: map[string]string{
				"CVD_LISTEN_ADDR":  "127.0.0.1:8081",
				"CVD_METRICS_ADDR": "127.0.0.1:9091",
				"CVD_DATA_DIR":     "data",
				"CVD_PDF_DIR":      "pdf",
				"CVD_LOG_LEVEL":    "debug",
			},
			want: config.Config{ListenAddr: "127.0.0.1:8081", MetricsAddr: "127.0.0.1:9091", DataDir: "data", PDFDir: "pdf", LogLevel: slog.LevelDebug},
		},
		{
			name: "blank values fall back",
			env:  map[string]string{"CVD_LISTEN_ADDR": "  ", "CVD_DATA_DIR": ""},
			want: config.Config{ListenAddr: ":8080", MetricsAddr: ":9090", DataDir: "/data", PDFDir: "/pdf", LogLevel: slog.LevelInfo},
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
			want: config.Config{ListenAddr: ":8080", MetricsAddr: ":9090", DataDir: "/data", PDFDir: "/pdf", LogLevel: slog.LevelInfo},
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
