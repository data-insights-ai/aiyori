// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Record keeps a channel's record of decisions, questions and action
// items; the memory module answers it.
type Record interface {
	// Propose stores entries as proposals of the caller, each linked to a
	// message of the channel; a fixed id makes it idempotent.
	Propose(ctx context.Context, in memory.Proposal) ([]memory.Entry, error)
}

// entry posts the step's text in its place, as a post does, and proposes
// it to the channel's record as an entry linked to that message, by the
// workflow's account for the workflow's owner: the message is how the
// proposal reaches people, and whoever may post there confirms or rejects
// it (ADR 0037, "Autonomy"). An action item or a question may name its
// owner. The entry's id derives from the step's effect id, so a job that
// runs twice proposes once.
func (s *Service) entry(ctx context.Context, a act) (outcome, error) {
	var owner uuid.UUID
	if v, _ := a.step.Fields["ownerId"].(string); v != "" {
		var err error
		if owner, err = targetOf(a, "ownerId"); err != nil {
			return outcome{failed: workflows.ErrorStepFailed}, nil //nolint:nilerr // a person the run does not hold fails the step
		}
	}
	p, failed, err := s.postStep(ctx, a, "text", nil)
	if err != nil || failed != nil {
		return deref(failed), err
	}
	text, err := s.fill(a, "text")
	if err != nil {
		return outcome{}, err
	}
	kind, _ := a.step.Fields["entryKind"].(string)
	in := memory.NewEntry{ID: entryID(a.claim.EffectID), Kind: memory.Kind(kind), Text: text, MessageID: p.m.ID, OwnerID: owner}
	entries, err := s.p.Record.Propose(p.as, memory.Proposal{ChannelID: p.place, For: a.w.OwnerID, Entries: []memory.NewEntry{in}})
	if refused(err) || errors.Is(err, chat.ErrEncrypted) || errors.Is(err, memory.ErrInvalidInput) ||
		errors.Is(err, memory.ErrForbidden) || errors.Is(err, memory.ErrConflict) || errors.Is(err, memory.ErrNotFound) {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if err != nil {
		return outcome{}, err
	}
	s.acted(ctx, a, p.place, map[string]string{"messageId": p.m.ID.String(), "entryId": entries[0].ID.String()})
	p.values["steps."+a.step.ID+".entry"] = entries[0].ID.String()
	return outcome{values: p.values}, nil
}

// entryID is the id of the entry a step proposes: fixed by the step's
// effect id, which is its message's.
func entryID(effect uuid.UUID) uuid.UUID {
	return notify.DerivedID(effect, "workflows.entry", uuid.UUID{})
}
