// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying

// Updating an applied template to its template's version now
// (docs/explanation/templates.md, "Applied templates"): what the preview
// shows of each part. Nothing updates by itself, and what people changed
// stays unless the caller names it.

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
)

// State is what an update finds of a part.
type State string

// The states of the contract's AppliedAgentTemplateUpdatePart.
const (
	// StateSame is a part the new version writes as it is now, and one that
	// is not the template's to write: an existing assistant and text in the
	// channel's document.
	StateSame State = "same"
	// StateChanged is one as applying wrote it that the new version writes
	// otherwise.
	StateChanged State = "changed"
	// StateEdited is one someone changed since.
	StateEdited State = "edited"
	StateAdded  State = "added"
	// StateRemoved is one the new version does not have.
	StateRemoved State = "removed"
	// StateGone is one someone removed.
	StateGone State = "gone"
	// StateHidden is one the caller may not see, another person's own
	// workflow: it stays in the applied template as it is, for them.
	StateHidden State = "hidden"
)

// UpdateRequest is what an applied template is updated with: the version
// and the skills' digests the preview showed, values for the parameters it
// has none of, and by the ids of what they created the edited parts to
// overwrite and the gone ones to create again.
type UpdateRequest struct {
	Version            int
	Values             map[string]any
	Overwrite, Restore []uuid.UUID
	SkillDigests       map[int]string
}

// UpdatePreview is what an update would do, part by part; with Problems in
// the values it has no parts.
type UpdatePreview struct {
	Applied Applied
	Version int
	// Problems are the values'.
	Problems []templates.Problem
	Parts    []UpdatePart
}

// Applicable reports whether the update would go ahead.
func (p UpdatePreview) Applicable() bool {
	return len(p.Problems) == 0 && !slices.ContainsFunc(p.Parts, func(part UpdatePart) bool { return part.Refusal != nil })
}

// UpdatePart is one part as the update would leave it: PartPreview is the
// new version's, of a removed one only its index in the version applied
// and its kind.
type UpdatePart struct {
	PartPreview
	// ID is what the part created or used; zero for an added one.
	ID    uuid.UUID
	State State
	// Writes says the update writes, creates or removes it.
	Writes bool
	// Now is what a changed or an edited part says now.
	Now *Content
}

// change is what an update does to the step beside it.
type change struct {
	state  State
	writes bool
	// part is what was applied; nil for an added part.
	part *AppliedPart
	now  live
}

// updating is an update's plan: the new version's, whose changes are
// beside its steps, and the parts it has no more.
type updating struct {
	plan
	from    Applied
	changes []change
	left    []AppliedPart
	// undone are parts as the row is to keep them once an update that
	// failed was undone (restored).
	undone  []AppliedPart
	catalog definition.Catalog
}

// PreviewUpdate shows what updating the applied template id would do,
// writing nothing.
func (s *Service) PreviewUpdate(ctx context.Context, id uuid.UUID, r UpdateRequest) (UpdatePreview, error) {
	a, err := s.Get(ctx, id)
	if err != nil {
		return UpdatePreview{}, err
	}
	u, err := s.updatePlan(ctx, a, r)
	if err != nil {
		return UpdatePreview{}, err
	}
	out := UpdatePreview{Applied: u.from, Version: u.Version, Problems: u.Problems}
	for i, c := range u.changes {
		part := UpdatePart{PartPreview: *u.steps[i].preview, State: c.state, Writes: c.writes}
		if c.part != nil {
			part.ID = c.part.ID
		}
		if c.state == StateChanged || c.state == StateEdited {
			part.Now = &c.now.content
		}
		out.Parts = append(out.Parts, part)
	}
	for _, part := range u.left {
		state := StateRemoved
		if hidden, err := s.hidden(ctx, part); err != nil {
			return UpdatePreview{}, err
		} else if hidden {
			state = StateHidden
		}
		out.Parts = append(out.Parts, UpdatePart{
			Index: part.Index, Kind: part.Kind, ChannelID: part.ChannelID, ID: part.ID, State: state, Writes: part.Created && state == StateRemoved,
		})
	}
	return out, nil
}

// updatePlan compares a with its template now, writing nothing.
func (s *Service) updatePlan(ctx context.Context, a Applied, r UpdateRequest) (*updating, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	d, _, err := s.p.Templates.Definition(ctx, a.TemplateID)
	if err != nil {
		return nil, err
	}
	values, unsent, err := updateValues(d, a.Values, r.Values)
	if err != nil {
		return nil, err
	}
	u := &updating{plan: newPlan(d, values, Choice{}, p.UserID), from: a, catalog: s.p.Templates.Catalog()}
	u.TemplateID, u.unsent, u.ownerID = a.TemplateID, unsent, a.OwnerID
	if u.Problems = valueProblems(d, values); len(u.Problems) > 0 {
		return u, nil
	}
	if err := s.readChannels(ctx, &u.plan); err != nil {
		return nil, err
	}
	groups := pairs(d, a.Parts)
	if err := s.nameApplied(ctx, u, groups); err != nil {
		return nil, err
	}
	parts, problems := s.render(u.plan)
	for _, problem := range problems {
		problem.Path = "/values" + problem.Path
		u.Problems = append(u.Problems, problem)
	}
	if len(u.Problems) > 0 {
		return u, nil
	}
	return u, s.compareAll(ctx, u, parts, groups, r)
}

