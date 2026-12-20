// SPDX-License-Identifier: LicenseRef-Proprietary

package problem_test

import (
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/ostendorf-cloud/cv/internal/api/gen"
	"github.com/ostendorf-cloud/cv/internal/problem"
)

// TestStatusTableMatchesTheContract keeps the table of statuses and the error codes of the
// OpenAPI file in step: a code without a status, or a status without a code, fails here.
func TestStatusTableMatchesTheContract(t *testing.T) {
	t.Parallel()

	spec, err := gen.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	schema := spec.Components.Schemas["ErrorCode"]
	if schema == nil || schema.Value == nil {
		t.Fatal("the contract has no schema ErrorCode")
	}
	var codes []gen.ErrorCode
	for _, v := range schema.Value.Enum {
		s, ok := v.(string)
		if !ok {
			t.Fatalf("enum value %v is not a string", v)
		}
		codes = append(codes, gen.ErrorCode(s))
	}

	for _, code := range codes {
		if problem.StatusByCode[code] == 0 {
			t.Errorf("the code %q of the contract has no status", code)
		}
		if !code.Valid() {
			t.Errorf("the generated type does not know the code %q", code)
		}
	}
	for code, status := range problem.StatusByCode {
		if !slices.Contains(codes, code) {
			t.Errorf("the table has the code %q, the contract does not", code)
		}
		if status < http.StatusBadRequest {
			t.Errorf("the status of %q is %d, want an error status", code, status)
		}
	}
}

func TestErrorKeepsTheCauseOutOfItsIdentity(t *testing.T) {
	t.Parallel()

	cause := errors.New("disk on fire")
	e := problem.ErrInternal.WithCause(cause)
	if !errors.Is(e, cause) {
		t.Error("the cause is not reachable with errors.Is")
	}
	if problem.ErrInternal.Err != nil {
		t.Error("WithCause changed the shared error")
	}
	if got, want := e.Error(), "internal: The server failed to handle the request: disk on fire"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}
