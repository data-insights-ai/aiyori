// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying

// The preview, which applying runs first: the values rendered into the
// parts and each part checked by its own operation, as the caller with
// that operation's scope, without writing anything.

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// kindOrder is the order applying creates the parts in (docs/explanation/templates.md): what
// a later part names exists before it.
var kindOrder = []string{
	definition.KindChannel, definition.KindAgent, definition.KindMembership, definition.KindDataSet,
	definition.KindWorkflow, definition.KindSkill, definition.KindDocument,
}

// plan is a preview with what applying needs of each part.
type plan struct {
	Preview
	def    definition.Definition
	source templates.Source
	values map[string]any
	steps  []step
	// names are the new channels' names, flows the workflows' by place,
	// members the channels' members besides the caller by part.
	names   map[string]bool
	flows   map[flowPlace][]string
	members map[int][]uuid.UUID
	known   definition.Known
	// sealed are the chosen channels that are end-to-end encrypted.
	sealed map[uuid.UUID]bool
	// unsent are the addresses parameters an update has no value of.
	unsent map[string]bool
	// assistant is the new assistant's request; zero ID in choice.
	choice    Choice
	newOne    assistant.NewAssistant
	ownerID   uuid.UUID
	applierID uuid.UUID
}

// flowPlace is where a workflow's name is taken: its channel, the one the
// part newIn creates, or for neither among the applier's own.
type flowPlace struct {
	channel uuid.UUID
	newIn   int
}

// step is one part to create: its preview and its rendered fields.
type step struct {
	preview *PartPreview
	part    definition.Part
	files   map[string][]byte
	// channel and labels are a channel part's request and its labels' ids.
	channel channels.NewChannel
	labels  []uuid.UUID
}

// Preview shows what applying r would create, writing nothing.
func (s *Service) Preview(ctx context.Context, r Request) (Preview, error) {
	pl, err := s.plan(ctx, r)
	return pl.Preview, err
}

// newPlan is a plan of nothing yet for d with values, whose ids it spells
// one way.
func newPlan(d definition.Definition, values map[string]any, choice Choice, applier uuid.UUID) plan {
	return plan{
		Version: d.Version, def: d, values: canonical(d, values), choice: choice, applierID: applier,
		names: map[string]bool{}, sealed: map[uuid.UUID]bool{}, members: map[int][]uuid.UUID{}, flows: map[flowPlace][]string{},
		known: definition.Known{Created: map[string]uuid.UUID{}, Channels: map[uuid.UUID]string{}},
	}
}

// newPlace is the channel part whose channel part i is in while that
// channel is not there yet.
func (pl *plan) newPlace(i int) (int, bool) {
	at, ok := definition.PlaceOf(pl.def, i)
	if !ok {
		return 0, false
	}
	as, _ := pl.def.Parts[at]["as"].(string)
	_, there := pl.known.Created[as]
	return at, !there
}

func (s *Service) plan(ctx context.Context, r Request) (plan, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return plan{}, err
	}
	d, source, err := s.p.Templates.Definition(ctx, r.TemplateID)
	if err != nil {
		return plan{}, err
	}
	pl := newPlan(d, r.Values, r.Assistant, p.UserID)
	// A written template's id is its own; the definition's is a short name.
	pl.TemplateID, pl.source = r.TemplateID, source
	pl.Problems = append(choiceProblems(r.Assistant), valueProblems(d, r.Values)...)
	if len(pl.Problems) > 0 {
		return pl, nil
	}
	if err := s.readChannels(ctx, &pl); err != nil {
		return plan{}, err
	}
	parts, problems := s.render(pl)
	for _, problem := range problems {
		problem.Path = "/values" + problem.Path
		pl.Problems = append(pl.Problems, problem)
	}
	if len(pl.Problems) > 0 {
		return pl, nil
	}
	for _, part := range parts {
		pl.Parts = append(pl.Parts, PartPreview{Index: part.Index, Kind: part.Kind})
	}
	for i, part := range parts {
		st := step{preview: &pl.Parts[i], part: part}
		if err := s.check(ctx, &pl, &st); err != nil {
			return plan{}, err
		}
		pl.steps = append(pl.steps, st)
	}
	return pl, nil
}

// render are the parts in the order applying creates them, with what is
// known so far in those that name it.
func (s *Service) render(pl plan) ([]definition.Part, []templates.Problem) {
	parts, problems := definition.RenderIn(pl.def, pl.values, pl.known, s.p.Templates.Catalog())
	slices.SortStableFunc(parts, func(a, b definition.Part) int {
		return cmp.Compare(slices.Index(kindOrder, a.Kind), slices.Index(kindOrder, b.Kind))
	})
	for _, part := range parts {
		guests, _ := pl.def.Parts[part.Index]["guests"].(string)
		if name, ok := definition.ParameterIn(guests); ok && pl.unsent[name] {
			delete(part.Fields, "guests")
		}
	}
	return parts, problems
}

