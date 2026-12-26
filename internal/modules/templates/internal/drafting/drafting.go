// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package drafting makes a template's definition from an agent and what
// works around it (docs/explanation/templates.md, "Save a setup as a
// template"): it reads each as the caller, with the scope of the operation
// that reads it, and hands it to definition.Draft, which leaves the
// workspace's ids, names and addresses out. It stores nothing.
package drafting

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Assistants read the agent and its skills.
type Assistants interface {
	Assistant(ctx context.Context, id uuid.UUID) (assistant.Assistant, error)
	SkillParts() assistant.SkillParts
}

// Workflows reads a workflow (getWorkflow).
type Workflows interface {
	Get(ctx context.Context, id uuid.UUID) (workflows.Workflow, error)
}

// DataSets reads a data set's columns (getDataSet).
type DataSets interface {
	Get(ctx context.Context, id uuid.UUID) (datasets.View, error)
}

// Documents reads a document as Markdown (getDocument).
type Documents interface {
	Written(ctx context.Context, id uuid.UUID) (channelID uuid.UUID, title, markdown string, err error)
}

// Chat reads a channel (getChannel).
type Chat interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
}

// Channels lists the channels the caller sees (listChannels), for the names a
// text may not keep.
type Channels interface {
	Directory(ctx context.Context, q channels.DirectoryQuery) (channels.DirectoryPage, error)
}

// People names the accounts, disabled ones too, for the same.
type People interface {
	Names(ctx context.Context) ([]string, error)
}

// Ports are what drafting reads.
type Ports struct {
	Catalog    definition.Catalog
	Assistants Assistants
	Workflows  Workflows
	DataSets   DataSets
	Documents  Documents
	Chat       Chat
	Channels   Channels
	People     People
	// Address is where the workspace is reached (PUBLIC_URL).
	Address string
}

// Service drafts templates.
type Service struct{ p Ports }

// NewService returns the service on p.
func NewService(p Ports) *Service { return &Service{p: p} }

// Request is what a template is drafted from, in a language of
// definition.Languages.
type Request struct {
	AssistantID uuid.UUID
	Language    string
	Workflows   []uuid.UUID
	Skills      []uuid.UUID
	Documents   []uuid.UUID
}

// draft is one draft being made.
type draft struct {
	*Service
	*definition.Draft
	assistant uuid.UUID
	caller    uuid.UUID
	// checked are the conversations read, named the data sets.
	checked, named map[string]bool
}

// Draft is a definition of the agent and everything r names. What the
// caller may not read is refused by its own operation's error; what no
// template can hold is templates.Invalid.
func (s *Service) Draft(ctx context.Context, r Request) ([]byte, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	if p.Role == identity.RoleGuest {
		return nil, templates.ErrForbidden
	}
	if !slices.Contains(definition.Languages, r.Language) {
		return nil, fmt.Errorf("%w: language", templates.ErrInvalidInput)
	}
	actx, err := templates.Doing(ctx, identity.ScopeAssistantRead)
	if err != nil {
		return nil, err
	}
	a, err := s.p.Assistants.Assistant(actx, r.AssistantID)
	if err != nil {
		return nil, err
	}
	names, err := s.names(ctx)
	if err != nil {
		return nil, err
	}
	d := &draft{
		Service: s, Draft: definition.NewDraft(s.p.Catalog, r.Language, names, a.DisplayName, a.Instructions),
		assistant: r.AssistantID, caller: p.UserID, checked: map[string]bool{}, named: map[string]bool{},
	}
	for i, id := range r.Workflows {
		if err := d.workflow(ctx, fmt.Sprintf("/workflowIds/%d", i), id); err != nil {
			return nil, err
		}
	}
	for i, id := range r.Skills {
		if err := d.skill(ctx, fmt.Sprintf("/skillIds/%d", i), id); err != nil {
			return nil, err
		}
	}
	for i, id := range r.Documents {
		if err := d.document(ctx, fmt.Sprintf("/documentIds/%d", i), id); err != nil {
			return nil, err
		}
	}
	raw, problems := d.JSON()
	if len(problems) > 0 {
		return nil, &templates.Invalid{Problems: problems}
	}
	return raw, nil
}

// names are the workspace's a draft may not keep. They are read with the
// caller's rights whatever an API key's scopes, as none of them is in the
// answer: a key that may not list them gets a draft as clean as another.
func (s *Service) names(ctx context.Context) (definition.Names, error) {
	out := definition.Names{Channels: map[string]string{}, Address: s.p.Address}
	var err error
	if out.People, err = s.p.People.Names(ctx); err != nil {
		return out, err
	}
	// The open ones last: a name two channels had is the open one's.
	for _, kind := range []channels.DirectoryType{channels.TypeArchived, channels.TypeAll} {
		if err := s.channelNames(ctx, kind, out.Channels); err != nil {
			return out, err
		}
	}
	return out, nil
}

// channelNames puts the ids of the channels of kind into byName.
func (s *Service) channelNames(ctx context.Context, kind channels.DirectoryType, byName map[string]string) error {
	q := channels.DirectoryQuery{Type: kind, Limit: channelPage}
	for {
		page, err := s.p.Channels.Directory(ctx, q)
		if err != nil {
			return err
		}
		for _, c := range page.Items {
			byName[strings.ToLower(c.Name)] = c.ID.String()
		}
		if page.Next == "" {
			return nil
		}
		q.Cursor = page.Next
	}
}

