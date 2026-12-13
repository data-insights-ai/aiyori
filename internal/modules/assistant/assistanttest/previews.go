// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/review"
)

// Previews are the held answers' texts on the runs' grants, in memory: a
// preview names the person, assistant and channel of its run's grant, as
// the postgres store joins them.
type Previews struct {
	grants *Grants
	kept   map[uuid.UUID]review.Preview
}

// NewPreviews returns no preview, on grants.
func NewPreviews(grants *Grants) *Previews {
	return &Previews{grants: grants, kept: map[uuid.UUID]review.Preview{}}
}

// PutAnswerPreview keeps a held answer's finished text, once.
func (p *Previews) PutAnswerPreview(_ context.Context, replyID uuid.UUID, text string, at time.Time) error {
	p.grants.mu.Lock()
	defer p.grants.mu.Unlock()
	if _, ok := p.kept[replyID]; !ok {
		p.kept[replyID] = review.Preview{ReplyID: replyID, Text: text, CreatedAt: at}
	}
	return nil
}

// AnswerPreview implements review.Store.
func (p *Previews) AnswerPreview(ctx context.Context, replyID uuid.UUID) (review.Preview, error) {
	g, err := p.grants.ToolGrant(ctx, replyID)
	if err != nil {
		return review.Preview{}, err
	}
	p.grants.mu.Lock()
	defer p.grants.mu.Unlock()
	kept, ok := p.kept[replyID]
	if !ok {
		return review.Preview{}, assistant.ErrNotFound
	}
	kept.For, kept.AssistantID, kept.ChannelID = g.RequestedBy, g.AssistantID, g.ChannelID
	return kept, nil
}

// DecideAnswerPreview implements review.Store: once, on the text seen.
func (p *Previews) DecideAnswerPreview(_ context.Context, replyID uuid.UUID, text string, d review.Decision, at time.Time) (bool, error) {
	p.grants.mu.Lock()
	defer p.grants.mu.Unlock()
	kept, ok := p.kept[replyID]
	if !ok || kept.Decision != "" || kept.Text != text {
		return false, nil
	}
	kept.Decision, kept.DecidedAt = d, at
	p.kept[replyID] = kept
	return true, nil
}
