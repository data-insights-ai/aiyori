// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

// Checking a request before it is stored: its name, its scope's place,
// its definition, what it names and what the policy allows.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

// Payer is who pays an agent step: the channel side of the run's
// channel (docs/explanation/assistants.md#who-pays, ADR 0037 "Billing"): a channel's workflow's channel,
// or for a workspace workflow each channel with LabelID, the one a run
// belongs to.
type Payer struct {
	StepID    string
	Side      string
	ChannelID uuid.UUID
	LabelID   uuid.UUID
}

// The sides that pay an agent step: the channel side of the run's
// channel, or the personal side of a person's workflow's owner.
const (
	SideChannel  = "channel"
	SidePersonal = "personal"
)

// Validation is a checked request.
type Validation struct {
	Problems []Problem
	// Places are the channels the definition names, the workflow's own
	// first.
	Places []uuid.UUID
	Payers []Payer
	// Examples are the example values where an id goes; only Validate
	// takes them.
	Examples []Example
	// Allowed is what the workspace's policy allows whoever writes a
	// workflow, with the limits as they apply in its channel.
	Allowed Allowance
}

// Example is an example value where a place (Type place), a person or an
// assistant goes, at its path in the request.
type Example struct {
	Path  string
	Type  string
	Label string
}

// Validate checks a request without storing it: every problem, the
// places and who pays each agent step. It needs the caller to read
// the channel, not to manage it.
func (s *Service) Validate(ctx context.Context, r Request) (Validation, error) {
	var v Validation
	checked := definition.Check(r.Definition)
	paid, err := s.paidSteps(ctx, checked.AgentSteps)
	if err != nil {
		return Validation{}, err
	}
	checked.AgentSteps = paid
	more, labelPayers, err := s.checkScope(ctx, r, checked)
	if err != nil {
		return Validation{}, err
	}
	v.Problems = slices.Concat(textProblems(r, checked), more)
	for _, check := range []func() ([]Problem, error){
		func() ([]Problem, error) { return s.otherCommand(ctx, r.Definition) },
		func() ([]Problem, error) { return s.checkNamed(ctx, r, checked) },
		func() ([]Problem, error) { return s.checkStarted(ctx, r, checked) },
		func() ([]Problem, error) { return s.checkTools(ctx, r, checked) },
		func() ([]Problem, error) { return s.checkURLs(ctx, r, checked) },
	} {
		more, err := check()
		if err != nil {
			return Validation{}, err
		}
		v.Problems = append(v.Problems, more...)
	}
	// A channel's workflow under its channel's limits, which checkScope
	// confirmed the caller reads; a workspace or a person's workflow under
	// the workspace's, whatever channel the request names.
	limitsOf := r.ChannelID
	if r.Scope != ScopeChannel {
		limitsOf = uuid.UUID{}
	}
	pol, err := s.ForChannel(ctx, limitsOf)
	if err != nil {
		return Validation{}, err
	}
	v.Problems = append(v.Problems, notAllowed(pol, checked)...)
	v.Allowed = Allowance{Creators: pol.Creators, StepKinds: slices.Clone(pol.StepKinds), Limits: pol.Limits}
	v.Examples = examplesOf(checked)
	if r.Scope == ScopeWorkspace {
		// Each run's channel pays: a workflow of a label names no place.
		v.Places, v.Payers = []uuid.UUID{}, labelPayers
		return v, nil
	}
	if r.Scope == ScopePerson {
		// No channel of its own: its places are those it names, and its
		// person's personal side pays.
		v.Places, v.Payers = places(uuid.UUID{}, checked), personalPayers(checked)
		return v, nil
	}
	v.Places = places(r.ChannelID, checked)
	v.Payers = payers(r.ChannelID, checked)
	return v, nil
}

