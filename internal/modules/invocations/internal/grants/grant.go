// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package grants decides whether an agent that is no member of a
// conversation may answer there, and what it may read (docs/explanation/agents.md, "Mention
// without membership", "The context grant", "Consent").
package grants

// Reach is how much of the conversation a grant reads.
type Reach string

// The reaches, from the least.
const (
	IDs          Reach = "ids"
	Message      Reach = "message"
	Thread       Reach = "thread"
	Conversation Reach = "conversation"
)

// rank orders the reaches; an unknown one is below every reach.
func (r Reach) rank() int {
	switch r {
	case IDs:
		return 0
	case Message:
		return 1
	case Thread:
		return 2
	case Conversation:
		return 3
	default:
		return -1
	}
}

// Grant is what one invocation may read: its reach, and the documents
// (docs/explanation/documents-and-polls.md) of what it reaches when Documents is set.
type Grant struct {
	Reach     Reach
	Documents bool
}

// Name is the grant as a channel's history records it (chat's
// agentGrant line): its reach, with "+documents" when it reads them.
func (g Grant) Name() string {
	if g.Documents {
		return string(g.Reach) + "+documents"
	}
	return string(g.Reach)
}

// Within is g never beyond limit: the lesser reach, and documents only
// where both read them. An unknown reach on either side leaves ids only.
func (g Grant) Within(limit Grant) Grant {
	out := Grant{Reach: g.Reach, Documents: g.Documents && limit.Documents}
	if limit.Reach.rank() < g.Reach.rank() {
		out.Reach = limit.Reach
	}
	if out.Reach.rank() < 0 {
		out.Reach = IDs
	}
	return out
}
