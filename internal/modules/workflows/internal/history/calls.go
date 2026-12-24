// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package history

import (
	"context"
	"errors"
	"uuid"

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
	// MessageID is the message that asks; zero until it is posted.
	MessageID uuid.UUID
}

// askedCalls are the calls of d that wait for a yes, for who sees its
// data. Read from the call itself, they go with it once the step ended or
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
		if out[st.Path], err = s.askedCall(ctx, d.ID, c); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Service) askedCall(ctx context.Context, runID uuid.UUID, c connectors.Call) (AskedCall, error) {
	input, err := callquestion.Input(c)
	if err != nil {
		return AskedCall{}, err
	}
	questions, err := s.Store.Questions(ctx, runID, c.ID)
	if err != nil {
		return AskedCall{}, err
	}
	out := AskedCall{Tool: module.Revealed(c.Tool), Input: input}
	for _, r := range c.Recipients {
		out.Recipients = append(out.Recipients, module.Revealed(r))
	}
	if len(questions) > 0 {
		out.MessageID = questions[0]
	}
	return out, nil
}
