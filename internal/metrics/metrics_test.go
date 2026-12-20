// SPDX-License-Identifier: Apache-2.0

package metrics

import (
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

// TestLookupMetric pins the name, the label and the values of the GitHub lookup counter: a
// dashboard and an alert depend on them.
func TestLookupMetric(t *testing.T) {
	t.Parallel()

	m := New()
	const want = `
# HELP cvd_github_lookups_total Repositories looked up on GitHub by result. Answers from the cache of a client are not counted.
# TYPE cvd_github_lookups_total counter
cvd_github_lookups_total{result="error"} 0
cvd_github_lookups_total{result="ok"} 0
`
	if err := testutil.GatherAndCompare(m.Registry(), strings.NewReader(want), "cvd_github_lookups_total"); err != nil {
		t.Fatalf("both series exist from the start: %v", err)
	}

	m.Lookup("ok")
	m.Lookup("ok")
	m.Lookup("error")
	m.Lookup("example/some-repository: rate limited") // never a label value
	const after = `
# HELP cvd_github_lookups_total Repositories looked up on GitHub by result. Answers from the cache of a client are not counted.
# TYPE cvd_github_lookups_total counter
cvd_github_lookups_total{result="error"} 2
cvd_github_lookups_total{result="ok"} 2
`
	if err := testutil.GatherAndCompare(m.Registry(), strings.NewReader(after), "cvd_github_lookups_total"); err != nil {
		t.Fatalf("after four lookups: %v", err)
	}
}