// check fills a part's preview and its refusal, if its operation would
// refuse the caller.
func (s *Service) check(ctx context.Context, pl *plan, st *step) error {
	var refusal error
	var err error
	switch st.part.Kind {
	case definition.KindChannel:
		refusal, err = s.checkChannel(ctx, pl, st)
	case definition.KindAgent:
		refusal, err = s.checkAssistant(ctx, pl, st)
		if err == nil && refusal == nil {
			refusal = opensDirect(ctx, pl)
		}
	case definition.KindMembership:
		refusal, err = s.checkMembership(ctx, pl, st)
	case definition.KindWorkflow:
		refusal, err = s.checkWorkflow(ctx, pl, st)
	case definition.KindSkill:
		refusal, err = s.checkSkill(ctx, pl, st)
	case definition.KindDataSet:
		refusal, err = s.checkDataSet(ctx, pl, st)
	case definition.KindDocument:
		refusal, err = s.checkDocument(ctx, pl, st)
	}
	if err != nil || refusal == nil {
		return err
	}
	// Joining one is allowed, so a refused membership has its own reason.
	if pl.sealed[st.preview.ChannelID] && st.part.Kind != definition.KindMembership {
		st.preview.Refusal = &Refusal{Code: RefusedEncrypted, Err: refusal}
		return nil
	}
	if st.preview.Refusal != nil { // with the problems it names
		return nil
	}
	st.preview.Refusal, err = refusalOf(refusal)
	return err
}

func (s *Service) checkAssistant(ctx context.Context, pl *plan, st *step) (error, error) {
	name, _ := st.part.Fields["displayName"].(string)
	instructions, _ := st.part.Fields["instructions"].(string)
	keyed, err := s.keyed(ctx)
	if err != nil {
		return nil, err
	}
	if pl.choice.ID != (uuid.UUID{}) {
		// Using an existing assistant reads it; the membership's
		// operation decides whether the caller may bring it in.
		actx, refused := as(ctx, identity.ScopeAssistantRead)
		if refused != nil {
			st.preview.Assistant = &AssistantPreview{ID: pl.choice.ID, Keeps: true}
			return refused, nil
		}
		a, err := s.p.Assistants.Assistant(actx, pl.choice.ID)
		if err != nil {
			st.preview.Assistant = &AssistantPreview{ID: pl.choice.ID, Keeps: true}
			return err, nil
		}
		pl.ownerID = ownerOf(a.OwnerID)
		st.preview.Assistant = &AssistantPreview{
			ID: a.ID, DisplayName: a.DisplayName, Instructions: a.Instructions, Keeps: true,
			Provider: a.Provider, Model: a.Model, Keyed: keyed[a.Provider],
		}
		return nil, nil
	}
	pl.newOne = assistant.NewAssistant{
		DisplayName: name, Instructions: instructions, Owner: pl.choice.Owner, Provider: pl.choice.Provider, Model: pl.choice.Model,
	}
	if pl.choice.Owner == assistant.OwnerMe {
		pl.ownerID = pl.applierID
	}
	st.preview.Assistant = &AssistantPreview{
		DisplayName: name, Instructions: instructions, Provider: pl.choice.Provider, Model: pl.choice.Model, Keyed: keyed[pl.choice.Provider],
	}
	actx, refused := as(ctx, identity.ScopeAssistantWrite)
	if refused != nil {
		return refused, nil
	}
	return s.p.Assistants.CheckNew(actx, pl.newOne), nil
}

// keyed are the providers a key is in place for, for the caller
// (listAgentModels).
func (s *Service) keyed(ctx context.Context) (map[string]bool, error) {
	models, err := s.p.Assistants.Models(ctx, false)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, m := range models {
		out[m.Provider] = out[m.Provider] || m.Keyed
	}
	return out, nil
}

func (s *Service) checkMembership(ctx context.Context, pl *plan, st *step) (error, error) {
	if at, ok := pl.newPlace(st.part.Index); ok {
		return s.checkNewMembership(ctx, pl, st, at), nil
	}
	channel, err := channelOf(st.part)
	if err != nil {
		return nil, err
	}
	st.preview.ChannelID = channel
	cctx, refused := as(ctx, identity.ScopeChatWrite)
	if refused != nil {
		return refused, nil
	}
	already, refused := s.p.Channels.MayAddMember(cctx, channel, pl.choice.ID, pl.ownerID)
	st.preview.AlreadyMember = already
	return refused, nil
}

