// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answering

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// HeldAnswers keep the finished text of an answer the api held for its
// person, in the work role, once, for the person to review (review).
type HeldAnswers interface {
	PutAnswerPreview(ctx context.Context, replyID uuid.UUID, text string, at time.Time) error
}

// heldText closes an answer the api held for its person (chat's
// Answer.HeldFor): its run read their own calendar, Drive or mail where
// others read. A done answer's text is kept as its preview, and the
// answer waits for their review; they post it or keep it on the api,
// which checks the text they saw. Any other outcome closes without text.
func (a *Answerer) heldText(ctx context.Context, replyID uuid.UUID, out *RunOutcome) error {
	if out.Answer.State == chat.AnswerDone {
		if a.waits.Held == nil {
			return errors.New("assistant: an answer held for its person, and no store for its preview")
		}
		if err := a.waits.Held.PutAnswerPreview(ctx, replyID, out.Text, a.now()); err != nil {
			return err
		}
		out.Answer = chat.Answer{State: chat.AnswerWaiting, WaitingFor: chat.WaitingReview}
	}
	return a.turn.Chat.WriteAnswer(ctx, replyID, "", out.Answer)
}

// heldStep is what show_progress reads once the answer is held: everyone
// reads its steps, so none is shown.
const heldStep = "Not shown: your answer is held for the person who asked, who sees it first, as it used their own data."
