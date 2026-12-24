// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package proposing is the assistants' propose_workflow and workflow_kinds
// (module.AssistantTools): an assistant writes a workflow for the person
// who asked, who alone sees it, checks it in the builder and enables it
// (docs/explanation/workflows.md, "Proposed by an assistant").
package proposing

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

const (
	// maxKinds is how many kinds one call describes.
	maxKinds = 10
	// maxProblems is how many problems a refusal names.
	maxProblems = 40
)

// Workflows stores a draft as the person in ctx and knows the kinds.
type Workflows interface {
	Propose(ctx context.Context, r workflows.Request, by workflows.Proposed) (workflows.Workflow, error)
	Kinds() (triggers, steps []workflows.Kind)
}

// Accounts rebuilds a person as they asked.
type Accounts interface {
	PrincipalOf(ctx context.Context, userID, keyID uuid.UUID) (identity.Principal, error)
}

// Connectors lists what a run could use, as asker would find it.
type Connectors interface {
	Available(ctx context.Context, r connectors.Run, asker uuid.UUID) ([]connectors.Available, error)
}

// Source is the tools' source.
type Source struct {
	Workflows  Workflows
	Accounts   Accounts
	Connectors Connectors
	// Public is the workspace's address, for the draft's link; nil gives
	// its path alone.
	Public *url.URL
}

var _ module.AssistantTools = Source{}

// Tools implements module.AssistantTools: only in a run a person waits on,
// who may own a workflow.
func (s Source) Tools(ctx context.Context, at module.AssistantToolContext) (module.ToolOffer, error) {
	_, ok, err := s.asker(ctx, at)
	if err != nil || !ok {
		return module.ToolOffer{}, err
	}
	return module.ToolOffer{
		Tools:  []module.AssistantTool{propose, kinds},
		Groups: []module.ToolGroup{{Name: group, Does: "Setting up workflows, which start by a time or an event"}},
	}, nil
}

// asker is the person who asked the run, as they asked; false for a run
// they do not wait on, a workflow's step among them, and for a guest.
func (s Source) asker(ctx context.Context, at module.AssistantToolContext) (identity.Principal, bool, error) {
	if at.Unattended || at.PersonID == (uuid.UUID{}) || at.WorkflowID != (uuid.UUID{}) {
		return identity.Principal{}, false, nil
	}
	p, err := s.Accounts.PrincipalOf(ctx, at.PersonID, at.KeyID)
	if identity.Refused(err) {
		return p, false, nil // who may no longer sign in is offered nothing
	}
	return p, err == nil && p.Role != identity.RoleGuest, err
}

// Call implements module.AssistantTools.
func (s Source) Call(ctx context.Context, at module.AssistantToolContext, name string, raw jsontext.Value) (module.ToolResult, error) {
	if name != ProposeTool && name != KindsTool {
		return module.ToolResult{}, module.ErrUnknownTool
	}
	p, ok, err := s.asker(ctx, at)
	if err != nil {
		return module.ToolResult{}, err
	}
	if !ok {
		return module.ToolResult{}, module.ErrUnknownTool
	}
	ctx = identity.WithPrincipal(ctx, p)
	if name == KindsTool {
		return s.describe(ctx, at, raw)
	}
	return s.propose(ctx, at, raw)
}

// input is what propose_workflow takes.
type input struct {
	Name       string         `json:"name"`
	Scope      string         `json:"scope"`
	Channel    string         `json:"channel,omitempty"`
	Definition jsontext.Value `json:"definition"`
}

var errInput = &module.ToolProblem{Err: errors.New("the input is not the tool's")}

func (s Source) propose(ctx context.Context, at module.AssistantToolContext, raw jsontext.Value) (module.ToolResult, error) {
	var in input
	if err := json.Unmarshal(raw, &in); err != nil {
		return module.ToolResult{}, errInput
	}
	r := workflows.Request{Scope: workflows.Scope(in.Scope), Name: in.Name, Definition: in.Definition}
	if in.Channel != "" {
		id, err := module.ChannelInput(in.Channel)
		if err != nil {
			return module.ToolResult{}, &module.ToolProblem{Err: errors.New("channel: a channel's id")}
		}
		r.ChannelID = id
	}
	d, err := s.Workflows.Propose(ctx, r, workflows.Proposed{
		By: at.AssistantID, RunID: at.RunID, ChannelID: at.ChannelID, Material: at.Material,
	})
	if err != nil {
		return module.ToolResult{}, refusal(err)
	}
	link := "/workflows/" + d.ID.String()
	if s.Public != nil {
		link = s.Public.JoinPath("workflows", url.PathEscape(d.ID.String())).String()
	}
	text := fmt.Sprintf("Draft %q stored; it runs nothing yet. The person checks and enables it at %s, or under Activity; "+
		"otherwise it is deleted after %d days.",
		d.Name, link, workflows.DraftDays)
	if len(d.Proposal.Foreign) > 0 {
		var values []string
		for _, f := range d.Proposal.Foreign {
			values = append(values, f.Value)
		}
		text += " The draft marks these, as the person did not write them: " + strings.Join(values, " ") + ". Say where each comes from."
	}
	return module.ToolResult{Text: text}, nil
}

