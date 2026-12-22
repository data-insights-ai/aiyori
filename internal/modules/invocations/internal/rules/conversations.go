// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package rules

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/grants"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/refusals"
)

// Conversation is what a conversation allows agents that are no member
// there (docs/explanation/agents.md, "Consent"): whether the workspace's switch is on and
// the conversation turned it off, the channel owners' grants per agent,
// and the yeses its members gave, those a hold keeps after an erasure
// left out.
type Conversation struct {
	Workspace, SwitchedOff bool
	Policies               []Policy
	Consents               []Consent
}

// MentionWithoutMembership says whether the workspace lets agents be
// mentioned where they are no member; everyone signed in may ask.
func (s *Service) MentionWithoutMembership(ctx context.Context) (bool, error) {
	if _, err := identity.PrincipalFrom(ctx); err != nil {
		return false, err
	}
	return s.p.Store.Workspace(ctx)
}

// SetMentionWithoutMembership turns the workspace's switch on or off, for
// an admin. Off ends every open handle of an external agent at once and
// closes its call (docs/explanation/agents.md, "Ownership").
func (s *Service) SetMentionWithoutMembership(ctx context.Context, on bool) (bool, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return false, err
	}
	if !p.ActsAsAdmin() {
		return false, refusals.ErrForbidden
	}
	if err := s.person(ctx, p); err != nil {
		return false, err
	}
	change := func(ctx context.Context, tx Store) error {
		if err := tx.SetWorkspace(ctx, on, s.p.Now()); err != nil {
			return err
		}
		return tx.SettingsChanged(ctx)
	}
	if on {
		return true, s.p.InTx(ctx, change)
	}
	return false, s.revoke(ctx, handles.Event{Reason: handles.WorkspaceOff}, change)
}

// revoke runs change as a revocation of e (Ports.Revoking): behind the
// rules' locks, then the end of the handles e scopes, in one transaction.
func (s *Service) revoke(ctx context.Context, e handles.Event, change func(context.Context, Store) error) error {
	return s.p.Revoking(ctx, e, func(ctx context.Context, tx Store, end func(context.Context) error) error {
		if err := change(ctx, tx); err != nil {
			return err
		}
		return end(ctx)
	})
}

// ConversationOf is what the conversation the caller reads allows agents
// that are no member there.
func (s *Service) ConversationOf(ctx context.Context, channel uuid.UUID) (Conversation, error) {
	if _, err := s.channel(ctx, channel); err != nil {
		return Conversation{}, err
	}
	return s.conversationOf(ctx, channel)
}

func (s *Service) conversationOf(ctx context.Context, channel uuid.UUID) (Conversation, error) {
	var c Conversation
	var err error
	st := s.p.Store
	if c.Workspace, err = st.Workspace(ctx); err != nil {
		return Conversation{}, err
	}
	if c.SwitchedOff, err = st.SwitchedOff(ctx, channel); err != nil {
		return Conversation{}, err
	}
	if c.Policies, err = st.PoliciesIn(ctx, channel); err != nil {
		return Conversation{}, err
	}
	consents, err := st.ConsentsIn(ctx, channel)
	c.Consents = slices.DeleteFunc(consents, func(c Consent) bool { return !c.Counts() })
	return c, err
}

// SwitchConversation turns mention without membership off in a
// conversation, or back to what the workspace says: in a channel for its
// owners and admins, in a direct or group conversation for its people.
// Off ends the open handles there at once and closes their calls.
func (s *Service) SwitchConversation(ctx context.Context, channel uuid.UUID, off bool) (Conversation, error) {
	v, err := s.channel(ctx, channel)
	if err != nil {
		return Conversation{}, err
	}
	decide := s.channelOwner
	if v.Kind == chat.KindDirect {
		decide = s.direct
	}
	p, err := decide(ctx, channel)
	if err != nil {
		return Conversation{}, err
	}
	change := told(channel, func(ctx context.Context, tx Store) error {
		if off {
			return tx.TurnOff(ctx, Switch{ChannelID: channel, OffBy: p.UserID, OffAt: s.p.Now()})
		}
		_, err := tx.TurnOn(ctx, channel)
		return err
	})
	if off {
		err = s.revoke(ctx, handles.Event{Reason: handles.ConversationOff, Channel: channel}, change)
	} else {
		err = s.p.InTx(ctx, change)
	}
	if err != nil {
		return Conversation{}, err
	}
	return s.conversationOf(ctx, channel)
}

// changing runs change in a transaction that tells the conversation's
// readers its rules for agents changed (EventAccessChanged).
func (s *Service) changing(ctx context.Context, channel uuid.UUID, change func(context.Context, Store) error) error {
	return s.p.InTx(ctx, told(channel, change))
}

