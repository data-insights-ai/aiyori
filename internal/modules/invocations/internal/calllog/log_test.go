// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package calllog_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/calllog"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/refusals"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/runtime"
)

// rows are the log, newest first.
type rows []calllog.Invocation

func (r rows) Log(_ context.Context, f calllog.Filter, after uuid.UUID, limit int) ([]calllog.Invocation, error) {
	var out []calllog.Invocation
	started := after == (uuid.UUID{})
	for _, inv := range r {
		if !started {
			started = inv.ID == after
			continue
		}
		if f.Agents != nil && !slices.Contains(f.Agents, inv.AgentID) || f.Channel != (uuid.UUID{}) && inv.ChannelID != f.Channel {
			continue
		}
		out = append(out, inv)
	}
	return out[:min(limit, len(out))], nil
}

func (r rows) AddCost(_ context.Context, reply uuid.UUID, cost float64) error {
	for i := range r {
		if r[i].ReplyID == reply {
			r[i].Cost = new(*r[i].Cost + cost)
		}
	}
	return nil
}

// A run's cost adds to its call's; a run that cost nothing writes none.
func TestARunsCostAddsUp(t *testing.T) {
	reply := uuid.NewV7()
	r := rows{{ID: uuid.NewV7(), ReplyID: reply, Cost: new(1.0)}}
	s := calllog.New(calllog.Ports{Store: r})
	for _, cost := range []float64{0.5, 0, -1} {
		if err := s.Spent(t.Context(), reply, cost); err != nil {
			t.Fatal(err)
		}
	}
	if *r[0].Cost != 1.5 {
		t.Errorf("cost %v", *r[0].Cost)
	}
}

// members are the people of each conversation.
type members map[uuid.UUID][]uuid.UUID

func (m members) MembersAmong(_ context.Context, channel uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return !slices.Contains(m[channel], id) }), nil
}

func as(t *testing.T, id uuid.UUID, role identity.Role) context.Context {
	return identity.WithPrincipal(t.Context(), identity.Principal{UserID: id, Role: role, SessionID: uuid.NewV7()})
}

// An admin reads every call by pages; an owner reads their agent's calls
// only where they are a member, another asker shown as nobody; anyone
// else reads neither.
func TestTheLogShowsEachReaderWhatTheyMaySee(t *testing.T) {
	admin, owner, other, agent := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	shared, apart := uuid.NewV7(), uuid.NewV7()
	r := rows{
		{ID: uuid.NewV7(), AgentID: agent, AskerID: other, ChannelID: shared},
		{ID: uuid.NewV7(), AgentID: agent, AskerID: owner, ChannelID: shared},
		{ID: uuid.NewV7(), AgentID: agent, AskerID: other, ChannelID: apart},
	}
	s := calllog.New(calllog.Ports{
		Store: r, Members: members{shared: {owner}},
		Owned: func(_ context.Context, person uuid.UUID) ([]uuid.UUID, error) {
			if person == owner {
				return []uuid.UUID{agent}, nil
			}
			return nil, nil
		},
	})
	page, err := s.AdminLog(as(t, admin, identity.RoleAdmin), uuid.UUID{}, uuid.UUID{}, uuid.UUID{}, 2)
	if err != nil || len(page.Items) != 2 || page.Next != r[1].ID {
		t.Fatalf("the admin's first page: %+v, %v", page, err)
	}
	page, err = s.AdminLog(as(t, admin, identity.RoleAdmin), uuid.UUID{}, uuid.UUID{}, page.Next, 2)
	if err != nil || len(page.Items) != 1 || page.Next != (uuid.UUID{}) {
		t.Fatalf("the admin's last page: %+v, %v", page, err)
	}
	_, err = s.AdminLog(as(t, owner, identity.RoleMember), uuid.UUID{}, uuid.UUID{}, uuid.UUID{}, 10)
	if !errors.Is(err, refusals.ErrForbidden) {
		t.Errorf("a member reads the admins' log: %v", err)
	}
	page, err = s.OwnerLog(as(t, owner, identity.RoleMember), agent, uuid.UUID{}, 10)
	if err != nil || len(page.Items) != 2 || page.Items[0].AskerID != runtime.Nobody || page.Items[1].AskerID != owner {
		t.Errorf("the owner's log: %+v, %v", page, err)
	}
	_, err = s.OwnerLog(as(t, other, identity.RoleMember), agent, uuid.UUID{}, 10)
	if !errors.Is(err, refusals.ErrNotFound) {
		t.Errorf("another reads the owner's log: %v", err)
	}
}
