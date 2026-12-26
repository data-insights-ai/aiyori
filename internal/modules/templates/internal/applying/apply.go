// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying

// Applying: the preview's checks again, then each part's operation in
// order, undoing the created ones in reverse when one fails (docs/explanation/templates.md:
// the parts live in several modules, so there is no one transaction).

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
)

// undo takes back one created part; index names it when it fails.
type undo struct {
	index int
	run   func(context.Context) error
}

// Apply creates the parts of r's template as the caller and stores the
// applied template. r names the version and the skills' digests the
// preview showed (templates.ErrStale otherwise). A refused part refuses
// the whole, with nothing created; a part that fails undoes those
// created before it (templates.PartError).
func (s *Service) Apply(ctx context.Context, r Request) (Applied, error) {
	if r.Version == 0 {
		return Applied{}, fmt.Errorf("%w: templateVersion: the version the preview showed", templates.ErrInvalidInput)
	}
	pl, err := s.plan(ctx, r)
	if err != nil {
		return Applied{}, err
	}
	if r.Version != pl.Version {
		return Applied{}, templates.ErrStale
	}
	if len(pl.Problems) > 0 {
		return Applied{}, &templates.Invalid{Problems: pl.Problems}
	}
	for _, st := range pl.steps {
		if st.preview.Skill != nil && r.SkillDigests[st.part.Index] != st.preview.Skill.Digest {
			return Applied{}, templates.ErrStale
		}
		if st.preview.Refusal != nil {
			return Applied{}, &templates.PartError{Index: st.part.Index, Kind: st.part.Kind, Err: st.preview.Refusal.Err}
		}
	}
	a := Applied{
		ID: uuid.NewV7(), TemplateID: pl.def.ID, Source: templates.SourceShipped, Version: pl.def.Version, Values: storedValues(pl.def, pl.values),
		AppliedBy: pl.applierID, OwnerID: pl.ownerID, AppliedAt: s.p.Now(),
	}
	var undos []undo
	a.Parts, undos, err = s.createAll(ctx, pl)
	if err != nil {
		return Applied{}, err
	}
	if err := s.p.Store.Insert(ctx, a, a.event()); err != nil {
		return Applied{}, templates.Undone(err, s.undone(ctx, undos))
	}
	s.record(ctx, a)
	a.Uninvited = pl.guests()
	return a, nil
}

// createAll creates pl's parts in order and returns them with how to
// take them back; when one fails, those before it, and what of it was
// created, are undone.
func (s *Service) createAll(ctx context.Context, pl plan) ([]AppliedPart, []undo, error) {
	assistantID := pl.choice.ID
	return s.each(ctx, pl, false, func(_ int, st step) (AppliedPart, func(context.Context) error, error) {
		return s.create(ctx, pl, st, &assistantID)
	})
}

// each runs one on every step of pl in order and puts the id of its part
// into the steps that name it. one returns how to take back what it did,
// nil for nothing; when a step fails, all of that is taken back.
func (s *Service) each(
	ctx context.Context, pl plan, updating bool, one func(i int, st step) (AppliedPart, func(context.Context) error, error),
) ([]AppliedPart, []undo, error) {
	var parts []AppliedPart
	var undos []undo
	for i := range pl.steps {
		st := pl.steps[i] // read again each time: what is created fills the steps after it (named)
		part, back, err := one(i, st)
		if back != nil {
			undos = append(undos, undo{index: st.part.Index, run: back})
		}
		if err == nil {
			err = s.named(ctx, pl, st, part.ID)
		}
		if err != nil {
			return nil, nil, &templates.PartError{
				Index: st.part.Index, Kind: st.part.Kind, Updating: updating, Created: len(undos) > 0, Leftovers: s.undone(ctx, undos), Err: err,
			}
		}
		if as, _ := pl.def.Parts[st.part.Index]["as"].(string); part.Kind == definition.KindAgent {
			part.Direct = pl.known.Created[as]
		}
		parts = append(parts, part)
	}
	return parts, undos, nil
}

