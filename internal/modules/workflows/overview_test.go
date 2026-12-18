// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/crypto/v2/envelope"
	"github.com/bds421/rho-kit/crypto/v2/envelope/kekstatic"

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
	err = w.s.Pause(t.Context(), created, workflows.ErrorPlaceLost, time.Now())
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

// cursors seals the overview's cursors as the module does, under a test
// key.
func cursors(t *testing.T) workflows.Sealer {
	t.Helper()
	kek, err := kekstatic.NewKEK("test", make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	return envelope.NewBox(kek, "test")
}

// overview is a store of workflows, one per channel given, and an
// admin's service over it who reads the channels reads names.
func overview(t *testing.T, admin uuid.UUID, reads chats, channels ...uuid.UUID) (*workflows.Service, []uuid.UUID) {
	t.Helper()
	store := &workflowstest.Store{}
	ids := make([]uuid.UUID, 0, len(channels))
	for _, channel := range channels {
		w := workflows.Workflow{
			ID: uuid.NewV7(), Scope: workflows.ScopeChannel, ChannelID: channel, Name: uuid.NewV7().String(), Version: 1,
			Definition: []byte(`{"trigger":{"kind":"member"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`),
		}
		if err := store.Insert(t.Context(), w, 50, workflows.Event{}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, w.ID)
	}
	return workflows.NewService(workflows.Ports{Store: store, Chat: reads, Cursors: cursors(t)}), ids
}

func adminCtx(admin uuid.UUID) context.Context {
	return identity.WithPrincipal(context.Background(), identity.Principal{UserID: admin, Role: identity.RoleAdmin})
}

// The overview keeps chat's privacy: an admin who cannot read a private
// channel sees none of its workflows, and the page is filled from the
// workflows after them, so it neither ends early nor tells how many were
// left out; one who reads it sees them.
func TestTheOverviewShowsNoWorkflowOfAChannelTheAdminCannotRead(t *testing.T) {
	admin, hidden, shown := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	reads := chats{{shown, admin}: {}}
	s, ids := overview(t, admin, reads, hidden, hidden, shown)
	got, next, err := s.ListAll(adminCtx(admin), "", 1)
	if err != nil || len(got) != 1 || got[0].ID != ids[2] || !got[0].Manageable {
		t.Fatalf("an admin outside the private channel: %+v %v %v", got, next, err)
	}
	reads[[2]uuid.UUID{hidden, admin}] = chat.ChannelView{Role: chat.RoleMember}
	got, _, err = s.ListAll(adminCtx(admin), "", 10)
	if err != nil || len(got) != 3 {
		t.Errorf("an admin in it: %+v %v", got, err)
	}
}

// The workflows of an end-to-end encrypted channel stay out of the
// overview, also for an admin who is in it.
func TestTheOverviewLeavesOutEncryptedChannels(t *testing.T) {
	admin, sealed := uuid.NewV7(), uuid.NewV7()
	reads := chats{{sealed, admin}: {Channel: chat.Channel{Encrypted: true}}}
	s, _ := overview(t, admin, reads, sealed)
	got, next, err := s.ListAll(adminCtx(admin), "", 10)
	if err != nil || len(got) != 0 || next != "" {
		t.Errorf("an encrypted channel's workflow: %+v %q %v", got, next, err)
	}
}

// A page reads the store a bounded number of times past what it leaves
// out; then it ends short with a cursor that names no workflow, from
// which the next page goes on. The last page has no cursor.
func TestTheOverviewsReadsAreBoundedAndItsCursorIsSealed(t *testing.T) {
	admin, hidden, shown := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	channels := make([]uuid.UUID, 0, 12)
	for range 11 {
		channels = append(channels, hidden)
	}
	s, ids := overview(t, admin, chats{{shown, admin}: {}}, append(channels, shown)...)
	got, next, err := s.ListAll(adminCtx(admin), "", 1)
	if err != nil || len(got) != 0 || next == "" {
		t.Fatalf("the bounded first page: %+v %q %v", got, next, err)
	}
	for _, id := range ids {
		if strings.Contains(next, id.String()) || strings.Contains(next, strings.ReplaceAll(id.String(), "-", "")) {
			t.Fatalf("the cursor names workflow %s: %q", id, next)
		}
	}
	got, next, err = s.ListAll(adminCtx(admin), next, 1)
	if err != nil || len(got) != 1 || got[0].ID != ids[11] {
		t.Fatalf("the page after it: %+v %q %v", got, next, err)
	}
	got, next, err = s.ListAll(adminCtx(admin), next, 1)
	if err != nil || len(got) != 0 || next != "" {
		t.Errorf("past the end: %+v %q %v", got, next, err)
	}
}

// A cursor is the admin's own: another admin's, or one this API did not
// give, is invalid input.
func TestAnOverviewCursorOpensOnlyForItsAdmin(t *testing.T) {
	admin, other, place := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	s, _ := overview(t, admin, chats{{place, admin}: {}, {place, other}: {}}, place, place)
	_, next, err := s.ListAll(adminCtx(admin), "", 1)
	if err != nil || next == "" {
		t.Fatalf("the first page: %q %v", next, err)
	}
	for _, c := range []struct {
		name   string
		ctx    context.Context
		cursor string
	}{
		{"another admin's", adminCtx(other), next},
		{"an id", adminCtx(admin), uuid.NewV7().String()},
	} {
		_, _, err := s.ListAll(c.ctx, c.cursor, 1)
		if !errors.Is(err, workflows.ErrInvalidInput) {
			t.Errorf("%s cursor: %v", c.name, err)
		}
	}
}

// Admins page through every workflow of the channels they read, with
// what they may change there; anyone else is refused, a key limited to
// channels too.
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
	first, next, err := w.s.ListAll(w.as(w.admin), "", 1)
	if err != nil || len(first) != 1 || first[0].ID != created.ID || next == "" {
		t.Fatalf("the first page: %+v %q %v", first, next, err)
	}
	rest, _, err := w.s.ListAll(w.as(w.admin), next, 1)
	if err != nil || len(rest) != 1 || rest[0].ID != second.ID || rest[0].ChannelID != w.other {
		t.Errorf("the second page: %+v %v", rest, err)
	}
	_, _, err = w.s.ListAll(w.as(w.owner), "", 10)
	if !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("an owner who is no admin: %v", err)
	}
	limited := identity.WithPrincipal(context.Background(), identity.Principal{
		UserID: w.admin, Role: identity.RoleAdmin, KeyID: uuid.NewV7(), Channels: []uuid.UUID{w.channel},
	})
	_, _, err = w.s.ListAll(limited, "", 10)
	if !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("an admin's key limited to a channel: %v", err)
	}
}
