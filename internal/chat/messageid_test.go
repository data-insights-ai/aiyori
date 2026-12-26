// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat_test

import (
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// A job that runs again finds its message by its time and key, and the
// message stands among the others by that time.
func TestADerivedMessageIDIsStableAndSortsByItsTime(t *testing.T) {
	at := time.UnixMilli(1_700_000_000_000)
	first, again := chat.MessageIDAt(at, "town-square", "ada", "1"), chat.MessageIDAt(at, "town-square", "ada", "1")
	// The bytes are kept: an import that goes on after an update finds what
	// it made before.
	if first != again || first.String() != "018bcfe5-6800-7d44-b50c-4cb2498940fa" {
		t.Errorf("the same message got %v, then %v", first, again)
	}
	if first == chat.MessageIDAt(at, "town-square", "ada", "2") || chat.MessageIDAt(at, "a", "bc") == chat.MessageIDAt(at, "ab", "c") {
		t.Error("two messages got one id")
	}
	if first[6]>>4 != 7 || first[8]>>6 != 0b10 {
		t.Errorf("%v is no version 7 of RFC 9562", first)
	}
	for _, key := range []string{"a", "k", "z"} {
		if later := chat.MessageIDAt(at.Add(time.Millisecond), key); later.Compare(first) <= 0 {
			t.Errorf("%s: a later message stands before an earlier one", key)
		}
	}
}
