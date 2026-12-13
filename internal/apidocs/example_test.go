// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package apidocs

import (
	"encoding/json/v2"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

// TestEveryBodyExampleIsValid checks that the example body of each
// operation of the real contract is one its request schema accepts: a
// reader or an AI copies it into a call.
func TestEveryBodyExampleIsValid(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			if op.RequestBody == nil || op.RequestBody.Value == nil {
				continue
			}
			mt := op.RequestBody.Value.Content.Get("application/json")
			if mt == nil || mt.Schema == nil {
				continue
			}
			var body any
			if err := json.Unmarshal([]byte(exampleJSON(mt.Schema)), &body); err != nil {
				t.Errorf("%s %s (%s): %v", method, path, op.OperationID, err)
				continue
			}
			if err := mt.Schema.Value.VisitJSON(body, openapi3.MultiErrors()); err != nil {
				t.Errorf("%s %s (%s): the example is invalid: %v", method, path, op.OperationID, err)
			}
		}
	}
}
