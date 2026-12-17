// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// A workflow the engine paused says why until a manager enables it
// again, which resumes it; one a person disabled names no reason.
func TestAPausedWorkflowSaysWhyUntilItIsResumed(t *testing.T) {
	w := newWorld(t)
	created, err := w.s.Create(w.as(w.owner), w.request(w.welcome()))
	if err != nil {
		t.Fatal(err)
	}
	err = w.s.Pause(t.Context(), created, workflows.ErrorPlaceLost)
	if err != nil {
		t.Fatal(err)
	}
	got, err := w.s.Get(w.as(w.member), created.ID)
	if err != nil || got.Enabled || got.PausedReason != workflows.ErrorPlaceLost {
		t.Fatalf("after the pause: %+v %v", got, err)
	}
	on := true
	resumed, err := w.s.Update(w.as(w.owner), created.ID, workflows.Change{Version: got.Version, Enabled: &on})
	if err != nil || !resumed.Enabled || resumed.PausedReason != "" {
		t.Fatalf("resumed: %+v %v", resumed, err)
	}
	off := false
	disabled, err := w.s.Update(w.as(w.owner), created.ID, workflows.Change{Version: resumed.Version, Enabled: &off})
	if err != nil || disabled.PausedReason != "" {
		t.Errorf("disabled by a person: %+v %v", disabled, err)
	}
}

// The overview keeps chat's privacy: an admin who cannot read a private
// channel sees none of its workflows, and the page is filled from the
// workflows after them, so it neither ends early nor tells how many were
// left out; one who reads it sees them.
func TestTheOverviewShowsNoWorkflowOfAChannelTheAdminCannotRead(t *testing.T) {
	admin, hidden, shown := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	store := &workflowstest.Store{}
	var ids []uuid.UUID
	for _, channel := range []uuid.UUID{hidden, hidden, shown} {
		w := workflows.Workflow{
			ID: uuid.NewV7(), Scope: workflows.ScopeChannel, ChannelID: channel, Name: uuid.NewV7().String(), Version: 1,
			Definition: []byte(`{"trigger":{"kind":"member"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`),
		}
		if err := store.Insert(t.Context(), w, 50, workflows.Event{}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, w.ID)
	}
	reads := chats{{shown, admin}: {}}
	s := workflows.NewService(workflows.Ports{Store: store, Chat: reads})
	as := identity.WithPrincipal(context.Background(), identity.Principal{UserID: admin, Role: identity.RoleAdmin})
	got, next, err := s.ListAll(as, uuid.UUID{}, 1)
	if err != nil || len(got) != 1 || got[0].ID != ids[2] || !got[0].Manageable {
		t.Fatalf("an admin outside the private channel: %+v %v %v", got, next, err)
	}
	reads[[2]uuid.UUID{hidden, admin}] = chat.ChannelView{Role: chat.RoleMember}
	got, _, err = s.ListAll(as, uuid.UUID{}, 10)
	if err != nil || len(got) != 3 {
		t.Errorf("an admin in it: %+v %v", got, err)
	}
}

// Admins page through every workflow of the workspace, all of which
// they manage; anyone else is refused.
func TestAdminsListEveryWorkflowOfTheWorkspace(t *testing.T) {
	w := newWorld(t)
	created, err := w.s.Create(w.as(w.owner), w.request(w.welcome()))
	if err != nil {
		t.Fatal(err)
	}
	other := w.request(`{"trigger":{"kind":"member"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`)
	other.ChannelID, other.Name = w.other, "Elsewhere"
	second, err := w.s.Create(w.as(w.admin), other)
	if err != nil {
		t.Fatal(err)
	}
	first, next, err := w.s.ListAll(w.as(w.admin), uuid.UUID{}, 1)
	if err != nil || len(first) != 1 || first[0].ID != created.ID || !first[0].Manageable || next != created.ID {
		t.Fatalf("the first page: %+v %v %v", first, next, err)
	}
	rest, next, err := w.s.ListAll(w.as(w.admin), next, 1)
	if err != nil || len(rest) != 1 || rest[0].ID != second.ID || rest[0].ChannelID != w.other {
		t.Errorf("the second page: %+v %v %v", rest, next, err)
	}
	_, _, err = w.s.ListAll(w.as(w.owner), uuid.UUID{}, 10)
	if !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("an owner who is no admin: %v", err)
	}
}
