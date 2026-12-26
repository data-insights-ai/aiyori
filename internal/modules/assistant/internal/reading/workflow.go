// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reading

import (
	"context"
	"maps"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// named is material with the ref of each account whose id is a value, and
// the name and the topic of the channel here beside its id.
func named(material map[string]string, here chat.ChannelView, people runs.Roster) map[string]string {
	out := maps.Clone(material)
	for name, value := range out {
		id, err := uuid.Parse(value)
		if err != nil {
			continue
		}
		if _, known := people.People[id]; known {
			out[name] = people.Ref(id)
		} else if id == here.ID && here.Name != "" {
			out[name] = "#" + here.Name + " (" + value + ")"
			if here.Topic != "" {
				out[name] += ": " + people.Render(here.Topic)
			}
		}
	}
	return out
}

// workflowMaterial is what a workflow's step hands its assistant: the
// values the run held, and the text of each message a reference names,
// read now as the workflow's owner (who requested the run), as they may
// read it: an edited message gives its new text, a deleted or unreadable
// one nothing, and an encrypted one is never sent to a model (ADR 0006).
// An owner who may no longer sign in or read ends the run with noAccess.
// A value that is an account's id and a mention in a text are the person's
// ref, by which the prompt lists their name and the answer mentions them.
func (rd *Reader) workflowMaterial(ctx context.Context, j chat.AnswerJob, here chat.ChannelView, people runs.Roster) (map[string]string, error) {
	out := named(j.Wake.Material, here, people)
	if len(j.Wake.Messages) == 0 {
		return out, nil
	}
	if rd.Callers == nil {
		return nil, errNoCallers
	}
	owner, err := rd.Callers.PrincipalOf(ctx, j.RequestedBy, j.KeyID)
	if err == nil {
		owner, err = owner.Doing(identity.ScopeChatRead)
	}
	if err != nil {
		return nil, chat.ErrForbidden
	}
	if j.Wake.Unowned {
		// A workspace workflow's account is in every channel its label is
		// on; its step reads only in the channel that pays it, as its run.
		owner.Channels = []uuid.UUID{j.Wake.BilledChannelID}
	}
	var ids []uuid.UUID
	for _, id := range j.Wake.Messages {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	views, _, err := rd.Chat.MessagesByID(identity.WithPrincipal(ctx, owner), ids)
	if err != nil {
		return nil, err
	}
	texts := map[uuid.UUID]string{}
	for _, v := range views {
		if !v.Deleted() && v.Markdown != "" {
			texts[v.ID] = v.Markdown
		}
	}
	if out == nil {
		out = map[string]string{}
	}
	for ref, id := range j.Wake.Messages {
		if text, ok := texts[id]; ok {
			out[ref] = people.Render(text)
		}
	}
	return out, nil
}
