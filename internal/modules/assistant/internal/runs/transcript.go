// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

// Said is a message as written: its Markdown and the text of its cards,
// which a webhook may post without any Markdown.
func Said(m chat.MessageView) string {
	return strings.TrimSpace(m.Markdown + "\n\n" + rich.CardsText(m.Cards))
}

// WithoutAnswers drops answers still open and messages that say nothing,
// and orders the rest oldest first.
func WithoutAnswers(newestFirst []chat.MessageView) []chat.MessageView {
	out := slices.DeleteFunc(slices.Clone(newestFirst), func(m chat.MessageView) bool {
		return m.Answer.Open() || m.Deleted() || Said(m) == ""
	})
	slices.SortFunc(out, func(x, y chat.MessageView) int { return x.ID.Compare(y.ID) })
	return out
}

// Transcript is messages as the model reads them, each author and
// mention by its ref in r; those self wrote are its own (zero for a
// reader that is no party to the conversation).
func Transcript(messages []chat.MessageView, r Roster, self uuid.UUID) []Line {
	out := make([]Line, len(messages))
	for i, m := range messages {
		out[i] = Line{
			ID: m.ID.String(), Author: r.Ref(m.AuthorID), Kind: string(m.AuthorKind),
			At: m.CreatedAt.UTC(), Text: r.Render(Said(m)), Original: m.Markdown, Own: self != (uuid.UUID{}) && m.AuthorID == self,
		}
		for _, f := range m.Attachments {
			if f.State == chat.AttachmentReady {
				out[i].Files = append(out[i].Files, LineFile{ID: f.ID.String(), Name: f.Name, Type: f.ContentType, Size: f.Size})
			}
		}
	}
	return out
}

// Tokens estimates what a turn costs in the model's context, its frame
// and the frames of its files with it.
func Tokens(t Line) int {
	n := Estimated(t.Text) + Estimated(t.Author) + Estimated(t.Thread) + FrameTokens
	for _, f := range t.Files {
		n += Estimated(f.Name) + Estimated(f.Type) + FrameTokens
	}
	return n
}

// CutTurn is t with its text cut so that it costs at most budget tokens.
func CutTurn(t Line, budget int) Line {
	if over := Tokens(t) - budget; over > 0 {
		runes := []rune(t.Text)
		t.Text = string(runes[:max(len(runes)-over*4, 0)])
	}
	return t
}

// TokensOf is what turns cost together.
func TokensOf(turns []Line) int {
	n := 0
	for _, t := range turns {
		n += Tokens(t)
	}
	return n
}

// Bounded keeps the newest turns that fit into budget tokens. The last,
// the message to answer, always stays, cut to the budget if it alone is
// larger.
func Bounded(turns []Line, budget int) []Line {
	if len(turns) == 0 {
		return turns
	}
	out := slices.Clone(turns[Recent(turns, budget):])
	out[len(out)-1] = CutTurn(out[len(out)-1], budget)
	return out
}

// Recent is where the newest turns that fit into budget tokens begin in
// turns; the last is always among them.
func Recent(turns []Line, budget int) int {
	used := 0
	start := len(turns)
	for start > 0 && (start == len(turns) || used+Tokens(turns[start-1]) <= budget) {
		start--
		used += Tokens(turns[start])
	}
	return start
}

// PeopleShare is the part of a call's budget the people part may take at
// most (people.go).
const PeopleShare = 8

// NextID is the cursor that lists messages up to and with id: lists take
// those older than the cursor, in chat's order of ids.
func NextID(id uuid.UUID) uuid.UUID {
	next := id
	for i := len(next) - 1; i >= 0; i-- {
		next[i]++
		if next[i] != 0 {
			break
		}
	}
	return next
}
