// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package grants

import (
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/runtime"
)

// Kind is what the conversation is: a channel, or a direct conversation
// of two people or a group of up to eight (chat's KindDirect).
type Kind string

// The kinds.
const (
	Channel Kind = "channel"
	Direct  Kind = "direct"
	Group   Kind = "group"
)

// Request is everything Admit decides on, as the caller read it in the
// message's transaction.
type Request struct {
	Runtime runtime.Runtime
	// PersonsAgent: the agent is a person's, not the organization's.
	PersonsAgent bool
	// AgentMember: the agent is a member of the conversation.
	AgentMember bool
	Kind        Kind
	Encrypted   bool
	// GuestMember: a guest is a member of the conversation.
	GuestMember bool
	AskerGuest  bool
	AskerMember bool
	// OwnerMember: the agent's owner is a member; asked only of a
	// person's external agent.
	OwnerMember bool
	// Askers is who the owner of a person's external agent lets ask it
	// (runtime.Askers): anything but members lets only its owner, so an
	// unset choice asks no more; AskerOwner: the asker is that owner.
	Askers     runtime.Askers
	AskerOwner bool
	// Workspace: the workspace's switch for mention without membership is
	// on (off by default); SwitchedOff: the conversation turned it off.
	Workspace, SwitchedOff bool
	// AssistantsOff: the channel has assistants off.
	AssistantsOff bool
	// IntegrationsOff, AssistantOff: the module is switched off.
	IntegrationsOff, AssistantOff bool
	// Policy is the channel owners' grant for the agent; nil for none.
	Policy *Grant
	// Members are the conversation's people now, and Yeses their and
	// others' consents to the agent, of a direct or group conversation.
	Members []uuid.UUID
	Yeses   []Yes
	// AskerReads, OwnerReads and GuestReads are what the asker, the
	// agent's owner and a guest read of the conversation from the message:
	// a grant never reaches beyond them. Unset, they leave ids only.
	AskerReads, OwnerReads, GuestReads Grant
}

// Yes is a member's consent to the agent; Erased marks one a legal hold
// keeps after its member's erasure, which is no yes.
type Yes struct {
	Member uuid.UUID
	Erased bool
}

// Reason is why an invocation was refused.
type Reason string

// The reasons.
const (
	ReasonEncrypted       Reason = "encrypted"
	ReasonNotInvocable    Reason = "notInvocable"
	ReasonGuest           Reason = "guestAsker"
	ReasonAskerNotMember  Reason = "askerNotMember"
	ReasonOwnerNotMember  Reason = "ownerNotMember"
	ReasonAskerNotOwner   Reason = "askerNotOwner"
	ReasonWorkspaceOff    Reason = "workspaceOff"
	ReasonConversationOff Reason = "conversationOff"
	ReasonAssistantsOff   Reason = "assistantsOff"
	ReasonModuleOff       Reason = "moduleOff"
	ReasonUnknown         Reason = "unknownConversation"
)

// Unreachable reports whether the asker is told the agent is unreachable
// (AnswerProblem agentUnreachable): its module is switched off.
func (r Reason) Unreachable() bool { return r == ReasonModuleOff }

// Decision is Admit's answer: refused with a reason, or admitted with a
// grant, or as a member, which reads as today and needs no grant.
type Decision struct {
	Grant   Grant
	Member  bool
	Refused Reason
}

// Admitted reports whether the invocation may run.
func (d Decision) Admitted() bool { return d.Refused == "" }

func refuse(r Reason) Decision { return Decision{Refused: r} }

