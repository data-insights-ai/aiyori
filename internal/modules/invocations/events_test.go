// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
)

// line is one system message a channel's grant posted.
type line struct {
	channel, agent uuid.UUID
	grant          string
}

// lines records the system messages chat would post; with fail set it
// posts none and fails, as chat failing to post.
type lines struct {
	posted []line
	fail   error
}

func (l *lines) PostAgentGrant(_ context.Context, channel, agent uuid.UUID, grant string) error {
	if l.fail != nil {
		return l.fail
	}
	l.posted = append(l.posted, line{channel, agent, grant})
	return nil
}

// Each change of what a conversation allows agents that are no member
// tells its readers (agent_access.changed), the workspace's switch
// everyone signed in (agent_settings.changed); a refused change tells
// no one.
func TestEveryChangeOfAConversationsRulesTellsItsReaders(t *testing.T) {
	o := operations(t)
	owner, admin, ada := as(t, o.owner, false), as(t, o.admin, true), as(t, o.ada, false)
	steps := []struct {
		name string
		do   func() error
	}{
		{"the workspace on", func() error { _, err := o.s.SetMentionWithoutMembership(admin, true); return err }},
		{"the channel off", func() error { _, err := o.s.SwitchConversation(owner, o.channel, true); return err }},
		{"the channel on", func() error { _, err := o.s.SwitchConversation(owner, o.channel, false); return err }},
		{"a grant", func() error {
			_, err := o.s.SetPolicy(owner, o.channel, o.agent, invocations.Grant{Reach: invocations.ReachThread})
			return err
		}},
		{"the grant removed", func() error { return o.s.RemovePolicy(owner, o.channel, o.agent) }},
		{"a yes", func() error { _, err := o.s.Consent(ada, o.direct, o.agent); return err }},
		{"the yes withdrawn", func() error { return o.s.WithdrawConsent(ada, o.direct, o.agent) }},
	}
	for _, step := range steps {
		err := step.do()
		if err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
	}
	want := []uuid.UUID{{}, o.channel, o.channel, o.channel, o.channel, o.direct, o.direct}
	got := o.store.Changed()
	if !slices.Equal(got, want) {
		t.Errorf("events %v, want %v", got, want)
	}
	err := o.s.RemovePolicy(owner, o.channel, o.agent)
	if err != nil {
		t.Fatalf("no grant to remove: %v", err)
	}
	_, err = o.s.SwitchConversation(as(t, o.member, false), o.channel, true)
	if !errors.Is(err, invocations.ErrForbidden) {
		t.Fatalf("a member's switch: %v", err)
	}
	after := o.store.Changed()
	if len(after) != len(want) {
		t.Errorf("refused and empty changes told %v", after[len(want):])
	}
}

// A channel's grant posts its line, naming the agent and the grant, and
// removing it posts the line of the default; a grant refused posts none.
func TestAChannelsGrantPostsALine(t *testing.T) {
	o := operations(t)
	var l lines
	ports := o.ports()
	ports.Lines = &l
	o.s = invocations.NewService(ports)
	owner := as(t, o.owner, false)
	_, err := o.s.SetPolicy(owner, o.channel, o.agent, invocations.Grant{Reach: invocations.ReachConversation, Documents: true})
	if err != nil {
		t.Fatal(err)
	}
	err = o.s.RemovePolicy(owner, o.channel, o.agent)
	if err != nil {
		t.Fatal(err)
	}
	_, err = o.s.SetPolicy(as(t, o.member, false), o.channel, o.agent, invocations.Grant{Reach: invocations.ReachThread})
	if !errors.Is(err, invocations.ErrForbidden) {
		t.Fatalf("a member's grant: %v", err)
	}
	want := []line{{o.channel, o.agent, "conversation+documents"}, {o.channel, o.agent, ""}}
	if !slices.Equal(l.posted, want) {
		t.Errorf("lines %+v, want %+v", l.posted, want)
	}
}

// A grant and its line commit together: when the line cannot be posted,
// the grant is not set, and a grant is not removed either.
func TestAGrantAndItsLineCommitTogether(t *testing.T) {
	o := operations(t)
	l := lines{fail: errors.New("chat down")}
	ports := o.ports()
	ports.Lines = &l
	o.s = invocations.NewService(ports)
	owner := as(t, o.owner, false)
	_, err := o.s.SetPolicy(owner, o.channel, o.agent, invocations.Grant{Reach: invocations.ReachThread})
	if err == nil {
		t.Fatal("set without its line")
	}
	conv, err := o.s.ConversationOf(owner, o.channel)
	if err != nil || len(conv.Policies) != 0 {
		t.Fatalf("a grant without its line: %+v, %v", conv.Policies, err)
	}
	l.fail = nil
	if _, err := o.s.SetPolicy(owner, o.channel, o.agent, invocations.Grant{Reach: invocations.ReachThread}); err != nil {
		t.Fatal(err)
	}
	l.fail = errors.New("chat down")
	if err := o.s.RemovePolicy(owner, o.channel, o.agent); err == nil {
		t.Fatal("removed without its line")
	}
	conv, err = o.s.ConversationOf(owner, o.channel)
	if err != nil || len(conv.Policies) != 1 {
		t.Errorf("removed without its line: %+v, %v", conv.Policies, err)
	}
}

// A grant names an active agent that is no member of the channel: no
// unknown or disabled account, no person, and no agent that is a member.
func TestAGrantNamesAnActiveAgentOutside(t *testing.T) {
	o := operations(t)
	disabled, person, inside, assistant := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	ports := o.ports()
	accounts := ports.Accounts.(invocationstest.Accounts)
	accounts.Of[disabled], accounts.Of[person] = identity.KindService, identity.KindPerson
	accounts.Of[inside], accounts.Of[assistant] = identity.KindService, identity.KindAssistant
	accounts.Disabled = []uuid.UUID{disabled}
	ports.Accounts = accounts
	members := ports.Members.(invocationstest.Members)
	members[o.channel] = append(members[o.channel], inside)
	o.s = invocations.NewService(ports)
	owner := as(t, o.owner, false)
	thread := invocations.Grant{Reach: invocations.ReachThread}
	for name, id := range map[string]uuid.UUID{
		"unknown": uuid.NewV7(), "disabled": disabled, "a person": person, "a member": inside,
	} {
		_, err := o.s.SetPolicy(owner, o.channel, id, thread)
		if !errors.Is(err, invocations.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, id := range map[string]uuid.UUID{"a service account": o.agent, "an assistant": assistant} {
		_, err := o.s.SetPolicy(owner, o.channel, id, thread)
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
