// SPDX-License-Identifier: Apache-2.0

package httpserver

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/legacy"
)

// validationMiddleware checks a request against the contract: the parameters of the operation
// and their schemas. The router attaches it to every operation, so it runs for exactly the
// requests the router serves. It fails closed: a request that matches no operation of the
// contract is answered with not found, never passed on.
//
// A query parameter the operation does not name, and one that is given twice, is an invalid
// query. A value of lang outside its enum is an invalid language.
func validationMiddleware(spec *openapi3.T) (Middleware, error) {
	// The servers entry names the prefix of the shared origin. The service does not see it.
	local := *spec
	local.Servers = openapi3.Servers{{URL: "/"}}
	router, err := legacy.NewRouter(&local)
	if err != nil {
		return nil, err
	}
	opts := &openapi3filter.Options{
		// Values stay out of the error text.
		SchemaValidationOptions: []openapi3.SchemaValidationOption{openapi3.DisableSchemaErrorDetails()},
		AuthenticationFunc:      openapi3filter.NoopAuthenticationFunc,
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			route, params, err := router.FindRoute(r)
			if err != nil {
				WriteProblem(w, r, ErrNotFound.WithCause(errors.New("validation: the matched route is not in the contract")))
				return
			}
			if e := queryProblem(route.Operation, r); e != nil {
				WriteProblem(w, r, e)
				return
			}
			err = openapi3filter.ValidateRequest(r.Context(), &openapi3filter.RequestValidationInput{
				Request: r, PathParams: params, Route: route, Options: opts,
			})
			if err != nil {
				WriteProblem(w, r, validationProblem(err))
				return
			}
			next.ServeHTTP(w, r)
		})
	}, nil
}

// queryProblem refuses a query parameter the operation does not name and one that is given more
// than once. The names are logged, the values never.
func queryProblem(op *openapi3.Operation, r *http.Request) *Error {
	var known []string
	for _, p := range op.Parameters {
		if p.Value != nil && p.Value.In == openapi3.ParameterInQuery {
			known = append(known, p.Value.Name)
		}
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return ErrInvalidQuery.WithCause(errors.New("validation: malformed query"))
	}
	for name, values := range query {
		switch {
		case !slices.Contains(known, name):
			return ErrInvalidQuery.WithCause(errors.New("validation: unknown query parameter " + quoteName(name)))
		case (name == "contact" || name == "skill_levels") && !slices.Contains([]string{"true", "false"}, values[0]):
			return ErrInvalidQuery.WithCause(errors.New("validation: expected true or false"))
		case len(values) > 1:
			return ErrInvalidQuery.WithCause(errors.New("validation: query parameter " + quoteName(name) + " is given more than once"))
		}
	}
	return nil
}

// quoteName shortens a name from the request, so a long one cannot fill the log.
func quoteName(name string) string {
	const most = 40
	if len(name) > most {
		name = name[:most] + "…"
	}
	return strings.ToValidUTF8(name, "?")
}

// validationProblem turns a validation failure into a problem. Text of the library stays in the
// cause. The answer names the code only.
func validationProblem(err error) *Error {
	var reqErr *openapi3filter.RequestError
	if errors.As(err, &reqErr) && reqErr.Parameter != nil && reqErr.Parameter.Name == "lang" {
		return ErrInvalidLanguage.WithCause(errors.New("validation: lang is not in the enum"))
	}
	return ErrInvalidQuery.WithCause(errors.New("validation: the query could not be read"))
}