func (s *Service) checkWorkflow(ctx context.Context, pl *plan, st *step) (error, error) {
	own := scopeOf(st.part.Fields) == workflows.ScopePerson
	if !own {
		if _, err := placed(pl, st); err != nil {
			return nil, err
		}
	}
	fields := st.part.Fields
	if pl.choice.ID != (uuid.UUID{}) {
		fields = definition.WithAssistant(st.part, pl.choice.ID.String(), s.p.Templates.Catalog())
	}
	r, err := workflowRequest(st.preview.ChannelID, fields)
	if err != nil {
		return nil, err
	}
	st.preview.Workflow = &WorkflowPreview{Name: r.Name, Scope: r.Scope, Enabled: *r.Enabled, Definition: r.Definition, Payers: []workflows.Payer{}}
	wctx, refused := as(ctx, identity.ScopeWorkflowWrite)
	if refused != nil {
		return refused, nil
	}
	name, v, refused := s.validate(wctx, pl, st, r)
	if refused != nil {
		return refused, nil
	}
	st.preview.Workflow.Name, st.preview.Workflow.Payers = name, v.Payers
	return holds(st, v), nil
}

// holds refuses a workflow whose definition has problems, naming them.
func holds(st *step, v workflows.Validation) error {
	if len(v.Problems) == 0 {
		return nil
	}
	st.preview.Refusal = &Refusal{Code: RefusedInvalid, Err: &workflows.Invalid{Problems: v.Problems}}
	for _, problem := range v.Problems {
		problem.Path = "/parts/" + itoa(st.part.Index) + problem.Path
		st.preview.Refusal.Problems = append(st.preview.Refusal.Problems, problem)
	}
	return st.preview.Refusal.Err
}

// validate checks the workflow and the caller's right to create it, in
// the channel r names or in one applying creates, and returns the name it
// gets there: one that is taken, also by a part before it, is refused in a
// channel and numbered among the applier's own.
func (s *Service) validate(ctx context.Context, pl *plan, st *step, r workflows.Request) (string, workflows.Validation, error) {
	place := flowPlace{channel: r.ChannelID}
	if at := st.preview.ChannelPart; at != nil {
		place.newIn = *at + 1
		r.Name = workflows.Numbered(r.Name, 1)
		if slices.Contains(pl.flows[place], r.Name) {
			return "", workflows.Validation{}, workflows.ErrNameTaken
		}
		v, err := s.p.Workflows.ValidateInNewChannel(ctx, r)
		pl.flows[place] = append(pl.flows[place], r.Name)
		return r.Name, v, err
	}
	var err error
	if r.Name, err = s.p.Workflows.MayCreate(ctx, r, pl.flows[place]...); err != nil {
		return "", workflows.Validation{}, err
	}
	pl.flows[place] = append(pl.flows[place], r.Name)
	v, err := s.p.Workflows.Validate(ctx, r)
	return r.Name, v, err
}

func (s *Service) checkSkill(ctx context.Context, pl *plan, st *step) (error, error) {
	st.files = filesOf(st.part.Fields)
	st.preview.Skill = &SkillPreview{Files: sortedFiles(st.files)}
	return s.maySkill(ctx, pl, st), nil
}

// maySkill refuses the skill's files, or a caller who may not manage the
// assistant's skills, and notes their digest and whether applying them
// approves them.
func (s *Service) maySkill(ctx context.Context, pl *plan, st *step) error {
	sctx, err := as(ctx, identity.ScopeSkillWrite)
	if err != nil {
		return err
	}
	skills := s.p.Assistants.SkillParts()
	digest, approves, err := skills.Inspect(sctx, st.files)
	if err != nil {
		return err
	}
	st.preview.Skill.Digest, st.preview.Skill.Approves = digest, approves
	if pl.choice.ID != (uuid.UUID{}) {
		// A new assistant's skills are managed by whoever creates it.
		return skills.MayCreate(sctx, pl.choice.ID)
	}
	return nil
}

// channelOf is a rendered part's channel, which Render checked is an id.
func channelOf(part definition.Part) (uuid.UUID, error) {
	s, _ := part.Fields["channelId"].(string)
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.UUID{}, errors.Join(templates.ErrInvalidInput, err)
	}
	return id, nil
}

// scopeOf is a workflow part's scope: its channel's, or the applier's own.
func scopeOf(fields map[string]any) workflows.Scope {
	s, _ := fields["scope"].(string)
	return workflows.Scope(s)
}

// workflowRequest is createWorkflow's request of a rendered workflow
// part: enabled, unless it fills a data set (WorkflowPreview.Enabled).
func workflowRequest(channel uuid.UUID, fields map[string]any) (workflows.Request, error) {
	raw, err := json.Marshal(fields["definition"], json.Deterministic(true))
	if err != nil {
		return workflows.Request{}, err
	}
	name, _ := fields["name"].(string)
	enabled := !definition.Fills(fields)
	return workflows.Request{Scope: scopeOf(fields), ChannelID: channel, Name: name, Enabled: &enabled, Definition: raw}, nil
}

func ownerOf(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.UUID{}
	}
	return *id
}
