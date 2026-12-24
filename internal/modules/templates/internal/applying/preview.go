// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying

// The preview, which applying runs first: the values rendered into the
// parts and each part checked by its own operation, as the caller with
// that operation's scope, without writing anything.

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"maps"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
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
	definition.KindChannel, definition.KindAgent, definition.KindMembership, definition.KindWorkflow, definition.KindSkill,
}

// plan is a preview with what applying needs of each part.
type plan struct {
	Preview
	def    definition.Definition
	values map[string]any
	steps  []step
	// names are the new channels' names, members their members besides
	// the caller by part, created their ids by the names (`as`) the parts
	// have for them.
	names   map[string]bool
	members map[int][]uuid.UUID
	created map[string]uuid.UUID
	// assistant is the new assistant's request; zero ID in choice.
	choice    Choice
	newOne    assistant.NewAssistant
	ownerID   uuid.UUID
	applierID uuid.UUID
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

func (s *Service) plan(ctx context.Context, r Request) (plan, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return plan{}, err
	}
	d, err := s.p.Templates.Definition(ctx, r.TemplateID)
	if err != nil {
		return plan{}, err
	}
	pl := plan{
		def: d, values: r.Values, choice: r.Assistant, applierID: p.UserID,
		names: map[string]bool{}, members: map[int][]uuid.UUID{}, created: map[string]uuid.UUID{},
	}
	pl.TemplateID, pl.Version = d.ID, d.Version
	pl.Problems = append(choiceProblems(r.Assistant), valueProblems(d, r.Values)...)
	if len(pl.Problems) > 0 {
		return pl, nil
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

// render are the parts in the order applying creates them, with the
// channels created so far as the place of those that name them.
func (s *Service) render(pl plan) ([]definition.Part, []templates.Problem) {
	parts, problems := definition.RenderIn(pl.def, pl.values, pl.created, s.p.Templates.Catalog())
	slices.SortStableFunc(parts, func(a, b definition.Part) int {
		return cmp.Compare(slices.Index(kindOrder, a.Kind), slices.Index(kindOrder, b.Kind))
	})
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
	case definition.KindMembership:
		refusal, err = s.checkMembership(ctx, pl, st)
	case definition.KindWorkflow:
		refusal, err = s.checkWorkflow(ctx, pl, st)
	case definition.KindSkill:
		refusal, err = s.checkSkill(ctx, pl, st)
	}
	if err != nil || refusal == nil {
		return err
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
	if at, ok := definition.PlaceOf(pl.def, st.part.Index); ok {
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
	at, isNew := definition.PlaceOf(pl.def, st.part.Index)
	var channel uuid.UUID
	if isNew {
		st.preview.ChannelPart = &at
	} else {
		var err error
		if channel, err = channelOf(st.part); err != nil {
			return nil, err
		}
	}
	st.preview.ChannelID = channel
	fields := st.part.Fields
	if pl.choice.ID != (uuid.UUID{}) {
		fields = definition.WithAssistant(st.part, pl.choice.ID.String(), s.p.Templates.Catalog())
	}
	r, err := workflowRequest(channel, fields)
	if err != nil {
		return nil, err
	}
	st.preview.Workflow = &WorkflowPreview{Name: r.Name, Definition: r.Definition, Payers: []workflows.Payer{}}
	wctx, refused := as(ctx, identity.ScopeWorkflowWrite)
	if refused != nil {
		return refused, nil
	}
	v, refused := s.validate(wctx, r, isNew)
	if refused != nil {
		return refused, nil
	}
	st.preview.Workflow.Payers = v.Payers
	if len(v.Problems) > 0 {
		st.preview.Refusal = &Refusal{Code: RefusedInvalid, Err: &workflows.Invalid{Problems: v.Problems}}
		for _, problem := range v.Problems {
			problem.Path = "/parts/" + itoa(st.part.Index) + problem.Path
			st.preview.Refusal.Problems = append(st.preview.Refusal.Problems, problem)
		}
		return st.preview.Refusal.Err, nil
	}
	return nil, nil
}

// validate checks the workflow and the caller's right to create it, in
// the channel r names or in one applying creates.
func (s *Service) validate(ctx context.Context, r workflows.Request, inNew bool) (workflows.Validation, error) {
	if inNew {
		return s.p.Workflows.ValidateInNewChannel(ctx, r)
	}
	if err := s.p.Workflows.MayCreate(ctx, r); err != nil {
		return workflows.Validation{}, err
	}
	return s.p.Workflows.Validate(ctx, r)
}

func (s *Service) checkSkill(ctx context.Context, pl *plan, st *step) (error, error) {
	items, _ := st.part.Fields["files"].([]any)
	st.files = map[string][]byte{}
	var files []File
	for _, item := range items {
		m, _ := item.(map[string]any)
		path, _ := m["path"].(string)
		content, _ := m["content"].(string)
		st.files[path] = []byte(content)
	}
	for _, path := range slices.Sorted(maps.Keys(st.files)) {
		files = append(files, File{Path: path, Content: string(st.files[path])})
	}
	st.preview.Skill = &SkillPreview{Files: files}
	sctx, refused := as(ctx, identity.ScopeSkillWrite)
	if refused != nil {
		return refused, nil
	}
	skills := s.p.Assistants.SkillParts()
	digest, approves, refused := skills.Inspect(sctx, st.files)
	if refused != nil {
		return refused, nil
	}
	st.preview.Skill.Digest, st.preview.Skill.Approves = digest, approves
	if pl.choice.ID != (uuid.UUID{}) {
		// A new assistant's skills are managed by whoever creates it.
		return skills.MayCreate(sctx, pl.choice.ID), nil
	}
	return nil, nil
}

// as is ctx with the caller doing what scope allows: an API key without
// it is refused, as the scope's own operation would refuse it.
func as(ctx context.Context, scope string) (context.Context, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	q, err := p.Doing(scope)
	if err != nil {
		return nil, err
	}
	return identity.WithPrincipal(ctx, q), nil
}

// refusalOf is the refusal of an operation's error; an error that is no
// refusal (a store that failed) is returned as it is.
func refusalOf(err error) (*Refusal, error) {
	is := func(targets ...error) bool {
		return slices.ContainsFunc(targets, func(t error) bool { return errors.Is(err, t) })
	}
	switch {
	case is(identity.ErrForbidden, chat.ErrForbidden, workflows.ErrForbidden, assistant.ErrForbidden):
		return &Refusal{Code: RefusedForbidden, Err: err}, nil
	case is(identity.ErrNotFound, chat.ErrNotFound, workflows.ErrNotFound, assistant.ErrNotFound):
		return &Refusal{Code: RefusedNotFound, Err: err}, nil
	case is(identity.ErrConflict, chat.ErrConflict, workflows.ErrConflict, assistant.ErrConflict):
		return &Refusal{Code: RefusedConflict, Err: err}, nil
	case is(identity.ErrInvalidInput, chat.ErrInvalidInput, workflows.ErrInvalidInput, assistant.ErrInvalidInput):
		return &Refusal{Code: RefusedInvalid, Err: err}, nil
	}
	return nil, err
}

// Message is a refusal in English, by its code: the operation's own text
// may hold values, so it is not shown.
func (r Refusal) Message() string {
	switch r.Code {
	case RefusedForbidden:
		return "you may not create this part, or the API key lacks the scope of its operation"
	case RefusedNotFound:
		return "you do not reach what this part names"
	case RefusedConflict:
		return "this part is taken or at a limit"
	}
	return "this part does not hold"
}

// choiceProblems are what is wrong with the assistant's choice: an
// existing one, or owner, provider and model of a new one.
func choiceProblems(c Choice) []templates.Problem {
	existing := c.ID != (uuid.UUID{})
	described := c.Owner != "" || c.Provider != "" || c.Model != ""
	complete := c.Owner != "" && c.Provider != "" && c.Model != ""
	if existing && !described || !existing && complete {
		return nil
	}
	return []templates.Problem{workflows.NewProblem("/agent", workflows.CodeOneOf,
		workflows.Params{"values": "agentId, or owner, provider and model"})}
}

// valueProblems refuse an example where a channel or a person goes: a
// template is applied to ids of the workspace.
func valueProblems(d definition.Definition, values map[string]any) []templates.Problem {
	var out []templates.Problem
	for _, p := range d.Parameters {
		var typ string
		switch p.Type {
		case definition.TypeChannel, definition.TypeChannels:
			typ = "place"
		case definition.TypePerson, definition.TypePeople:
			typ = "person"
		default:
			continue
		}
		v := values[p.Name]
		items, list := v.([]any)
		if !list {
			items = []any{v}
		}
		for _, item := range items {
			if _, example := item.(map[string]any); example {
				out = append(out, workflows.NewProblem("/values/"+p.Name, workflows.CodeExampleValue, workflows.Params{"type": typ}))
				break
			}
		}
	}
	return out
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

// workflowRequest is createWorkflow's request of a rendered workflow
// part: enabled, as docs/explanation/templates.md has it.
func workflowRequest(channel uuid.UUID, fields map[string]any) (workflows.Request, error) {
	raw, err := json.Marshal(fields["definition"], json.Deterministic(true))
	if err != nil {
		return workflows.Request{}, err
	}
	name, _ := fields["name"].(string)
	enabled := true
	return workflows.Request{Scope: workflows.ScopeChannel, ChannelID: channel, Name: name, Enabled: &enabled, Definition: raw}, nil
}

// hashOf is the hash of a part's content as written.
func hashOf(v any) string {
	raw, err := json.Marshal(v, json.Deterministic(true))
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func ownerOf(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.UUID{}
	}
	return *id
}
