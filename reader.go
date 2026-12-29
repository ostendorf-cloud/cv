// SPDX-License-Identifier: Apache-2.0

// Package cv reads a private cvd from a site server and serves selected public fields.
package cv

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ostendorf-cloud/cv/internal/api/gen"
)

// CV is the parsed curriculum vitae in one language.
type CV = gen.Cv

// Project is a localized catalog entry.
type Project = gen.Project

// Projects includes the upstream refresh time, nil for pinned data.
type Projects = gen.ProjectSnapshot

// Config controls both upstream access and the fields exposed by Handler.
type Config struct {
	BaseURL         string
	TokenFile       string
	RefreshInterval time.Duration
	// Sections is an explicit list of CV JSON keys. An empty list disables /cv.
	Sections []string
	// PDF enables PDF retrieval independently of the JSON sections.
	PDF bool
	// Contact opts into the full PDF and permits the contact section in Sections.
	Contact bool
	// SkillLevels selects a PDF variant. Nil follows the service setting.
	SkillLevels *bool
}

// Snapshot is a caller-owned copy of the parsed data. CV contains the complete
// upstream document for server use. Use Handler for public responses.
type Snapshot struct {
	CV       CV
	Projects Projects
}

type resource struct {
	body []byte
	tag  string
}

type cache struct {
	upstream map[string]resource
	public   map[string]resource
	parsed   map[string]Snapshot
}

// Reader is safe for concurrent use. Its credentials stay on the configured origin.
type Reader struct {
	base, token string
	interval    time.Duration
	sections    map[string]bool
	pdfQuery    string
	client      http.Client
	busy        atomic.Bool
	current     atomic.Pointer[cache]
}

