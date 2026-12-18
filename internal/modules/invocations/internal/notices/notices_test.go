// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notices_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/notices"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/refusals"
)

// shown are the notices by person and agent.
type shown map[[2]uuid.UUID]notices.Notice

func (s shown) NoticeOf(_ context.Context, person, agent uuid.UUID) (notices.Notice, bool, error) {
	n, ok := s[[2]uuid.UUID{person, agent}]
	return n, ok, nil
}

func (s shown) PutNotice(_ context.Context, n notices.Notice) error {
	s[[2]uuid.UUID{n.PersonID, n.AgentID}] = n
	return nil
}

// A person is due the notice of an external agent until they were shown
// where it sends now, and again once it sends elsewhere; a host that is
// not the agent's now is refused, an agent that sends nowhere is none.
func TestANoticeIsDueUntilItsHostWasShown(t *testing.T) {
	agent, other := uuid.NewV7(), uuid.NewV7()
	host := "a.example"
	s := notices.New(notices.Ports{
		Store: shown{},
		Host: func(_ context.Context, id uuid.UUID) (string, error) {
			if id == agent {
				return host, nil
			}
			return "", nil
		},
		Now: time.Now,
	})
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleMember, SessionID: uuid.NewV7()})
	got, err := s.NoticeFor(ctx, agent)
	if err != nil || !got.Due || got.Host != host {
		t.Fatalf("before: %+v, %v", got, err)
	}
	_, err = s.NoticeShown(ctx, agent, "b.example")
	if !errors.Is(err, refusals.ErrConflict) {
		t.Errorf("another host: %v", err)
	}
	_, err = s.NoticeShown(ctx, other, "")
	if !errors.Is(err, refusals.ErrNotFound) {
		t.Errorf("an agent that sends nowhere: %v", err)
	}
	if _, err := s.NoticeShown(ctx, agent, host); err != nil {
		t.Fatal(err)
	}
	got, err = s.NoticeFor(ctx, agent)
	if err != nil || got.Due {
		t.Errorf("after: %+v, %v", got, err)
	}
	host = "c.example"
	got, err = s.NoticeFor(ctx, agent)
	if err != nil || !got.Due || got.Shown != "a.example" {
		t.Errorf("moved: %+v, %v", got, err)
	}
}
