// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// accounts rebuilds every account as itself, unrestricted, as identity
// does for a keyless caller; gone ones are refused.
type accounts struct{ gone map[uuid.UUID]bool }

func (a accounts) PrincipalOf(_ context.Context, userID, keyID uuid.UUID) (identity.Principal, error) {
	if a.gone[userID] {
		return identity.Principal{}, identity.ErrNotFound
	}
	return identity.Principal{UserID: userID, KeyID: keyID, Role: identity.RoleMember}, nil
}

// A step no person asked acts for its workflow's account held to the
// channel that pays it, as its run is: a keyed caller limited to that
// channel, whatever identity rebuilds. A person's keyless request keeps
// their account as it is.
func TestAStepNoPersonAskedActsInItsChannelAlone(t *testing.T) {
	account, billed := uuid.NewV7(), uuid.NewV7()
	j := chat.AnswerJob{RequestedBy: account, Wake: &wakes.Wake{Kind: wakes.WakeWorkflow, BilledChannelID: billed, Unowned: true}}
	got, keyed, err := runs.AskerOf(t.Context(), accounts{}, j)
	if err != nil || !keyed || got.UserID != account || !slices.Equal(got.Channels, []uuid.UUID{billed}) {
		t.Errorf("the step's asker: %+v %v %v", got, keyed, err)
	}
	person := chat.AnswerJob{RequestedBy: uuid.NewV7()}
	if _, keyed, err := runs.AskerOf(t.Context(), accounts{}, person); err != nil || keyed {
		t.Errorf("a person's keyless request: %v %v", keyed, err)
	}
	gone := accounts{gone: map[uuid.UUID]bool{account: true}}
	if _, _, err := runs.AskerOf(t.Context(), gone, j); !errors.Is(err, runs.ErrAskerGone) {
		t.Errorf("an account that is gone: %v", err)
	}
}
