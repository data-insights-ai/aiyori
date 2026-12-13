// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package api_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// Each signed endpoint is an operation of SignedSpec, without a key or a
// session, and of GetSpec only as an entry of x-endpoints: the api's
// router and the scopes never see it.
func TestSignedSpecHasTheSignedEndpointsAsOperations(t *testing.T) {
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	signed, err := api.SignedSpec()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range api.Endpoints(spec) {
		if e.Access != api.AccessSigned {
			continue
		}
		n++
		if item := spec.Paths.Value(e.Path); item != nil && item.GetOperation(e.Method) != nil {
			t.Errorf("%s is an operation of the contract", e.Pattern())
		}
		item := signed.Paths.Value(e.Path)
		if item == nil || item.GetOperation(e.Method) == nil {
			t.Errorf("%s is no operation of SignedSpec", e.Pattern())
			continue
		}
		if op := item.GetOperation(e.Method); op.Security == nil || len(*op.Security) != 0 || len(op.Tags) != 1 {
			t.Errorf("%s: security %v, tags %v, want none and one", e.Pattern(), op.Security, op.Tags)
		}
	}
	if n == 0 {
		t.Fatal("no signed endpoint")
	}
}

// ReferenceSpec places each operation of the contract at its line in
// api/openapi.yaml, by which the API reference orders them.
func TestReferenceSpecHasTheOperationsPlaces(t *testing.T) {
	spec, err := api.ReferenceSpec()
	if err != nil {
		t.Fatal(err)
	}
	op := spec.Paths.Value("/health").Get
	if op == nil || op.Origin == nil || op.Origin.Key == nil || op.Origin.Key.Line == 0 {
		t.Errorf("getHealth has no place in the contract: %+v", op)
	}
}
