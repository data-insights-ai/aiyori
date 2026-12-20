// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package hooks_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// channels owns one channel for its owner; a direct conversation and
// other public channels nobody owns besides, a member of those true. lookups has the size of each
// batch looked up.
type channels struct {
	owner, channel, direct uuid.UUID
	others                 map[uuid.UUID]bool
	lookups                *[]int
}

func (c channels) Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error) {
	p, _ := identity.PrincipalFrom(ctx)
	switch id {
	case c.channel:
		role := chat.RoleMember
		if p.UserID == c.owner {
			role = chat.RoleOwner
		}
		return chat.ChannelView{ID: id, Kind: chat.KindPublic, Role: role}, nil
	case c.direct:
		return chat.ChannelView{ID: id, Kind: chat.KindDirect, Role: chat.RoleOwner}, nil
	}
	if member, ok := c.others[id]; ok {
		view := chat.ChannelView{ID: id, Kind: chat.KindPublic}
		if member {
			view.Role = chat.RoleMember
		}
		return view, nil
	}
	return chat.ChannelView{}, chat.ErrNotFound
}

func (c channels) Channels(ctx context.Context, ids []uuid.UUID) ([]chat.ChannelView, error) {
	*c.lookups = append(*c.lookups, len(ids))
	var out []chat.ChannelView
	for _, id := range ids {
		if v, err := c.Channel(ctx, id); err == nil {
			out = append(out, v)
		}
	}
	return out, nil
}

// assistants lets its manager manage its one assistant.
type assistants struct{ manager, assistant uuid.UUID }

func (a assistants) Managed(ctx context.Context, id uuid.UUID) (assistant.Assistant, error) {
	p, _ := identity.PrincipalFrom(ctx)
	switch {
	case id != a.assistant:
		return assistant.Assistant{}, assistant.ErrNotFound
	case p.UserID != a.manager:
		return assistant.Assistant{}, assistant.ErrForbidden
	}
	return assistant.Assistant{}, nil
}

type world struct {
	service *hooks.Service
	store   *assistanttest.Hooks
	audit   *audittest.Recorder
	now     time.Time
	ch      channels
	as      assistants
}

func newWorld() *world {
	w := &world{store: assistanttest.NewHooks(), audit: &audittest.Recorder{}, now: time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)}
	w.ch = channels{owner: uuid.NewV7(), channel: uuid.NewV7(), direct: uuid.NewV7(), others: map[uuid.UUID]bool{}, lookups: new([]int)}
	w.as = assistants{manager: uuid.NewV7(), assistant: uuid.NewV7()}
	w.service = hooks.NewService(hooks.Ports{Store: w.store, Channels: w.ch, Assistants: w.as, Audit: w.audit, Now: func() time.Time { return w.now }})
	return w
}

func as(id uuid.UUID, role identity.Role) context.Context {
	return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: role, SessionID: uuid.NewV7()})
}

func deny(scope hooks.Scope, owner uuid.UUID) hooks.Hook {
	return hooks.Hook{Scope: scope, OwnerID: owner, Name: "no reactions", Action: hooks.ActionDeny, Tools: []string{"react"}}
}

func TestEachScopeIsManagedByItsOwnPeople(t *testing.T) {
	w := newWorld()
	admin, member := as(uuid.NewV7(), identity.RoleAdmin), as(uuid.NewV7(), identity.RoleMember)
	cases := []struct {
		name    string
		ctx     context.Context
		hook    hooks.Hook
		allowed bool
	}{
		{"an admin, the organization's", admin, deny(hooks.ScopeOrganization, uuid.UUID{}), true},
		{"a member, the organization's", member, deny(hooks.ScopeOrganization, uuid.UUID{}), false},
		{"the owner, the channel's", as(w.ch.owner, identity.RoleMember), deny(hooks.ScopeChannel, w.ch.channel), true},
		{"a member, the channel's", member, deny(hooks.ScopeChannel, w.ch.channel), false},
		{"an admin, the channel's", admin, deny(hooks.ScopeChannel, w.ch.channel), true},
		{"the owner, a direct conversation's", as(w.ch.owner, identity.RoleMember), deny(hooks.ScopeChannel, w.ch.direct), false},
		{"a member, their own", member, deny(hooks.ScopePerson, uuid.UUID{}), true},
		{"the manager, the assistant's", as(w.as.manager, identity.RoleMember), deny(hooks.ScopeAssistant, w.as.assistant), true},
		{"a member, the assistant's", member, deny(hooks.ScopeAssistant, w.as.assistant), false},
	}
	for _, c := range cases {
		h := c.hook
		h.Name = c.name
		_, err := w.service.Create(c.ctx, h)
		if (err == nil) != c.allowed {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if n := len(w.audit.Actions()); n != 5 {
		t.Errorf("%d entries", n)
	}
}

func TestALowerScopeCannotRemoveTheOrganizationsHook(t *testing.T) {
	w := newWorld()
	admin := as(uuid.NewV7(), identity.RoleAdmin)
	org, err := w.service.Create(admin, deny(hooks.ScopeOrganization, uuid.UUID{}))
	if err != nil {
		t.Fatal(err)
	}
	owner := as(w.ch.owner, identity.RoleMember)
	if err := w.service.Delete(owner, org.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("the channel's owner removed it: %v", err)
	}
	if _, err := w.service.Hooks(owner, hooks.Filter{Scope: hooks.ScopeOrganization}); !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("listed: %v", err)
	}
	if _, err := w.service.Create(admin, deny(hooks.ScopeOrganization, uuid.UUID{})); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("a second of the name: %v", err)
	}
	if err := w.service.Delete(admin, org.ID); err != nil {
		t.Fatal(err)
	}
	if got := w.audit.Actions(); got[len(got)-1] != audit.AssistantHookDeleted {
		t.Errorf("actions %v", got)
	}
}

