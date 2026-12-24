// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package hooks

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Always is a level the person chose on a confirmation besides their yes
// (docs/explanation/trust-rules.md): the targets of a rule for targets, each one of the call's
// destinations, and whether it holds in runs nobody waits on.
type Always struct {
	Level      runs.Level
	Targets    []string
	Unattended bool
}

// trusts checks who may create the trust rule h and fills its end. A
// trust rule decides that a person's confirmation is not needed, so it
// creates access as a key does: only a browser session makes one
// (docs/explanation/trust-rules.md), never an API key, so no agent allows
// itself. A person's rule for
// every outbound tool ends after BlanketDays; one the organization's
// policy does not allow at all is refused.
func (s *Service) trusts(ctx context.Context, p identity.Principal, h *Hook) error {
	if h.Action != ActionTrust {
		return nil
	}
	if p.ViaKey() {
		return fmt.Errorf("%w: a trust rule needs a browser session", assistant.ErrForbidden)
	}
	if h.Scope != ScopePerson {
		return nil
	}
	policy, err := s.store.Policy(ctx)
	if err != nil {
		return err
	}
	if h.Trust.Level == runs.LevelAll {
		if !policy.Blanket {
			return fmt.Errorf("%w: the organization allows no rule for every outbound tool", assistant.ErrForbidden)
		}
		end := s.now().AddDate(0, 0, BlanketDays)
		if h.Trust.ExpiresAt == nil || h.Trust.ExpiresAt.After(end) {
			h.Trust.ExpiresAt = &end
		}
	}
	if err := s.member(ctx, p, *h); err != nil {
		return err
	}
	if h.Trust.Unattended && !policy.Unattended {
		return fmt.Errorf("%w: the organization allows no rule in runs nobody waits on", assistant.ErrForbidden)
	}
	return nil
}

// member checks that a person's rule for a conversation is one of a
// conversation they are in: it holds only there.
func (s *Service) member(ctx context.Context, p identity.Principal, h Hook) error {
	if h.Trust.ChannelID == (uuid.UUID{}) {
		return nil
	}
	v, err := s.channels.Channel(ctx, h.Trust.ChannelID)
	if chat.Unreadable(err) || err == nil && (v.Role == "" || h.OwnerID != p.UserID) {
		return invalid("trust.channelId", "a conversation you are in")
	}
	return err
}

// ruleFor is the person's trust rule a confirmation's always makes: of
// its tool in its conversation, for the destinations chosen, of its tool,
// or of every outbound tool; only a level the card offered and targets
// that each match one of the call's destinations.
func ruleFor(c runs.Confirmation, a Always) (Hook, error) {
	if !slices.Contains(c.Ask.Levels, a.Level) {
		return Hook{}, invalid("always.level", "one of the levels the confirmation offers")
	}
	if a.Unattended && a.Level != runs.LevelTarget {
		return Hook{}, invalid("always.unattended", "only with level target")
	}
	h := Hook{Scope: ScopePerson, OwnerID: c.Job.RequestedBy, Action: ActionTrust, Mode: ModeActive, Trust: Trust{Level: a.Level, Unattended: a.Unattended}}
	tool := c.Call.Name
	switch a.Level {
	case runs.LevelConversation:
		h.Tools, h.Trust.ChannelID = []string{tool}, c.Job.ChannelID
		h.Name = tool + " · " + c.Job.ChannelID.String()
	case runs.LevelTarget:
		if len(a.Targets) == 0 || slices.ContainsFunc(a.Targets, func(t string) bool {
			return !slices.ContainsFunc(c.Ask.Destinations, func(d runs.Destination) bool { return d.Matchable() && matchOne(t, d.Target()) })
		}) {
			return Hook{}, invalid("always.targets", "patterns that each match a destination of the call")
		}
		h.Targets = slices.Clone(a.Targets)
		h.Name = strings.Join(h.Targets, ", ")
	case runs.LevelTool:
		h.Tools, h.Name = []string{tool}, tool
	case runs.LevelAll:
		h.Name = "*"
	}
	h.Name = cut("always: "+h.Name, maxName)
	return h, h.check()
}

func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// always stores the trust rule a person's yes chose, as Create would.
func (s *Service) always(ctx context.Context, p identity.Principal, c runs.Confirmation, a *Always) (Hook, error) {
	if a == nil {
		return Hook{}, nil
	}
	h, err := ruleFor(c, *a)
	if err != nil {
		return Hook{}, err
	}
	if err := s.trusts(ctx, p, &h); err != nil {
		return Hook{}, err
	}
	return h, nil
}

