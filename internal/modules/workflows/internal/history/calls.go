// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package history

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/callquestion"
)

// Calls are the calls connector steps make; the connectors module answers
// it.
type Calls interface {
	CallOf(ctx context.Context, id uuid.UUID) (connectors.Call, error)
}

// AskedCall is a connector step's call that waits for a yes: what goes out
// once a person allows it. The message that asks leaves the values out
// where not everyone may read them, so whoever decides reads them here.
type AskedCall struct {
	Tool string
	// Input and Recipients are as the message shows them.
	Input      string
	Recipients []string
	// MessageID is the message that asks.
	MessageID uuid.UUID
}

// askedCalls are the calls of d that wait for a yes, for who sees its
// data and reads the message that asks: the input may quote messages of
// that place, which the run's data never holds. Read from the call itself, they go with it once the step ended or
// a person in them is erased.
func (s *Service) askedCalls(ctx context.Context, d Detail) (map[string]AskedCall, error) {
	if d.Data == nil || d.State.Ended() || s.Calls == nil {
		return nil, nil
	}
	out := map[string]AskedCall{}
	for _, st := range d.Steps {
		if st.Kind != "connector" || st.State != workflows.StepRunning {
			continue
		}
		c, err := s.Calls.CallOf(ctx, st.EffectID)
		if errors.Is(err, connectors.ErrNotFound) || err == nil && (c.State != connectors.CallAsks || c.Ended) {
			continue
		}
		if err != nil {
			return nil, err
		}
		question, err := s.question(ctx, d.ID, st.EffectID)
		if err != nil {
			return nil, err
		}
		if question == (uuid.UUID{}) {
			continue
		}
		if out[st.Path], err = askedCall(c, question); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// question is the message that asks for a step's call; zero while there is
// none the caller reads.
func (s *Service) question(ctx context.Context, runID, effectID uuid.UUID) (uuid.UUID, error) {
	questions, err := s.Store.Questions(ctx, runID, effectID)
	if err != nil {
		return uuid.UUID{}, err
	}
	for _, id := range questions {
		_, err := s.Chat.Message(ctx, id)
		if err == nil {
			return id, nil
		}
		if !chat.Unreadable(err) {
			return uuid.UUID{}, err
		}
	}
	return uuid.UUID{}, nil
}

func askedCall(c connectors.Call, question uuid.UUID) (AskedCall, error) {
	input, err := callquestion.Input(c)
	if err != nil {
		return AskedCall{}, err
	}
	out := AskedCall{Tool: module.Revealed(c.Tool), Input: input, MessageID: question}
	for _, r := range c.Recipients {
		out.Recipients = append(out.Recipients, module.Revealed(r))
	}
	return out, nil
}
