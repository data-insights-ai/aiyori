// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

// A person's side of the module. Their own workflows (docs/explanation/workflows.md, "Who
// creates, sees and runs", scope person): every member creates, reads
// and changes their own, and nobody else sees them, admins included.
// Such a workflow has no channel: it acts as its person wherever they
// may act, names each place it acts in, and its runs belong to the
// person. And their personal data (ADR 0016): the export and the erasure.

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

// ListOwn returns the caller's own workflows, oldest first, then the
// drafts of one: one page, as a person holds at most the policy's
// workflows and MaxDrafts. A key limited to
// channels gets none, as it reaches no workflow without a channel.
func (s *Service) ListOwn(ctx context.Context) ([]Workflow, error) {
	p, err := s.person(ctx)
	if err != nil {
		return nil, err
	}
	if p.Limited() {
		return []Workflow{}, nil
	}
	out, err := s.p.Store.PersonWorkflows(ctx, p.UserID)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Manageable = true
	}
	drafts, err := s.drafts(ctx, p, uuid.UUID{})
	return append(out, drafts...), err
}

// person is the caller when they are a person and no guest: only a
// member keeps workflows of their own, which act as them. An assistant
// or another service account acts for someone else, and has no personal
// side to pay; a guest owns no workflow.
func (s *Service) person(ctx context.Context) (identity.Principal, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return p, err
	}
	if p.Role == identity.RoleGuest {
		return p, fmt.Errorf("%w: a guest owns no workflow", ErrForbidden)
	}
	kinds, err := s.p.Accounts.Kinds(ctx, []uuid.UUID{p.UserID})
	if err != nil {
		return p, err
	}
	if kinds[p.UserID] != identity.KindPerson {
		return p, ErrForbidden
	}
	return p, nil
}

// readOwn is a person's workflow for its person alone, who manages it;
// anyone else, an admin too, finds none.
func readOwn(p identity.Principal, w Workflow) (Workflow, error) {
	if p.UserID != w.OwnerID || p.Limited() {
		return Workflow{}, ErrNotFound
	}
	return w, nil
}

// personProblems is what a person's workflow names wrongly: no channel and no
// label, a place on every trigger and step that acts in one, since it
// has no channel to stand in for an empty one, and no slash command,
// which is a channel's.
func personProblems(r Request, checked definition.Checked) []Problem {
	var out []Problem
	if r.ChannelID != (uuid.UUID{}) {
		out = append(out, problem("/channelId", definition.CodeScopeField, definition.Params{"scope": ScopeChannel}))
	}
	if r.LabelID != (uuid.UUID{}) {
		out = append(out, problem("/labelId", definition.CodeScopeField, definition.Params{"scope": ScopeWorkspace}))
	}
	for _, path := range checked.Unplaced {
		out = append(out, problem("/definition"+path, definition.CodePersonPlace, nil))
	}
	if definition.CommandOf(r.Definition) != "" {
		out = append(out, problem(commandPath, definition.CodePersonCommand, nil))
	}
	return out
}

// personalPayers are a person's workflow's agent steps, each paid by
// the personal side of its owner (docs/explanation/workflows.md, "Billing").
func personalPayers(c definition.Checked) []Payer {
	out := make([]Payer, 0, len(c.AgentSteps))
	for _, id := range c.AgentSteps {
		out = append(out, Payer{StepID: id, Side: SidePersonal})
	}
	return out
}

// ErrPersonWorkflowsOff is the workspace's policy turning people's own
// workflows off: none is created, written, enabled or started.
var ErrPersonWorkflowsOff = fmt.Errorf("%w: the workspace's policy turned people's own workflows off", ErrForbidden)

// personPolicy is the policy that holds for a person's own workflow once
// it lets people keep theirs.
func (s *Service) personPolicy(ctx context.Context) (Policy, error) {
	pol, err := s.ForChannel(ctx, uuid.UUID{})
	if err == nil && !pol.PersonWorkflows {
		err = ErrPersonWorkflowsOff
	}
	return pol, err
}

// PersonalData is what the module keeps of a person for their export
// (docs/adr/0016-retention-and-personal-data.md): the workflows they own,
// the drafts proposed to them, and the versions they wrote, which erasure
// unnames.
func (s *Service) PersonalData(ctx context.Context, userID uuid.UUID) (PersonalData, error) {
	owned, err := s.p.Store.OwnedBy(ctx, userID)
	if err != nil {
		return PersonalData{}, err
	}
	drafts, err := s.p.Store.DraftsOf(ctx, userID)
	if err != nil {
		return PersonalData{}, err
	}
	written, err := s.p.Store.VersionsBy(ctx, userID)
	if err != nil {
		return PersonalData{}, err
	}
	return PersonalData{Workflows: append(owned, drafts...), Versions: written}, nil
}