// MayCreate checks, without storing anything, that the caller may create
// r as Create would, and returns the name it may have: a channel's owner
// or an admin where the policy lets them write, an admin for a workspace
// workflow. A name taken there, or by taken, is ErrNameTaken for a
// channel's or the workspace's, where a second one is rarely meant; a
// person's own gets a number after it. The definition is Validate's to
// check; an assistant template previews and applies its workflow parts
// with both (docs/explanation/templates.md).
func (s *Service) MayCreate(ctx context.Context, r Request, taken ...string) (string, error) {
	p, _, err := s.creator(ctx, r)
	if err != nil {
		return "", err
	}
	var there []Workflow
	if r.Scope == ScopePerson {
		there, err = s.p.Store.PersonWorkflows(ctx, p.UserID)
	} else {
		there, err = s.p.Store.Workflows(ctx, r.ChannelID)
	}
	if err != nil {
		return "", err
	}
	held := map[string]bool{}
	for _, name := range taken {
		held[name] = true
	}
	for _, w := range there {
		held[w.Name] = true
	}
	base := strings.TrimSpace(r.Name)
	name := Numbered(base, 1)
	for n := 2; held[name]; n++ {
		if r.Scope != ScopePerson {
			return "", ErrNameTaken
		}
		name = Numbered(base, n)
	}
	return name, nil
}

// ValidateInNewChannel checks a channel's workflow as MayCreate and
// Validate do, for a channel that does not exist yet: the caller creates
// it, and so owns it, with the workflow (a template's channel part,
// docs/explanation/templates.md). Where r names that channel it holds an
// example; the payers name no channel.
func (s *Service) ValidateInNewChannel(ctx context.Context, r Request) (Validation, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Validation{}, err
	}
	if _, err := s.mayWrite(ctx, p, uuid.UUID{}); err != nil {
		return Validation{}, err
	}
	r.Scope, r.ChannelID, r.newChannel = ScopeChannel, uuid.UUID{}, true
	return s.Validate(ctx, r)
}

// TextProblems is what is wrong with a request to store by its text alone,
// whoever sends it and whatever they may reach: it says nothing of them.
func TextProblems(r Request) []Problem {
	checked := definition.Check(r.Definition)
	v := Validation{Problems: textProblems(r, checked), Examples: examplesOf(checked)}
	return storable(v).Problems
}

// textProblems is TextProblems of what validateWorkflow takes, which may
// hold example values. A command that works in every channel is a
// workspace workflow's alone, as admins registered commands.
func textProblems(r Request, checked definition.Checked) []Problem {
	out := CheckName(r.Name)
	if checked.Everywhere && r.Scope != ScopeWorkspace {
		out = append(out, problem("/definition/trigger/everywhere", definition.CodeScopeField, definition.Params{"scope": ScopeWorkspace}))
	}
	if r.Scope == ScopePerson {
		out = append(out, personProblems(r, checked)...)
	}
	return slices.Concat(out, scopedElsewhere(r.Scope, checked), unowned(r.Scope, checked), under("/definition", checked.Problems))
}

// checkScope checks what the request's scope names: a channel's
// workflow's channel, or a workspace workflow's label (Workspaces.Check,
// which also says who pays its agent steps).
func (s *Service) checkScope(ctx context.Context, r Request, checked definition.Checked) ([]Problem, []Payer, error) {
	switch {
	case r.Scope == ScopeChannel && r.newChannel:
		return nil, nil, nil
	case r.Scope == ScopeChannel:
		more, err := s.checkChannel(ctx, r)
		return more, nil, err
	case r.Scope == ScopePerson:
		_, err := s.person(ctx)
		return nil, nil, err
	case r.Scope == ScopeWorkspace && s.p.Workspaces != nil:
		// Only admins write one, so only they check one.
		if _, err := admin(ctx); err != nil {
			return nil, nil, err
		}
		return s.p.Workspaces.Check(ctx, r, checked)
	}
	return []Problem{problem("/scope", definition.CodeScope, nil)}, nil, nil
}

// checkChannel checks a channel's workflow's channel, which the caller
// reads: neither direct nor encrypted, and no label beside it.
func (s *Service) checkChannel(ctx context.Context, r Request) ([]Problem, error) {
	var out []Problem
	if r.LabelID != (uuid.UUID{}) {
		out = append(out, problem("/labelId", definition.CodeScopeField, definition.Params{"scope": ScopeWorkspace}))
	}
	_, c, err := s.reader(ctx, r.ChannelID)
	switch {
	case err != nil:
		return nil, err
	case c.Kind == chat.KindDirect || c.Encrypted:
		out = append(out, problem("/channelId", definition.CodeChannel, nil))
	}
	return out, nil
}

