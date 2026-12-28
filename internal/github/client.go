// SPDX-License-Identifier: Apache-2.0

// Package github is a small client for the two GitHub REST endpoints the CV
// render enriches a project with: a repository's languages and its latest
// release. It is bounded in time per call and in the number of calls per
// client, caches every result for the life of the client, never retries and
// treats a rate limit as the end of all further calls.
package github

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultBaseURL is the public GitHub REST API.
	DefaultBaseURL = "https://api.github.com"
	// DefaultCallTimeout bounds one HTTP call.
	DefaultCallTimeout = 10 * time.Second
	// DefaultMaxCalls bounds the HTTP calls one client makes in its lifetime.
	// Two calls fetch one repository, so this covers thirty repositories.
	DefaultMaxCalls = 60

	maxBodyBytes = 1 << 20
	userAgent    = "cv (https://github.com/ostendorf-cloud/cv)"
)

// The errors a lookup reports. Match them with errors.Is.
var (
	// ErrNotFound means the repository does not exist, or is not visible to
	// the token in use.
	ErrNotFound = errors.New("repository not found")
	// ErrRateLimited means GitHub refused the call for rate limit reasons.
	// Once seen, the client makes no further call.
	ErrRateLimited = errors.New("rate limited")
	// ErrCallBudget means the client already made its maximum number of calls.
	ErrCallBudget = errors.New("call budget exhausted")
	// ErrMalformed means GitHub answered with a body that is not what the
	// endpoint documents.
	ErrMalformed = errors.New("malformed response")
	// ErrInvalidRepo means the repository is not spelled owner/name. No call
	// is made for it.
	ErrInvalidRepo = errors.New("invalid repository name")
	// ErrUnexpectedStatus means GitHub answered with a status this client
	// does not handle, a plain 403 or a 5xx for example.
	ErrUnexpectedStatus = errors.New("unexpected status")
)

// The results a Recorder is told about, one per lookup.
const (
	// ResultOK is a lookup that returned the facts of a repository.
	ResultOK = "ok"
	// ResultError is a lookup that failed, whatever the reason.
	ResultError = "error"
)

// Recorder counts the lookups of a client. The client tells it the outcome
// of each lookup that was not answered from its cache, as ResultOK or
// ResultError and nothing else, so an implementation never sees a repository
// name or an error text.
type Recorder interface {
	Lookup(result string)
}

