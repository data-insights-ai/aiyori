// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package polls

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// The modes a poll takes; Prepare refuses others.
var (
	Votes   = []chat.PollVotes{chat.VotesChangeable, chat.VotesFinal}
	Ballots = []chat.PollBallot{chat.BallotOpen, chat.BallotAnonymous}
)

// The values of create_poll's choice: whether a vote chooses one option
// or several.
const (
	ChoiceSingle   = "single"
	ChoiceMultiple = "multiple"
)

// ToolInput is the poll create_poll takes (docs/explanation/documents-and-polls.md). The assistants'
// tool and the MCP task tool of that name take it alike; where it is
// posted is each one's own.
type ToolInput struct {
	Question string   `json:"question"`
	Options  []string `json:"options"`
	Choice   string   `json:"choice,omitempty"`
	Votes    string   `json:"votes,omitempty"`
	Ballot   string   `json:"ballot,omitempty"`
	ClosesAt string   `json:"closesAt,omitempty"`
	RemindAt string   `json:"remindAt,omitempty"`
}

// ToolRequired are the fields of ToolInput a call must give.
var ToolRequired = []string{"question", "options"}

// ToolProperties are ToolInput's fields as JSON Schema, with the poll's
// limits and each mode's values.
func ToolProperties() map[string]any {
	return map[string]any{
		"question": map[string]any{"type": "string", "minLength": 1, "maxLength": chat.MaxMarkdown, "description": "The question, the poll message's text"},
		"options": map[string]any{
			"type": "array", "minItems": 2, "maxItems": identity.MaxPollOptions,
			"description": "The choices in order, each once; at most the workspace's maximum",
			"items":       map[string]any{"type": "string", "minLength": 1, "maxLength": MaxOption},
		},
		"choice": map[string]any{
			"type": "string", "enum": []string{ChoiceSingle, ChoiceMultiple},
			"description": "single (default): a vote chooses one option; multiple: several",
		},
		"votes": map[string]any{
			"type": "string", "enum": names(Votes),
			"description": "changeable (default): a voter changes their vote until the poll closes; final: the first vote stays",
		},
		"ballot": map[string]any{
			"type": "string", "enum": names(Ballots),
			"description": "open (default): every reader sees who chose what; anonymous: nobody does, and closing shows how many voted " +
				"and, from three voters, the counts",
		},
		"closesAt": map[string]any{"type": "string", "format": "date-time", "description": "When the poll closes by itself, RFC 3339 with offset, in the future"},
		"remindAt": map[string]any{
			"type": "string", "format": "date-time",
			"description": "When those who have not voted are reminded once, RFC 3339 with offset, before closesAt",
		},
	}
}

// Message is the poll message of in. A value outside its field's values
// is chat.ErrInvalidInput naming the field, never read as the default;
// the options and times are checked when it is posted (Prepare).
func (in ToolInput) Message() (chat.NewMessage, error) {
	if strings.TrimSpace(in.Question) == "" {
		return chat.NewMessage{}, fmt.Errorf("%w: question: required", chat.ErrInvalidInput)
	}
	p := chat.NewPoll{Options: in.Options, Votes: chat.PollVotes(in.Votes), Ballot: chat.PollBallot(in.Ballot)}
	switch in.Choice {
	case "", ChoiceSingle:
	case ChoiceMultiple:
		p.Multiple = true
	default:
		return chat.NewMessage{}, fmt.Errorf("%w: choice: %s or %s", chat.ErrInvalidInput, ChoiceSingle, ChoiceMultiple)
	}
	if p.Votes != "" && !slices.Contains(Votes, p.Votes) {
		return chat.NewMessage{}, fmt.Errorf("%w: votes: one of %s", chat.ErrInvalidInput, joined(Votes))
	}
	if p.Ballot != "" && !slices.Contains(Ballots, p.Ballot) {
		return chat.NewMessage{}, fmt.Errorf("%w: ballot: one of %s", chat.ErrInvalidInput, joined(Ballots))
	}
	var err error
	if p.ClosesAt, err = toolTime("closesAt", in.ClosesAt); err != nil {
		return chat.NewMessage{}, err
	}
	if p.RemindAt, err = toolTime("remindAt", in.RemindAt); err != nil {
		return chat.NewMessage{}, err
	}
	return chat.NewMessage{Markdown: in.Question, Poll: &p}, nil
}

// toolTime is the time of field, nil when left out.
func toolTime(field, raw string) (*time.Time, error) {
	if raw == "" {
		return nil, nil
	}
	at, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: RFC 3339 with offset", chat.ErrInvalidInput, field)
	}
	return &at, nil
}

func names[T ~string](values []T) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = string(v)
	}
	return out
}

func joined[T ~string](values []T) string { return strings.Join(names(values), ", ") }
