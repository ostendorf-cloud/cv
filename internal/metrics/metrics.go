// SPDX-License-Identifier: Apache-2.0

// Package metrics holds the Prometheus metrics of cvd and their registry: the HTTP requests
// by route template and status, their duration, and the requests for the document.
package metrics

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// The values of the label result of cvd_document_requests_total. Every label value of the
// metric is one of these or one of the languages, so the label stays bounded.
const (
	ResultOK          = "ok"
	ResultNotModified = "not_modified"
	// ResultUnavailable is a request for a PDF the service does not hold.
	ResultUnavailable = "unavailable"
)

// Metrics holds the registry and the metrics of the process.
type Metrics struct {
	registry  *prometheus.Registry
	requests  *prometheus.CounterVec
	duration  *prometheus.HistogramVec
	documents *prometheus.CounterVec
	pdfs      *prometheus.CounterVec
}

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
	}
	m.registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		m.requests,
		m.duration,
		m.documents,
		m.pdfs,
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
