// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"

	"github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi"
)

// The tools that act later: a message sent later or proposed to the
// account's owner
// (internal/modules/scheduledmessages) and a reminder
// (internal/modules/reminders).

type scheduleIn struct {
	To             string `json:"to,omitempty" jsonschema:"#channel or @person or an id; may be left out with thread"`
	Text           string `json:"text" jsonschema:"required,max=40000,Markdown; a line break is a new line, a blank line parts paragraphs, and each further blank line is an empty line, at most 2 in a row"`
	At             string `json:"at" jsonschema:"required,format=date-time,When to send it (RFC 3339) within a year"`
	Thread         string `json:"thread,omitempty" jsonschema:"Reply in the thread of this message"`
	AlsoInChannel  bool   `json:"also_in_channel,omitempty" jsonschema:"With thread: show the reply in the channel too"`
	IdempotencyKey string `json:"idempotency_key,omitempty" jsonschema:"max=200,pattern=^[!-~]+$,A key of yours (such as a UUID) that makes a retry of this call safe: the same key and input within 24 hours do it once and answer as the first time"`
}

type scheduledOut struct {
	ID           string `json:"id,omitempty"`
	Conversation string `json:"conversation,omitempty"`
	At           string `json:"at,omitempty"`
}

type created struct {
	ID string `json:"id"`
}

func (o *ops) scheduleMessage(ctx context.Context, in scheduleIn) (scheduledOut, error) {
	ctx = httpapi.WithIdempotencyKey(ctx, in.IdempotencyKey)
	l := newLookup(ctx, o)
	c, err := l.target(in.To, in.Thread)
	if err != nil {
		return scheduledOut{}, err
	}
	body := map[string]any{"channelId": c.Id.String(), "markdown": in.Text, "sendAt": in.At}
	if in.Thread != "" {
		body["threadRootId"], body["alsoInChannel"] = in.Thread, in.AlsoInChannel
	}
	s, err := fetch[created](ctx, o, "scheduleMessage", map[string]any{"body": body})
	if err != nil {
		return scheduledOut{}, err
	}
	return scheduledOut{ID: s.ID, Conversation: l.label(c), At: in.At}, nil
}

type remindIn struct {
	At             string `json:"at" jsonschema:"required,format=date-time,When (RFC 3339) within a year"`
	Message        string `json:"message,omitempty" jsonschema:"The message to be reminded of"`
	Text           string `json:"text,omitempty" jsonschema:"What to be reminded of; with or without a message"`
	IdempotencyKey string `json:"idempotency_key,omitempty" jsonschema:"max=200,pattern=^[!-~]+$,A key of yours (such as a UUID) that makes a retry of this call safe: the same key and input within 24 hours do it once and answer as the first time"`
}

func (o *ops) remindMe(ctx context.Context, in remindIn) (scheduledOut, error) {
	ctx = httpapi.WithIdempotencyKey(ctx, in.IdempotencyKey)
	if in.Message == "" && in.Text == "" {
		return scheduledOut{}, httpapi.Problem("give a message or a text to be reminded of")
	}
	body := map[string]any{"remindAt": in.At}
	if in.Message != "" {
		body["messageId"] = in.Message
	}
	if in.Text != "" {
		body["text"] = in.Text
	}
	r, err := fetch[created](ctx, o, "createReminder", map[string]any{"body": body})
	if err != nil {
		return scheduledOut{}, err
	}
	return scheduledOut{ID: r.ID, At: in.At}, nil
}

type proposeMessageIn struct {
	To             string `json:"to,omitempty" jsonschema:"#channel or @person or an id; may be left out with thread"`
	Text           string `json:"text" jsonschema:"required,max=40000,Markdown, as send_message takes it"`
	Thread         string `json:"thread,omitempty" jsonschema:"Reply in the thread of this message"`
	IdempotencyKey string `json:"idempotency_key,omitempty" jsonschema:"max=200,pattern=^[!-~]+$,A key of yours (such as a UUID) that makes a retry of this call safe: the same key and input within 24 hours do it once and answer as the first time"`
}

type proposedMessageOut struct {
	ID           string `json:"id,omitempty"`
	Conversation string `json:"conversation,omitempty"`
}

func (o *ops) proposeMessage(ctx context.Context, in proposeMessageIn) (proposedMessageOut, error) {
	ctx = httpapi.WithIdempotencyKey(ctx, in.IdempotencyKey)
	l := newLookup(ctx, o)
	c, err := l.target(in.To, in.Thread)
	if err != nil {
		return proposedMessageOut{}, err
	}
	body := map[string]any{"channelId": c.Id.String(), "markdown": in.Text}
	if in.Thread != "" {
		body["threadRootId"] = in.Thread
	}
	p, err := fetch[created](ctx, o, "proposeMessage", map[string]any{"body": body})
	if err != nil {
		return proposedMessageOut{}, err
	}
	return proposedMessageOut{ID: p.ID, Conversation: l.label(c)}, nil
}
