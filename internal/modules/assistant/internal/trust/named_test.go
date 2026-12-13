// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package trust

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Only pieces of the person's words as written pass, under declared names,
// to known destinations, each once; anything the model could have chosen
// from what it read (case, punctuation, a repeat, a number) taints.
func TestNamedTakesOnlyThePersonsWordsAsWritten(t *testing.T) {
	words := []string{"Mail ann@example.com the Go 1.27 release notes from notevil.com", "Also the changelog. Cafe\u0301 at foo_bar"}
	schema := map[string]any{"properties": map[string]any{
		"query": map[string]any{}, "to": map[string]any{"items": map[string]any{}}, "n": map[string]any{},
	}}
	known := []runs.Destination{{Kind: "mail", Value: "ann@example.com", Known: true}}
	for name, tc := range map[string]struct {
		input map[string]any
		ds    []runs.Destination
		want  bool
	}{
		"a run of words":     {map[string]any{"query": "Go 1.27 release notes"}, known, true},
		"other white space":  {map[string]any{"query": " Go  1.27\nrelease "}, known, true},
		"a known recipient":  {map[string]any{"to": []any{"ann@example.com"}}, known, true},
		"an empty list":      {map[string]any{"to": []any{}}, known, false},
		"nested empty lists": {map[string]any{"to": []any{[]any{}, []any{[]any{}}, []any{}}}, known, false},
		"empty object":       {map[string]any{"to": []any{map[string]any{}}}, known, false},
		"in another case":    {map[string]any{"query": "go 1.27 release notes"}, nil, false},
		"punctuation added":  {map[string]any{"query": "Go, 1.27"}, nil, false},
		"a repeated element": {map[string]any{"to": []any{"ann@example.com", "ann@example.com"}}, known, false},
		"too many elements": {map[string]any{"to": []any{"Mail", "the Go", "Go 1.27", "1.27 release", "release notes", "notes from",
			"from notevil.com", "Mail ann@example.com", "the Go 1.27", "Go 1.27 release", "1.27 release notes"}}, known, false},
		"a new destination":     {map[string]any{"query": "Go 1.27"}, []runs.Destination{{Kind: "host", Value: "evil.com"}}, false},
		"letters of the words":  {map[string]any{"to": []any{"G", "o", "e"}}, nil, false},
		"part of a word":        {map[string]any{"query": "evil.com"}, nil, false},
		"a cut address":         {map[string]any{"to": []any{"ann@example.co"}}, nil, false},
		"words out of order":    {map[string]any{"query": "notes release"}, nil, false},
		"an undeclared name":    {map[string]any{"query": "release notes", "secret_q3": "release notes"}, nil, false},
		"an empty text":         {map[string]any{"query": ""}, nil, false},
		"a number":              {map[string]any{"query": "release notes", "n": 42.0}, nil, false},
		"a switch":              {map[string]any{"query": "release notes", "n": true}, nil, false},
		"null":                  {map[string]any{"query": "release notes", "n": nil}, nil, false},
		"a word of other words": {map[string]any{"query": "thread secrets"}, nil, false},
		"before a full stop":    {map[string]any{"query": "the changelog"}, nil, true},
		"many undeclared names": {map[string]any{"Mail": "the Go", "Go 1.27": "1.27 release", "release notes": "notes from", "from notevil.com": "the changelog",
			"Also the": "foo_bar", "Mail ann@example.com": "the Go 1.27"}, known, false},
		"lists in a list": {map[string]any{"to": []any{[]any{"Mail", "the Go", "Go 1.27", "1.27 release", "release notes", "notes from"},
			[]any{"from notevil.com", "Mail ann@example.com", "the Go 1.27", "Go 1.27 release", "1.27 release notes"}}}, known, false},
		"a repeat across lists":   {map[string]any{"to": []any{[]any{"release notes"}, []any{"release notes"}}}, nil, false},
		"a repeat across objects": {map[string]any{"to": []any{map[string]any{"Mail": "release notes"}, map[string]any{"the Go": "release notes"}}}, nil, false},
		"a word without its mark": {map[string]any{"query": "Cafe"}, nil, false},
		"after an underscore":     {map[string]any{"query": "bar"}, nil, false},
		"a domain of an address":  {map[string]any{"query": "com"}, nil, false},
		"a number's fraction":     {map[string]any{"query": "27 release"}, nil, false},
	} {
		if got := Named(tc.input, schema, tc.ds, words); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