// widens reports whether p lets assistants do more on their own than
// old: a higher cap of a group (or of tools without one), rules for every
// outbound tool, rules in runs nobody waits on, rules that last longer,
// higher rate caps, mail outside the own domains, or more domains of its
// own (whose mail the caps of outside recipients do not count).
func (p Policy) widens(old Policy) bool {
	for _, g := range append([]string{""}, Groups...) {
		if p.Cap(g).Rank() > old.Cap(g).Rank() {
			return true
		}
	}
	longer := old.RuleDays > 0 && (p.RuleDays == 0 || p.RuleDays > old.RuleDays)
	moreDomains := slices.ContainsFunc(p.InternalDomains, func(d string) bool { return !old.Internal(d) })
	return p.Blanket && !old.Blanket || p.Unattended && !old.Unattended || longer ||
		p.CallsPerHour > old.CallsPerHour || p.ExternalPerHour > old.ExternalPerHour ||
		moreDomains || old.InternalMailOnly && !p.InternalMailOnly
}

// policied is a copy of c under the organization's trust policy as stored
// now, at this time; the copy rereads it too (Chain.Current).
func (s *Service) policied(ctx context.Context, c *Chain) (*Chain, error) {
	policy, err := s.store.Policy(ctx)
	if err != nil {
		return nil, err
	}
	out := *c
	return out.Under(policy, s.now()), nil
}

// Policy returns the organization's trust policy; everyone signed in
// reads it, which the card and the list of rules explain.
func (s *Service) Policy(ctx context.Context) (Policy, error) {
	if _, err := identity.PrincipalFrom(ctx); err != nil {
		return Policy{}, err
	}
	return s.store.Policy(ctx)
}

// StandingYes implements module.Trust: the policy lets a person's yes for
// a tool of group hold in runs nobody waits on, as a rule for targets does
// (runs.LevelTarget), and with InternalMailOnly only to its own domains.
func (s *Service) StandingYes(ctx context.Context, group string, recipients []string) (bool, error) {
	p, err := s.store.Policy(ctx)
	if err != nil {
		return false, err
	}
	if p.InternalMailOnly && slices.ContainsFunc(recipients, func(address string) bool {
		return !p.Internal(address[strings.LastIndex(address, "@")+1:])
	}) {
		return false, nil
	}
	return p.Unattended && p.Cap(group).Rank() >= runs.LevelTarget.Rank(), nil
}

// SetPolicy stores the organization's trust policy; admins alone. A
// change that lets assistants do more on their own needs a browser
// session, as a trust rule does (docs/explanation/trust-rules.md): an agent with an admin's key
// could otherwise lift the caps for itself. Narrowing works with a key.
func (s *Service) SetPolicy(ctx context.Context, in Policy) (Policy, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Policy{}, err
	}
	if err := forbiddenUnless(p.ActsAsAdmin()); err != nil {
		return Policy{}, err
	}
	if err := in.Check(); err != nil {
		return Policy{}, err
	}
	if p.ViaKey() {
		old, err := s.store.Policy(ctx)
		if err != nil {
			return Policy{}, err
		}
		if in.widens(old) {
			return Policy{}, fmt.Errorf("%w: a policy that allows more needs a browser session", assistant.ErrForbidden)
		}
	}
	in.UpdatedBy, in.UpdatedAt = p.UserID, s.now()
	ev := assistant.Event{Type: assistant.TrustPolicyChanged, Topics: []string{chat.PublicChannels}}
	if err := s.store.SetPolicy(ctx, in, ev); err != nil {
		return Policy{}, err
	}
	levels := make([]string, 0, len(in.MaxLevels))
	for _, g := range Groups {
		if l, ok := in.MaxLevels[g]; ok {
			levels = append(levels, g+"="+string(l))
		}
	}
	s.audit.Record(ctx, audit.Entry{
		Action: audit.AssistantTrustPolicyUpdated, Target: "assistant-trust-policy", Actor: p.UserID, Outcome: audit.OutcomeSuccess,
		Details: map[string]string{
			"maxLevels": strings.Join(levels, ","), "blanket": strconv.FormatBool(in.Blanket),
			"internalMailOnly": strconv.FormatBool(in.InternalMailOnly), "ruleDays": strconv.Itoa(in.RuleDays),
			"callsPerHour": strconv.Itoa(in.CallsPerHour), "externalPerHour": strconv.Itoa(in.ExternalPerHour),
			"unattended": strconv.FormatBool(in.Unattended),
		},
	})
	return in, nil
}