// channelPage is how many channels one page of the names holds.
const channelPage = 200

// refused is a problem of what the request names, at path.
func refused(path, reason string) error {
	return &templates.Invalid{Problems: []templates.Problem{definition.NewProblem(path, definition.CodeRefused,
		workflows.Params{"owner": "templates", "error": reason})}}
}

// workflow adds a workflow with the data sets it fills; it may name no
// other agent, as a template has one.
func (d *draft) workflow(ctx context.Context, path string, id uuid.UUID) error {
	wctx, err := templates.Doing(ctx, identity.ScopeWorkflowRead)
	if err != nil {
		return err
	}
	w, err := d.p.Workflows.Get(wctx, id)
	if err != nil {
		return err
	}
	var def map[string]any
	if err := json.Unmarshal(w.Definition, &def); err != nil {
		return fmt.Errorf("templates/drafting: the definition of workflow %s: %w", id, err)
	}
	names := definition.NamesOf(def, d.p.Catalog)
	if len(names.Problems) > 0 {
		for i := range names.Problems {
			names.Problems[i].Path = path + names.Problems[i].Path
		}
		return &templates.Invalid{Problems: names.Problems}
	}
	if slices.ContainsFunc(names.Agents, func(agent string) bool { return !strings.EqualFold(agent, d.assistant.String()) }) {
		return refused(path, "it names another agent, and a template has one")
	}
	place := ""
	if w.Scope != workflows.ScopePerson && w.ChannelID != (uuid.UUID{}) {
		place = w.ChannelID.String()
		names.Places = append(names.Places, place)
	}
	if w.Scope == workflows.ScopeWorkspace {
		return refused(path, "it runs in every channel with a label, and a template's workflow is in one")
	}
	for _, at := range names.Places {
		if err := d.conversation(ctx, path, at); err != nil {
			return err
		}
	}
	for _, set := range names.DataSets {
		if err := d.dataSet(ctx, path, set); err != nil {
			return err
		}
	}
	d.Workflow(place, w.Name, def)
	return nil
}

// conversation notes the conversation id: the caller's with the agent, or
// a channel; another direct conversation takes no agent.
func (d *draft) conversation(ctx context.Context, path, id string) error {
	if d.checked[id] {
		return nil
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return refused(path, "it names no channel")
	}
	cctx, err := templates.Doing(ctx, identity.ScopeChatRead)
	if err != nil {
		return err
	}
	c, err := d.p.Chat.Channel(cctx, parsed)
	if err != nil {
		return err
	}
	d.checked[id] = true
	if c.Kind != chat.KindDirect {
		return nil
	}
	if _, key := chat.DirectKey([]uuid.UUID{d.caller, d.assistant}); c.DirectKey != key {
		return refused(path, "it writes into a direct conversation with others")
	}
	d.Direct(id)
	return nil
}

// dataSet adds the data set id once.
func (d *draft) dataSet(ctx context.Context, path, id string) error {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return refused(path, "it names no data set")
	}
	if d.named[id] {
		return nil
	}
	sctx, err := templates.Doing(ctx, identity.ScopeDatasetsRead)
	if err != nil {
		return err
	}
	set, err := d.p.DataSets.Get(sctx, parsed)
	if err != nil {
		return err
	}
	if err := d.conversation(ctx, path, set.ChannelID.String()); err != nil {
		return err
	}
	d.named[id] = true
	d.DataSet(id, set.ChannelID.String(), datasets.New{Name: set.Name, Key: set.Key, Columns: set.Columns})
	return nil
}

// skill adds a skill's files, which are texts.
func (d *draft) skill(ctx context.Context, path string, id uuid.UUID) error {
	sctx, err := templates.Doing(ctx, identity.ScopeSkillRead)
	if err != nil {
		return err
	}
	skill, err := d.p.Assistants.SkillParts().Contents(sctx, id)
	if err != nil {
		return err
	}
	texts := make(map[string]string, len(skill.Files))
	for name, content := range skill.Files {
		if !utf8.Valid(content) {
			return refused(path, "one of its files is no text")
		}
		texts[name] = string(content)
	}
	d.Skill(texts)
	return nil
}

// document adds a document with the data sets its live blocks show; an id
// in it that is none of the caller's data sets is left out of the text.
func (d *draft) document(ctx context.Context, path string, id uuid.UUID) error {
	dctx, err := templates.Doing(ctx, identity.ScopeDocumentsRead)
	if err != nil {
		return err
	}
	channelID, title, markdown, err := d.p.Documents.Written(dctx, id)
	if err != nil {
		return err
	}
	if strings.TrimSpace(markdown) == "" {
		return refused(path, "it has no text the server reads")
	}
	if err := d.conversation(ctx, path, channelID.String()); err != nil {
		return err
	}
	for _, shown := range definition.IDsIn(markdown) {
		if err := d.dataSet(ctx, path, shown); err != nil && !errors.Is(err, datasets.ErrNotFound) {
			return err
		}
	}
	d.Document(channelID.String(), title, markdown)
	return nil
}
