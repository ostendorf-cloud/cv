// SPDX-License-Identifier: LicenseRef-Proprietary

package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/ostendorf-cloud/cv/internal/api/gen"
	"github.com/ostendorf-cloud/cv/internal/problem"
)

// ProblemContentType is the media type of every error answer.
const ProblemContentType = "application/problem+json"

// Error is the error of a handler. It lives in package problem.
type Error = problem.Error

// The errors the edge answers with.
var (
	ErrNotFound         = problem.ErrNotFound
	ErrMethodNotAllowed = problem.ErrMethodNotAllowed
	ErrServiceNotReady  = problem.ErrServiceNotReady
	ErrInternal         = problem.ErrInternal
	ErrInvalidLanguage  = problem.ErrInvalidLanguage
	ErrInvalidQuery     = problem.ErrInvalidQuery
)

// ProblemFrom builds the answer for an error. An error that is not an *Error becomes a generic
// internal error: its text never leaves the server.
func ProblemFrom(err error) gen.Problem {
	var e *Error
	if !errors.As(err, &e) {
		e = ErrInternal
	}
	status := e.Status
	if status == 0 {
		status = problem.StatusByCode[e.Code]
	}
	if status == 0 {
		status = http.StatusInternalServerError
	}
	p := gen.Problem{Type: "about:blank", Title: e.Title, Status: status, Code: e.Code}
	if e.Detail != "" {
		p.Detail = &e.Detail
	}
	return p
}

// WriteProblem is the one place that writes an error answer. It hands the cause to the request
// log line, which is written once per request.
func WriteProblem(w http.ResponseWriter, r *http.Request, err error) {
	p := ProblemFrom(err)
	if st := stateFrom(r.Context()); st != nil {
		st.err = err
	}

	body, mErr := json.Marshal(p)
	if mErr != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	var e *Error
	if errors.As(err, &e) {
		for k, v := range e.Header {
			w.Header()[k] = v
		}
	}
	w.Header().Set("Content-Type", ProblemContentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(p.Status)
	_, _ = w.Write(body)
}

// requestError answers a request the generated code could not decode. The cause goes to the
// log, never into the answer.
func requestError(w http.ResponseWriter, r *http.Request, err error) {
	e := *ErrInvalidQuery
	var invalid *gen.InvalidParamFormatError
	// The generated code reads the parameters before the validation runs. A lang that is given
	// twice is a problem of the query, not of the language.
	if errors.As(err, &invalid) && invalid.ParamName == "lang" && len(r.URL.Query()["lang"]) == 1 {
		e = *ErrInvalidLanguage
	}
	// The text of the decoder can quote request values: log the type only.
	e.Err = fmt.Errorf("request could not be decoded (%T)", err)
	WriteProblem(w, r, &e)
}

// requestState carries what the request log line needs from deeper layers.
type requestState struct {
	err error
}

func stateFrom(ctx context.Context) *requestState {
	st, _ := ctx.Value(keyState).(*requestState)
	return st
}
