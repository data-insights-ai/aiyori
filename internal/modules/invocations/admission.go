// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/admission"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/grants"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/limits"
)

// Kind is a conversation's kind as Admit tells them apart.
type Kind = grants.Kind

// Conversation kinds as Admit tells them apart.
const (
	KindChannel = grants.Channel
	KindDirect  = grants.Direct
	KindGroup   = grants.Group
)

// The values of admission (internal/admission, internal/grants,
// internal/limits).
type (
	// Request is what decides an invocation's admission and grant
	// (grants.Request).
	Request = grants.Request
	// Yes is a member's consent as Request counts it.
	Yes = grants.Yes
	// Caps are the core's keyed limiters of the invocation caps
	// (AGENT_INVOCATIONS_PER_ASKER_PER_HOUR, AGENT_INVOCATIONS_PER_CHANNEL_PER_HOUR).
	Caps = limits.Caps
	// CapSizes are the caps per hour as configured.
	CapSizes = limits.Sizes
	// Ask is one invocation to decide.
	Ask = admission.Ask
	// Refusal is why an invocation was refused.
	Refusal = admission.Refusal
	// Admission is Admit's answer.
	Admission = admission.Admission
	// Chat is the module as chat's port (chat.Invocations).
	Chat = admission.Chat
)

// The refusals: Admit's, a chain of agents too deep, and a cap reached.
const (
	RefusedEncrypted       = admission.RefusedEncrypted
	RefusedNotInvocable    = admission.RefusedNotInvocable
	RefusedGuest           = admission.RefusedGuest
	RefusedAskerNotMember  = admission.RefusedAskerNotMember
	RefusedOwnerNotMember  = admission.RefusedOwnerNotMember
	RefusedAskerNotOwner   = admission.RefusedAskerNotOwner
	RefusedWorkspaceOff    = admission.RefusedWorkspaceOff
	RefusedConversationOff = admission.RefusedConversationOff
	RefusedAssistantsOff   = admission.RefusedAssistantsOff
	RefusedModuleOff       = admission.RefusedModuleOff
	RefusedUnknown         = admission.RefusedUnknown
	RefusedTooDeep         = admission.RefusedTooDeep
	RefusedCapped          = admission.RefusedCapped
)

// YesOf is the consent as Request counts it: one marked erased is no yes.
func YesOf(c Consent) Yes { return Yes{Member: c.MemberID, Erased: !c.Counts()} }

// NewChat is the port on s; on says whether a module is switched on.
func NewChat(s *Service, on func(name string) bool) Chat { return admission.NewChat(s.admission, on) }

// Admit decides one invocation (admission.Service.Admit).
func (s *Service) Admit(ctx context.Context, a Ask) (Admission, error) {
	return s.admission.Admit(ctx, a)
}

// MessageDepth is the depth of a message by author in channel: 0 for a
// person's, for an agent's the highest hops of its open invocations
// there and at least 1.
func (s *Service) MessageDepth(ctx context.Context, author uuid.UUID, byAgent bool, channel uuid.UUID) (int, error) {
	return s.admission.MessageDepth(ctx, author, byAgent, channel)
}

// CapUse is the caps with the busiest askers' and conversations' use of
// them in the hour before now.
type CapUse = limits.Use

// CapUsed is how many counted invocations one asker or conversation had.
type CapUsed = limits.Used

// UseOfCaps is the caps' use, for an admin.
func (s *Service) UseOfCaps(ctx context.Context) (CapUse, error) {
	return limits.UseOf(ctx, s.p.Store, s.p.CapSizes, s.p.Now())
}
