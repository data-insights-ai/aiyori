// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package apispec_test

import (
	"bytes"
	"testing"

	apispec "github.com/data-insights-ai/aiyori/api"
)

func TestTheContractIsEmbedded(t *testing.T) {
	if !bytes.Contains(apispec.YAML, []byte("\nopenapi: 3.")) {
		t.Fatalf("embedded contract starts with %q", apispec.YAML[:min(len(apispec.YAML), 200)])
	}
}
