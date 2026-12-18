// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi"
)

// The memory module's tools: a channel's record of decisions, open
// questions and action items, and proposing entries for it
// (internal/modules/memory). The built-in assistants' propose_entries takes the
// same entries, without the channel, which their run gives.

type recordIn struct {
	Conversation string `json:"conversation" jsonschema:"required,#channel or an id"`
	Proposed     bool   `json:"proposed,omitempty" jsonschema:"Only the proposals that wait for a person; else only confirmed entries"`
}

type recordOut struct {
	Conversation string        `json:"conversation"`
	Entries      []recordEntry `json:"entries"`
}

type recordEntry struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Text    string `json:"text"`
	Message string `json:"message,omitempty"`
	Owner   string `json:"owner,omitempty"`
	Due     string `json:"due,omitempty"`
	Closed  bool   `json:"closed,omitempty"`
}

func (o *ops) readRecord(ctx context.Context, in recordIn) (recordOut, error) {
	l := newLookup(ctx, o)
	c, err := l.conversation(in.Conversation, false)
	if err != nil {
		return recordOut{}, err
	}
	state := "confirmed"
	if in.Proposed {
		state = "proposed"
	}
	page, err := fetch[api.ChannelEntryList](ctx, o, "listChannelEntries", map[string]any{"channelId": c.Id.String(), "state": state, "limit": 200})
	if err != nil {
		return recordOut{}, err
	}
	out := recordOut{Conversation: l.label(c), Entries: make([]recordEntry, len(page.Items))}
	for i, e := range page.Items {
		out.Entries[i] = recordEntry{ID: e.Id.String(), Kind: string(e.Kind), Text: e.Text, Closed: e.Closed}
		if e.MessageId != nil {
			out.Entries[i].Message = e.MessageId.String()
		}
		if e.OwnerId != nil {
			out.Entries[i].Owner = l.name(e.OwnerId.String())
		}
		if e.DueAt != nil {
			out.Entries[i].Due = e.DueAt.UTC().Format("2006-01-02T15:04:05Z")
		}
	}
	return out, nil
}

type proposeIn struct {
	Conversation string       `json:"conversation" jsonschema:"required,#channel or an id"`
	Entries      []proposedIn `json:"entries" jsonschema:"required,1 to 20 entries"`
}

type proposedIn struct {
	Kind    string `json:"kind" jsonschema:"required,One of decision, question or actionItem"`
	Text    string `json:"text" jsonschema:"required,max=500,The entry in one sentence"`
	Message string `json:"message" jsonschema:"required,The id of the message it comes from"`
	Owner   string `json:"owner,omitempty" jsonschema:"Who does an action item, or whom a question is asked: a person's whole name or id"`
	Due     string `json:"due,omitempty" jsonschema:"format=date-time,An action item's due date (RFC 3339) within a year"`
}

type proposedOut struct {
	Conversation string   `json:"conversation"`
	IDs          []string `json:"ids"`
}

func (o *ops) proposeEntries(ctx context.Context, in proposeIn) (proposedOut, error) {
	for i, e := range in.Entries {
		if !api.ChannelEntryKind(e.Kind).Valid() {
			return proposedOut{}, httpapi.Problem(fmt.Sprintf("entries[%d].kind: decision, question or actionItem", i))
		}
	}
	l := newLookup(ctx, o)
	c, err := l.conversation(in.Conversation, false)
	if err != nil {
		return proposedOut{}, err
	}
	entries := make([]map[string]any, len(in.Entries))
	for i, e := range in.Entries {
		entry := map[string]any{"kind": e.Kind, "text": e.Text, "messageId": e.Message}
		if owner := strings.TrimPrefix(strings.TrimSpace(e.Owner), "@"); owner != "" {
			p, err := l.person(owner, true)
			if err != nil {
				return proposedOut{}, err
			}
			entry["ownerId"] = p.id
		}
		if e.Due != "" {
			entry["dueAt"] = e.Due
		}
		entries[i] = entry
	}
	params := map[string]any{"channelId": c.Id.String(), "body": map[string]any{"entries": entries}}
	list, err := fetch[api.ChannelEntryList](ctx, o, "proposeChannelEntries", params)
	if err != nil {
		return proposedOut{}, err
	}
	out := proposedOut{Conversation: l.label(c), IDs: make([]string, len(list.Items))}
	for i, e := range list.Items {
		out.IDs[i] = e.Id.String()
	}
	return out, nil
}