// compareAll makes a step of each rendered part beside what the update
// does to it, and notes what the new version does not have.
func (s *Service) compareAll(ctx context.Context, u *updating, parts []definition.Part, groups map[int][]int, r UpdateRequest) error {
	u.Parts, u.steps, u.changes = make([]PartPreview, len(parts)), make([]step, len(parts)), make([]change, len(parts))
	for i, part := range parts {
		u.Parts[i] = PartPreview{Index: part.Index, Kind: part.Kind}
		u.steps[i] = step{preview: &u.Parts[i], part: part}
		group := groups[part.Index]
		u.changes[i].part = placedIn(u.steps[i], u.from.Parts, &group)
		groups[part.Index] = group
	}
	for i := range u.steps {
		if err := s.compare(ctx, u, i, r); err != nil {
			return err
		}
	}
	u.left = slices.DeleteFunc(slices.Clone(u.from.Parts), func(part AppliedPart) bool {
		return !part.Obsolete && slices.ContainsFunc(u.changes, func(c change) bool {
			return c.part != nil && c.part.Index == part.Index && c.part.Kind == part.Kind && c.part.ID == part.ID
		})
	})
	return nil
}

// nameApplied notes the template's assistant and the ids of what the
// applied parts created by the names the new version has for them.
func (s *Service) nameApplied(ctx context.Context, u *updating, groups map[int][]int) error {
	for at, m := range u.def.Parts {
		if len(groups[at]) == 0 {
			continue
		}
		part := u.from.Parts[groups[at][0]]
		as, _ := m["as"].(string)
		id := part.ID
		if part.Kind == definition.KindAgent {
			u.choice.ID = part.ID
			var err error
			if id, err = s.direct(ctx, u, part, as); err != nil {
				return err
			}
		}
		if as != "" && id != (uuid.UUID{}) {
			u.known.Created[as] = id
		}
	}
	return nil
}

// compare finds the state of step i and what the update does to it. One
// that needs the direct conversation is refused to a caller who may not
// open it: what names it cannot be told from what is there either.
func (s *Service) compare(ctx context.Context, u *updating, i int, r UpdateRequest) error {
	st, c := &u.steps[i], &u.changes[i]
	unopened := opensNamed(ctx, u, st)
	if c.part == nil {
		c.state, c.writes = StateAdded, true
		if err := s.check(ctx, &u.plan, st); err != nil {
			return err
		}
		return refuse(st, unopened)
	}
	var err error
	c.now, err = s.live(ctx, u, st, *c.part)
	if err == nil {
		err = unopened
	}
	if err != nil {
		return s.missing(ctx, u, i, r, err)
	}
	fields := u.fields(*st)
	want := c.now.wanted(contentOf(st.part.Kind, fields))
	wrote, same := writtenAs(c.part.Hash, st.part.Kind, c.now.content, fields), hashOf(c.now.content) == hashOf(want)
	if since := c.now.since; since != nil {
		// A document's Markdown reads otherwise than what was written: its
		// owner says whether anybody touched it.
		wrote = since.Untouched
		same = wrote && (c.part.Hash == hashOf(want) || c.part.Hash == hashOf(fields))
	}
	switch {
	case c.now.kept || same:
		c.state = StateSame
	case wrote:
		c.state, c.writes = StateChanged, true
	default:
		c.state, c.writes = StateEdited, slices.Contains(r.Overwrite, c.part.ID)
	}
	c.now.show(want)
	var refused error
	if c.writes && c.now.refuses != nil {
		refused = c.now.refuses(want)
	}
	if st.part.Kind == definition.KindAgent {
		refused = cmp.Or(opensDirect(ctx, &u.plan), refused)
	}
	return refuse(st, refused)
}

// refuse notes refusal at st's preview; an error that is none is returned.
func refuse(st *step, refusal error) error {
	if refusal == nil || st.preview.Refusal != nil { // with the problems it names
		return nil
	}
	var err error
	st.preview.Refusal, err = refusalOf(refusal)
	return err
}

// missing is step i whose part could not be read: gone, once the caller
// reads where it was (stillReads), hidden from them, or refused. A gone part the caller
// restores is created anew, and those that name it name the new one.
func (s *Service) missing(ctx context.Context, u *updating, i int, r UpdateRequest, cause error) error {
	st, c := &u.steps[i], &u.changes[i]
	c.state = StateGone
	if !errors.Is(cause, errGone) {
		refusal, err := refusalOf(cause)
		if err != nil {
			return err
		}
		if st.part.Kind == definition.KindChannel || refusal.Code != RefusedNotFound {
			st.preview.Refusal = refusal
			return nil
		}
		switch unread := s.stillReads(ctx, *c.part, u.choice.ID); {
		case errors.Is(unread, errHidden):
			c.state = StateHidden
		case unread != nil:
			return refuse(st, unread)
		}
	}
	// A channel is archived, not deleted: whoever wants it back opens it.
	c.writes = c.state == StateGone && st.part.Kind != definition.KindChannel && slices.Contains(r.Restore, c.part.ID)
	if c.writes {
		as, _ := u.def.Parts[st.part.Index]["as"].(string)
		if _, named := u.known.Created[as]; named {
			delete(u.known.Created, as)
			if err := s.again(u.plan); err != nil {
				return err
			}
		}
	}
	if err := s.check(ctx, &u.plan, st); err != nil {
		return err
	}
	if c.writes {
		return refuse(st, opensNamed(ctx, u, st))
	}
	st.preview.Refusal = nil
	if room := st.preview.Channel; room != nil {
		room.Guests = []string{} // nobody is asked to invite into it
	}
	return nil
}

// fields are st's rendered fields with the template's assistant in them.
func (u *updating) fields(st step) map[string]any {
	return definition.WithAssistant(st.part, u.choice.ID.String(), u.catalog)
}
