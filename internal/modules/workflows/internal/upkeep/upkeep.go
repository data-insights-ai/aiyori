// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package upkeep is a channel's upkeep as its built-in workflow
// (docs/explanation/documents-and-polls.md, "Upkeep"): it says which
// assistant keeps the channel's record and document and when, and reads
// the digest its last run wrote. The assistant module does the work
// (module.Upkeep); the workflow's runs, history, cost, pause and limits
// are any workflow's.
package upkeep

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/names"
)

// name is the built-in workflow's name, numbered where the channel has a
// workflow of it; the web app shows it in the reader's language.
const name = "Channel upkeep"

// maxNames is how many numbered names are tried.
const maxNames = 100

// instruction is the agent step's text. The engine runs the upkeep and
// never reads it; the release before 0.6.0 would, and then summarizes.
const instruction = "Summarize what happened in this channel since your last summary, in at most five short lines."

// Settings are what a channel's owners choose; a zero number leaves the
// trigger's default.
type Settings struct {
	ChannelID      uuid.UUID
	AgentID        uuid.UUID
	QuietMinutes   int
	MinMessages    int
	MaxWaitMinutes int
}

// Workflows keep the built-in workflow; *workflows.Service is one, which
// checks the caller.
type Workflows interface {
	List(ctx context.Context, channelID uuid.UUID) ([]workflows.Workflow, error)
	Create(ctx context.Context, r workflows.Request) (workflows.Workflow, error)
	Update(ctx context.Context, id uuid.UUID, ch workflows.Change) (workflows.Workflow, error)
}

// Digests read what the upkeep's assistant wrote, for a caller who reads
// the channel.
type Digests interface {
	ChannelDigest(ctx context.Context, assistantID, channelID uuid.UUID) (module.ChannelDigest, bool, error)
}

// Service sets a channel's upkeep and reads its digest.
type Service struct {
	workflows Workflows
	digests   Digests
}

// New returns the service on its ports.
func New(w Workflows, d Digests) *Service { return &Service{workflows: w, digests: d} }

// Set switches the channel's upkeep on as in says, for a caller who may
// write the channel's workflows: it creates the built-in workflow, or
// writes its next version and enables it. The caller becomes its owner.
func (s *Service) Set(ctx context.Context, in Settings) (workflows.Workflow, error) {
	def, err := definitionOf(in)
	if err != nil {
		return workflows.Workflow{}, err
	}
	for n := 1; ; n++ {
		w, found, err := s.of(ctx, in.ChannelID)
		if err != nil {
			return workflows.Workflow{}, err
		}
		if found {
			w, err = s.workflows.Update(ctx, w.ID, workflows.Change{Version: w.Version, Enabled: new(true), Definition: def, BuiltIn: true})
			return w, fields(err)
		}
		w, err = s.workflows.Create(ctx, workflows.Request{
			Scope: workflows.ScopeChannel, ChannelID: in.ChannelID, Name: names.Numbered(name, n), Definition: def, BuiltIn: workflows.BuiltInUpkeep,
		})
		// Taken by another workflow, or by the upkeep someone switched on at
		// the same moment, which the next look finds.
		taken := errors.Is(err, workflows.ErrNameTaken) || errors.Is(err, workflows.ErrBuiltInTaken)
		if !taken || n == maxNames {
			return w, fields(err)
		}
	}
}

// of is the channel's upkeep, for a caller who reads the channel.
func (s *Service) of(ctx context.Context, channelID uuid.UUID) (workflows.Workflow, bool, error) {
	list, err := s.workflows.List(ctx, channelID)
	i := slices.IndexFunc(list, func(w workflows.Workflow) bool { return w.BuiltIn == workflows.BuiltInUpkeep })
	if err != nil || i < 0 {
		return workflows.Workflow{}, false, err
	}
	return list[i], true, nil
}

// Digest is what the channel's upkeep wrote last, with its assistant, zero
// without an upkeep, for a caller who reads the channel; false for none.
// It tells what messages said, so a key needs chat's read scope too.
func (s *Service) Digest(ctx context.Context, channelID uuid.UUID) (module.ChannelDigest, uuid.UUID, bool, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return module.ChannelDigest{}, uuid.UUID{}, false, err
	}
	if !p.Allows(identity.ScopeChatRead) {
		return module.ChannelDigest{}, uuid.UUID{}, false, fmt.Errorf("%w: a digest needs %s too", workflows.ErrForbidden, identity.ScopeChatRead)
	}
	w, found, err := s.of(ctx, channelID)
	if err != nil || !found {
		return module.ChannelDigest{}, uuid.UUID{}, false, err
	}
	agent, err := agentOf(w.Definition)
	if err != nil {
		return module.ChannelDigest{}, uuid.UUID{}, false, err
	}
	d, found, err := s.digests.ChannelDigest(ctx, agent, channelID)
	return d, agent, found, err
}

// definitionOf is the built-in definition with the owners' choices.
func definitionOf(in Settings) ([]byte, error) {
	trigger := map[string]any{"kind": "quiet"}
	for field, n := range map[string]int{"quietMinutes": in.QuietMinutes, "minMessages": in.MinMessages, "maxWaitMinutes": in.MaxWaitMinutes} {
		if n != 0 {
			trigger[field] = n
		}
	}
	return json.Marshal(map[string]any{
		"trigger": trigger,
		"steps":   []any{map[string]any{"id": "upkeep", "kind": "agent", "agentId": in.AgentID.String(), "instruction": instruction}},
	}, json.Deterministic(true))
}

// agentOf is the assistant a stored definition names.
func agentOf(def []byte) (uuid.UUID, error) {
	var d struct {
		Steps []struct {
			AgentID uuid.UUID `json:"agentId"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(def, &d); err != nil {
		return uuid.UUID{}, err
	}
	if len(d.Steps) == 0 {
		return uuid.UUID{}, errors.New("workflows/upkeep: the stored definition has no step")
	}
	return d.Steps[0].AgentID, nil
}

// fields names the problems of the definition by the fields of the
// request, which knows no definition.
func fields(err error) error {
	invalid, ok := errors.AsType[*workflows.Invalid](err)
	if !ok {
		return err
	}
	out := slices.Clone(invalid.Problems)
	for i, p := range out {
		for _, prefix := range []string{"/definition/trigger", "/definition/steps/0"} {
			if path, under := strings.CutPrefix(p.Path, prefix); under && path != "" {
				out[i].Path = path
			}
		}
	}
	return &workflows.Invalid{Problems: out}
}
