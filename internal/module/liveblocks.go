// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import (
	"errors"
	"fmt"
	"regexp"
)

// LiveBlock is a kind of live block (Provides.LiveBlocks): what a document
// shows of a module's data without holding any of it. The document keeps
// Kind and the parameters alone; the module's web feature shows the block
// and reads the data with Operation, so with each reader's own rights
// (docs/explanation/documents-and-polls.md, "Documents").
type LiveBlock struct {
	// Kind names it in documents for good, unique among all modules':
	// a stored document may hold it.
	Kind string
	// Operation is the operation of the contract that answers its data, by
	// its id (listChannelEntries).
	Operation string
	// Description says to a person or an agent who writes a document what
	// it shows.
	Description string
	// Params is the JSON Schema of its parameters, an object that takes no
	// others: those of Operation it stores by their names there, and what
	// says how the block shows the answer. It refers to nothing outside
	// itself. A change of it takes what documents hold already.
	Params map[string]any
	// Most is how many of them a document holds at most, for one whose data
	// costs the reader more than a read; 0 is as many as live blocks of all
	// kinds together.
	Most int
}

// OfferedLiveBlock is a kind of live block as documents ask for it
// (Core.LiveBlocks): On is whether its module takes work now.
type OfferedLiveBlock struct {
	LiveBlock
	On bool
}

var liveBlockKind = regexp.MustCompile(`^[a-z][A-Za-z]{0,39}$`)

// checkLiveBlocks refuses a kind that is incomplete or named twice.
func checkLiveBlocks(built []Built) error {
	var errs []error
	seen := map[string]bool{}
	for _, l := range CoreLiveBlocks() {
		seen[l.Kind] = true
	}
	for _, b := range built {
		for _, l := range b.LiveBlocks {
			if !liveBlockKind.MatchString(l.Kind) || l.Operation == "" || l.Description == "" || l.Params["additionalProperties"] != false {
				errs = append(errs, fmt.Errorf("module %s: live block %q needs a kind in letters, an operation, a description and closed parameters", b.Name, l.Kind))
			}
			if seen[l.Kind] {
				errs = append(errs, fmt.Errorf("module %s: live block %q is another's", b.Name, l.Kind))
			}
			seen[l.Kind] = true
		}
	}
	return errors.Join(errs...)
}

// CoreLiveBlocks are the kinds the core brings, which is never off: chat's
// polls and searches.
func CoreLiveBlocks() []LiveBlock {
	return []LiveBlock{
		{
			Kind: "poll", Operation: "getMessage",
			Description: "A poll with its question, its options to vote on and its results as far as its ballot shows them; messageId is the poll's message.",
			Params: map[string]any{
				"type": "object", "additionalProperties": false, "required": []any{"messageId"},
				"properties": map[string]any{"messageId": map[string]any{"type": "string", "format": "uuid"}},
			},
		},
		{
			// Each asks a question at the reader's cost.
			Kind: "query", Operation: "searchWorkspace", Most: 10,
			Description: "The messages that answer a question, among those each reader may read, found when they open the document.",
			Params: map[string]any{
				"type": "object", "additionalProperties": false, "required": []any{"q"},
				"properties": map[string]any{
					"q":     map[string]any{"type": "string", "minLength": 1, "maxLength": 500, "pattern": `\S`},
					"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 20},
				},
			},
		},
	}
}
