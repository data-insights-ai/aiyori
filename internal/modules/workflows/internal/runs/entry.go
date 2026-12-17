// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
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
	material, err := s.runMaterial(a)
	if err != nil {
		return outcome{}, err
	}
	// The owner comes from the definition, which a person wrote: no
	// automation chose it (ADR 0038, "Foreign input does not act unseen").
	in := memory.NewEntry{ID: entryID(a.claim.EffectID), Kind: memory.Kind(kind), Text: text, MessageID: p.m.ID, OwnerID: owner, OwnerByPerson: true}
	entries, err := s.p.Record.Propose(p.as, memory.Proposal{
		ChannelID: p.place, For: a.w.OwnerID, WorkflowRunID: a.r.ID, Propose: a.w.Autonomy == identity.AutonomyPropose,
		Material: material, Entries: []memory.NewEntry{in},
	})
	if refused(err) || errors.Is(err, chat.ErrEncrypted) || errors.Is(err, memory.ErrInvalidInput) ||
		errors.Is(err, memory.ErrForbidden) || errors.Is(err, memory.ErrConflict) || errors.Is(err, memory.ErrNotFound) {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if err != nil {
		return outcome{}, err
	}
	p.values["steps."+a.step.ID+".entry"] = entries[0].ID.String()
	p.values["steps."+a.step.ID+".inEffect"] = strconv.FormatBool(entries[0].InEffect())
	return outcome{values: p.values, acted: acted(a, p.place, map[string]string{"messageId": p.m.ID.String(), "entryId": entries[0].ID.String()})}, nil
}

// readBefore is how many messages before an assistant step's answer an
// entry step hands the record as what that assistant read.
const readBefore = 200

// runMaterial is what the run read and was given, against which the
// record checks the entry for foreign input: the step's text as its owner
// wrote it, with the people and ids it names but none of the texts; every
// message the run holds (the trigger's, the steps'), which the record
// reads again to see who wrote it; for an assistant's answer the messages
// before it in its conversation, which its assistant read; and the run's
// other values, which no person wrote here (a command's text, a form's).
func (s *Service) runMaterial(a act) ([]memory.Material, error) {
	written, err := s.written(a, "text")
	if err != nil {
		return nil, err
	}
	out := []memory.Material{{Origin: memory.Origin{Kind: memory.OriginInstruction, ID: a.step.ID}, Text: written, Author: a.w.OwnerID}}
	for _, key := range slices.Sorted(maps.Keys(a.r.Data)) {
		v := a.r.Data[key]
		id, err := uuid.Parse(v)
		switch {
		case err == nil && strings.HasSuffix(key, ".message"):
			out = append(out, memory.Material{Origin: memory.Origin{Kind: memory.OriginMessage, ID: v}})
			read, err := s.readBefore(a, id)
			if err != nil {
				return nil, err
			}
			out = append(out, read...)
		case err == nil:
		case strings.HasPrefix(key, "trigger."):
			out = append(out, memory.Material{Origin: memory.Origin{Kind: memory.OriginTrigger, Name: key}, Text: v})
		default:
			out = append(out, memory.Material{Origin: memory.Origin{Kind: memory.OriginToolResult, Name: key}, Text: v})
		}
	}
	return out, nil
}

// readBefore is, for an assistant's answer, the messages its assistant
// read: those before it in its thread, or in its channel, as the owner
// reads them. Any other message, or one the owner no longer reads, adds
// nothing.
func (s *Service) readBefore(a act, id uuid.UUID) ([]memory.Material, error) {
	m, err := s.p.Chat.Message(a.owner, id)
	if refused(err) || err == nil && m.Answer.State == "" {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var page chat.Page[chat.MessageView]
	if m.ThreadRootID != (uuid.UUID{}) {
		page, err = s.p.Chat.Replies(a.owner, m.ThreadRootID, id, readBefore)
		page.Items = append(page.Items, chat.MessageView{ID: m.ThreadRootID})
	} else {
		page, err = s.p.Chat.Messages(a.owner, m.ChannelID, id, readBefore)
	}
	if refused(err) {
		return nil, nil
	}
	out := make([]memory.Material, len(page.Items))
	for i, v := range page.Items {
		out[i] = memory.Material{Origin: memory.Origin{Kind: memory.OriginMessage, ID: v.ID.String()}}
	}
	return out, err
}

// written is a step's text field as its owner wrote it: the people,
// places, entries and other ids it names filled in, every text, choice or
// message's text left out, since a person did not write those here.
func (s *Service) written(a act, field string) (string, error) {
	text, _ := a.step.Fields[field].(string)
	shown, types := s.shown(a), s.types(a.prog)
	return engine.Fill(text, func(ref string) (string, bool, error) {
		switch types[ref] {
		case definition.ValuePerson, definition.ValuePlace, definition.ValueEntry, definition.ValueNumber, definition.ValueTime, definition.ValueYesNo:
			return shown(ref)
		}
		return "", true, nil
	})
}

// entryID is the id of the entry a step proposes: fixed by the step's
// effect id, which is its message's.
func entryID(effect uuid.UUID) uuid.UUID {
	return notify.DerivedID(effect, "workflows.entry", uuid.UUID{})
}
