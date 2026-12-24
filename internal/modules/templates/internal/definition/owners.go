// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Workflows checks a workflow part's definition as validateWorkflow does,
// without a channel; its catalog says which fields take what.
type Workflows interface {
	Kinds() (triggers, steps []workflows.Kind)
	CheckDefinition(ctx context.Context, raw []byte) ([]workflows.Problem, error)
}

// Skills checks a skill part's files against the Agent Skills format, as
// the assistant module does for an upload.
type Skills interface {
	CheckSkill(files map[string][]byte) error
}

// Owners are the modules that would create the parts.
type Owners struct {
	Workflows Workflows
	Skills    Skills
	DataSets  DataSets
	Documents Documents
}

// CheckParts checks each rendered part against the module that would
// create it: a channel's name and topic, an assistant's name and
// instructions, a workflow's definition and name, a skill's format,
// a data set and a document. A part rendered once per channel is checked
// once.
func CheckParts(ctx context.Context, parts []Part, o Owners) ([]Problem, error) {
	var out []Problem
	checked := map[int]bool{}
	for _, p := range parts {
		if checked[p.Index] {
			continue
		}
		checked[p.Index] = true
		path := itemPath("/parts", p.Index)
		switch p.Kind {
		case KindChannel:
			out = append(out, channelProblems(path, p.Fields)...)
		case KindAgent:
			out = append(out, assistantProblems(path, p.Fields)...)
		case KindWorkflow:
			problems, err := workflowProblems(ctx, path, p.Fields, o.Workflows)
			if err != nil {
				return nil, err
			}
			out = append(out, problems...)
		case KindSkill:
			if err := o.Skills.CheckSkill(skillFiles(p.Fields["files"])); err != nil {
				out = append(out, refused(path+"/files", "agent", err))
			}
		case KindDataSet, KindDocument:
			problems, err := ownerProblems(ctx, path, p, o)
			if err != nil {
				return nil, err
			}
			out = append(out, problems...)
		}
	}
	slices.SortStableFunc(out, func(a, b Problem) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
}

// assistantProblems are what identity refuses of an assistant's name and
// the assistant module of its instructions.
func assistantProblems(path string, fields map[string]any) []Problem {
	var out []Problem
	name, _ := fields["displayName"].(string)
	if _, err := identity.NormalizeName("displayName", name); err != nil {
		out = append(out, refused(path+"/displayName", "identity", err))
	}
	text, _ := fields["instructions"].(string)
	if err := assistant.CheckInstructions(text); err != nil {
		out = append(out, refused(path+"/instructions", "agent", err))
	}
	return out
}

// workflowProblems are a workflow's name and what workflows finds in its
// definition.
func workflowProblems(ctx context.Context, path string, fields map[string]any, w Workflows) ([]Problem, error) {
	name, _ := fields["name"].(string)
	out := workflows.CheckName(name)
	for i := range out {
		out[i].Path = path + out[i].Path
	}
	raw, err := json.Marshal(fields["definition"])
	if err != nil {
		return nil, err
	}
	problems, err := w.CheckDefinition(ctx, raw)
	if err != nil {
		return nil, err
	}
	for _, p := range problems {
		p.Path = path + p.Path
		out = append(out, p)
	}
	return out, nil
}

// refused is a part an owner refuses, with the owner's reason in English:
// its error is no code a client could translate.
func refused(path, owner string, err error) Problem {
	return NewProblem(path, CodeRefused, workflows.Params{"owner": owner, "error": err.Error()})
}

// refusedInput is err as a part's problem when its owner refuses what the
// part says; any other error is no answer to a definition.
func refusedInput(path, owner string, err error) ([]Problem, error) {
	switch {
	case err == nil:
		return nil, nil
	case errors.Is(err, datasets.ErrInvalidInput), errors.Is(err, documents.ErrInvalidInput):
		return []Problem{refused(path, owner, err)}, nil
	}
	return nil, err
}

// skillFiles are a skill part's files by path.
func skillFiles(v any) map[string][]byte {
	items, _ := v.([]any)
	out := make(map[string][]byte, len(items))
	for _, item := range items {
		m, _ := item.(map[string]any)
		path, _ := m["path"].(string)
		content, _ := m["content"].(string)
		out[path] = []byte(content)
	}
	return out
}