// ErasePerson deletes the person's own workflows with their runs and the
// drafts proposed to them, which
// go with the account (docs/explanation/workflows.md, "Identity"), pauses the channels'
// workflows they own, which are their channels' and stay, and takes the
// person's id off them and off the versions they wrote. A workflow
// without owner acts for nobody until a manager enables it again and
// becomes its owner.
func (s *Service) ErasePerson(ctx context.Context, userID uuid.UUID) error {
	// Paused first as those of a disabled account, so the channels' other
	// owners hear that a workflow waits for one of them.
	owned, err := s.p.Store.OwnedBy(ctx, userID)
	if err != nil {
		return err
	}
	for _, w := range owned {
		if w.Personal() {
			// It goes with the account, and so does what it fills.
			if s.p.DataSets != nil {
				if err := s.p.DataSets.Disconnect(ctx, w.ID); err != nil {
					return err
				}
			}
			continue
		}
		if err := s.Pause(ctx, w, ErrorOwnerLost, s.p.Now()); err != nil {
			return err
		}
	}
	paused, deleted, err := s.p.Store.ErasePerson(ctx, userID, s.p.Now(), s.p.Held)
	if err != nil {
		return err
	}
	for _, w := range paused {
		s.record(ctx, identity.Principal{}, audit.WorkflowPaused, w)
	}
	for _, w := range deleted {
		var details map[string]string
		if w.Proposal != nil {
			details = map[string]string{"draft": "true"}
		}
		s.record(ctx, identity.Principal{}, audit.WorkflowDeleted, w, details)
	}
	return nil
}

// A run's data names people: its trigger who asked, wrote, joined or owns
// the entry, a step's result who answered. An erasure takes them out, an
// export and a legal hold find the runs by them, so each is under a name
// the database finds (runs_people): the trigger's own (personIDKeys), and
// one per person for the others, whose value is the person.
const (
	// namesPrefix starts the names of the people a step's result named.
	namesPrefix = "run.names."
	// handedPrefix starts the names of the people whose data the run that
	// started this one may have handed on in its text.
	handedPrefix = "run.handed."
	// typistKey names who alone wrote the text a started run was handed.
	typistKey = "run.typist"
	// startersKey names the runs that led to this one, the last first.
	startersKey = "run.starters"
	textKey     = "trigger.text"
	optionsKey  = "trigger.options"
	// ValuesPrefix starts the names of what a person typed into a form
	// that started a run.
	ValuesPrefix = "trigger.values."
)

// WordKeys are the trigger's values that hold what the person it names
// wrote, beside a form's answers (ValuesPrefix): a command's text or the
// one a start step handed on, and a poll's options, which its counts and
// its winner repeat. Every store takes them out with the person; a trigger
// that keeps more of a person's words names them here.
var WordKeys = []string{textKey, optionsKey, "trigger.counts", "trigger.winner"}

// HoldsWords reports whether the value key is what a person wrote that
// started a run.
func HoldsWords(key string) bool {
	return slices.Contains(WordKeys, key) || strings.HasPrefix(key, ValuesPrefix)
}

// personIDKeys are the trigger's values that are a person: who asked,
// wrote, joined, or whose entry of the record it is.
var personIDKeys = []string{"trigger.person", "trigger.author", "trigger.member", "trigger.owner"}

// Names adds to a run's values the people a step's result named.
func Names(values map[string]string, people ...string) {
	for _, id := range people {
		values[namesPrefix+id] = id
	}
}

// Involves reports whether r names the person, but for its trigger: a
// step's result did, or the run that started it handed on their data.
func (r Run) Involves(person uuid.UUID) bool {
	id := person.String()
	return r.Data[namesPrefix+id] == id || r.Data[handedPrefix+id] == id
}

// NamesPerson reports whether r names the person: they started it, its
// trigger names them, or it involves them. RunsOf finds the same runs.
func (r Run) NamesPerson(person uuid.UUID) bool {
	return r.StartedBy == person || r.Involves(person) || slices.ContainsFunc(personIDKeys, func(k string) bool { return r.Data[k] == person.String() })
}

// Unnamed is r's data without the person: every value that is them, and,
// when the trigger named them or they were handed on, what a person wrote
// that started the run (HoldsWords).
func (r Run) Unnamed(person uuid.UUID) map[string]string {
	id := person.String()
	wrote := r.StartedBy == person || r.Data[handedPrefix+id] == id ||
		slices.ContainsFunc(personIDKeys, func(k string) bool { return r.Data[k] == id })
	out := maps.Clone(r.Data)
	maps.DeleteFunc(out, func(k, v string) bool {
		return v == id || wrote && HoldsWords(k)
	})
	return out
}

