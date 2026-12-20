// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package waiting_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
)

// source keeps proposals of one kind and records its decisions.
type source struct {
	kind     waiting.Kind
	items    []waiting.Proposal
	accepted []uuid.UUID
	rejected []uuid.UUID
	edits    []byte
	// scopes, when set, are what a key needs, as a module checks them.
	scopes waiting.Scopes
}

func (s *source) Scopes() waiting.Scopes { return s.scopes }

// allowed is whether the caller holds every scope of need.
func allowed(ctx context.Context, need []string) bool {
	p, err := identity.PrincipalFrom(ctx)
	return err == nil && !slices.ContainsFunc(need, func(sc string) bool { return !p.Allows(sc) })
}

func (s *source) Kinds() []waiting.Kind { return []waiting.Kind{s.kind} }

func (s *source) Waiting(ctx context.Context, l waiting.Listing) ([]waiting.Proposal, error) {
	if !allowed(ctx, s.scopes.Read) {
		return nil, nil
	}
	var out []waiting.Proposal
	for _, p := range s.items {
		if (l.ChannelID == uuid.UUID{} || p.ChannelID == l.ChannelID) && (l.After == nil || l.After.Before(waiting.KeyOf(p))) {
			out = append(out, p)
		}
	}
	return out[:min(l.Limit, len(out))], nil
}

func (s *source) Proposal(ctx context.Context, id uuid.UUID) (waiting.Proposal, bool, error) {
	if !allowed(ctx, s.scopes.Read) {
		return waiting.Proposal{}, false, nil
	}
	i := slices.IndexFunc(s.items, func(p waiting.Proposal) bool { return p.ID == id })
	if i < 0 {
		return waiting.Proposal{}, false, nil
	}
	return s.items[i], true, nil
}

func (s *source) Accept(ctx context.Context, p waiting.Proposal, edits []byte) (any, error) {
	if !allowed(ctx, s.scopes.Write) {
		return nil, identity.ErrForbidden
	}
	s.accepted, s.edits = append(s.accepted, p.ID), edits
	return map[string]string{"made": p.ID.String()}, nil
}

func (s *source) Reject(_ context.Context, p waiting.Proposal) error {
	s.rejected = append(s.rejected, p.ID)
	return nil
}

var start = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func proposal(kind waiting.Kind, minute int, channel uuid.UUID) waiting.Proposal {
	return waiting.Proposal{ID: uuid.NewV7(), Kind: kind, ChannelID: channel, CreatedAt: start.Add(time.Duration(minute) * time.Minute), Decidable: true}
}

func caller(t *testing.T, channels []uuid.UUID) context.Context {
	return identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleMember, Channels: channels})
}

// Every source's proposals come as one list, oldest first, page by page,
// and narrowed by kind and channel.
func TestTheSourcesAreOneListOldestFirst(t *testing.T) {
	general, random := uuid.NewV7(), uuid.NewV7()
	messages := &source{kind: waiting.KindMessage, items: []waiting.Proposal{
		proposal(waiting.KindMessage, 1, general), proposal(waiting.KindMessage, 4, random),
	}}
	entries := &source{kind: waiting.KindRecordEntry, items: []waiting.Proposal{
		proposal(waiting.KindRecordEntry, 2, general), proposal(waiting.KindRecordEntry, 3, random),
	}}
	s := waiting.New()
	s.SetSources(func() []waiting.Source { return []waiting.Source{messages, entries} })
	ctx := caller(t, nil)

	first, err := s.List(ctx, waiting.Filter{}, "", 3)
	if err != nil || len(first.Items) != 3 || first.Next == "" {
		t.Fatalf("first page: %+v, %v", first, err)
	}
	second, err := s.List(ctx, waiting.Filter{}, first.Next, 3)
	if err != nil || len(second.Items) != 1 || second.Next != "" {
		t.Fatalf("second page: %+v, %v", second, err)
	}
	var order []waiting.Proposal
	order = append(append(order, first.Items...), second.Items...)
	want := []uuid.UUID{messages.items[0].ID, entries.items[0].ID, entries.items[1].ID, messages.items[1].ID}
	for i, p := range order {
		if p.ID != want[i] {
			t.Errorf("item %d: %s, want %s", i, p.ID, want[i])
		}
	}

	kind, err := s.List(ctx, waiting.Filter{Kind: waiting.KindRecordEntry, ChannelID: general}, "", 10)
	if err != nil || len(kind.Items) != 1 || kind.Items[0].ID != entries.items[0].ID {
		t.Errorf("record entries in general: %+v, %v", kind.Items, err)
	}
	if _, err := s.List(ctx, waiting.Filter{}, "not ours", 10); !errors.Is(err, notify.ErrInvalidInput) {
		t.Errorf("a cursor not ours: %v", err)
	}
}

