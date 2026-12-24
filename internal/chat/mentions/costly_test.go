// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mentions

import (
	"strings"
	"testing"
	"uuid"
)

// Rows pasted below a block of code leave its tokens code; a text too
// costly to read notifies nobody, and Escape still disarms every token of
// it, so that no part of it does.
func TestALongTextNotifiesNobodyFromCode(t *testing.T) {
	person := "<@" + uuid.NewV7().String() + ">"
	tokens := "```\n<@channel> " + person + "\n```\n`" + person + "`\n"
	rows := strings.Repeat("user_id,first_name,is_active\n", 38_000/29)
	if got := Parse(tokens + rows); mentionsAny(got) {
		t.Errorf("code above rows mentions %+v", got)
	}
	if got := Parse(rows + person); len(got.People) != 1 {
		t.Errorf("a mention below rows: %+v", got)
	}
	costly := tokens + person + "\n\n" + strings.Repeat(">", 38_000)
	people, groups := IDs(costly)
	if got := Parse(costly); mentionsAny(got) || len(people)+len(groups) != 0 {
		t.Errorf("a costly text mentions %+v %v %v", got, people, groups)
	}
	if escaped := Escape(costly); mentionsAny(Parse(strings.ReplaceAll(strings.ReplaceAll(escaped, "`", ""), ">>", ""))) {
		t.Error("a part of an escaped costly text mentions someone")
	}
}
