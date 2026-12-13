// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package summaries

import (
	"context"
	"strconv"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// Service lets people read and reset the summaries of their direct
// conversations.
type Service struct {
	summaries Summaries
	audit     assistant.Audit
}

// NewService returns the service on the stored summaries, recording
// resets through a.
func NewService(s Summaries, a assistant.Audit) *Service {
	return &Service{summaries: s, audit: a}
}

// ConversationSummaries returns the caller's summaries of their direct
// conversation channelID, one per assistant that compacted it; none for
// a channel that is no direct conversation of theirs, so the answer
// reveals no channel.
func (s *Service) ConversationSummaries(ctx context.Context, channelID uuid.UUID) ([]Summary, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	if !p.Reaches(channelID) {
		return nil, assistant.ErrNotFound
	}
	return s.summaries.PersonSummaries(ctx, p.UserID, channelID)
}

// ResetConversationSummaries deletes the caller's summaries of their
// direct conversation channelID: the next answer that needs one
// summarizes the conversation as it is then. It goes to the audit log.
func (s *Service) ResetConversationSummaries(ctx context.Context, channelID uuid.UUID) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	if !p.Reaches(channelID) {
		return assistant.ErrNotFound
	}
	n, err := s.summaries.DeletePersonSummaries(ctx, p.UserID, channelID)
	if err != nil || n == 0 {
		return err
	}
	s.audit.Record(ctx, audit.Entry{
		Action: audit.AssistantSummaryReset, Target: "channels/" + channelID.String(), Actor: p.UserID, KeyID: p.KeyID,
		Details: map[string]string{"summaries": strconv.Itoa(n)},
	})
	return nil
}