// storedValues are the values the applied row keeps: never an addresses
// parameter's addresses (docs/explanation/templates.md, "Applied templates"), of which the
// channel part keeps the invitations' ids.
func storedValues(def definition.Definition, values map[string]any) map[string]any {
	out := maps.Clone(values)
	for _, p := range def.Parameters {
		if p.Type == definition.TypeAddresses {
			delete(out, p.Name)
		}
	}
	return out
}

// create runs one part's operation as the caller, with its scope, and
// returns what it created and how to take it back; nil when it created
// nothing (an existing assistant, a membership there already). With an
// error it takes back what the part created before it failed.
func (s *Service) create(ctx context.Context, pl plan, st step, assistantID *uuid.UUID) (AppliedPart, func(context.Context) error, error) {
	part := AppliedPart{Index: st.part.Index, Kind: st.part.Kind, ChannelID: st.preview.ChannelID,
		Hash: hashOf(contentOf(st.part.Kind, st.part.Fields)), Key: definition.KeyOf(pl.def.Parts[st.part.Index])}
	switch st.part.Kind {
	case definition.KindChannel:
		return s.createChannel(ctx, pl, st, part)
	case definition.KindAgent:
		return s.createAssistant(ctx, pl, part, assistantID)
	case definition.KindMembership:
		return s.addMember(ctx, st, part, *assistantID)
	case definition.KindWorkflow:
		return s.createWorkflow(ctx, st, part, *assistantID)
	case definition.KindSkill:
		return s.createSkill(ctx, st, part, *assistantID)
	case definition.KindDataSet:
		return s.createDataSet(ctx, st, part)
	case definition.KindDocument:
		return s.createDocument(ctx, st, part)
	}
	return part, nil, fmt.Errorf("templates/applying: a part of kind %q", st.part.Kind)
}

// createAssistant creates a new assistant and sets assistantID; an
// existing one it leaves as it is.
func (s *Service) createAssistant(ctx context.Context, pl plan, part AppliedPart, assistantID *uuid.UUID) (AppliedPart, func(context.Context) error, error) {
	part.ID = *assistantID
	if part.ID != (uuid.UUID{}) {
		return part, nil, nil
	}
	actx, err := as(ctx, identity.ScopeAssistantWrite)
	if err != nil {
		return part, nil, err
	}
	created, err := s.p.Assistants.Create(actx, pl.newOne)
	if err != nil {
		return part, nil, err
	}
	*assistantID, part.ID, part.Created = created.ID, created.ID, true
	// An assistant is never deleted, only disabled (docs/explanation/templates.md,
	// "Removing"): undoing it does the same.
	return part, scoped(identity.ScopeAssistantWrite, func(ctx context.Context) error {
		_, err := s.p.Assistants.SetDisabled(ctx, created.ID, true)
		return err
	}), nil
}

// scoped is an undo that runs as the caller with scope on the context
// it is given (undone's, which outlives the request), never on the
// request's own.
func scoped(scope string, run func(context.Context) error) func(context.Context) error {
	return func(ctx context.Context) error {
		sctx, err := as(ctx, scope)
		if err != nil {
			return err
		}
		return run(sctx)
	}
}

// addMember adds the assistant to the membership's channel, unless it is
// a member already.
func (s *Service) addMember(ctx context.Context, st step, part AppliedPart, assistantID uuid.UUID) (AppliedPart, func(context.Context) error, error) {
	part.ID = st.preview.ChannelID
	if st.preview.AlreadyMember {
		return part, nil, nil
	}
	cctx, err := as(ctx, identity.ScopeChatWrite)
	if err != nil {
		return part, nil, err
	}
	// The assistant may have been added since the preview: then it was not
	// this add, and nothing is taken back.
	m, added, err := s.p.Channels.AddNewMember(cctx, part.ID, assistantID)
	if err != nil || !added {
		return part, nil, err
	}
	part.Created, part.Joined = true, &m.JoinedAt
	// One already gone is done.
	return part, scoped(identity.ScopeChatWrite, func(ctx context.Context) error {
		err := s.p.Channels.TakeBackAdd(ctx, part.ID, assistantID, *part.Joined)
		if errors.Is(err, chat.ErrNotFound) {
			return nil
		}
		return err
	}), nil
}