// refusal is what the model reads of a refused draft: every problem of its
// definition, or the module's own words for a right or a bound.
func refusal(err error) error {
	if invalid, ok := errors.AsType[*workflows.Invalid](err); ok {
		lines := []string{"nothing was stored; correct each of these and propose it again:"}
		for i, p := range invalid.Problems {
			if i == maxProblems {
				lines = append(lines, fmt.Sprintf("and %d more", len(invalid.Problems)-i))
				break
			}
			lines = append(lines, p.Path+": "+p.Message)
		}
		return &module.ToolProblem{Err: errors.New(strings.Join(lines, "\n"))}
	}
	if errors.Is(err, workflows.ErrNotFound) {
		return &module.ToolProblem{Err: errors.New("channel: no channel the person reads")}
	}
	if errors.Is(err, workflows.ErrForbidden) || errors.Is(err, workflows.ErrConflict) || errors.Is(err, workflows.ErrInvalidInput) {
		return &module.ToolProblem{Err: err}
	}
	return err
}

// described is what workflow_kinds answers.
type described struct {
	Triggers []string `json:"triggers,omitempty"`
	Steps    []string `json:"steps,omitempty"`
	Kinds    []kind   `json:"kinds,omitempty"`
	IDs      ids      `json:"ids"`
}

type kind struct {
	Kind    string         `json:"kind"`
	Role    string         `json:"role"`
	Fields  map[string]any `json:"fields"`
	Results map[string]any `json:"results"`
}

type ids struct {
	ThisConversation string      `json:"thisConversation,omitempty"`
	YourAgentID      string      `json:"yourAgentId"`
	Person           string      `json:"person"`
	Connectors       []connector `json:"connectors,omitempty"`
}

// connector is one the workflow may name, in the scopes it may name it in.
type connector struct {
	ConnectorID string   `json:"connectorId"`
	Title       string   `json:"title"`
	Scopes      []string `json:"scopes"`
}

func (s Source) describe(ctx context.Context, at module.AssistantToolContext, raw jsontext.Value) (module.ToolResult, error) {
	var in struct {
		Kinds []string `json:"kinds"`
	}
	if err := json.Unmarshal(raw, &in); err != nil || len(in.Kinds) > maxKinds {
		return module.ToolResult{}, errInput
	}
	out := described{IDs: ids{YourAgentID: at.AssistantID.String(), Person: at.PersonID.String()}}
	if at.ChannelID != (uuid.UUID{}) {
		out.IDs.ThisConversation = at.ChannelID.String()
	}
	triggers, steps := s.Workflows.Kinds()
	add := func(role string, all []workflows.Kind, names *[]string) {
		for _, k := range all {
			if len(in.Kinds) == 0 {
				*names = append(*names, k.Kind)
			} else if slices.Contains(in.Kinds, k.Kind) {
				out.Kinds = append(out.Kinds, kind{Kind: k.Kind, Role: role, Fields: k.Fields, Results: k.Results})
			}
		}
	}
	add("trigger", triggers, &out.Triggers)
	add("step", steps, &out.Steps)
	var err error
	if out.IDs.Connectors, err = s.usable(ctx, at); err != nil {
		return module.ToolResult{}, err
	}
	text, err := json.Marshal(out, json.Deterministic(true))
	return module.ToolResult{Text: string(text)}, err
}

// usable are the connectors a workflow of the conversation's channel or of
// the person's own may name.
func (s Source) usable(ctx context.Context, at module.AssistantToolContext) ([]connector, error) {
	if s.Connectors == nil {
		return nil, nil
	}
	var out []connector
	for _, in := range []struct {
		scope workflows.Scope
		run   connectors.Run
	}{
		{workflows.ScopeChannel, connectors.Run{ChannelID: at.ChannelID}},
		{workflows.ScopePerson, connectors.Run{PersonID: at.PersonID}},
	} {
		if in.scope == workflows.ScopeChannel && at.ChannelID == (uuid.UUID{}) {
			continue
		}
		list, err := s.Connectors.Available(ctx, in.run, at.PersonID)
		if err != nil {
			return nil, err
		}
		for _, a := range list {
			// One not connected is named too: whether the person connected it is
			// theirs to know, in an answer others may read. A built-in connector
			// works with a person's account alone (connectors.CheckCall).
			if a.Availability != connectors.AvailableActive && a.Availability != connectors.AvailableNotConnected ||
				a.Server.Kind == connectors.KindBuiltin && in.scope != workflows.ScopePerson {
				continue
			}
			id := a.Server.ID.String()
			if i := slices.IndexFunc(out, func(c connector) bool { return c.ConnectorID == id }); i >= 0 {
				out[i].Scopes = append(out[i].Scopes, string(in.scope))
				continue
			}
			out = append(out, connector{ConnectorID: id, Title: a.Server.Title, Scopes: []string{string(in.scope)}})
		}
	}
	return out, nil
}
