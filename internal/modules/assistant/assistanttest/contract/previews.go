// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/review"
)

// Previews keep the held answers' texts: the work role puts one, the api
// reads and decides it.
type Previews interface {
	review.Store
	PutAnswerPreview(ctx context.Context, replyID uuid.UUID, text string, at time.Time) error
}

// previewsCases are what the previews' store holds of the held answers.
var previewsCases = cases{
	{"a held answer's text is kept once, for its grant's person", keptPreviews},
	{"a preview is decided once, on the text the person saw", decidedPreviews},
}

// preview holds the answer of a granted run with text at minute.
func preview(t *testing.T, s Stores, text string, minute int) uuid.UUID {
	t.Helper()
	replyID := uuid.NewV7()
	if err := s.Grants.PutToolGrantTx(t.Context(), replyID, grant(30), at(minute)); err != nil {
		t.Fatal(err)
	}
	if err := s.Previews.PutAnswerPreview(t.Context(), replyID, text, at(minute)); err != nil {
		t.Fatal(err)
	}
	return replyID
}

func keptPreviews(t *testing.T, s Stores) {
	ctx := t.Context()
	replyID := preview(t, s, "Draft one.", 1)
	if err := s.Previews.PutAnswerPreview(ctx, replyID, "Draft two.", at(2)); err != nil {
		t.Fatal(err)
	}
	g := must(s.Grants.ToolGrant(ctx, replyID))(t)
	got := must(s.Previews.AnswerPreview(ctx, replyID))(t)
	if got.ReplyID != replyID || got.Text != "Draft one." || !got.CreatedAt.Equal(at(1)) || got.For != g.RequestedBy || got.AssistantID != g.AssistantID ||
		got.ChannelID != g.ChannelID || got.Decision != "" || !got.DecidedAt.IsZero() {
		t.Errorf("the first text, for the grant's person: %+v", got)
	}
	ungranted := uuid.NewV7()
	if err := s.Previews.PutAnswerPreview(ctx, ungranted, "Draft.", at(1)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Previews.AnswerPreview(ctx, ungranted); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("a preview without a grant: %v", err)
	}
	if _, err := s.Previews.AnswerPreview(ctx, uuid.NewV7()); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("an unknown preview: %v", err)
	}
}

func decidedPreviews(t *testing.T, s Stores) {
	ctx := t.Context()
	replyID := preview(t, s, "Draft one.", 1)
	if must(s.Previews.DecideAnswerPreview(ctx, replyID, "Another text.", review.Posted, at(2)))(t) {
		t.Error("decided on a text the person did not see")
	}
	if !must(s.Previews.DecideAnswerPreview(ctx, replyID, "Draft one.", review.Private, at(3)))(t) {
		t.Fatal("not decided")
	}
	if must(s.Previews.DecideAnswerPreview(ctx, replyID, "Draft one.", review.Posted, at(4)))(t) {
		t.Error("decided twice")
	}
	got := must(s.Previews.AnswerPreview(ctx, replyID))(t)
	if got.Decision != review.Private || !got.DecidedAt.Equal(at(3)) {
		t.Errorf("decided: %+v", got)
	}
	if must(s.Previews.DecideAnswerPreview(ctx, uuid.NewV7(), "Draft one.", review.Posted, at(2)))(t) {
		t.Error("an unknown preview decided")
	}
}
