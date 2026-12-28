// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package personal is the invocations module's part of a person's data
// (ADR 0016, ADR 0040 "The invocation log"): the export of every person
// column as the fragment describes it, the erasure and the retention of
// the askers.
package personal

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// Part is the module's personal data. Retention is how long an invocation
// names who asked (AGENT_INVOCATION_RETENTION); the retention sweep also
// finishes the erasures a released hold held back (ForgetErased). It erases after chat
// (StageData): nothing here acts in the person's name.
func Part(s *invocations.Service, retention time.Duration) module.Personal {
	return module.Personal{
		Stage: module.StageData,
		Erase: func(ctx context.Context, e module.Erasure) error { return s.ErasePerson(ctx, e.Person) },
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			p, err := s.PersonalData(ctx, me)
			return func(w module.ExportWriter) { write(w, p) }, err
		},
		Retain: func(ctx context.Context, r module.Retention) (module.Removed, error) {
			n, err := s.ForgetAskersBefore(ctx, r.Now.Add(-retention))
			// What a hold kept of a person erased meanwhile goes once no
			// hold keeps it (docs/explanation/legal-holds.md).
			return module.Removed{"invocationAskers": n}, errors.Join(err, s.ForgetErased(ctx))
		},
	}
}

func write(w module.ExportWriter, p invocations.Personal) {
	w.Items("agentInvocations", module.All(p.Asked, Invocation))
	w.Items("ownedAgentInvocations", module.All(p.OfAgents, Invocation))
	w.Items("agentConsents", module.All(p.Consents, consent))
	w.Items("agentPolicies", module.All(p.Policies, policy))
	w.Items("agentSwitches", module.All(p.Switches, switchOff))
	w.Items("agentNotices", module.All(p.Notices, notice))
	w.Items("agentEnvelopeOptIns", module.All(p.Envelopes, envelope))
}

// Invocation is an invocation as the export and the log show it.
func Invocation(i invocations.Invocation) api.ExportedInvocation {
	out := api.ExportedInvocation{
		Id: types.UUID(i.ID), AgentId: types.UUID(i.AgentID), AskerId: optionalID(i.AskerID), ChannelId: optionalID(i.ChannelID),
		MessageId: optionalID(i.MessageID), ReplyId: optionalID(i.Answer()),
		Trigger: api.ExportedInvocationTrigger(i.Trigger), Hops: i.Hops,
		Grant: api.InvocationGrant(i.Grant.Reach), Documents: i.Grant.Documents,
		Runtime: shownRuntime(i), Host: i.Host, CostUsd: i.Cost,
		CreatedAt: i.CreatedAt, ClosedAt: optionalTime(i.ClosedAt),
	}
	if i.Outcome != "" {
		o := api.ExportedInvocationOutcome(i.Outcome)
		out.Outcome = &o
	}
	return out
}

func consent(c invocations.Consent) api.ExportedInvocationConsent {
	return api.ExportedInvocationConsent{ChannelId: types.UUID(c.ChannelID), AgentId: types.UUID(c.AgentID), SaidAt: c.SaidAt, ErasedAt: optionalTime(c.ErasedAt)}
}

func policy(p invocations.Policy) api.ExportedInvocationPolicy {
	return api.ExportedInvocationPolicy{
		ChannelId: types.UUID(p.ChannelID), AgentId: types.UUID(p.AgentID), Grant: api.InvocationGrant(p.Grant.Reach), Documents: p.Grant.Documents, SetAt: p.SetAt,
	}
}

func switchOff(s invocations.Switch) api.ExportedInvocationSwitch {
	return api.ExportedInvocationSwitch{ChannelId: types.UUID(s.ChannelID), OffAt: s.OffAt}
}

func notice(n invocations.Notice) api.ExportedInvocationNotice {
	return api.ExportedInvocationNotice{AgentId: types.UUID(n.AgentID), Host: n.Host, ShownAt: n.ShownAt}
}

func envelope(e invocations.Envelope) api.ExportedEnvelopeOptIn {
	return api.ExportedEnvelopeOptIn{AgentId: types.UUID(e.AgentID), Version: e.Version, OptedInAt: e.OptedInAt}
}

// optionalID leaves out the zero id, which is Nobody for a person.
func optionalID(id uuid.UUID) *types.UUID {
	if id == invocations.Nobody {
		return nil
	}
	return new(types.UUID(id))
}

func optionalTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// shownRuntime is the runtime of the agent an invocation called, as the
// API shows it: the log stores none for a call where the agent could not
// be asked without membership, which is an external agent reached as a
// member, and for an integration's firing, whose account is no agent and
// shows none.
func shownRuntime(i invocations.Invocation) *api.AgentRuntime {
	switch {
	case i.Runtime == invocations.RuntimeHosted:
		return new(api.AgentRuntimeHosted)
	case i.Runtime == invocations.RuntimeExternal, i.Trigger == invocations.TriggerMembership:
		return new(api.AgentRuntimeExternal)
	}
	return nil
}
