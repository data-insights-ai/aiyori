// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying

// The update itself, under its claim (claim.go): what is new is created and what changed is written,
// in the order applying creates; a failure takes all of it back. Only then
// is what the new version no longer has removed, which nothing takes back.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
)

// Update brings the applied template id the caller sees to its template's
// version r names, which the preview showed (templates.ErrStale
// otherwise, also for an edited or a gone part named that is none by now).
// A refused part refuses the whole, with nothing written; one that fails
// undoes those written before it. A part whose removal fails stays with
// the applied template, whose version is the new one already, and updating
// again goes on from there.
func (s *Service) Update(ctx context.Context, id uuid.UUID, r UpdateRequest) (Applied, error) {
	if r.Version == 0 {
		return Applied{}, fmt.Errorf("%w: templateVersion: the version the preview showed", templates.ErrInvalidInput)
	}
	a, err := s.Get(ctx, id)
	if err != nil {
		return Applied{}, err
	}
	if a, err = s.claim(ctx, a); err != nil {
		return Applied{}, err
	}
	var undone []AppliedPart
	next, err := s.update(ctx, a, r, &undone)
	if err != nil {
		s.release(ctx, a, undone) // nothing, once the update stored the row
	}
	return next, err
}

// update is Update of a, which it claimed; undone gets what a failure left
// of the parts it had written.
func (s *Service) update(ctx context.Context, a Applied, r UpdateRequest, undone *[]AppliedPart) (Applied, error) {
	u, err := s.updatePlan(ctx, a, r)
	if err != nil {
		return Applied{}, err
	}
	if r.Version != u.Version {
		return Applied{}, templates.ErrStale
	}
	if len(u.Problems) > 0 {
		return Applied{}, &templates.Invalid{Problems: u.Problems}
	}
	if err := u.may(r); err != nil {
		return Applied{}, err
	}
	defer func() { *undone = u.undone }()
	next := u.from
	next.Version, next.Values = u.Version, storedValues(u.def, u.values)
	var undos []undo
	if next.Parts, undos, err = s.writeAll(ctx, u); err != nil {
		return Applied{}, err
	}
	u.keepDirect(next.Parts)
	for _, part := range u.left {
		part.Obsolete = true
		next.Parts = append(next.Parts, part)
	}
	if len(u.left) == 0 { // else claimed until they are removed
		next.Claimed = time.Time{}
	}
	if err := s.p.Store.Replace(ctx, u.from, next, next.event()); err != nil {
		return Applied{}, templates.Undone(err, s.undone(ctx, undos))
	}
	next, err = s.removeLeft(ctx, u, next)
	s.recordUpdate(ctx, u, next)
	next.Uninvited = u.guests()
	return next, err
}

// keepDirect keeps in the row the direct conversation of who applied the
// template when another person updates it, whose own is not theirs.
func (u *updating) keepDirect(parts []AppliedPart) {
	if u.applierID == u.from.AppliedBy {
		return
	}
	for i, c := range u.changes {
		if parts[i].Kind == definition.KindAgent && c.part != nil {
			parts[i].Direct = c.part.Direct
		}
	}
}

// may refuses an update that is not the one the preview showed, or one
// with a refused part.
func (u *updating) may(r UpdateRequest) error {
	named := func(ids []uuid.UUID, state State) error {
		for _, id := range ids {
			i := slices.IndexFunc(u.changes, func(c change) bool { return c.state == state && c.part.ID == id })
			if i < 0 {
				return templates.ErrStale
			}
			if !u.changes[i].writes {
				return fmt.Errorf("%w: restore: a channel is archived and comes back by opening it again", templates.ErrInvalidInput)
			}
		}
		return nil
	}
	if err := errors.Join(named(r.Overwrite, StateEdited), named(r.Restore, StateGone)); err != nil {
		return err
	}
	for i, st := range u.steps {
		if st.preview.Refusal != nil {
			return &templates.PartError{Index: st.part.Index, Kind: st.part.Kind, Updating: true, Err: st.preview.Refusal.Err}
		}
		if u.changes[i].writes && st.preview.Skill != nil && r.SkillDigests[st.part.Index] != st.preview.Skill.Digest {
			return templates.ErrStale
		}
	}
	return nil
}

