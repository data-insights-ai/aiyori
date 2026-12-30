// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// SystemKind is what a system message records (docs/explanation/system-messages.md).
type SystemKind string

// The kinds of system messages: changes of a channel's members and of
// its name, topic, description and archive state, and a channel passing
// to a new owner when its only owner's account was deleted.
const (
	SystemJoined      SystemKind = "joined"
	SystemLeft        SystemKind = "left"
	SystemAdded       SystemKind = "added"
	SystemRemoved     SystemKind = "removed"
	SystemRenamed     SystemKind = "renamed"
	SystemTopic       SystemKind = "topic"
	SystemDescription SystemKind = "description"
	SystemArchived    SystemKind = "archived"
	SystemUnarchived  SystemKind = "unarchived"
	// SystemOwner is how the API shows an added record that is a hand-over
	// (System.Owner); the store keeps it as added, which its check on the
	// kinds admits, so no migration and no release before need to know it.
	SystemOwner SystemKind = "owner"
	// SystemAgentGrant: the channel's owners set what an agent that is no
	// member reads there (docs/explanation/agents.md, "In a channel"); UserID is the agent,
	// To the grant, empty for the default again.
	SystemAgentGrant SystemKind = "agentGrant"
)

// System is a system message's record: who was added, removed or
// made owner (UserID), and the old and new text of a renamed channel or
// a changed topic or description. The message's author is who made the change.
type System struct {
	Kind   SystemKind `json:"kind"`
	UserID uuid.UUID  `json:"userId,omitzero"`
	From   string     `json:"from,omitzero"`
	To     string     `json:"to,omitzero"`
	// Owner marks an added record as UserID taking the channel over from
	// the author, whose account was deleted; UserID may have been a
	// member before.
	Owner bool `json:"owner,omitzero"`
}

// Shown is the kind as the API shows it: owner for a hand-over.
func (s System) Shown() SystemKind {
	if s.Kind == SystemAdded && s.Owner {
		return SystemOwner
	}
	return s.Kind
}

// ErrSystemMessage refuses a reply, a reaction or an edit to a system
// message.
var ErrSystemMessage = fmt.Errorf("%w: a system message takes no replies, reactions or edits", ErrConflict)

// Membership is the system message of userID coming into a channel (in)
// or leaving it, and its author: by themselves, joined or left; by
// someone else, added or removed by them. Without a caller (a group
// that follows a provider) the person comes or goes themselves.
func Membership(ctx context.Context, userID uuid.UUID, in bool) (uuid.UUID, System) {
	p, err := identity.PrincipalFrom(ctx)
	switch self := err != nil || p.UserID == userID || p.UserID == (uuid.UUID{}); {
	case self && in:
		return userID, System{Kind: SystemJoined}
	case self:
		return userID, System{Kind: SystemLeft}
	case in:
		return p.UserID, System{Kind: SystemAdded, UserID: userID}
	default:
		return p.UserID, System{Kind: SystemRemoved, UserID: userID}
	}
}

// PostAgentGrant records in a channel that the caller set what the agent
// that is no member there reads (grant, "thread" or "conversation+documents"
// as the invocations module names it; empty for the default again), with
// channel.updated so its readers refetch (docs/explanation/agents.md, "In a channel"). The
// invocations module checked the caller; a direct or group conversation
// gets none, as it decides by its people's yeses.
func (s *Service) PostAgentGrant(ctx context.Context, channelID, agentID uuid.UUID, grant string) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(ctx context.Context, tx Store, events *Events) error {
		err := PostSystem(ctx, tx, channelID, p.UserID, s.now(), System{Kind: SystemAgentGrant, UserID: agentID, To: grant})
		if err != nil {
			return err
		}
		events.Add(ChannelEvent(ChannelUpdated, channelID))
		return nil
	})
}

// PostSystem stores a system message in tx: no text, so search,
// previews and assistants never see it, and no message.posted, so no
// notification, push or webhook follows; the event of the change itself
// tells the channel's readers to refetch.
func PostSystem(ctx context.Context, tx interface {
	InsertMessage(ctx context.Context, m Message) error
}, channelID, author uuid.UUID, at time.Time, s System,
) error {
	return tx.InsertMessage(ctx, SystemLine(channelID, author, at, s))
}

// SystemLine is the message PostSystem stores.
func SystemLine(channelID, author uuid.UUID, at time.Time, s System) Message {
	return Message{ID: uuid.NewV7(), ChannelID: channelID, AuthorID: author, CreatedAt: at, System: &s}
}

// Besides system lines, a message its author did not type shows so: the
// name an integration posts under, or the workflow that posted it for a
// person.

// Persona is the display name and emoji icon an incoming webhook posts a
// message under (Mattermost's and Slack's username and icon_emoji). The
// icon is an emoji, never an image fetched for it, so showing the message
// asks no outside host anything.
type Persona struct {
	Name  string `json:"name"`
	Emoji string `json:"emoji,omitzero"`
}

// Automation is the person's own workflow that posted a message for them
// (docs/explanation/workflows.md, "Identity"): readers see "for Ann, by workflow X", and no
// workflow's trigger fires on it, so none loops on what it posted. Name
// is the workflow's as it was then, since readers may not read it.
type Automation struct {
	WorkflowID uuid.UUID `json:"workflowId"`
	Name       string    `json:"name"`
	// RunDepth is WorkflowRun.Depth of the run that posted it, for an
	// assistant asked to answer it later (answers.Asker.Ask).
	RunDepth int `json:"runDepth,omitzero"`
}

// Command is the command a person typed that a message comes from: the
// question a workflow's step put to an agent outside, or the answer of an
// assistant it asked. Readers see what was typed and by whom, not only
// what the workflow made of it. Workflow is the workflow's name as it was
// then, since readers may not read it.
type Command struct {
	UserID   uuid.UUID `json:"userId"`
	Text     string    `json:"text"`
	Workflow string    `json:"workflow"`
}

// WorkflowRun is the run of a workflow that posts a message, a person's
// own or any other: what an assistant does as it answers the message is an
// effect of that run (docs/explanation/workflows.md, "Loops"). Depth is
// how deep it is in a chain of runs. The zero WorkflowRun is no run.
type WorkflowRun struct {
	WorkflowID uuid.UUID
	ID         uuid.UUID
	Depth      int
}

// AgentAsk is what a workflow's agent step asks with the message it posts
// (NewMessage.Asks): one agent that runs outside, a member of the
// conversation or not, for Asker, the workflow's owner, whose rights
// decide whether the agent may be asked and what it reads. The call stays
// open until Until at the latest.
//
// CallID is the call's id, the step's effect, so the call finds its step.
type AgentAsk struct {
	CallID, AgentID uuid.UUID
	Asker           identity.Principal
	Until           time.Time
}
