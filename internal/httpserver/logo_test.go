// SPDX-License-Identifier: Apache-2.0

package httpserver_test

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/ostendorf-cloud/cv/internal/api/gen"
)

func TestTechnologyLogo(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)
	logo := f.store.Pair()["en"].Technologies[9].Logo
	if logo.Light.Url == logo.Dark.Url {
		t.Fatal("expected distinct Ansible marks")
	}
	for _, asset := range []gen.LogoAsset{logo.Light, logo.Dark} {
		rec := f.do("GET", asset.Url, http.Header{"If-None-Match": {`"stale"`}})
		if rec.Code != 200 || fmt.Sprintf("%x", sha256.Sum256(rec.Body.Bytes())) != asset.Sha256 {
			t.Fatalf("GET %s: %d, expected verified PNG", asset.Url, rec.Code)
		}
		tag := rec.Header().Get("ETag")
		if tag != strconv.Quote(asset.Sha256) {
			t.Fatalf("tag = %s", tag)
		}
		for _, method := range []string{"GET", "HEAD"} {
			r := f.do(method, asset.Url, nil)
			if r.Code != 200 || method == "HEAD" && r.Body.Len() != 0 {
				t.Errorf("%s: %d, length %d", method, r.Code, r.Body.Len())
			}
			for name, want := range map[string]string{"Content-Length": strconv.Itoa(rec.Body.Len()), "Content-Type": "image/png", "X-Content-Type-Options": "nosniff", "Cache-Control": "private, no-cache", "Vary": "Authorization", "ETag": tag} {
				if got := r.Header().Get(name); got != want {
					t.Errorf("%s %s = %q", method, name, got)
				}
			}
			cached := f.do(method, asset.Url, http.Header{"If-None-Match": {"W/" + tag}})
			if cached.Code != 304 || cached.Body.Len() != 0 || cached.Header().Get("ETag") != tag {
				t.Errorf("%s conditional status %d, headers %v", method, cached.Code, cached.Header())
			}
			for _, auth := range [][]string{nil, {"Bearer wrong"}} {
				denied := f.do(method, asset.Url, http.Header{"Authorization": auth, "If-None-Match": {tag}})
				if denied.Code != 401 || denied.Header().Get("ETag") != "" {
					t.Errorf("%s unauthorized status %d", method, denied.Code)
				}
			}
		}
	}
	for _, tc := range []struct {
		method, path string
		status       int
		code         gen.ErrorCode
	}{
		{"GET", "/v1/technology-logos/bad.svg", 400, gen.InvalidQuery},
		{"GET", "/v1/technology-logos/" + strings.Repeat("0", 64), 404, gen.NotFound},
		{"POST", logo.Light.Url, 405, gen.MethodNotAllowed},
	} {
		r := f.do(tc.method, tc.path, nil)
		if r.Code != tc.status || decodeProblem(t, r).Code != tc.code {
			t.Errorf("%s %s: %d %s", tc.method, tc.path, r.Code, r.Body)
		}
	}
}
