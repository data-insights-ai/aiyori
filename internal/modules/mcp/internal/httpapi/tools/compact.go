// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"fmt"
	"strings"
	"time"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
)

// maxText is how much of a message's text a listing carries; get it
// whole with call_api getMessage.
const maxText = 2000

// message is a message as a task tool shows it: who, when, what, and the
// ids an agent needs to follow up.
type message struct {
	ID        string `json:"id"`
	At        string `json:"at"`
	Author    string `json:"author"`
	AuthorID  string `json:"author_id"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated,omitzero"`
	// ThreadRoot is set on a reply: the message whose thread it is in.
	ThreadRoot string `json:"thread_root,omitempty"`
	Replies    int    `json:"replies,omitzero"`
	Files      []file `json:"files,omitempty"`
	Reactions  string `json:"reactions,omitempty"`
	Edited     bool   `json:"edited,omitzero"`
	Deleted    bool   `json:"deleted,omitzero"`
	// System is what a system message records, as words (its text is
	// empty): "joined", "added <name>", "renamed from <a> to <b>".
	System string `json:"system,omitempty"`
	// Command is what a person typed that a workflow's question or an
	// agent's answer comes from: "/name text, typed by <name>".
	Command string `json:"command,omitempty"`
	// Cards are the structured blocks a webhook posted under the text
	// (Mattermost's and Slack's message attachments).
	Cards []api.MessageCard `json:"cards,omitempty"`
	// Form is the message's buttons and form (A2UI); answer it with
	// answer_form.
	Form *form `json:"form,omitempty"`
}

// form is what an agent needs to answer a message's buttons and form.
type form struct {
	UI        api.InteractiveUI `json:"ui"`
	CanAnswer bool              `json:"can_answer"`
	Closed    bool              `json:"closed,omitzero"`
	Answers   int               `json:"answers"`
}

type file struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

func (l *lookup) compact(m api.Message) message {
	out := message{
		ID:       m.Id.String(),
		At:       stamp(m.CreatedAt),
		Author:   l.name(m.AuthorId.String()),
		AuthorID: m.AuthorId.String(),
		Text:     m.Markdown,
		Replies:  m.ReplyCount,
		Edited:   m.EditedAt != nil,
		Deleted:  m.Deleted,
		// The message whose thread it is in.
		ThreadRoot: threadRoot(m),
	}
	if m.AuthorKind == api.KindAgent {
		out.Author += " (agent)"
	}
	out.System = l.system(m.System)
	if m.Cards != nil && !m.Deleted {
		out.Cards = *m.Cards
	}
	if c := m.Command; c != nil && !m.Deleted {
		out.Command = c.Text + ", typed by " + l.name(c.UserId.String())
	}
	if r := []rune(out.Text); len(r) > maxText {
		out.Text, out.Truncated = string(r[:maxText]), true
	}
	for _, a := range m.Attachments {
		out.Files = append(out.Files, file{ID: a.Id.String(), Name: a.Name, Size: a.Size})
	}
	var reactions []string
	for _, r := range m.Reactions {
		reactions = append(reactions, fmt.Sprintf("%s %d", r.Emoji, r.Count))
	}
	out.Reactions = strings.Join(reactions, ", ")
	if i := m.Interaction; i != nil {
		out.Form = &form{UI: i.Ui, CanAnswer: i.CanAnswer, Closed: i.ClosedAt != nil, Answers: i.AnswerCount}
	}
	return out
}

// oldestFirst turns a page the API lists newest first into reading order.
func (l *lookup) oldestFirst(items []api.Message) []message {
	out := make([]message, len(items))
	for i, m := range items {
		out[len(items)-1-i] = l.compact(m)
	}
	return out
}

// stamp is a time in UTC to the minute.
func stamp(t time.Time) string { return t.UTC().Format("2006-01-02 15:04Z") }

// system is a system message's record in words for an agent; empty for
// any other message.
func (l *lookup) system(s *api.SystemEvent) string {
	if s == nil {
		return ""
	}
	out := string(s.Kind)
	if s.UserId != nil {
		out += " " + l.name(s.UserId.String())
	}
	if s.From != nil || s.To != nil {
		out += fmt.Sprintf(" from %q to %q", maybe.Value(s.From), maybe.Value(s.To))
	}
	return out
}