// A decision goes to the source that keeps the proposal; one no source
// keeps is not found, and one answered elsewhere is a conflict.
func TestADecisionGoesToItsSource(t *testing.T) {
	asks := &source{kind: waiting.KindAsk, items: []waiting.Proposal{proposal(waiting.KindAsk, 1, uuid.NewV7())}}
	asks.items[0].Decidable = false
	skills := &source{kind: waiting.KindSkill, items: []waiting.Proposal{proposal(waiting.KindSkill, 2, uuid.UUID{})}}
	s := waiting.New()
	s.SetSources(func() []waiting.Source { return []waiting.Source{asks, skills} })
	ctx := caller(t, nil)

	kind, made, err := s.Accept(ctx, skills.items[0].ID, []byte(`{"skillDigest":"x"}`))
	if err != nil || kind != waiting.KindSkill || made == nil || len(skills.accepted) != 1 || string(skills.edits) != `{"skillDigest":"x"}` {
		t.Errorf("accept: %s %v %v; accepted %v", kind, made, err, skills.accepted)
	}
	if err := s.Reject(ctx, skills.items[0].ID); err != nil || len(skills.rejected) != 1 {
		t.Errorf("reject: %v", err)
	}
	if err := s.Reject(ctx, asks.items[0].ID); !errors.Is(err, notify.ErrConflict) {
		t.Errorf("reject a question: %v", err)
	}
	if _, err := s.Get(ctx, uuid.NewV7()); !errors.Is(err, notify.ErrNotFound) {
		t.Errorf("get one nobody keeps: %v", err)
	}
}

// A key limited to channels reaches only the proposals there; one in no
// conversation (a skill) it reaches not at all.
func TestALimitedKeyReachesItsChannelsAlone(t *testing.T) {
	general := uuid.NewV7()
	out := proposal(waiting.KindMessage, 1, uuid.NewV7())
	in := proposal(waiting.KindMessage, 2, general)
	skill := proposal(waiting.KindSkill, 3, uuid.UUID{})
	s := waiting.New()
	s.SetSources(func() []waiting.Source {
		return []waiting.Source{
			&source{kind: waiting.KindMessage, items: []waiting.Proposal{in, out}},
			&source{kind: waiting.KindSkill, items: []waiting.Proposal{skill}},
		}
	})
	ctx := caller(t, []uuid.UUID{general})

	page, err := s.List(ctx, waiting.Filter{}, "", 10)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != in.ID {
		t.Errorf("limited list: %+v, %v", page.Items, err)
	}
	// The oldest is beyond the key: a page of one reads on behind it.
	first, err := s.List(ctx, waiting.Filter{}, "", 1)
	if err != nil || len(first.Items) != 1 || first.Items[0].ID != in.ID {
		t.Errorf("a page of one: %+v, %v", first.Items, err)
	}
	for _, id := range []uuid.UUID{out.ID, skill.ID} {
		if _, err := s.Get(ctx, id); !errors.Is(err, notify.ErrNotFound) {
			t.Errorf("get %s beyond the key: %v", id, err)
		}
	}
}

// key is a caller by an API key with scopes.
func key(t *testing.T, scopes ...string) context.Context {
	return identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleMember, KeyID: uuid.NewV7(), Scopes: scopes})
}

// The proposals' scopes stand in for every module's own, and a key that
// holds a module's scope, as before /proposals, keeps reaching that
// module's kinds alone.
func TestTheProposalsScopesCoverEveryKindAndAModulesScopeItsOwn(t *testing.T) {
	skill := proposal(waiting.KindSkill, 1, uuid.UUID{})
	message := proposal(waiting.KindMessage, 2, uuid.NewV7())
	skills := &source{kind: waiting.KindSkill, items: []waiting.Proposal{skill},
		scopes: waiting.Scopes{Read: []string{"skill:read"}, Write: []string{"skill:write"}}}
	messages := &source{kind: waiting.KindMessage, items: []waiting.Proposal{message},
		scopes: waiting.Scopes{Read: []string{"schedule:read"}, Write: []string{"schedule:write"}}}
	s := waiting.New()
	s.SetSources(func() []waiting.Source { return []waiting.Source{skills, messages} })
	for _, c := range []struct {
		scopes []string
		want   int
	}{
		{[]string{identity.ScopeProposalsRead}, 2},
		{[]string{"skill:read"}, 1},
		{[]string{"chat:read"}, 0},
	} {
		page, err := s.List(key(t, c.scopes...), waiting.Filter{}, "", 10)
		if err != nil || len(page.Items) != c.want {
			t.Errorf("a key with %v lists %+v, %v; want %d", c.scopes, page.Items, err, c.want)
		}
	}
	_, _, err := s.Accept(key(t, identity.ScopeProposalsWrite), skill.ID, nil)
	if err != nil {
		t.Errorf("accept with proposals:write: %v", err)
	}
	_, _, err = s.Accept(key(t, "skill:write"), skill.ID, nil)
	if err != nil {
		t.Errorf("accept with the skill's write scope alone: %v", err)
	}
	_, _, err = s.Accept(key(t, "skill:read", "skill:write"), skill.ID, nil)
	if err != nil {
		t.Errorf("accept with the skill's scopes: %v", err)
	}
	_, _, err = s.Accept(key(t, identity.ScopeProposalsRead), skill.ID, nil)
	if !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("accept with proposals:read alone: %v, want forbidden", err)
	}
	// Edits are the caller's own content: they need the module's own
	// write scope, which proposals:write does not stand in for.
	edits := []byte(`{"files":[]}`)
	_, _, err = s.Accept(key(t, identity.ScopeProposalsWrite), skill.ID, edits)
	if !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("accept with edits and proposals:write alone: %v, want forbidden", err)
	}
	_, _, err = s.Accept(key(t, identity.ScopeProposalsWrite, "skill:write"), skill.ID, edits)
	if err != nil {
		t.Errorf("accept with edits and the skill's write scope: %v", err)
	}
}
