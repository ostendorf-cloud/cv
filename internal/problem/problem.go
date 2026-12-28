// SPDX-License-Identifier: Apache-2.0

// Package problem holds the error a handler returns for the HTTP edge. The edge turns it
// into an application/problem+json answer with a stable code.
package problem

import (
	"net/http"

	"github.com/ostendorf-cloud/cv/internal/api/gen"
)

// StatusByCode is the one table of HTTP statuses for the error codes of the contract. A test
// keeps it in step with the contract.
var StatusByCode = map[gen.ErrorCode]int{
	gen.Unauthorized:     http.StatusUnauthorized,
	gen.InvalidLanguage:  http.StatusBadRequest,
	gen.InvalidQuery:     http.StatusBadRequest,
	gen.NotFound:         http.StatusNotFound,
	gen.MethodNotAllowed: http.StatusMethodNotAllowed,
	gen.PdfUnavailable:   http.StatusServiceUnavailable,
	gen.Internal:         http.StatusInternalServerError,
}

// Error is an error with a stable code. A handler returns it, and the edge turns it into the
// answer.
type Error struct {
	// Code is the stable, machine readable code from the contract.
	Code gen.ErrorCode
	// Status overrides the status of the code when it is not zero.
	Status int
	// Title is a short, fixed text. It never holds internal details.
	Title string
	// Detail is an optional fixed text for the person, safe to show.
	Detail string
	// Header holds extra response headers, for example Allow.
	Header http.Header
	// Err is the cause. It is logged and never sent.
	Err error
}

// Error implements the error interface.
func (e *Error) Error() string {
	if e.Err != nil {
		return string(e.Code) + ": " + e.Title + ": " + e.Err.Error()
	}
	return string(e.Code) + ": " + e.Title
}

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.Err }

// WithCause returns a copy of e that carries err as its cause.
func (e *Error) WithCause(err error) *Error {
	c := *e
	c.Err = err
	return &c
}

// The errors the edge and the handlers answer with.
var (
	ErrInvalidLanguage  = &Error{Code: gen.InvalidLanguage, Title: "The language is not valid", Detail: "Use de or en."}
	ErrInvalidQuery     = &Error{Code: gen.InvalidQuery, Title: "The query is not valid", Detail: "Use each supported parameter only once."}
	ErrNotFound         = &Error{Code: gen.NotFound, Title: "The resource does not exist"}
	ErrMethodNotAllowed = &Error{Code: gen.MethodNotAllowed, Title: "The method is not allowed for this resource"}
	ErrServiceNotReady  = &Error{Code: gen.Internal, Status: http.StatusServiceUnavailable, Title: "The service is not ready"}
	ErrPDFUnavailable   = &Error{Code: gen.PdfUnavailable, Title: "The PDF is not available", Detail: "The service holds no PDF of this language."}
	ErrInternal         = &Error{Code: gen.Internal, Title: "The server failed to handle the request"}
)
