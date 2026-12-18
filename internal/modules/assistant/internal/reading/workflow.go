// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reading

import (
	"context"
	"maps"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// workflowMaterial is what a workflow's step hands its assistant: the
// values the run held, and the text of each message a reference names,
// read now as the workflow's owner (who requested the run), as they may
// read it: an edited message gives its new text, a deleted or unreadable
// one nothing, and an encrypted one is never sent to a model (ADR 0006).
// An owner who may no longer sign in or read ends the run with noAccess.
func (rd *Reader) workflowMaterial(ctx context.Context, j chat.AnswerJob) (map[string]string, error) {
	out := maps.Clone(j.Wake.Material)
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
			out[ref] = text
		}
	}
	return out, nil
}
