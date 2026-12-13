// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// AnswerStopper stops an open answer for the caller; the chat service
// answers it (chat.Service.StopAnswer), which decides who may and
// enqueues the work role's job that ends the run.
type AnswerStopper interface {
	StopAnswer(ctx context.Context, replyID uuid.UUID, problem chat.AnswerProblem) (chat.MessageView, error)
}

// WithAnswerStopper lets the service cancel and take over answers.
func WithAnswerStopper(a AnswerStopper) Option { return func(s *Service) { s.stopper = a } }

// Handover is the state of an answer someone took over: what its run did
// (its steps), the text it wrote and the files it attached, so the person
// goes on where it stopped.
type Handover struct {
	Answer chat.MessageView
}

// CancelAnswer stops an assistant's open answer: its run ends where it is,
// a model call, a sandbox run or a wait for the person, and the answer
// closes as canceled. The person it is for and whoever manages its
// conversation may; anyone else is chat.ErrForbidden, a closed answer
// chat.ErrAnswerClosed.
func (s *Service) CancelAnswer(ctx context.Context, replyID uuid.UUID) error {
	_, err := s.stopAnswer(ctx, replyID, chat.ProblemCanceled)
	return err
}

// TakeOverAnswer stops an assistant's open answer as CancelAnswer does,
// closed as takenOver, and hands its state to the caller: the steps, the
// text and the files stay on the answer, and the handover names them.
func (s *Service) TakeOverAnswer(ctx context.Context, replyID uuid.UUID) (Handover, error) {
	m, err := s.stopAnswer(ctx, replyID, chat.ProblemTakenOver)
	return Handover{Answer: m}, err
}

// stopAnswer stops the answer through chat and audits who stopped which
// answer of which assistant, and how, never its text.
func (s *Service) stopAnswer(ctx context.Context, replyID uuid.UUID, how chat.AnswerProblem) (chat.MessageView, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return chat.MessageView{}, err
	}
	if s.stopper == nil {
		return chat.MessageView{}, errors.New("assistant: no answers to stop")
	}
	m, err := s.stopper.StopAnswer(ctx, replyID, how)
	if errors.Is(err, chat.ErrAnswerClosed) {
		return chat.MessageView{}, fmt.Errorf("%w: the answer is closed already", ErrConflict)
	}
	if err != nil {
		return chat.MessageView{}, err
	}
	s.audit.Record(ctx, audit.Entry{
		Action: audit.AssistantAnswerStopped, Target: "messages/" + replyID.String(), Actor: p.UserID, Outcome: audit.OutcomeSuccess,
		Details: map[string]string{
			"assistant": m.AuthorID.String(), "channel": m.ChannelID.String(), "requestedBy": m.Answer.For.String(), "how": string(how),
		},
	})
	return m, nil
}