// told is change, then EventAccessChanged of the conversation, in its
// transaction.
func told(channel uuid.UUID, change func(context.Context, Store) error) func(context.Context, Store) error {
	return func(ctx context.Context, tx Store) error {
		if err := change(ctx, tx); err != nil {
			return err
		}
		return tx.AccessChanged(ctx, channel)
	}
}

// line records a channel's grant for an agent in its history; grant is
// empty for the default again.
func (s *Service) line(ctx context.Context, channel, agent uuid.UUID, grant string) error {
	if s.p.Lines == nil {
		return nil
	}
	return s.p.Lines.PostAgentGrant(ctx, channel, agent, grant)
}

// SetPolicy sets the grant an agent that is no member reads by in a
// channel, for its owners and admins (docs/explanation/agents.md, "In a channel"): an
// active service account or assistant (outsider). It ends the agent's
// open handles there, which were given under the grant before, and posts
// its line in the same transaction.
func (s *Service) SetPolicy(ctx context.Context, channel, agent uuid.UUID, g grants.Grant) (Policy, error) {
	if !slices.Contains([]grants.Reach{grants.IDs, grants.Message, grants.Thread, grants.Conversation}, g.Reach) {
		return Policy{}, fmt.Errorf("%w: grant: one of ids, message, thread, conversation", refusals.ErrInvalidInput)
	}
	p, err := s.channelOwner(ctx, channel)
	if err != nil {
		return Policy{}, err
	}
	if err := s.outsider(ctx, channel, agent); err != nil {
		return Policy{}, err
	}
	policy := Policy{ChannelID: channel, AgentID: agent, Grant: g, SetBy: p.UserID, SetAt: s.p.Now()}
	put := told(channel, func(ctx context.Context, tx Store) error { return tx.PutPolicy(ctx, policy) })
	return policy, s.withLine(ctx, channel, agent, g.Name(), put)
}

// RemovePolicy returns an agent to the default grant in a channel, for
// its owners and admins, and ends its open handles there, with its line
// in the same transaction. Without a grant it still ends them, so a retry
// ends what a failure left open, and posts no line.
func (s *Service) RemovePolicy(ctx context.Context, channel, agent uuid.UUID) error {
	if _, err := s.channelOwner(ctx, channel); err != nil {
		return err
	}
	return s.withLine(ctx, channel, agent, "", func(ctx context.Context, tx Store) error {
		removed, err := tx.RemovePolicy(ctx, channel, agent)
		if err != nil || !removed {
			return err
		}
		return tx.AccessChanged(ctx, channel)
	})
}

// withLine changes the agent's grant in channel by change, ends its open
// handles there and posts the line of the grant it now has, all in one
// transaction (ADR 0018: chat joins it through the context). Every path
// takes its locks in one order, rules, then the invocation's and handle's
// rows, then the channel's head, so none deadlocks: a message's post
// takes the rules shared in the chat port's Invoke and the head as it
// flushes; an outside agent's answer closes its invocation and handle
// (the chat port's Closed) and then takes the head as it flushes. So the
// grant takes the rules (Revoking), ends the handles (end) and only then
// posts its line, which takes the head. A removal of no grant posts none.
func (s *Service) withLine(ctx context.Context, channel, agent uuid.UUID, grant string, change func(context.Context, Store) error) error {
	e := handles.Event{Reason: handles.PolicyOff, Agent: agent, Channel: channel}
	return s.p.Revoking(ctx, e, func(ctx context.Context, tx Store, end func(context.Context) error) error {
		post, err := s.hadGrant(ctx, tx, channel, agent, grant)
		if err != nil {
			return err
		}
		if err := change(ctx, tx); err != nil {
			return err
		}
		if err := end(ctx); err != nil || !post {
			return err
		}
		return s.line(ctx, channel, agent, grant)
	})
}

// hadGrant is whether withLine posts a line: for a grant set, or for a
// removal of a grant the agent has, read before the change removes it.
func (s *Service) hadGrant(ctx context.Context, tx Store, channel, agent uuid.UUID, grant string) (bool, error) {
	if grant != "" {
		return true, nil
	}
	policies, err := tx.PoliciesIn(ctx, channel)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(policies, func(p Policy) bool { return p.AgentID == agent }), nil
}

// outsider refuses a grant for what is no active agent outside channel:
// an unknown or disabled account, a person, or an agent that is a member
// there, whose grant would never be read. Without Accounts or Members it
// refuses every one.
func (s *Service) outsider(ctx context.Context, channel, agent uuid.UUID) error {
	refused := fmt.Errorf("%w: agentId: an active service account or assistant that is no member", refusals.ErrInvalidInput)
	if s.p.Accounts == nil || s.p.Members == nil {
		return refused
	}
	active, err := s.p.Accounts.ActiveOf(ctx, []uuid.UUID{agent})
	if err != nil {
		return err
	}
	kinds, err := s.p.Accounts.Kinds(ctx, []uuid.UUID{agent})
	if err != nil {
		return err
	}
	if kind := kinds[agent]; len(active) == 0 || kind != identity.KindService && kind != identity.KindAssistant {
		return refused
	}
	members, err := s.p.Members.MembersAmong(ctx, channel, []uuid.UUID{agent})
	if err != nil {
		return err
	}
	if len(members) > 0 {
		return refused
	}
	return nil
}