// writeAll creates and writes u's parts in order and returns all of them,
// also those it left, with how to take back what it did; when one fails,
// that is taken back.
func (s *Service) writeAll(ctx context.Context, u *updating) ([]AppliedPart, []undo, error) {
	return s.each(ctx, u.plan, true, func(i int, st step) (AppliedPart, func(context.Context) error, error) {
		c := u.changes[i]
		switch {
		case c.writes && (c.state == StateAdded || c.state == StateGone):
			return s.create(ctx, u.plan, st, &u.choice.ID)
		case c.writes:
			return s.rewritePart(ctx, u, st, c)
		}
		part := u.kept(st, *c.part)
		if c.state == StateSame && !c.now.kept {
			part.Hash = hashOf(c.now.wanted(contentOf(part.Kind, u.fields(st))))
		}
		return part, nil, nil
	})
}

// kept is part as the new version knows it.
func (u *updating) kept(st step, part AppliedPart) AppliedPart {
	part.Index, part.Key = st.part.Index, definition.KeyOf(u.def.Parts[st.part.Index])
	if part.Kind == definition.KindWorkflow || part.Kind == definition.KindDocument {
		part.ChannelID = placeOf(st.part)
	}
	return part
}

// rewritePart writes what the new version says into the part.
func (s *Service) rewritePart(ctx context.Context, u *updating, st step, c change) (AppliedPart, func(context.Context) error, error) {
	part := u.kept(st, *c.part)
	want := c.now.wanted(contentOf(part.Kind, u.fields(st)))
	did, err := c.now.write(ctx, want)
	if err != nil {
		return part, did.back, err
	}
	if st.preview.Workflow != nil {
		want.Name = st.preview.Workflow.Name // as it was written
	}
	part.Hash = hashOf(want)
	if did.written != nil {
		part.Written = did.written
	}
	if part.Kind == definition.KindSkill {
		part.Approved = did.approved
	}
	return part, did.back, nil
}

// removeLeft removes the parts the new version does not have, the last
// created first, as removing the applied template does: a channel stays,
// and so do a document someone touched and a data set in use, which are
// the channel's from now on. One the caller may not see stays in the row.
func (s *Service) removeLeft(ctx context.Context, u *updating, a Applied) (Applied, error) {
	if len(u.left) == 0 {
		return a, nil
	}
	// A document that stays as someone changed it may show the data set.
	shown := slices.ContainsFunc(u.changes, func(c change) bool {
		return c.state == StateEdited && !c.writes && c.part.Kind == definition.KindDocument
	})
	next := a
	next.Claimed = time.Time{}
	next.Parts = slices.DeleteFunc(slices.Clone(a.Parts), func(p AppliedPart) bool { return p.Obsolete })
	var failed error
	var stay []AppliedPart
	for i, part := range slices.Backward(u.left) {
		outcome, err := s.takeBack(ctx, part, u.choice.ID, Removal{}, shown)
		if errors.Is(err, errHidden) { // for who sees it to remove, by updating again
			stay = slices.Insert(stay, 0, part)
			continue
		}
		if err != nil {
			failed = &templates.PartError{Index: part.Index, Kind: part.Kind, Updating: true, Removing: true, Err: err}
			stay = slices.Concat(u.left[:i+1], stay)
			break
		}
		shown = shown || part.Kind == definition.KindDocument && outcome == Kept
	}
	for _, part := range stay {
		part.Obsolete = true
		next.Parts = append(next.Parts, part)
	}
	// What was removed is gone also when the request was canceled since.
	return next, errors.Join(failed, s.p.Store.Replace(context.WithoutCancel(ctx), a, next, next.event()))
}

// recordUpdate audits the update by identifiers, beside each part's own
// entry.
func (s *Service) recordUpdate(ctx context.Context, u *updating, a Applied) {
	p, _ := identity.PrincipalFrom(ctx)
	var parts []string
	for i, c := range u.changes {
		if c.writes {
			parts = append(parts, a.Parts[i].Kind+":"+a.Parts[i].ID.String()+":"+string(c.state))
		}
	}
	for _, part := range u.left {
		if slices.ContainsFunc(a.Parts, func(p AppliedPart) bool { return p.Obsolete && p.ID == part.ID }) {
			continue // still there
		}
		parts = append(parts, part.Kind+":"+part.ID.String()+":"+string(StateRemoved))
	}
	s.p.Audit.Record(ctx, audit.Entry{
		Action: audit.AssistantTemplateUpdated, Target: "applied-assistant-templates/" + a.ID.String(),
		Actor: p.UserID, KeyID: p.KeyID, Outcome: audit.OutcomeSuccess,
		Details: map[string]string{"templateId": a.TemplateID, "version": strconv.Itoa(a.Version), "parts": strings.Join(parts, " ")},
	})
}