// HandOn is what a run that r starts with text keeps of the people r
// names, so that text is found by each of them: all of them, since text
// may quote any, and those r was handed itself. onlyTyped says text is
// made of what started r alone, so who typed that typed text too. authors
// wrote what text quotes from outside r's data.
func (r Run) HandOn(text string, onlyTyped bool, authors ...uuid.UUID) map[string]string {
	out := map[string]string{}
	if text == "" {
		return out
	}
	hand := func(id string) {
		if id != "" {
			out[handedPrefix+id] = id
		}
	}
	for _, id := range authors {
		hand(id.String())
	}
	for k, v := range r.Data {
		if strings.HasPrefix(k, namesPrefix) || strings.HasPrefix(k, handedPrefix) {
			hand(v)
		}
	}
	// A started run's trigger names who acts for the workflow that started
	// it, who is not in the text.
	if !r.StartedByRun() {
		for _, k := range personIDKeys {
			hand(r.Data[k])
		}
		if r.StartedBy != (uuid.UUID{}) {
			hand(r.StartedBy.String())
		}
	}
	if typist := r.typist(); onlyTyped && typist != "" {
		out[typistKey] = typist
	}
	return out
}

// ShownData is r's data as a manager reads it, without the names kept
// only to find whose data it is: the run that started r may have been in
// a place they do not read.
func (r Run) ShownData() map[string]string {
	out := maps.Clone(r.Data)
	maps.DeleteFunc(out, func(k, _ string) bool {
		return k == typistKey || k == startersKey || strings.HasPrefix(k, namesPrefix) || strings.HasPrefix(k, handedPrefix)
	})
	return out
}

// typist is who typed what started r, "" when nobody did or nobody knows.
func (r Run) typist() string {
	switch {
	case r.StartedByRun():
		return r.Data[typistKey]
	case r.Trigger == "command" && r.StartedBy != (uuid.UUID{}):
		return r.StartedBy.String()
	case r.Trigger == "command", r.Trigger == "form":
		return r.Data["trigger.person"]
	case r.Trigger == "message", r.Trigger == "poll":
		return r.Data["trigger.author"]
	}
	return ""
}

// Words are what a person typed that started a run: a command's text or
// the one another run handed on, a poll's options, and a form's answers by
// question.
type Words struct {
	Text, Options string
	Answers       map[string]string
}

// Typed is what the person typed that started r, or that the run before
// it handed on; nothing of what anyone else wrote.
func (r Run) Typed(person uuid.UUID) Words {
	if r.typist() != person.String() {
		return Words{}
	}
	out := Words{Text: r.Data[textKey], Options: r.Data[optionsKey]}
	for k, v := range r.Data {
		if name, ok := strings.CutPrefix(k, ValuesPrefix); ok {
			if out.Answers == nil {
				out.Answers = map[string]string{}
			}
			out.Answers[name] = v
		}
	}
	return out
}

// StartedPrefix starts the trigger key of a run another workflow's start
// step started, before the step's effect id.
const StartedPrefix = "start:"

// Lead keeps in the data of a run that r starts which runs led to it: its
// text may hold what any of them read, so who may not read that there does
// not read it here (docs/explanation/data-sets.md, "Who sees it").
func (r Run) Lead(data map[string]string) {
	data[startersKey] = strings.TrimSpace(r.ID.String() + " " + r.Data[startersKey])
}

// Starters are the runs that led to r, the last first; the policy's run
// depth bounds them. One that cannot be read is the zero id, which no run
// has.
func (r Run) Starters() []uuid.UUID {
	names := strings.Fields(r.Data[startersKey])
	out := make([]uuid.UUID, len(names))
	for i, name := range names {
		if id, err := uuid.Parse(name); err == nil {
			out[i] = id
		}
	}
	return out
}

// StartedByRun reports whether another run started r.
func (r Run) StartedByRun() bool { return strings.HasPrefix(r.TriggerKey, StartedPrefix) }

// PersonalData is what the module keeps of one person: the workflows they
// own and the versions they wrote, also of others' workflows.
type PersonalData struct {
	Workflows []Workflow
	Versions  []WrittenVersion
}

// WrittenVersion is a version a person wrote, without its definition,
// which is the channel's.
type WrittenVersion struct {
	WorkflowID uuid.UUID
	Number     int
	CreatedAt  time.Time
}