var repoName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/([A-Za-z0-9._-]+)$`)

// ValidRepo reports whether repo is spelled owner/name, the one pattern the
// client and the data validation share. A name made only of dots is refused,
// so no path segment can climb out of /repos/<owner>/<name>.
func ValidRepo(repo string) bool {
	m := repoName.FindStringSubmatch(repo)
	return m != nil && strings.Trim(m[1], ".") != ""
}

// Language is one language of a repository and the bytes of code in it.
type Language struct {
	Name  string
	Bytes int64
}

// Release is a repository's latest published release.
type Release struct {
	Tag         string
	Name        string
	URL         string
	PublishedAt string
}

// Info is what GitHub knows about one repository. LatestRelease is nil for a
// repository without a published release.
type Info struct {
	Omit     bool
	Metadata *Repository
	// Languages is ordered by bytes, largest first, then by name.
	Languages     []Language
	LatestRelease *Release
}

// Config configures a Client. The zero value of every field but Token is
// replaced by a default.
type Config struct {
	BaseURL     string
	Token       string
	HTTPClient  *http.Client
	CallTimeout time.Duration
	MaxCalls    int
	// Recorder counts the lookups. Nil counts nothing.
	Recorder Recorder
}

// Client fetches repository facts. It is safe for concurrent use and
// serializes its calls, so the cache and the call budget stay exact.
type Client struct {
	inventory map[string]Repository
	next      bool
	retry     time.Time
	baseURL   string
	token     string
	http      *http.Client
	timeout   time.Duration
	max       int
	rec       Recorder

	mu    sync.Mutex
	calls int
	// stopped is the reason no further call is made: a rate limit, or the
	// first transport failure (a timeout, a refused or reset connection).
	// Once set, every later lookup fails without a request, so a dead
	// network costs one timeout, not one per call.
	stopped error
	cache   map[string]result
}

type result struct {
	info Info
	err  error
}

// New returns a client for cfg. An empty Token makes anonymous calls, which
// work against public repositories at GitHub's lower rate limit.
func New(cfg Config) *Client {
	c := &Client{
		baseURL: strings.TrimRight(cmp.Or(cfg.BaseURL, DefaultBaseURL), "/"),
		token:   cfg.Token,
		http:    cfg.HTTPClient,
		timeout: cmp.Or(cfg.CallTimeout, DefaultCallTimeout),
		max:     cmp.Or(cfg.MaxCalls, DefaultMaxCalls),
		rec:     cfg.Recorder,
		cache:   map[string]result{},
	}
	if c.http == nil {
		c.http = &http.Client{}
	}
	return c
}

// Repo returns the languages and latest release of repo, spelled owner/name.
// The first outcome for a repo, success or failure, is kept: a second call
// for it makes no request and returns the same outcome, so a missing
// repository is reported by one call only. A Recorder counts a lookup that
// ran, not an answer from the cache.
func (c *Client) Repo(ctx context.Context, repo string) (Info, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if r, ok := c.cache[repo]; ok {
		return r.info, r.err
	}
	r, eligible := c.inventory[repo]
	if c.inventory != nil && !eligible {
		return Info{Omit: true}, nil
	}
	info, err := c.fetch(ctx, repo)
	if eligible {
		if err == nil && len(info.Languages) == 0 {
			info.Omit = true
		}
		if err == nil && info.LatestRelease != nil {
			release := info.LatestRelease
			if _, dateErr := time.Parse(time.RFC3339, release.PublishedAt); dateErr != nil || !strings.HasPrefix(release.URL, "https://github.com/"+repo+"/releases/tag/") {
				return Info{}, ErrMalformed
			}
		}
		info.Metadata = &r
	}
	c.record(err)
	if ctx.Err() == nil {
		c.cache[repo] = result{info: info, err: err}
	}
	return info, err
}

// record tells the Recorder the outcome of one lookup.
func (c *Client) record(err error) {
	if c.rec == nil {
		return
	}
	if err != nil {
		c.rec.Lookup(ResultError)
		return
	}
	c.rec.Lookup(ResultOK)
}

func (c *Client) fetch(ctx context.Context, repo string) (Info, error) {
	if !ValidRepo(repo) {
		return Info{}, fmt.Errorf("github: %q: %w", repo, ErrInvalidRepo)
	}

	var raw map[string]int64
	if err := c.get(ctx, "/repos/"+repo+"/languages", &raw); err != nil {
		return Info{}, err
	}
	if raw == nil {
		return Info{}, ErrMalformed
	}
	info := Info{}
	for name, n := range raw {
		if strings.TrimSpace(name) == "" || n <= 0 {
			return Info{}, ErrMalformed
		}
		info.Languages = append(info.Languages, Language{Name: name, Bytes: n})
	}
	slices.SortFunc(info.Languages, func(a, b Language) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), strings.Compare(a.Name, b.Name))
	})

	var rel struct {
		Tag         string `json:"tag_name"`
		Name        string `json:"name"`
		URL         string `json:"html_url"`
		PublishedAt string `json:"published_at"`
	}
	err := c.get(ctx, "/repos/"+repo+"/releases/latest", &rel)
	switch {
	case errors.Is(err, ErrNotFound):
		// A repository without a release answers 404 here. It exists,
		// because the languages call above found it.
		return info, nil
	case err != nil:
		return Info{}, err
	case rel.Tag == "":
		return Info{}, ErrMalformed
	}
	info.LatestRelease = &Release{Tag: rel.Tag, Name: rel.Name, URL: rel.URL, PublishedAt: rel.PublishedAt}
	return info, nil
}

// get makes one bounded call and decodes a 200 answer into out.
func (c *Client) get(ctx context.Context, path string, out any) error {
	if c.stopped != nil {
		return fmt.Errorf("github: get %s: no further calls: %w", path, c.stopped)
	}
	if c.calls >= c.max {
		if c.retry.IsZero() {
			c.retry = time.Now().Add(time.Hour)
		}
		return fmt.Errorf("github: get %s: %w", path, ErrCallBudget)
	}
	c.calls++

	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return fmt.Errorf("github: get %s: %w", path, err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", userAgent)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		// The error names the URL and the cause, never a request header.
		err = fmt.Errorf("github: get %s: %w", path, err)
		if parent.Err() == nil {
			// Not the caller giving up: the network or GitHub failed.
			c.stopped = err
		}
		return err
	}
	defer func() { _ = resp.Body.Close() }() // nothing to do about a failed close of a read body

	c.observeHeaders(resp.Header, resp.StatusCode)
	switch {
	case resp.StatusCode == http.StatusOK:
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
		if err != nil || len(data) > maxBodyBytes {
			return ErrMalformed
		}
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("github: get %s: %w: %w", path, ErrMalformed, err)
		}
		return nil
	case resp.StatusCode == http.StatusNotFound:
		return fmt.Errorf("github: get %s: %w", path, ErrNotFound)
	case resp.StatusCode == http.StatusTooManyRequests,
		resp.StatusCode == http.StatusForbidden && (rateLimitHeaders(resp.Header) || bodyNamesRateLimit(resp.Body)):
		c.stopped = ErrRateLimited
		if c.retry.IsZero() {
			c.retry = time.Now().Add(time.Minute)
		}
		return fmt.Errorf("github: get %s: %w", path, ErrRateLimited)
	default:
		return fmt.Errorf("github: get %s: %w: %d", path, ErrUnexpectedStatus, resp.StatusCode)
	}
}

// bodyNamesRateLimit reports whether a 403 body says "rate limit", which is
// how GitHub words a secondary limit that carries no header. It reads at most
// 4 KiB.
func bodyNamesRateLimit(r io.Reader) bool {
	b, err := io.ReadAll(io.LimitReader(r, 4096))
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(string(b)), "rate limit")
}

// rateLimitHeaders reports whether a 403 is a rate limit: the primary limit
// is spent, or GitHub asks to wait (the secondary limit).
func rateLimitHeaders(h http.Header) bool {
	return h.Get("X-RateLimit-Remaining") == "0" || h.Get("Retry-After") != ""
}

// Repository contains only the public fields used by the catalog.
type Repository struct {
	FullName string    `json:"full_name"`
	Private  *bool     `json:"private"`
	Archived *bool     `json:"archived"`
	Size     *int64    `json:"size"`
	Language string    `json:"language"`
	Topics   []string  `json:"topics"`
	PushedAt time.Time `json:"pushed_at"`
	License  *struct {
		SPDX string `json:"spdx_id"`
	} `json:"license"`
}

// Inventory follows the public organization listing. It never follows a URL
// supplied in Link, so a page cannot change the destination of credentials.
func (c *Client) Inventory(ctx context.Context) (map[string]Repository, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string]Repository{}
	seen := map[string]bool{}
	for page := 1; ; page++ {
		var entries []Repository
		path := fmt.Sprintf("/orgs/ostendorf-cloud/repos?type=public&per_page=100&page=%d", page)
		if err := c.get(ctx, path, &entries); err != nil {
			return nil, err
		}
		if len(entries) == 0 {
			return nil, ErrMalformed
		}
		next := c.next
		for _, r := range entries {
			if r.Private == nil || *r.Private || r.Size == nil || r.Archived == nil || !strings.HasPrefix(r.FullName, "ostendorf-cloud/") || !ValidRepo(r.FullName) || seen[r.FullName] {
				return nil, ErrMalformed
			}
			seen[r.FullName] = true
			if *r.Archived || *r.Size == 0 || strings.HasSuffix(r.FullName, "-old") {
				continue
			}
			if r.PushedAt.IsZero() || r.Topics == nil {
				return nil, ErrMalformed
			}
			if r.Language == "" {
				var langs map[string]int64
				if err := c.get(ctx, "/repos/"+r.FullName+"/languages", &langs); err != nil {
					return nil, err
				}
				if langs == nil {
					return nil, ErrMalformed
				}
				if len(langs) == 0 {
					continue
				}
			}
			out[r.FullName] = r
		}
		if !next {
			break
		}
	}
	c.inventory = out
	return out, nil
}

// RetryAt is the earliest time a new round may start after a rate limit.
func (c *Client) RetryAt() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.retry
}

func (c *Client) observeHeaders(h http.Header, status int) {
	c.next = strings.Contains(h.Get("Link"), `rel="next"`)
	if h.Get("X-RateLimit-Remaining") == "0" || status == 429 || h.Get("Retry-After") != "" {
		c.stopped = ErrRateLimited
		c.retry = time.Now().Add(time.Minute)
		if reset, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			if at := time.Unix(reset, 0); at.After(time.Now()) {
				c.retry = at
			}
		}
		if seconds, err := strconv.Atoi(h.Get("Retry-After")); err == nil {
			if after := time.Now().Add(time.Duration(seconds) * time.Second); after.After(c.retry) {
				c.retry = after
			}
		} else if date, err := http.ParseTime(h.Get("Retry-After")); err == nil && date.After(c.retry) {
			c.retry = date
		}
	}
}

// Resume seeds a new window with successful lookups from a paused round.
// Always take eligibility, license and topics from the new public listing.
func (c *Client) Resume(pending map[string]Info) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for repo, info := range pending {
		current, ok := c.inventory[repo]
		if !ok || info.Metadata == nil || !current.PushedAt.Equal(info.Metadata.PushedAt) {
			continue
		}
		info.Metadata = &current
		c.cache[repo] = result{info: info}
	}
}
