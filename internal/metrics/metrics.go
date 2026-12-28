// SPDX-License-Identifier: Apache-2.0

// Package metrics holds the Prometheus metrics of cvd and their registry: the HTTP requests
// by route template and status, their duration, the requests for the document and the GitHub
// lookups.
package metrics

import (
	"net/http"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/ostendorf-cloud/cv/internal/github"
)

// The values of the label result of cvd_document_requests_total. Every label value of the
// metric is one of these or one of the languages, so the label stays bounded.
const (
	ResultOK          = "ok"
	ResultNotModified = "not_modified"
	// ResultUnavailable is a request for a PDF the service does not hold.
	ResultUnavailable = "unavailable"
)

// Refreshed records the last complete publication.
func (m *Metrics) Refreshed(at time.Time) { m.last.Store(at.UnixNano()) }

// Metrics holds the registry and the metrics of the process.
type Metrics struct {
	last      atomic.Int64
	registry  *prometheus.Registry
	requests  *prometheus.CounterVec
	duration  *prometheus.HistogramVec
	documents *prometheus.CounterVec
	pdfs      *prometheus.CounterVec
	lookups   *prometheus.CounterVec
}

// *Metrics counts the lookups of the GitHub client, so internal/github needs no Prometheus.
var _ github.Recorder = (*Metrics)(nil)

// New creates the registry with the metrics and the Go and process collectors.
func New() *Metrics {
	m := &Metrics{
		registry: prometheus.NewRegistry(),
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "cvd_http_requests_total",
			Help: "HTTP requests by method, route template and status.",
		}, []string{"method", "route", "status"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "cvd_http_request_duration_seconds",
			Help:    "Duration of HTTP requests by method and route template.",
			Buckets: prometheus.DefBuckets,
		}, []string{"method", "route"}),
		documents: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "cvd_document_requests_total",
			Help: "Requests for the document by language and result.",
		}, []string{"lang", "result"}),
		pdfs: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "cvd_pdf_requests_total",
			Help: "Requests for the PDF by language and result.",
		}, []string{"lang", "result"}),
		lookups: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "cvd_github_lookups_total",
			Help: "Repositories looked up on GitHub by result. Answers from the cache of a client are not counted.",
		}, []string{"result"}),
	}
	m.registry.MustRegister(
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "cvd_github_refresh_age_seconds", Help: "Seconds since the last complete GitHub refresh, or -1 before success."}, func() float64 {
			last := m.last.Load()
			if last == 0 {
				return -1
			}
			return time.Since(time.Unix(0, last)).Seconds()
		}),
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		m.requests,
		m.duration,
		m.documents,
		m.pdfs,
		m.lookups,
	)
	// Every combination exists from the start, so a rate has a first sample.
	for _, lang := range []string{"de", "en"} {
		for _, result := range []string{ResultOK, ResultNotModified} {
			m.documents.WithLabelValues(lang, result)
		}
		for _, result := range []string{ResultOK, ResultNotModified, ResultUnavailable} {
			m.pdfs.WithLabelValues(lang, result)
		}
	}
	for _, result := range []string{github.ResultOK, github.ResultError} {
		m.lookups.WithLabelValues(result)
	}
	return m
}

// Registry returns the registry.
func (m *Metrics) Registry() *prometheus.Registry { return m.registry }

// Handler serves the metrics in the Prometheus text format.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}

// ObserveRequest records one request. The route is a template, never a raw path, so the label
// stays bounded.
func (m *Metrics) ObserveRequest(method, route string, status int, d time.Duration) {
	m.requests.WithLabelValues(method, route, strconv.Itoa(status)).Inc()
	m.duration.WithLabelValues(method, route).Observe(d.Seconds())
}

// ObserveDocument counts one request for the document of lang. lang is "de" or "en" and result
// is ResultOK or ResultNotModified, as the handler checked before.
func (m *Metrics) ObserveDocument(lang, result string) {
	m.documents.WithLabelValues(lang, result).Inc()
}

// ObservePDF counts one request for the PDF of lang. lang is "de" or "en" and result is
// ResultOK, ResultNotModified or ResultUnavailable, as the handler checked before.
func (m *Metrics) ObservePDF(lang, result string) {
	m.pdfs.WithLabelValues(lang, result).Inc()
}

// Lookup counts one repository looked up on GitHub. result is github.ResultOK or
// github.ResultError, as the client reports it. Any other value counts as an error, so the
// label stays bounded.
func (m *Metrics) Lookup(result string) {
	if result != github.ResultOK {
		result = github.ResultError
	}
	m.lookups.WithLabelValues(result).Inc()
}