// createWorkflow creates the workflow, naming the assistant where the
// definition names the template's.
func (s *Service) createWorkflow(ctx context.Context, st step, part AppliedPart, assistantID uuid.UUID) (AppliedPart, func(context.Context) error, error) {
	wctx, err := as(ctx, identity.ScopeWorkflowWrite)
	if err != nil {
		return part, nil, err
	}
	fields := maps.Clone(definition.WithAssistant(st.part, assistantID.String(), s.p.Templates.Catalog()))
	fields["name"] = st.preview.Workflow.Name // as the preview showed it
	r, err := workflowRequest(st.preview.ChannelID, fields)
	if err != nil {
		return part, nil, err
	}
	w, err := s.p.Workflows.Create(wctx, r)
	if err != nil {
		return part, nil, err
	}
	part.ID, part.Created, part.Hash = w.ID, true, hashOf(contentOf(part.Kind, fields))
	return part, scoped(identity.ScopeWorkflowWrite, func(ctx context.Context) error { return s.p.Workflows.Delete(ctx, w.ID) }), nil
}

// createSkill creates the assistant's skill and approves it where the
// caller could by hand.
func (s *Service) createSkill(ctx context.Context, st step, part AppliedPart, assistantID uuid.UUID) (AppliedPart, func(context.Context) error, error) {
	sctx, err := as(ctx, identity.ScopeSkillWrite)
	if err != nil {
		return part, nil, err
	}
	skills := s.p.Assistants.SkillParts()
	id, digest, err := skills.Create(sctx, assistantID, st.files)
	if err != nil {
		return part, nil, err
	}
	part.ID, part.Created = id, true
	back := scoped(identity.ScopeSkillWrite, func(ctx context.Context) error { return skills.Delete(ctx, id) })
	if st.preview.Skill.Approves {
		if err := skills.Approve(sctx, id, digest); err != nil {
			return part, nil, errors.Join(err, back(context.WithoutCancel(ctx)))
		}
		part.Approved = true
	}
	return part, back, nil
}

// errTurnedOff is an undo that put a workflow back turned off, as its
// owner was another person.
var errTurnedOff = errors.New("templates/applying: the workflow is turned off")

// errTakenOver is an undo that put a workflow back that was not enabled,
// as the caller's now, where its owner was another person.
var errTakenOver = errors.New("templates/applying: the workflow has another owner")

// undone undoes the created parts in reverse, even when the request was
// canceled, and returns those it did not leave as they were.
func (s *Service) undone(ctx context.Context, undos []undo) templates.Leftovers {
	ctx = context.WithoutCancel(ctx)
	var left templates.Leftovers
	for _, u := range slices.Backward(undos) {
		err := u.run(ctx)
		switch {
		case errors.Is(err, errTurnedOff):
			left.TurnedOff = append(left.TurnedOff, u.index)
		case errors.Is(err, errTakenOver):
			left.TakenOver = append(left.TakenOver, u.index)
		case err != nil:
			left.UndoFailed = append(left.UndoFailed, u.index)
			s.p.Logger.LogAttrs(ctx, slog.LevelError, "undo a template's part", slog.Int("part", u.index), slog.Any("error", err))
		}
	}
	return left
}

// record audits the applying by identifiers, beside each part's own
// entry.
func (s *Service) record(ctx context.Context, a Applied) {
	p, _ := identity.PrincipalFrom(ctx)
	parts := make([]string, len(a.Parts))
	for i, part := range a.Parts {
		parts[i] = part.Kind + ":" + part.ID.String()
	}
	s.p.Audit.Record(ctx, audit.Entry{
		Action: audit.AssistantTemplateApplied, Target: "applied-assistant-templates/" + a.ID.String(),
		Actor: p.UserID, KeyID: p.KeyID, Outcome: audit.OutcomeSuccess,
		Details: map[string]string{"templateId": a.TemplateID, "version": strconv.Itoa(a.Version), "parts": strings.Join(parts, " ")},
	})
}

func itoa(i int) string { return strconv.Itoa(i) }