// Admit decides an invocation of an agent where it may be no member. A
// member is reached as today. Without membership: an encrypted
// conversation, an agent of runtime none and a guest asker are refused;
// the asker must be a member. An external agent needs integrations on,
// a person's its owner as a member and, unless its owner lets members
// ask it, the owner as the asker, the workspace's switch on and the
// conversation's not off, and reads the message unless the channel's
// policy or every member's yes says more. A hosted agent reads a direct
// or group conversation as today; in a channel it needs the assistant
// module and the channel's assistants on and both switches, and reads
// the thread unless the policy says otherwise. A grant never reaches
// beyond what the asker reads, for a person's external agent its owner,
// and with a guest member a guest.
func Admit(r Request) Decision {
	if r.AgentMember {
		return Decision{Member: true}
	}
	switch {
	case r.Encrypted:
		return refuse(ReasonEncrypted)
	case r.AskerGuest:
		return refuse(ReasonGuest)
	case !r.AskerMember:
		return refuse(ReasonAskerNotMember)
	case r.Kind != Channel && r.Kind != Direct && r.Kind != Group:
		return refuse(ReasonUnknown)
	}
	var d Decision
	switch r.Runtime {
	case runtime.External:
		d = external(r)
	case runtime.Hosted:
		d = hosted(r)
	default:
		return refuse(ReasonNotInvocable)
	}
	if !d.Admitted() {
		return d
	}
	d.Grant = d.Grant.Within(r.AskerReads)
	if r.Runtime == runtime.External && r.PersonsAgent {
		d.Grant = d.Grant.Within(r.OwnerReads)
	}
	if r.GuestMember {
		d.Grant = d.Grant.Within(r.GuestReads)
	}
	return d
}

func external(r Request) Decision {
	switch {
	case r.IntegrationsOff:
		return refuse(ReasonModuleOff)
	case r.PersonsAgent && !r.OwnerMember:
		return refuse(ReasonOwnerNotMember)
	case r.PersonsAgent && r.Askers != runtime.AskersMembers && !r.AskerOwner:
		return refuse(ReasonAskerNotOwner)
	}
	if d := switches(r); !d.Admitted() {
		return d
	}
	g, _ := Default(runtime.External)
	switch {
	case r.Kind == Channel && r.Policy != nil:
		g = *r.Policy
	case r.Kind != Channel && everyoneSaidYes(r.Members, r.Yeses):
		g = Grant{Reach: Conversation}
	}
	return Decision{Grant: g}
}

func hosted(r Request) Decision {
	if r.Kind != Channel {
		// Today's answer in a direct conversation of people, behind no
		// switch (ADR 0040: a hosted agent answers there as today).
		return Decision{Grant: Grant{Reach: Conversation}}
	}
	switch {
	case r.AssistantOff:
		return refuse(ReasonModuleOff)
	case r.AssistantsOff:
		return refuse(ReasonAssistantsOff)
	}
	if d := switches(r); !d.Admitted() {
		return d
	}
	if r.Policy != nil {
		return Decision{Grant: *r.Policy}
	}
	g, _ := Default(runtime.Hosted)
	return Decision{Grant: g}
}

// Default is what an agent of rt reads where it is no member without a
// channel's policy or everyone's yes (docs/explanation/agents.md, "The context grant"): the
// thread for a hosted agent, the asking message for an external one;
// false for none, which is never asked there.
func Default(rt runtime.Runtime) (Grant, bool) {
	switch rt {
	case runtime.Hosted:
		return Grant{Reach: Thread}, true
	case runtime.External:
		return Grant{Reach: Message}, true
	default:
		return Grant{}, false
	}
}

// switches refuses while the workspace's switch is off or the
// conversation turned it off.
func switches(r Request) Decision {
	switch {
	case !r.Workspace:
		return refuse(ReasonWorkspaceOff)
	case r.SwitchedOff:
		return refuse(ReasonConversationOff)
	}
	return Decision{}
}

// everyoneSaidYes reports whether every member now has a yes that counts:
// one a hold keeps after its member's erasure does not, and a member who
// joined later has none until they say it.
func everyoneSaidYes(members []uuid.UUID, yeses []Yes) bool {
	if len(members) == 0 {
		return false
	}
	for _, m := range members {
		if !slices.ContainsFunc(yeses, func(y Yes) bool { return y.Member == m && !y.Erased }) {
			return false
		}
	}
	return true
}
