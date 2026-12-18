// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package personaldata_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/personaldata"
)

// An erasure ends the handles of the calls the person asked first, while
// those calls still name them; without the holds it removes nothing.
func TestAnErasureEndsTheAskersHandlesFirst(t *testing.T) {
	person := uuid.NewV7()
	var ended handles.Event
	s := personaldata.New(personaldata.Ports{
		End: func(_ context.Context, e handles.Event) (int, error) {
			ended = e
			return 0, nil
		},
		Now: time.Now,
	})
	err := s.ErasePerson(t.Context(), person)
	if !errors.Is(err, personaldata.ErrNoHolds) || ended.Reason != handles.AskerErased || ended.Asker != person {
		t.Errorf("%+v: %v", ended, err)
	}
	_, err = s.ForgetAskersBefore(t.Context(), time.Now())
	if !errors.Is(err, personaldata.ErrNoHolds) {
		t.Errorf("the sweep: %v", err)
	}
}
