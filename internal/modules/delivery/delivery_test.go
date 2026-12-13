// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package delivery_test

import (
	"bytes"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
)

// A text missing in a language falls back to English, with its
// placeholders filled.
func TestATextFallsBackToEnglish(t *testing.T) {
	texts := delivery.Texts{"en": {"hello": "Hello %s"}, "de": {}}
	if got := texts.Say("de", "hello", "Ada"); got != "Hello Ada" {
		t.Errorf("got %q", got)
	}
}

// Addresses compare without case and surrounding space.
func TestAnAddressHashIgnoresCaseAndSpace(t *testing.T) {
	if !bytes.Equal(delivery.AddressHash(" Ada@Example.org "), delivery.AddressHash("ada@example.org")) {
		t.Error("the same address hashes apart")
	}
}
