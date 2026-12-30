// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// CreateIn creates a document in a channel a person names in their direct
// conversation with the assistant. What is written there leaves that
// conversation for people who do not read it, so the person says yes to
// every call, whatever their trust rules.
const CreateIn = "create_document_in_channel"

// elsewhere is CreateIn's group, as an index of a run's tools names it.
const elsewhere = "documentsOfAChannel"

var (
	createIn = module.AssistantTool{
		Name: CreateIn,
		Description: "Create a document in a channel the person names, from their direct conversation with you. " +
			"Both of you must be able to write there. They confirm it first. " +
			"The answer's inEffect says whether its text is in it, or waits as a suggestion for a person of the channel.",
		Schema: object(with(createFields, map[string]any{"channel": field("string", "The channel's id, or <#id>")}), "channel", "title"),
		Needs:  identity.ScopeChannelDocumentsWrite, Writes: true, Confirm: true, Judged: true, ChannelInputs: []string{"channel"}, Group: elsewhere,
	}
	elsewhereWords = module.ToolGroup{Name: elsewhere, Does: "Creating a document in a channel the person names (" + CreateIn + ")"}
)

// asksAlone is whether at is a run a person waits on whose answer they
// alone read: their direct conversation with the assistant.
func asksAlone(at module.AssistantToolContext) bool {
	return at.Private && !at.Unattended && at.PersonID != (uuid.UUID{})
}

// createIn creates a document in the channel the input names, as the
// assistant, where the person may write too with the key they asked with.
// The person is checked first, so nobody learns of a channel by where the
// assistant is a member.
func (s Source) createIn(ctx context.Context, at module.AssistantToolContext, input jsontext.Value) (any, error) {
	in, err := decoded[struct {
		Channel  string `json:"channel"`
		Title    string `json:"title"`
		Markdown string `json:"markdown"`
	}](input)
	if err != nil {
		return nil, err
	}
	channelID, err := module.ChannelInput(in.Channel)
	if err != nil {
		return nil, fmt.Errorf("%w: channel: a channel's id", documents.ErrInvalidInput)
	}
	person, err := s.Accounts.PrincipalOf(ctx, at.PersonID, at.KeyID)
	if err != nil {
		return nil, err
	}
	err = s.Service.Writable(identity.WithPrincipal(ctx, person), channelID)
	if chat.Unreadable(err) {
		return nil, &module.ToolProblem{Err: errors.New("the person has no such channel, or may not write there")}
	}
	if err != nil {
		return nil, err
	}
	// The run's own conversation too: what the run read there is judged.
	as, err := s.as(ctx, at, channelID)
	if err != nil {
		return nil, err
	}
	err = s.Service.Writable(as, channelID)
	if chat.Unreadable(err) {
		return nil, &module.ToolProblem{Err: errors.New(
			"you are no member of that channel, or may not write there: someone who manages its members adds you, then the person asks again")}
	}
	if err != nil {
		return nil, err
	}
	d, wrote, err := s.Service.CreateDocument(as, documents.NewDocument{ChannelID: channelID, Title: in.Title, Markdown: in.Markdown, Run: run(at)})
	if err != nil {
		return nil, err
	}
	return outcomeOf(d.ID, wrote), nil
}
