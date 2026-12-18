// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// AnswerInteraction implements api.StrictServerInterface.
func (h *Handlers) AnswerInteraction(ctx context.Context, r api.AnswerInteractionRequestObject) (api.AnswerInteractionResponseObject, error) {
	var values map[string]rich.FieldValue
	if r.Body.Values != nil {
		if err := recode(*r.Body.Values, &values); err != nil {
			return nil, err
		}
	}
	m, err := h.parts.Forms.Answer(ctx, uuid.UUID(r.MessageId), chat.Answering{
		Action: r.Body.Action, Values: values, Replace: r.Body.Replace != nil && *r.Body.Replace,
	})
	// A vote on an anonymous poll, refused or not, leaves no answer for a
	// retry: its key would keep the choice beside the voter.
	if h.parts.Forms.Anonymous(ctx, uuid.UUID(r.MessageId)) {
		api.Unkept(ctx)
	}
	if err != nil {
		return nil, err
	}
	return api.AnswerInteraction200JSONResponse(ToMessage(ctx, m)), nil
}

// UpdateInteraction implements api.StrictServerInterface.
func (h *Handlers) UpdateInteraction(ctx context.Context, r api.UpdateInteractionRequestObject) (api.UpdateInteractionResponseObject, error) {
	change := chat.InteractionChange{Close: r.Body.Closed != nil && *r.Body.Closed}
	if r.Body.Ui != nil {
		ui, err := toUI(*r.Body.Ui)
		if err != nil {
			return nil, err
		}
		change.UI = &ui
	}
	m, err := h.parts.Forms.UpdateInteraction(ctx, uuid.UUID(r.MessageId), change)
	if err != nil {
		return nil, err
	}
	return api.UpdateInteraction200JSONResponse(ToMessage(ctx, m)), nil
}

// ListInteractionAnswers implements api.StrictServerInterface.
func (h *Handlers) ListInteractionAnswers(ctx context.Context, r api.ListInteractionAnswersRequestObject) (api.ListInteractionAnswersResponseObject, error) {
	after, err := paging.Cursor(r.Params.Cursor, chat.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	page, err := h.parts.Forms.InteractionAnswers(ctx, uuid.UUID(r.MessageId), after, limit(r.Params.Limit))
	if err != nil {
		return nil, err
	}
	items := make([]api.InteractionAnswer, len(page.Items))
	for i, a := range page.Items {
		items[i] = toInteractionAnswer(a)
	}
	return api.ListInteractionAnswers200JSONResponse{Items: items, NextCursor: nextCursor(page.Next)}, nil
}

// toNewInteraction is what a message is posted with; nil without one.
func toNewInteraction(in *api.NewInteraction) (*chat.NewInteraction, error) {
	if in == nil {
		return nil, nil
	}
	ui, err := toUI(in.Ui)
	if err != nil {
		return nil, err
	}
	out := &chat.NewInteraction{UI: ui, PerPerson: in.PerPerson != nil && *in.PerPerson}
	if in.People != nil {
		out.People = ids(*in.People)
	}
	return out, nil
}

// toUI checks the contract's UI as chat does for every sender.
func toUI(in api.InteractiveUI) (rich.UI, error) {
	raw, err := json.Marshal(in)
	if err != nil {
		return rich.UI{}, err
	}
	return rich.ParseUI(raw)
}

// toInteraction is a message's interaction for the API; nil without one.
func toInteraction(v *chat.InteractionView) *api.Interaction {
	if v == nil {
		return nil
	}
	out := &api.Interaction{
		People: make([]types.UUID, len(v.People)), PerPerson: v.PerPerson, ClosedAt: v.ClosedAt,
		AnswerCount: v.Answers.Count, CanAnswer: v.CanAnswer, Poll: toPoll(v.Poll),
	}
	for i, id := range v.People {
		out.People[i] = types.UUID(id)
	}
	// A stored UI passed ParseUI, so it fits the contract's.
	_ = recode(v.UI, &out.Ui)
	if l := v.Answers.Last; l != nil {
		out.LastAnswer = &api.InteractionAnswerSummary{UserId: types.UUID(l.UserID), Action: l.Action, AnsweredAt: l.AnsweredAt}
	}
	if mine := v.Answers.Mine; mine != nil {
		out.MyAnswer = new(toInteractionAnswer(*mine))
	}
	return out
}

func toInteractionAnswer(a chat.InteractionAnswer) api.InteractionAnswer {
	out := api.InteractionAnswer{UserId: types.UUID(a.UserID), Action: a.Action, AnsweredAt: a.AnsweredAt, Values: api.InteractionValues{}}
	// The values passed checkAnswer, so they fit the contract's.
	_ = recode(a.Values, &out.Values)
	return out
}

// recode moves a value between the contract's and chat's types of the
// same JSON.
func recode(from, to any) error {
	raw, err := json.Marshal(from)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, to); err != nil {
		return fmt.Errorf("%w: %s", chat.ErrInvalidInput, err.Error())
	}
	return nil
}