// Consent is the caller's yes to an agent in a direct or group
// conversation they are a person of (docs/explanation/agents.md, "In a direct or group
// conversation"); a second yes keeps the first.
func (s *Service) Consent(ctx context.Context, channel, agent uuid.UUID) (Consent, error) {
	p, err := s.direct(ctx, channel)
	if err != nil {
		return Consent{}, err
	}
	c := Consent{ChannelID: channel, AgentID: agent, MemberID: p.UserID, SaidAt: s.p.Now()}
	if err := s.changing(ctx, channel, func(ctx context.Context, tx Store) error { return tx.GiveYes(ctx, c) }); err != nil {
		return Consent{}, err
	}
	conv, err := s.conversationOf(ctx, channel)
	if i := slices.IndexFunc(conv.Consents, func(o Consent) bool { return o.AgentID == agent && o.MemberID == p.UserID }); i >= 0 {
		c = conv.Consents[i]
	}
	return c, err
}

// WithdrawConsent withdraws the caller's yes to an agent there, which ends
// the agent's open handles in the conversation at once. Without a yes it
// still ends them, so a retry ends what a failure left open, and tells no
// one.
func (s *Service) WithdrawConsent(ctx context.Context, channel, agent uuid.UUID) error {
	p, err := s.direct(ctx, channel)
	if err != nil {
		return err
	}
	return s.revoke(ctx, handles.Event{Reason: handles.ConsentWithdrawn, Agent: agent, Channel: channel}, func(ctx context.Context, tx Store) error {
		withdrawn, err := tx.Withdraw(ctx, channel, agent, p.UserID)
		if err != nil || !withdrawn {
			return err
		}
		return tx.AccessChanged(ctx, channel)
	})
}

// channel is the conversation the caller reads; refusals.ErrConflict for an
// encrypted one, which admits no agent that is no member.
func (s *Service) channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error) {
	if s.p.Channels == nil {
		return chat.ChannelView{}, errors.New("invocations: built without chat's channels")
	}
	v, err := s.p.Channels.Channel(ctx, id)
	if err != nil {
		return chat.ChannelView{}, err
	}
	if v.Encrypted {
		return chat.ChannelView{}, fmt.Errorf("%w: an encrypted conversation admits no agent that is no member", refusals.ErrConflict)
	}
	return v, nil
}

// channelOwner is the caller, an owner of the channel or an admin there;
// a direct or group conversation has no policy.
func (s *Service) channelOwner(ctx context.Context, channel uuid.UUID) (identity.Principal, error) {
	v, err := s.channel(ctx, channel)
	if err != nil {
		return identity.Principal{}, err
	}
	p, _ := identity.PrincipalFrom(ctx)
	switch {
	case v.Kind == chat.KindDirect:
		return identity.Principal{}, fmt.Errorf("%w: a direct or group conversation decides by its members' yeses", refusals.ErrConflict)
	case !mayDecide(p, v):
		return identity.Principal{}, refusals.ErrForbidden
	}
	return p, s.person(ctx, p)
}

// direct is the caller, a person of the direct or group conversation; a
// channel decides by its policy.
func (s *Service) direct(ctx context.Context, channel uuid.UUID) (identity.Principal, error) {
	v, err := s.channel(ctx, channel)
	if err != nil {
		return identity.Principal{}, err
	}
	p, _ := identity.PrincipalFrom(ctx)
	switch {
	case v.Kind != chat.KindDirect:
		return identity.Principal{}, fmt.Errorf("%w: a channel decides by its owners' policy", refusals.ErrConflict)
	case !slices.Contains(v.DirectMembers(), p.UserID):
		return identity.Principal{}, refusals.ErrForbidden
	}
	return p, s.person(ctx, p)
}

// person refuses p unless it is a person. Only people decide what agents
// that are no member read: an agent in a conversation, one that owns a
// channel it created, or a service account with the admin role decides
// nothing for the people there, or it could let other agents in.
func (s *Service) person(ctx context.Context, p identity.Principal) error {
	if s.p.People == nil {
		return errors.New("invocations: built without identity's people")
	}
	people, err := s.p.People.PeopleOf(ctx, []uuid.UUID{p.UserID})
	if err != nil {
		return err
	}
	if len(people) == 0 {
		return refusals.ErrForbidden
	}
	return nil
}

// mayDecide reports whether p decides for a channel: its owner or an
// admin there (a person, which person checks).
func mayDecide(p identity.Principal, v chat.ChannelView) bool {
	return v.Role == chat.RoleOwner || p.ActsAsAdminIn(v.ID)
}