// NewReader loads the reader token once. HTTP is allowed only on loopback.
func NewReader(cfg Config) (*Reader, error) {
	u, err := url.Parse(cfg.BaseURL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || cfg.RefreshInterval <= 0 {
		return nil, errors.New("cv: invalid base URL or refresh interval")
	}
	local := u.Scheme == "http" && slices.Contains([]string{"localhost", "127.0.0.1", "::1"}, u.Hostname())
	if u.Scheme != "https" && !local {
		return nil, errors.New("cv: expected HTTPS")
	}
	raw, err := os.ReadFile(cfg.TokenFile) //nolint:gosec // Configured by the site operator.
	if err != nil {
		return nil, errors.New("cv: cannot read token file")
	}
	token := strings.TrimSpace(string(raw))
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return nil, errors.New("cv: invalid token file")
	}
	r := &Reader{base: strings.TrimRight(u.String(), "/"), token: token, interval: cfg.RefreshInterval, sections: map[string]bool{}, client: http.Client{
		Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	known := map[string]bool{}
	typ := reflect.TypeFor[CV]()
	for f := range typ.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		known[name] = true
	}
	for _, key := range cfg.Sections {
		if !known[key] || key == "contact" && !cfg.Contact {
			return nil, fmt.Errorf("cv: section %q is unknown or disabled", key)
		}
		r.sections[key] = true
	}
	if cfg.PDF {
		r.pdfQuery = "&contact=" + strconv.FormatBool(cfg.Contact)
		if cfg.SkillLevels != nil {
			r.pdfQuery += "&skill_levels=" + strconv.FormatBool(*cfg.SkillLevels)
		}
	}
	return r, nil
}

// Snapshot returns a deep copy so mutations cannot change the cache.
func (r *Reader) Snapshot(lang string) (Snapshot, bool) {
	c := r.current.Load()
	if c == nil {
		return Snapshot{}, false
	}
	s, ok := c.parsed[lang]
	if !ok {
		return Snapshot{}, false
	}
	data, err := json.Marshal(s)
	var result Snapshot
	if err != nil || json.Unmarshal(data, &result) != nil {
		return Snapshot{}, false
	}
	return result, true
}

// Run refreshes immediately and at the configured interval until cancellation.
// Failures retry after one second, doubling up to a minute or the interval, whichever is shorter.
// report, when non-nil, receives errors without credentials or response bodies.
func (r *Reader) Run(ctx context.Context, report func(error)) {
	backoff := time.Second
	for ctx.Err() == nil {
		delay := r.interval
		if err := r.Refresh(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			if report != nil {
				report(err)
			}
			delay = min(delay, backoff)
			backoff = min(2*backoff, time.Minute)
		} else {
			backoff = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

func (r *Reader) fetch(ctx context.Context, path string, previous resource) (resource, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.base+"/v1"+path, nil)
	if err != nil {
		return resource{}, errors.New("cv: invalid request")
	}
	req.Header.Set("Authorization", "Bearer "+r.token)
	if previous.tag != "" {
		req.Header.Set("If-None-Match", previous.tag)
	}
	resp, err := r.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return resource{}, ctx.Err()
		}
		return resource{}, errors.New("cv: upstream request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == 304 && previous.tag != "" {
		return previous, nil
	}
	if resp.StatusCode != 200 {
		return resource{}, fmt.Errorf("cv: upstream status %d", resp.StatusCode)
	}
	const limit = 16 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		if ctx.Err() != nil {
			return resource{}, ctx.Err()
		}
		if errors.Is(err, context.Canceled) {
			return resource{}, context.Canceled
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return resource{}, context.DeadlineExceeded
		}
		return resource{}, errors.New("cv: upstream response read failed")
	}
	if len(body) == 0 || len(body) > limit {
		return resource{}, errors.New("cv: invalid response size")
	}
	return resource{body: body, tag: resp.Header.Get("ETag")}, nil
}

func (c *cache) put(key string, b []byte) {
	c.public[key] = resource{body: b, tag: fmt.Sprintf(`"%x"`, sha256.Sum256(b))}
}

// Refresh replaces both languages together. Failed rounds leave the cache intact.
// If the caller cancels a request or its deadline expires, errors.Is matches
// context.Canceled or context.DeadlineExceeded, including during body reads.
func (r *Reader) Refresh(ctx context.Context) error {
	if !r.busy.CompareAndSwap(false, true) {
		return errors.New("cv: refresh already running")
	}
	defer r.busy.Store(false)
	old := r.current.Load()
	if old == nil {
		old = &cache{}
	}
	next := &cache{upstream: map[string]resource{}, public: map[string]resource{}, parsed: map[string]Snapshot{}}
	for _, lang := range []string{"de", "en"} {
		suffix := "?lang=" + lang
		paths := []string{"/cv", "/projects"}
		if r.pdfQuery != "" {
			paths = append(paths, "/cv.pdf")
		}
		for _, path := range paths {
			key := path + suffix
			target := key
			if path == "/cv.pdf" {
				target += r.pdfQuery
			}
			result, err := r.fetch(ctx, target, old.upstream[key])
			if err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
			next.upstream[key] = result
		}
		if err := r.prepare(next, lang, suffix); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	r.current.Store(next)
	return nil
}

func (r *Reader) prepare(c *cache, lang, suffix string) error {
	var s Snapshot
	if err := json.Unmarshal(c.upstream["/cv"+suffix].body, &s.CV); err != nil || string(s.CV.Language) != lang || s.CV.SchemaVersion != 1 || s.CV.Projects == nil {
		return errors.New("cv: invalid CV")
	}
	if err := json.Unmarshal(c.upstream["/projects"+suffix].body, &s.Projects); err != nil || s.Projects.Items == nil || !reflect.DeepEqual(s.CV.Projects, s.Projects.Items) {
		return errors.New("cv: inconsistent project snapshot")
	}
	c.parsed[lang] = s
	projects, err := json.Marshal(s.Projects)
	if err != nil {
		return fmt.Errorf("cv: encode projects: %w", err)
	}
	c.put("/projects"+suffix, projects)
	if len(r.sections) > 0 {
		fields := map[string]any{}
		v := reflect.ValueOf(s.CV)
		for f := range v.Type().Fields() {
			key, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if r.sections[key] {
				fields[key] = v.FieldByIndex(f.Index).Interface()
			}
		}
		b, err := json.Marshal(fields)
		if err != nil {
			return fmt.Errorf("cv: encode sections: %w", err)
		}
		c.put("/cv"+suffix, b)
	}
	if r.pdfQuery != "" {
		key := "/cv.pdf" + suffix
		pdf := c.upstream[key].body
		if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
			return errors.New("cv: invalid PDF")
		}
		c.put(key, pdf)
	}
	return nil
}

// Handler serves /projects, /cv and /cv.pdf below a mount point.
// Only lang may be set by the browser. The default language is German.
func (r *Reader) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		path := req.URL.Path
		enabled := path == "/projects" || path == "/cv" && len(r.sections) > 0 || path == "/cv.pdf" && r.pdfQuery != ""
		if !enabled {
			w.WriteHeader(404)
			return
		}
		if req.Method != "GET" && req.Method != "HEAD" {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(405)
			return
		}
		q, err := url.ParseQuery(req.URL.RawQuery)
		lang := "de"
		if len(q) > 0 {
			lang = q.Get("lang")
		}
		if err != nil || len(q) > 1 || len(q["lang"]) > 1 || lang != "de" && lang != "en" {
			w.WriteHeader(400)
			return
		}
		c := r.current.Load()
		if c == nil {
			w.WriteHeader(503)
			return
		}
		d, ok := c.public[path+"?lang="+lang]
		if !ok {
			w.WriteHeader(503)
			return
		}
		h := w.Header()
		h.Set("ETag", d.tag)
		h.Set("Cache-Control", "no-cache")
		for _, line := range req.Header.Values("If-None-Match") {
			for tag := range strings.SplitSeq(line, ",") {
				tag = strings.TrimSpace(tag)
				if tag == "*" || strings.TrimPrefix(tag, "W/") == d.tag {
					w.WriteHeader(304)
					return
				}
			}
		}
		h.Set("Content-Type", "application/json")
		if path == "/cv.pdf" {
			h.Set("Content-Type", "application/pdf")
			h.Set("Content-Disposition", `inline; filename="cv.`+lang+`.pdf"`)
		}
		h.Set("Content-Length", strconv.Itoa(len(d.body)))
		w.WriteHeader(200)
		if req.Method == "GET" {
			_, _ = w.Write(d.body)
		}
	})
}

// String prevents diagnostics from disclosing the configured credential.
func (*Reader) String() string { return "cv.Reader" }

// GoString redacts the reader when printed with the Go syntax format.
func (*Reader) GoString() string { return "cv.Reader" }
