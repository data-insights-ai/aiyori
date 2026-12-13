// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrationstest

import (
	"encoding/json/v2"
	"maps"
	"testing"
)

// RoundTrip decodes body strictly into the contract's type and encodes
// it again: a field the contract lacks fails the decode, one the code
// leaves out or names differently shows in the comparison.
func RoundTrip[T any](t testing.TB, body []byte) {
	t.Helper()
	var typed T
	if err := json.Unmarshal(body, &typed, json.RejectUnknownMembers(true)); err != nil {
		t.Fatalf("the contract refuses %s: %v", body, err)
	}
	again, err := json.Marshal(typed)
	if err != nil {
		t.Fatal(err)
	}
	var sent, contract map[string]any
	if err := json.Unmarshal(body, &sent); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(again, &contract); err != nil {
		t.Fatal(err)
	}
	if !maps.EqualFunc(sent, contract, func(a, b any) bool { return a == b }) {
		t.Errorf("sent %v, the contract reads %v", sent, contract)
	}
}
