package cvd

import (
	"github.com/prometheus/client_golang/prometheus"

	"github.com/ostendorf-cloud/govue/metrics"

	"github.com/ostendorf-cloud/cv/internal/cv"
	"github.com/ostendorf-cloud/cv/internal/github"
)

// The values of the label format of cv_documents_served_total.
const (
	formatJSON = "json"
	formatPDF  = "pdf"
)

// The values of the label result of cv_documents_served_total. A request for
// a language that is not supported counts as resultUnavailable with the lang
// metrics.Other: the document it asks for does not exist.
const (
	resultServed      = "served"
	resultNotModified = "not_modified"
	resultUnavailable = "unavailable"
)

// appMetrics is the set of metrics of the App, registered in the registry
// that New passes to metrics.Handler. The handlers and the GitHub client see
// the two methods only, never a Prometheus type.
//
// Every label is a fixed set declared here. A value outside its set is
// counted as metrics.Other, so no request can add a series.
type appMetrics struct {
	documents *metrics.CounterVec
	lookups   *metrics.CounterVec
}

// newAppMetrics registers the metrics in registry.
func newAppMetrics(registry prometheus.Registerer) *appMetrics {
	return &appMetrics{
		documents: metrics.NewCounterVec(registry, "cv_documents_served_total",
			"Answers of the document routes by format, language and result.",
			metrics.Label{Name: "format", Values: []string{formatJSON, formatPDF}},
			metrics.Label{Name: "lang", Values: cv.Languages},
			metrics.Label{Name: "result", Values: []string{resultServed, resultNotModified, resultUnavailable}},
		),
		lookups: metrics.NewCounterVec(registry, "cv_github_lookups_total",
			"GitHub lookups of the client by result.",
			metrics.Label{Name: "result", Values: []string{github.ResultOK, github.ResultError}},
		),
	}
}

// document counts one answer of a document route.
func (m *appMetrics) document(format, lang, result string) {
	m.documents.Inc(format, lang, result)
}

// Lookup counts one GitHub lookup. It makes appMetrics a github.Recorder.
func (m *appMetrics) Lookup(result string) {
	m.lookups.Inc(result)
}
