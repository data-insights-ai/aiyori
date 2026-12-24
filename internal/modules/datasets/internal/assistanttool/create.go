// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttool

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/url"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/foreign"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
)

// CreateName is the name of the tool that creates a data set for a
// dashboard (docs/explanation/data-sets.md, "Agents build dashboards").
const CreateName = "create_data_set"

// createGroup is apart from group: the tool writes what the conversation
// holds, as the assistant, and reads nothing of the asking person's.
const createGroup = "channelDataSets"

var createTool = module.AssistantTool{
	Name: CreateName,
	Description: "Create an empty data set in this conversation's channel: a small table for numbers from elsewhere, which documents show live. " +
		"For a dashboard someone asked for: create the data set, then the document with the live blocks this tool answers (create_document), " +
		"then propose the workflow that fills it (propose_workflow), whose step dataset names it. Everyone who reads the channel sees its rows. " +
		"Give a key column where a row stands for one thing, so a new value replaces its row; without one every write adds a row, which gives a trend.",
	Schema: map[string]any{
		"type": "object",
		"properties": map[string]any{
			"name": map[string]any{"type": "string", "minLength": 1, "maxLength": datasets.MaxName, "description": "What it holds, in a few words"},
			"columns": map[string]any{
				"type": "array", "minItems": 1, "maxItems": datasets.MaxColumns,
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name": map[string]any{"type": "string", "description": "1 to 64 letters, digits, - and _"},
						"type": map[string]any{"type": "string", "enum": []string{
							string(datasets.TypeText), string(datasets.TypeNumber), string(datasets.TypeTime),
						}},
					},
					"required": []string{"name", "type"}, "additionalProperties": false,
				},
			},
			"keyColumn": map[string]any{"type": "string", "description": "The column whose value names a row"},
		},
		"required": []string{"name", "columns"}, "additionalProperties": false,
	},
	Needs: identity.ScopeDatasetsWrite, Writes: true, Inside: true, Group: createGroup,
}

// mayCreate is ctx of the run's assistant, which reaches the run's
// conversation alone, once a person waits for the answer who may create a
// data set there themselves, as may the assistant. A workflow's step makes
// none: it would make one at every run.
func (s Source) mayCreate(ctx context.Context, at module.AssistantToolContext) (context.Context, error) {
	if at.Unattended || at.WorkflowID != (uuid.UUID{}) || at.PersonID == (uuid.UUID{}) || at.ChannelID == (uuid.UUID{}) {
		return nil, datasets.ErrForbidden
	}
	person, err := s.Accounts.PrincipalOf(ctx, at.PersonID, at.KeyID)
	if err != nil {
		return nil, err
	}
	if err := s.DataSets.MayCreate(identity.WithPrincipal(ctx, person), at.ChannelID); err != nil {
		return nil, err
	}
	assistant, err := s.Accounts.PrincipalOf(ctx, at.AssistantID, uuid.UUID{})
	if err != nil {
		return nil, err
	}
	assistant.Channels = []uuid.UUID{at.ChannelID}
	as := identity.WithPrincipal(ctx, assistant)
	return as, s.DataSets.MayCreate(as, at.ChannelID)
}

// notHeld refuses a run whose answer is held for the person who asked
// (chat's Answer.HeldFor), as the documents do: it read their own data, and
// the channel reads a data set's name and columns.
func (s Source) notHeld(ctx context.Context, runID uuid.UUID) error {
	answers, _, err := s.Chat.MessagesByID(ctx, []uuid.UUID{runID})
	if err != nil {
		return err
	}
	if len(answers) != 1 || answers[0].Answer.HeldFor != (uuid.UUID{}) {
		return &module.ToolProblem{Err: errors.New("your answer is held for the person who asked, who sees it first; create nothing others read from it")}
	}
	return nil
}

// refused says the run may create no data set where it is, for good.
func refused(err error) bool {
	return errors.Is(err, datasets.ErrForbidden) || errors.Is(err, datasets.ErrConflict) || chat.Unreadable(err) ||
		errors.Is(err, chat.ErrForbidden) || errors.Is(err, chat.ErrArchived) || errors.Is(err, chat.ErrConflict) || identity.Refused(err)
}

// nextSteps is how a dashboard goes on from an empty data set.
const nextSteps = "It is empty, and a live block says so until something fills it. For a dashboard: put the live blocks you need into a document " +
	"with create_document, each alone in its paragraph, and propose the workflow that fills it with propose_workflow, by a step " +
	"of the kind dataset with this dataSetId as dataSet and a value for each column under cells."

// created is what the model reads of a new data set: its id for the
// workflow's step, and its live blocks as a document takes them.
type created struct {
	ID         uuid.UUID         `json:"dataSetId"`
	LiveBlocks map[string]string `json:"liveBlocks"`
	Note       string            `json:"note"`
}

func (s Source) create(ctx context.Context, at module.AssistantToolContext, input jsontext.Value) (module.ToolResult, error) {
	var in struct {
		Name      string            `json:"name"`
		Columns   []datasets.Column `json:"columns"`
		KeyColumn string            `json:"keyColumn"`
	}
	if err := json.Unmarshal(input, &in, json.RejectUnknownMembers(true)); err != nil {
		return module.ToolResult{}, &module.ToolProblem{Err: errors.New("the input does not fit the tool's schema")}
	}
	// Its name stands wherever it is shown, with no mark of what the run read.
	if len(foreign.Values(in.Name)) > 0 {
		return module.ToolResult{}, &module.ToolProblem{Err: errors.New("name: no URL and no mention")}
	}
	as, err := s.mayCreate(ctx, at)
	if refused(err) {
		return module.ToolResult{}, &module.ToolProblem{Err: errors.New("no data set can be created in this conversation")}
	}
	if err != nil {
		return module.ToolResult{}, err
	}
	if err := s.notHeld(as, at.RunID); err != nil {
		return module.ToolResult{}, err
	}
	d, err := s.DataSets.Create(as, at.ChannelID, datasets.New{
		Name: in.Name, Columns: in.Columns, Key: in.KeyColumn, Audience: datasets.AudienceChannel,
		Asked: datasets.Asked{RunID: at.RunID, PersonID: at.PersonID},
	})
	switch {
	case errors.Is(err, datasets.ErrInvalidInput), errors.Is(err, datasets.ErrConflict):
		return module.ToolResult{}, &module.ToolProblem{Err: err}
	case err != nil:
		return module.ToolResult{}, explained(err)
	}
	text, err := json.Marshal(created{
		ID: d.ID, LiveBlocks: liveBlocks(d.DataSet),
		Note: nextSteps,
	}, json.Deterministic(true))
	return module.ToolResult{Text: string(text)}, err
}

// liveBlocks are the live blocks data (datasets.LiveBlock) that d's columns
// can fill, by how they show it.
func liveBlocks(d datasets.DataSet) map[string]string {
	link := func(as, column string) string {
		query := url.Values{"dataSetId": {d.ID.String()}, "as": {as}}
		if column != "" {
			query.Set("columns", column)
		}
		return "[data set](<aiyori:live/" + datasets.LiveBlock().Kind + "?" + query.Encode() + ">)"
	}
	out := map[string]string{"table": link("table", "")}
	for _, c := range d.Columns {
		if c.Type != datasets.TypeNumber {
			continue
		}
		for _, as := range []string{"number", "line", "bar"} {
			out[as+" of "+c.Name] = link(as, c.Name)
		}
	}
	return out
}