func TestOnlyThePersonWhoAskedDecidesAndOnlyInTime(t *testing.T) {
	w := newWorld()
	ada := uuid.NewV7()
	c := runs.Confirmation{
		ID: uuid.NewV7(), Job: chat.AnswerJob{ReplyID: uuid.NewV7(), ChannelID: w.ch.channel, RequestedBy: ada, AssistantID: w.as.assistant},
		Call: runs.ToolCall{ID: "1", Name: "react"}, State: runs.ConfirmationPending, CreatedAt: w.now, ExpiresAt: w.now.Add(time.Hour),
	}
	if err := w.store.Ask(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	if _, err := w.service.Decide(as(uuid.NewV7(), identity.RoleAdmin), c.ID, c.Call.Hash(), true, false, nil); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("someone else decided: %v", err)
	}
	pending, err := w.service.Confirmations(as(ada, identity.RoleMember))
	if err != nil || len(pending) != 1 {
		t.Fatalf("%d pending: %v", len(pending), err)
	}
	// The person was shown another call than the one that waits now: the
	// work role swapped it after it was listed. Their yes decides nothing.
	shown := runs.ToolCall{ID: "1", Name: "react", Input: map[string]any{"emoji": "thumbsup"}}
	if _, err := w.service.Decide(as(ada, identity.RoleMember), c.ID, shown.Hash(), true, false, nil); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("a swapped call was decided: %v", err)
	}
	decided, err := w.service.Decide(as(ada, identity.RoleMember), c.ID, c.Call.Hash(), true, false, nil)
	if err != nil || decided.State != runs.ConfirmationConfirmed {
		t.Fatalf("%+v: %v", decided, err)
	}
	if resumed := w.store.Resumed(); len(resumed) != 1 || resumed[0].ReplyID != c.Job.ReplyID {
		t.Errorf("resumed %+v", resumed)
	}
	if _, err := w.service.Decide(as(ada, identity.RoleMember), c.ID, c.Call.Hash(), false, false, nil); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("decided twice: %v", err)
	}
	late := c
	late.ID, late.Job.ReplyID = uuid.NewV7(), uuid.NewV7()
	if err := w.store.Ask(context.Background(), late); err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(time.Hour)
	if _, err := w.service.Decide(as(ada, identity.RoleMember), late.ID, late.Call.Hash(), true, false, nil); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("decided after its time: %v", err)
	}
	gone := c
	gone.ID, gone.Job.ReplyID, gone.Job.ChannelID, gone.ExpiresAt = uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), w.now.Add(time.Hour)
	if err := w.store.Ask(context.Background(), gone); err != nil {
		t.Fatal(err)
	}
	if _, err := w.service.Decide(as(ada, identity.RoleMember), gone.ID, gone.Call.Hash(), true, false, nil); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("decided in a conversation they cannot read: %v", err)
	}
	if got := w.audit.Actions(); len(got) != 1 || got[0] != audit.AssistantConfirmed {
		t.Errorf("actions %v", got)
	}
}

