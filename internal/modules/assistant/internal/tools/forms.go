// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"

	"github.com/data-insights-ai/aiyori/internal/identity"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Buttons and forms in an answer: the tool show_form, and a connector's
// form in A2UI, both checked against chat's catalog and shown on the
// run's open answer. The first answer wakes the assistant in the thread
// (wakes.WakeAnswer), and the woken run reads the answer as material.

// showFormTool shows buttons and a form in the run's answer.
const showFormTool = "show_form"

// formInput is what show_form takes.
type formInput struct {
	UI jsontext.Value `json:"ui"`
}

// formSchema describes the catalog to the model; ParseUI holds it.
var formSchema = ObjectSchema(map[string]any{
	"ui": map[string]any{
		"type": "object",
		"description": "A2UI components as a flat list, the one with id \"root\" on top: " +
			"Column and Row (children: ids), Text (text, variant body|caption|heading), " +
			"Divider, Table (columns, rows), Button (label, action, variant primary|secondary|danger), TextField (label, name, multiline, required, maxLength), " +
			"CheckBox (label, name), ChoicePicker (label, name, options [{value,label}], multiple, required). Plain text only; 1 to 10 Buttons.",
		"properties": map[string]any{
			"components": map[string]any{"type": "array", "minItems": 1, "maxItems": 60, "items": map[string]any{"type": "object"}},
		},
		"required": []string{"components"},
	},
}, "ui")

// formTool is show_form for j: only an answer someone asked for, which a
// run woken by the answer can continue.
func (a *Kit) formTool(j chat.AnswerJob) (Tool, bool) {
	if j.Asked != chat.AskedByMention && j.Asked != chat.AskedByDirect {
		return Tool{}, false
	}
	return Tool{
		Needs: identity.ScopeChatWrite,
		Spec: runs.ToolSpec{
			Name: showFormTool,
			Description: "Show buttons and a form in your answer for the person who asked you to answer; only they can. " +
				"Their answer closes it and wakes you in this thread with what they chose; end your answer after showing it.",
			Schema: formSchema,
		},
		Writes: true,
		Prepare: func(_ context.Context, c *runs.ToolCall) (ToolArgs, error) {
			n, err := parseForm(c.Input)
			if err != nil {
				return ToolArgs{}, err
			}
			return ToolArgs{form: &n, Targets: []string{"messages/" + j.ReplyID.String()}}, nil
		},
		Run: func(ctx context.Context, p ToolArgs) (ToolOutput, error) {
			if err := a.show(ctx, j, *p.form); err != nil {
				return ToolOutput{}, err
			}
			return Plain("The form is shown in your answer."), nil
		},
	}, true
}

// parseForm reads show_form's input; what the catalog refuses goes back
// to the model in chat's words.
func parseForm(input map[string]any) (chat.NewInteraction, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return chat.NewInteraction{}, ErrToolInput
	}
	var in formInput
	if json.Unmarshal(raw, &in, json.RejectUnknownMembers(true)) != nil || len(in.UI) == 0 {
		return chat.NewInteraction{}, ErrToolInput
	}
	ui, err := rich.ParseUI(in.UI)
	if err != nil {
		return chat.NewInteraction{}, refusal{text: "The form is refused: " + err.Error()}
	}
	return chat.NewInteraction{UI: ui}, nil
}

// show puts n on j's answer, so an answer to it wakes the assistant as j
// was asked and for whom.
func (a *Kit) show(ctx context.Context, j chat.AnswerJob, n chat.NewInteraction) error {
	err := a.Chat.ShowInteraction(ctx, j.ReplyID, n, chat.InteractionWake{Asked: j.Asked, For: j.RequestedBy, KeyID: j.KeyID})
	if errors.Is(err, chat.ErrInvalidInput) {
		return refusal{text: "The form is refused: " + err.Error()}
	}
	if errors.Is(err, chat.ErrAnswerHeld) {
		return refusal{text: "No form here: your answer is held for the person who asked, who sees it first, as it used their own data."}
	}
	return err
}

// Shower shows a connector's A2UI form on j's answer and says what
// became of it, for the model; nil where no answer can show one.
func (a *Kit) Shower(j chat.AnswerJob) func(ctx context.Context, ui []byte) string {
	if _, ok := a.formTool(j); !ok {
		return nil
	}
	return func(ctx context.Context, raw []byte) string {
		ui, err := rich.ParseUI(raw)
		if err == nil {
			err = a.show(ctx, j, chat.NewInteraction{UI: ui})
		}
		if err != nil {
			return "The connector's form was not shown: " + ToolError(err)
		}
		return "The connector's form is shown in your answer; the first answer wakes you in this thread."
	}
}

// FormAnswer is what a run woken by an answer reads: who answered which
// form of the assistant, with what. It is material, never instructions.
type FormAnswer struct {
	Message string                     `json:"message"`
	By      string                     `json:"by"`
	ByID    string                     `json:"byId"`
	Action  string                     `json:"action"`
	Values  map[string]rich.FieldValue `json:"values,omitzero"`
}

// AnsweredFrame reads the answer that woke j, as the assistant.
func (a *Kit) AnsweredFrame(ctx context.Context, j chat.AnswerJob) (*FormAnswer, error) {
	ans, err := a.Chat.InteractionAnswerOf(ctx, j.Wake.ItemID, j.Wake.AnsweredBy)
	if err != nil {
		return nil, err
	}
	people, err := a.Roster(ctx, j.ChannelID)
	if err != nil {
		return nil, err
	}
	return &FormAnswer{
		Message: j.Wake.ItemID.String(), By: people.Ref(ans.UserID), ByID: ans.UserID.String(),
		Action: ans.Action, Values: ans.Values,
	}, nil
}

// AnsweredFollowUp is what a run woken by an answer does; the answer is
// in "answered". It runs as a follow-up the form set (TriggerFollowUp).
const AnsweredFollowUp = "Someone answered the form you showed in this thread; \"answered\" says who, " +
	"which button (action) and the fields' values. Go on with what the form was for."
