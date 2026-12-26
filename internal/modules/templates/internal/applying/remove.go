// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying

// Removing an applied template (docs/explanation/templates.md, "Applied templates"): each
// part's own operation as the caller, the last created first, taking
// back only what applying created.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Outcome is what removing did to a part.
type Outcome string

// The outcomes of the contract's AppliedAssistantTemplateRemovedPart.
const (
	// Removed is a deleted skill, workflow, data set or document, or a
	// membership taken back.
	Removed Outcome = "removed"
	// Disabled is the assistant the template created.
	Disabled Outcome = "disabled"
	// Archived is a channel the template created, when the caller asked.
	Archived Outcome = "archived"
	// Gone is a part removed by hand before.
	Gone Outcome = "gone"
	// Kept is a part left as it was: a document someone changed or replied
	// to since, a data set with rows or one such a document may show, text
	// in the channel's document, an existing assistant, one kept
	// (Removal.KeepAssistant), a channel (Removal.ArchiveChannels), a membership applying did not create, or one the
	// caller did not add or that was added again since.
	Kept Outcome = "kept"
)

// RemovedPart is a part and what removing did to it.
type RemovedPart struct {
	AppliedPart
	Outcome Outcome
}

// Removal is what the caller chooses of a removal.
type Removal struct {
	// KeepAssistant leaves an assistant the template created enabled.
	KeepAssistant bool
	// ArchiveChannels archives the channels the template created: people
	// may write in them by now, so they stay unless asked.
	ArchiveChannels bool
}

// keeps reports whether part stays as it is.
func (r Removal) keeps(part AppliedPart) bool {
	switch part.Kind {
	case definition.KindAgent:
		return r.KeepAssistant
	case definition.KindChannel:
		return !r.ArchiveChannels
	}
	return false
}

// Remove removes the applied template id the caller sees (Get): skills
// and workflows it created are deleted, the membership it created is
// taken back where the caller added it, a document nobody touched since and
// an empty data set are deleted, and an assistant and a channel
// it created are disabled and archived as r says. When a part's operation fails, the
// parts removed before it stay removed, the applied template stays, and
// the answer is a templates.PartError; removing again goes on, finding
// those parts gone. Another person's own workflow, which only they may
// remove, refuses the whole before anything is removed.
func (s *Service) Remove(ctx context.Context, id uuid.UUID, r Removal) ([]RemovedPart, error) {
	a, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if a, err = s.claim(ctx, a); err != nil {
		return nil, err
	}
	out, err := s.remove(ctx, a, r)
	if err != nil {
		s.release(ctx, a, nil)
		return nil, err
	}
	s.recordRemoval(ctx, a, out)
	return out, nil
}

// remove is Remove of a, which it claimed.
func (s *Service) remove(ctx context.Context, a Applied, r Removal) ([]RemovedPart, error) {
	var assistantID uuid.UUID
	for _, part := range a.Parts {
		if part.Kind == definition.KindAgent {
			assistantID = part.ID
		}
		hidden, err := s.hidden(ctx, part)
		if err == nil && hidden {
			err = errHidden
		}
		if err != nil {
			return nil, &templates.PartError{Index: part.Index, Kind: part.Kind, Removing: true, Refused: true, Err: err}
		}
	}
	out := make([]RemovedPart, len(a.Parts))
	shown := false // a document stays, which may show the data set
	for i, part := range slices.Backward(a.Parts) {
		outcome, err := s.takeBack(ctx, part, assistantID, r, shown)
		if err != nil {
			return nil, &templates.PartError{Index: part.Index, Kind: part.Kind, Removing: true, Err: err}
		}
		out[i] = RemovedPart{AppliedPart: part, Outcome: outcome}
		shown = shown || part.Kind == definition.KindDocument && outcome == Kept
	}
	return out, s.p.Store.Delete(ctx, a.ID, a.Claimed, a.event())
}

// takeBack removes one part, which is gone only once the caller
// reads where it was.
func (s *Service) takeBack(ctx context.Context, part AppliedPart, assistantID uuid.UUID, r Removal, shown bool) (Outcome, error) {
	outcome, err := s.removePart(ctx, part, assistantID, r, shown)
	if outcome == Gone {
		err = s.stillReads(ctx, part, assistantID)
	}
	return outcome, err
}

// errHidden is a part that is there, though not for the caller.
var errHidden = fmt.Errorf("%w: it is another person's own", workflows.ErrForbidden)

