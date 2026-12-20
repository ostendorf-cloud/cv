// SPDX-License-Identifier: Apache-2.0

// Package config reads the settings of cvd from the environment.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
)

// Prefix is the prefix of every environment variable of cvd.
const Prefix = "CVD_"

// Config holds every setting of cvd. It is read once at start. There is no secret in it.
type Config struct {
	// ListenAddr is the address of the API.
	ListenAddr string
	// MetricsAddr is the address of the metrics endpoint.
	MetricsAddr string
	// DataDir is the directory that holds cv.de.yaml and cv.en.yaml.
	DataDir string
	// PDFDir is the directory that holds cv.de.pdf and cv.en.pdf, rendered when the image was built.
	PDFDir string
	// LogLevel is the minimum level of the log.
	LogLevel slog.Level
}

// Lookup reads one environment variable. os.LookupEnv is the production value.
type Lookup func(name string) (string, bool)

// Load reads and validates the settings. It reports every problem at once.
func Load(lookup Lookup) (Config, error) {
	r := reader{lookup: lookup}

	cfg := Config{
		ListenAddr:  r.value("LISTEN_ADDR", ":8080"),
		MetricsAddr: r.value("METRICS_ADDR", ":9090"),
		DataDir:     r.value("DATA_DIR", "/data"),
		PDFDir:      r.value("PDF_DIR", "/pdf"),
	}
	r.checkAddr("LISTEN_ADDR", cfg.ListenAddr)
	r.checkAddr("METRICS_ADDR", cfg.MetricsAddr)
	if cfg.ListenAddr == cfg.MetricsAddr {
		r.fail("METRICS_ADDR", errors.New("must differ from LISTEN_ADDR"))
	}
	if err := cfg.LogLevel.UnmarshalText([]byte(r.value("LOG_LEVEL", "info"))); err != nil {
		r.fail("LOG_LEVEL", errors.New("must be debug, info, warn or error"))
	}

	if err := errors.Join(r.errs...); err != nil {
		return Config{}, fmt.Errorf("invalid configuration: %w", err)
	}
	return cfg, nil
}

// LoadListenAddr reads the one setting the health check needs: the address the server
// listens on.
func LoadListenAddr(lookup Lookup) (string, error) {
	r := reader{lookup: lookup}
	addr := r.value("LISTEN_ADDR", ":8080")
	r.checkAddr("LISTEN_ADDR", addr)
	if err := errors.Join(r.errs...); err != nil {
		return "", fmt.Errorf("invalid configuration: %w", err)
	}
	return addr, nil
}

type reader struct {
	lookup Lookup
	errs   []error
}

func (r *reader) fail(name string, err error) {
	r.errs = append(r.errs, fmt.Errorf("%s%s: %w", Prefix, name, err))
}

func (r *reader) checkAddr(name, addr string) {
	if _, port, err := net.SplitHostPort(addr); err != nil || port == "" {
		r.fail(name, errors.New("must be host:port or :port"))
	}
}

// value returns the trimmed variable, or the fallback when it is empty.
func (r *reader) value(name, fallback string) string {
	if v, ok := r.lookup(Prefix + name); ok {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return fallback
}
