// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package revoke_test

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/calllog"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/revoke"
)

// Every transaction takes the rules' locks in one order, the workspace's
// first, so no two wait on each other; a revocation of one
// conversation's or agent's rules takes the workspace's key shared.
func TestTheRulesLocksComeInOneOrder(t *testing.T) {
	channel, agent := uuid.NewV7(), uuid.NewV7()
	for _, c := range []struct {
		name string
		lock revoke.RuleLock
		want []revoke.LockKey
	}{
		{"every rule", revoke.RuleLock{Exclusive: true}, []revoke.LockKey{{Name: "invocations.rules", Exclusive: true}}},
		{"an invocation's read", revoke.RuleLock{Channel: channel, Agent: agent}, []revoke.LockKey{
			{Name: "invocations.rules"}, {Name: "invocations.rules:" + channel.String()}, {Name: "invocations.rules:" + agent.String()},
		}},
		{"a conversation's revocation", revoke.RuleLock{Channel: channel, Exclusive: true}, []revoke.LockKey{
			{Name: "invocations.rules"}, {Name: "invocations.rules:" + channel.String(), Exclusive: true},
		}},
	} {
		got := c.lock.Keys()
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

// steps records what a transaction did, in order.
type steps struct{ did []string }

func (s *steps) LockRules(_ context.Context, l revoke.RuleLock) error {
	s.did = append(s.did, "lock "+l.Keys()[len(l.Keys())-1].Name)
	return nil
}

func (s *steps) EndHandles(context.Context, handles.Scope, handles.Reason, time.Time) (int, error) {
	s.did = append(s.did, "end")
	return 2, nil
}

func (s *steps) CloseOpenExternal(_ context.Context, _ handles.Scope, o calllog.Outcome, _ time.Time) ([]uuid.UUID, error) {
	s.did = append(s.did, "close "+string(o))
	return nil, nil
}

func service(st *steps) *revoke.Service[*steps] {
	return revoke.New(revoke.Ports[*steps]{
		InTx: func(ctx context.Context, fn func(context.Context, *steps) error) error { return fn(ctx, st) },
		Now:  time.Now,
	})
}

// A revocation locks the rules it changes, then changes them, then ends
// their handles and closes their calls: stopped for a rule taken away,
// agentUnreachable for an agent no longer reached.
func TestARevocationLocksChangesThenEnds(t *testing.T) {
	agent := uuid.NewV7()
	st := &steps{}
	err := service(st).Revoking(t.Context(), handles.Event{Reason: handles.ConsentWithdrawn, Agent: agent, Channel: uuid.NewV7()},
		func(ctx context.Context, tx *steps, end func(context.Context) (int, error)) error {
			tx.did = append(tx.did, "change")
			_, err := end(ctx)
			return err
		})
	if err != nil || len(st.did) != 4 || st.did[1] != "change" || st.did[2] != "end" || st.did[3] != "close stopped" {
		t.Errorf("%v: %v", st.did, err)
	}
	st = &steps{}
	n, err := service(st).Revoke(t.Context(), handles.Event{Reason: handles.RuntimeNone, Agent: agent})
	if err != nil || n != 2 || !slices.Equal(st.did, []string{"lock invocations.rules:" + agent.String(), "end", "close agentUnreachable"}) {
		t.Errorf("%d %v: %v", n, st.did, err)
	}
}
