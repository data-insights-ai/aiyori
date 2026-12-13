// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reading

import (
	"strings"
	"testing"
)

// What a run remembers takes at most a share of its budget: the oldest
// entries go first, then the notes, and nothing remembered sends no part.
func TestTheRemembranceFitsItsShareOfTheBudget(t *testing.T) {
	long := strings.Repeat("x", 400)
	r := Remembrance{Notes: []string{long}}
	for range 20 {
		r.Record = append(r.Record, recordItem{Kind: "decision", Text: long, Message: "m"})
	}
	newest := r.Record[0]
	got := r.Within(4000)
	if got.Tokens() > 4000/rememberShare || len(got.Record) == 0 || got.Record[0] != newest || len(got.Notes) != 1 {
		t.Errorf("%d tokens, %d entries, %d notes", got.Tokens(), len(got.Record), len(got.Notes))
	}
	if got := r.Within(40); got.Tokens() > 10 && (len(got.Record) > 0 || len(got.Notes) > 0) {
		t.Errorf("a tiny budget keeps %+v", got)
	}
	if (Remembrance{}).Parts() != nil || (Remembrance{}).Tokens() != 0 {
		t.Error("an empty remembrance sends a part")
	}
}