// A person's rules and confirmations are in their export (ADR 0016); with
// the account the rules and decided confirmations go, and a call still
// waiting ends at once without naming them, for the sweep to close.
func TestAPersonsRulesAndConfirmationsGoWithTheAccount(t *testing.T) {
	w := newWorld()
	ada := uuid.NewV7()
	if _, err := w.service.Create(as(ada, identity.RoleMember), deny(hooks.ScopePerson, ada)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.service.Create(as(w.ch.owner, identity.RoleMember), deny(hooks.ScopeChannel, w.ch.channel)); err != nil {
		t.Fatal(err)
	}
	ask := func(state runs.ConfirmationState) runs.Confirmation {
		c := runs.Confirmation{
			ID: uuid.NewV7(), Job: chat.AnswerJob{ReplyID: uuid.NewV7(), RequestedBy: ada}, Call: runs.ToolCall{Name: "react"},
			Turns: []runs.Turn{{Text: "Ada's thread"}},
			State: state, CreatedAt: w.now, ExpiresAt: w.now.Add(time.Hour),
		}
		if err := w.store.Ask(context.Background(), c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	ask(runs.ConfirmationRefused)
	waiting := ask(runs.ConfirmationPending)
	data, err := w.service.PersonalDataOf(context.Background(), ada)
	if err != nil || len(data.Rules) != 1 || len(data.Confirmations) != 2 {
		t.Fatalf("%+v: %v", data, err)
	}
	if err := w.service.ErasePerson(context.Background(), ada); err != nil {
		t.Fatal(err)
	}
	if data, _ := w.service.PersonalDataOf(context.Background(), ada); len(data.Rules) != 0 || len(data.Confirmations) != 0 {
		t.Errorf("left %+v", data)
	}
	if expired, _ := w.store.Expired(context.Background(), w.now, 10); len(expired) != 1 || expired[0].ID != waiting.ID ||
		expired[0].Job.RequestedBy != (uuid.UUID{}) || len(expired[0].Turns) != 0 {
		t.Errorf("the waiting call: %+v", expired)
	}
	if left, _ := w.store.Hooks(context.Background(), hooks.ScopeChannel, w.ch.channel); len(left) != 1 {
		t.Errorf("the channel's rule went too: %+v", left)
	}
}

// A wait for a sandbox is decided by its run: the person who asked
// neither sees it among their confirmations nor decides it.
func TestAWaitForASandboxIsNoPersonsToDecide(t *testing.T) {
	w := newWorld()
	ada := uuid.NewV7()
	c := runs.Confirmation{
		ID: uuid.NewV7(), Kind: runs.ConfirmationSandbox,
		Job:  chat.AnswerJob{ReplyID: uuid.NewV7(), ChannelID: w.ch.channel, RequestedBy: ada, AssistantID: w.as.assistant},
		Call: runs.ToolCall{ID: "1", Name: "run_skill_script"}, State: runs.ConfirmationPending, CreatedAt: w.now, ExpiresAt: w.now.Add(time.Hour),
	}
	if err := w.store.Ask(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	if pending, err := w.service.Confirmations(as(ada, identity.RoleMember)); err != nil || len(pending) != 0 {
		t.Errorf("%d pending: %v", len(pending), err)
	}
	if _, err := w.service.Decide(as(ada, identity.RoleMember), c.ID, c.Call.Hash(), true, false, nil); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("decided: %v", err)
	}
}

// Creating and removing a hook tells whoever manages its scope, by ids.
func TestAHooksChangeTellsWhoManagesItsScope(t *testing.T) {
	w := newWorld()
	topics := []string{"user:managers"}
	w.service = hooks.NewService(hooks.Ports{
		Store: w.store, Channels: w.ch, Assistants: w.as, Audit: w.audit, Now: func() time.Time { return w.now },
		Audience: func(_ context.Context, scope hooks.Scope, owner uuid.UUID) ([]string, error) {
			if scope != hooks.ScopeChannel || owner != w.ch.channel {
				t.Errorf("audience of %s %s", scope, owner)
			}
			return topics, nil
		},
	})
	owner := as(w.ch.owner, identity.RoleMember)
	h, err := w.service.Create(owner, deny(hooks.ScopeChannel, w.ch.channel))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.service.Delete(owner, h.ID); err != nil {
		t.Fatal(err)
	}
	if len(w.store.Events) != 2 {
		t.Fatalf("events %+v", w.store.Events)
	}
	for _, ev := range w.store.Events {
		if ev.Type != assistant.HookChanged || ev.ID != h.ID || ev.Scope != string(hooks.ScopeChannel) || !slices.Equal(ev.Topics, topics) {
			t.Errorf("event %+v", ev)
		}
	}
}

func TestOwnersListsOnlyTheChannelsTheCallerManagesWithTheirCounts(t *testing.T) {
	w := newWorld()
	owner := as(w.ch.owner, identity.RoleMember)
	for _, name := range []string{"one", "two"} {
		h := deny(hooks.ScopeChannel, w.ch.channel)
		h.Name = name
		if _, err := w.service.Create(owner, h); err != nil {
			t.Fatal(err)
		}
	}
	got, err := w.service.Owners(owner, hooks.ScopeChannel)
	if err != nil || len(got) != 1 || got[0].ID != w.ch.channel || got[0].Hooks != 2 {
		t.Fatalf("owner's channels = %+v, %v; want the channel with 2", got, err)
	}
	if got, err := w.service.Owners(as(uuid.NewV7(), identity.RoleMember), hooks.ScopeChannel); err != nil || len(got) != 0 {
		t.Errorf("a member's channels = %+v, %v; want none", got, err)
	}
	if _, err := w.service.Owners(owner, hooks.ScopePerson); !errors.Is(err, assistant.ErrInvalidInput) {
		t.Errorf("person scope = %v, want invalid", err)
	}
}

func TestOwnersLooksTheChannelsUpInBatches(t *testing.T) {
	w := newWorld()
	for range 150 {
		id := uuid.NewV7()
		w.ch.others[id] = true
		if err := w.store.InsertHook(t.Context(), hooks.Hook{ID: uuid.NewV7(), Scope: hooks.ScopeChannel, OwnerID: id, Name: "rule"}, assistant.Event{}); err != nil {
			t.Fatal(err)
		}
	}
	for _, owner := range []uuid.UUID{w.ch.direct, uuid.NewV7()} {
		err := w.store.InsertHook(t.Context(), hooks.Hook{ID: uuid.NewV7(), Scope: hooks.ScopeChannel, OwnerID: owner, Name: "rule"}, assistant.Event{})
		if err != nil {
			t.Fatal(err)
		}
	}
	got, err := w.service.Owners(as(uuid.NewV7(), identity.RoleAdmin), hooks.ScopeChannel)
	if err != nil || len(got) != 150 || slices.ContainsFunc(got, func(o hooks.Owner) bool { return !w.ch.others[o.ID] }) {
		t.Fatalf("an admin's channels = %d, %v; want the 150 public ones", len(got), err)
	}
	if !slices.Equal(*w.ch.lookups, []int{100, 52}) {
		t.Errorf("lookups %v, want two batches", *w.ch.lookups)
	}
	if got, err := w.service.Owners(as(uuid.NewV7(), identity.RoleMember), hooks.ScopeChannel); err != nil || len(got) != 0 {
		t.Errorf("a member's channels = %+v, %v; want none", got, err)
	}
}

// Approving a call lets the assistant do it, so a key approves only with
// the scope the person grants knowingly (docs/explanation/trust-rules.md); with assistant:write
// it refuses a call and answers a question, which add nothing.
func TestAKeyApprovesOnlyWithItsOwnScope(t *testing.T) {
	w := newWorld()
	ada := uuid.NewV7()
	waits := func(name string) runs.Confirmation {
		c := runs.Confirmation{
			ID: uuid.NewV7(), Job: chat.AnswerJob{ReplyID: uuid.NewV7(), ChannelID: w.ch.channel, RequestedBy: ada, AssistantID: w.as.assistant},
			Call: runs.ToolCall{ID: "1", Name: name}, State: runs.ConfirmationPending, CreatedAt: w.now, ExpiresAt: w.now.Add(time.Hour),
		}
		if err := w.store.Ask(context.Background(), c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	key := viaKey(ada, identity.ScopeAssistantRead, identity.ScopeAssistantWrite)
	approve := waits("react")
	if _, err := w.service.Decide(key, approve.ID, approve.Call.Hash(), true, false, nil); !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("approved without the scope: %v", err)
	}
	if _, err := w.service.Decide(key, approve.ID, approve.Call.Hash(), false, false, nil); err != nil {
		t.Errorf("a refusal: %v", err)
	}
	question := waits(runs.AskTool)
	if _, err := w.service.Answer(key, question.ID, question.Call.Hash(), "Tuesday."); err != nil {
		t.Errorf("an answer: %v", err)
	}
	approve = waits("react")
	if _, err := w.service.Decide(viaKey(ada), approve.ID, approve.Call.Hash(), true, false, nil); err != nil {
		t.Errorf("approved with the scope: %v", err)
	}
}