// stillReads refuses to take a part that was not found for a part that is
// gone while the caller does not read its channel, does not manage the
// assistant a skill is of, or the part is another person's own workflow
// (errHidden): there it may well be, and the applied template, which alone
// knows of it, stays.
func (s *Service) stillReads(ctx context.Context, part AppliedPart, assistantID uuid.UUID) error {
	switch {
	case part.ChannelID != (uuid.UUID{}):
		cctx, err := as(ctx, identity.ScopeChatRead)
		if err != nil {
			return err
		}
		if _, err := s.p.Chat.Channel(cctx, part.ChannelID); err != nil {
			return fmt.Errorf("the part's channel: %w", err)
		}
	case part.Kind == definition.KindWorkflow: // its applier's own, or applied before its channel was kept
		there, err := s.p.Workflows.Exists(ctx, part.ID)
		if err == nil && there {
			err = errHidden
		}
		return err
	case part.Kind == definition.KindSkill:
		actx, err := as(ctx, identity.ScopeAssistantWrite)
		if err != nil {
			return err
		}
		if _, err := s.p.Assistants.Managed(actx, assistantID); err != nil {
			return fmt.Errorf("the skill's assistant: %w", err)
		}
	}
	return nil
}

// hidden reports whether part is there, though not for the caller.
func (s *Service) hidden(ctx context.Context, part AppliedPart) (bool, error) {
	if part.Kind != definition.KindWorkflow || part.ChannelID != (uuid.UUID{}) {
		return false, nil
	}
	wctx, err := as(ctx, identity.ScopeWorkflowWrite)
	if err != nil {
		return false, nil // the key's missing scope is the removal's refusal
	}
	if _, err = s.p.Workflows.Get(wctx, part.ID); !errors.Is(err, workflows.ErrNotFound) {
		return false, err
	}
	err = s.stillReads(ctx, part, uuid.UUID{})
	if errors.Is(err, errHidden) {
		return true, nil
	}
	return false, err
}

// removePart runs the part's removal as the caller with its operation's
// scope; what is not found is gone, once the caller reads where it was
// (stillReads).
func (s *Service) removePart(ctx context.Context, part AppliedPart, assistantID uuid.UUID, r Removal, shown bool) (Outcome, error) {
	if !part.Created || r.keeps(part) {
		return Kept, nil
	}
	if part.Kind == definition.KindDataSet || part.Kind == definition.KindDocument {
		return s.removeContent(ctx, part, shown)
	}
	scope, remove, done := s.remover(part, assistantID)
	if remove == nil {
		return Kept, nil
	}
	sctx, err := as(ctx, scope)
	if err != nil {
		return "", err
	}
	err = remove(sctx)
	switch {
	case err == nil:
		return done, nil
	case part.Kind == definition.KindMembership && errors.Is(err, chat.ErrForbidden):
		// Not the caller's add, or added again since: someone's
		// membership, which removing leaves.
		return Kept, nil
	case part.Kind == definition.KindChannel:
		// Chat deletes no channel: one not found is one the caller does not
		// reach, which stays.
		return "", err
	}
	if refusal, _ := refusalOf(err); refusal != nil && refusal.Code == RefusedNotFound {
		return Gone, nil
	}
	return "", err
}

// remover is the operation that removes a created part, its scope and
// what it does; nil for a part removing leaves (a membership applying
// recorded no join of).
func (s *Service) remover(part AppliedPart, assistantID uuid.UUID) (string, func(context.Context) error, Outcome) {
	switch part.Kind {
	case definition.KindSkill:
		return identity.ScopeSkillWrite, func(ctx context.Context) error { return s.p.Assistants.SkillParts().Delete(ctx, part.ID) }, Removed
	case definition.KindWorkflow:
		return identity.ScopeWorkflowWrite, func(ctx context.Context) error { return s.p.Workflows.Delete(ctx, part.ID) }, Removed
	case definition.KindMembership:
		if part.Joined == nil {
			return "", nil, Kept
		}
		return identity.ScopeChatWrite, func(ctx context.Context) error {
			return s.p.Channels.TakeBackAdd(ctx, part.ID, assistantID, *part.Joined)
		}, Removed
	case definition.KindChannel:
		return identity.ScopeChatWrite, func(ctx context.Context) error {
			archived := true
			_, err := s.p.NewChannels.UpdateChannel(ctx, part.ID, channels.ChannelChange{Archived: &archived})
			return err
		}, Archived
	case definition.KindAgent:
		return identity.ScopeAssistantWrite, func(ctx context.Context) error {
			_, err := s.p.Assistants.SetDisabled(ctx, part.ID, true)
			return err
		}, Disabled
	}
	return "", nil, Kept
}

// recordRemoval audits the removal by identifiers, beside each part's
// own entry.
func (s *Service) recordRemoval(ctx context.Context, a Applied, parts []RemovedPart) {
	p, _ := identity.PrincipalFrom(ctx)
	list := make([]string, len(parts))
	for i, part := range parts {
		list[i] = part.Kind + ":" + part.ID.String() + ":" + string(part.Outcome)
	}
	s.p.Audit.Record(ctx, audit.Entry{
		Action: audit.AssistantTemplateRemoved, Target: "applied-assistant-templates/" + a.ID.String(),
		Actor: p.UserID, KeyID: p.KeyID, Outcome: audit.OutcomeSuccess,
		Details: map[string]string{"templateId": a.TemplateID, "parts": strings.Join(list, " ")},
	})
}
