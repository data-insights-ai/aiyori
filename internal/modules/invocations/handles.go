// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
)

// HandleLifetime is how long a read handle reads at most.
const HandleLifetime = handles.Lifetime

// Handle is the read handle of an external invocation, by its token's
// hash; EndReason says why it ended before ExpiresAt.
type Handle = handles.Handle

// EndReason is why read handles ended early; the events are the
// handles package's constants, re-exported here.
type EndReason = handles.Reason

// The events that end read handles (docs/explanation/agents.md, "The read handle").
const (
	EndReplyClosed      = handles.ReplyClosed
	EndReplyStopped     = handles.ReplyStopped
	EndAskerDisabled    = handles.AskerDisabled
	EndAskerErased      = handles.AskerErased
	EndAskerLeft        = handles.AskerLeft
	EndMentionDeleted   = handles.MentionDeleted
	EndMentionEdited    = handles.MentionEdited
	EndPolicyOff        = handles.PolicyOff
	EndConsentWithdrawn = handles.ConsentWithdrawn
	EndWorkspaceOff     = handles.WorkspaceOff
	EndConversationOff  = handles.ConversationOff
	EndAgentDisabled    = handles.AgentDisabled
	EndAccessRevoked    = handles.AccessRevoked
	EndOwnerChanged     = handles.OwnerChanged
	EndOwnerLeft        = handles.OwnerLeft
	EndIntegrationsOff  = handles.IntegrationsOff
	EndRuntimeNone      = handles.RuntimeNone
)

// HandleScope is which open handles an event ends.
type HandleScope = handles.Scope

// HandleEvent is something that ends read handles, with the ids its
// reason is scoped by.
type HandleEvent = handles.Event

// HandleCall is the call a read handle is presented with.
type HandleCall = handles.Call

// Issue makes the read handle of an open external invocation and returns
// its token, once (handles.Service.Issue).
func (s *Service) Issue(ctx context.Context, inv Invocation) (string, Handle, error) {
	return s.handles.Issue(ctx, inv, time.Time{})
}

// Read is the invocation whose grant token reads for call
// (handles.Service.Read).
func (s *Service) Read(ctx context.Context, token string, call HandleCall) (Invocation, error) {
	return s.handles.Read(ctx, token, call)
}

// Presented is the invocation whose live read handle the caller in ctx
// presents, nil for none (handles.Service.Presented).
func (s *Service) Presented(ctx context.Context) (*Invocation, error) {
	return s.handles.Presented(ctx)
}

// Close closes an open invocation with outcome and ends its read handle
// in one transaction (handles.Service.Close).
func (s *Service) Close(ctx context.Context, id uuid.UUID, outcome Outcome) error {
	return s.handles.Close(ctx, id, outcome)
}

// CloseReply closes the open invocation whose reply is replyID and ends
// its read handle, in ctx's transaction (handles.Service.CloseReply).
func (s *Service) CloseReply(ctx context.Context, replyID uuid.UUID, outcome Outcome) error {
	return s.handles.CloseReply(ctx, replyID, outcome)
}

// End ends at once the read handles the event scopes and closes their
// calls in one transaction, and says how many handles it ended
// (revoke.Service.Revoke).
func (s *Service) End(ctx context.Context, e HandleEvent) (int, error) {
	return s.revoke.Revoke(ctx, e)
}