func examplesOf(checked definition.Checked) []Example {
	var out []Example
	for _, e := range checked.Examples {
		out = append(out, Example{Path: "/definition" + e.Path, Type: string(e.Type), Label: e.Label})
	}
	return out
}

// storable is v with a problem for each example value: a workflow that
// is stored acts, so every target in it is an id or a reference (ADR
// 0037: examples are for validateWorkflow).
func storable(v Validation) Validation {
	for _, e := range v.Examples {
		v.Problems = append(v.Problems, problem(e.Path, definition.CodeExampleValue, definition.Params{"type": e.Type}))
	}
	return v
}

// scopedElsewhere refuses a field another scope of workflow alone may
// set (definition.Field.Only): a channel an agent step reads beside its
// place is a person's own workflow's, as the agent reads as that person
// and a channel's or the workspace's workflow would hand what one person
// reads to whoever manages it; a webhook's message under a name of its
// own is a channel's, which posts as its own account, where a person's
// would post as them under any name.
func scopedElsewhere(scope Scope, c definition.Checked) []Problem {
	var out []Problem
	for _, f := range c.Scoped {
		if Scope(f.Only) != scope {
			out = append(out, problem("/definition"+f.Path, definition.CodeScopeField, definition.Params{"scope": f.Only}))
		}
	}
	return out
}

// checkStarted checks each workflow the definition starts: one its writer
// reads where the workflow runs, whose trigger is a command, and that does
// not start r's workflow again. Two workflows changed at once may still
// form a loop; the depth of what runs cause ends it.
func (s *Service) checkStarted(ctx context.Context, r Request, c definition.Checked) ([]Problem, error) {
	var out []Problem
	for _, n := range c.Workflows {
		ok, err := s.mayStart(ctx, r, n.ID)
		if err != nil {
			return nil, err
		}
		if !ok {
			out = append(out, problem("/definition"+n.Path, definition.CodeWorkflow, nil))
			continue
		}
		loops, err := s.startsAgain(ctx, n.ID, r.WorkflowID)
		if err != nil {
			return nil, err
		}
		if loops {
			out = append(out, problem("/definition"+n.Path, definition.CodeStartsItself, nil))
		}
	}
	return out, nil
}

// mayStart reports whether a run of r could start the workflow id, as the
// caller reads it: a workspace workflow, which acts as its own account in
// every labeled channel, starts only others of the workspace.
func (s *Service) mayStart(ctx context.Context, r Request, id uuid.UUID) (bool, error) {
	var w Workflow
	var err error
	if r.Scope == ScopeChannel {
		w, _, _, err = s.AccessIn(ctx, id, r.ChannelID)
	} else {
		w, _, _, err = s.Access(ctx, id)
	}
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	everywhere, _ := definition.EverywhereOf(w.Definition)
	sameReach := w.Workspace() == (r.Scope == ScopeWorkspace) || w.Workspace() && r.Scope == ScopeChannel
	return sameReach && !everywhere && definition.TriggerKindOf(w.Definition) == "command", nil
}

// startsAgain reports whether the workflow from starts the workflow id,
// directly or through those it starts, by their current versions.
func (s *Service) startsAgain(ctx context.Context, from, id uuid.UUID) (bool, error) {
	if id == (uuid.UUID{}) {
		return false, nil // not stored yet, so nothing starts it
	}
	seen := map[uuid.UUID]bool{}
	next := []uuid.UUID{from}
	for len(next) > 0 {
		at := next[0]
		next = next[1:]
		if at == id {
			return true, nil
		}
		if seen[at] {
			continue
		}
		seen[at] = true
		w, err := s.p.Store.Workflow(ctx, at)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return false, err
		}
		next = append(next, definition.StartedBy(w.Definition)...)
	}
	return false, nil
}
