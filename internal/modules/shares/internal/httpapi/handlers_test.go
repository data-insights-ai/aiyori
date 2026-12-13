// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/shares"
	"github.com/data-insights-ai/aiyori/internal/modules/shares/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/shares/sharestest"
)

// Each of the module's errors has its status, wrapped or not; only those
// that name a field, a clash or the other side's failure show their text.
func TestTheModulesErrorsMapToTheirStatus(t *testing.T) {
	for err, want := range map[error]int{
		shares.ErrNotFound: http.StatusNotFound, shares.ErrForbidden: http.StatusForbidden,
		shares.ErrInvalidInput: http.StatusUnprocessableEntity, shares.ErrConflict: http.StatusConflict,
		shares.ErrBadToken: http.StatusUnauthorized, shares.ErrRateLimited: http.StatusTooManyRequests,
		shares.ErrUnavailable: http.StatusBadGateway,
	} {
		if got, ok := httpapi.Status(fmt.Errorf("wrapped: %w", err)); !ok || got != want {
			t.Errorf("%v: %d, want %d", err, got, want)
		}
	}
	if _, ok := httpapi.Status(errors.New("other")); ok {
		t.Error("another error has a status")
	}
	if httpapi.Detail(shares.ErrBadToken) || !httpapi.Detail(shares.ErrConflict) {
		t.Error("detail")
	}
}

// A person's erasure tells every connected share's other side, before
// chat; the export has nothing of the module's.
func TestThePersonalPartTellsTheOtherSides(t *testing.T) {
	store := sharestest.NewStore()
	active := shares.Share{ID: uuid.NewV7(), ChannelID: uuid.NewV7(), State: shares.ShareActive}
	invited := shares.Share{ID: uuid.NewV7(), ChannelID: uuid.NewV7(), State: shares.ShareInvited}
	for _, sh := range []shares.Share{active, invited} {
		if err := store.InsertShare(t.Context(), sh); err != nil {
			t.Fatal(err)
		}
	}
	part := httpapi.Personal(shares.NewService(shares.Ports{Store: store}))
	if part.Stage != module.StageActing {
		t.Error("it tells the other side in the person's stead: it erases before chat")
	}
	moduletest.Export(t, shares.ModuleName, part, uuid.NewV7())
	if err := part.Erase(t.Context(), module.Erasure{Person: uuid.NewV7()}); err != nil {
		t.Fatal(err)
	}
	if d := store.ShareDeliveries(); len(d) != 1 || d[0].ShareID != active.ID || d[0].Kind != shares.ShareAuthor {
		t.Errorf("deliveries %+v", d)
	}
}

// readable is a channel every caller reads; the rest of chat is not asked.
type readable struct{ shares.Chat }

func (readable) Channel(_ context.Context, id uuid.UUID) (chat.ChannelView, error) {
	return chat.ChannelView{ID: id}, nil
}

// A channel without a share answers 200 without one, not 404: every
// channel asks when it opens, and a failed request would be logged.
func TestAChannelWithoutAShareAnswersWithoutOne(t *testing.T) {
	h := httpapi.NewHandlers(shares.NewService(shares.Ports{Store: sharestest.NewStore(), Chat: readable{}}))
	got, err := h.GetChannelShare(t.Context(), api.GetChannelShareRequestObject{ChannelId: api.ChannelId(uuid.NewV7())})
	apitest.Answer(t, got)
	if err != nil {
		t.Fatal(err)
	}
	if res, ok := got.(api.GetChannelShare200JSONResponse); !ok || res.Share != nil {
		t.Errorf("got %#v, want 200 without a share", got)
	}
}
