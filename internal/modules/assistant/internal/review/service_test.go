// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package review_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/review"
)

type store map[uuid.UUID]review.Preview

func (s store) AnswerPreview(_ context.Context, id uuid.UUID) (review.Preview, error) {
	p, ok := s[id]
	if !ok {
		return review.Preview{}, assistant.ErrNotFound
	}
	return p, nil
}

func (s store) DecideAnswerPreview(_ context.Context, id uuid.UUID, text string, d review.Decision, at time.Time) (bool, error) {
	p := s[id]
	if p.Decision != "" || p.Text != text {
		return false, nil
	}
	p.Decision, p.DecidedAt = d, at
	s[id] = p
	return true, nil
}

// conversation is chat's side: who each answer is held for, what was
// posted or kept.
type conversation struct {
	held   map[uuid.UUID]uuid.UUID
	posted map[uuid.UUID]string
	kept   map[uuid.UUID]bool
}

func (c *conversation) Message(_ context.Context, id uuid.UUID) (chat.MessageView, error) {
	var m chat.MessageView
	m.ID, m.Answer.HeldFor = id, c.held[id]
	return m, nil
}

func (c *conversation) ReleaseAnswer(_ context.Context, id, _ uuid.UUID, text string) error {
	if _, done := c.posted[id]; done || c.kept[id] {
		return chat.ErrAnswerClosed
	}
	c.posted[id] = text
	return nil
}

func (c *conversation) KeepAnswerPrivate(_ context.Context, id, _ uuid.UUID) error {
	c.kept[id] = true
	return nil
}

// The person an answer was held for reads it, and posts exactly the text
// they were shown, once, or keeps it; anyone else reads nothing of it, and
// a decision on another text is refused.
func TestOnlyThePersonPostsTheTextTheySaw(t *testing.T) {
	t.Parallel()
	ada, bob := uuid.NewV7(), uuid.NewV7()
	posted, kept := uuid.NewV7(), uuid.NewV7()
	s := store{
		posted: {ReplyID: posted, Text: "Grace wrote: 40 seats.", For: ada},
		kept:   {ReplyID: kept, Text: "Your salary is …", For: ada},
	}
	c := &conversation{held: map[uuid.UUID]uuid.UUID{posted: ada, kept: ada}, posted: map[uuid.UUID]string{}, kept: map[uuid.UUID]bool{}}
	rec := &audittest.Recorder{}
	svc := review.NewService(s, c, c, rec)
	as := func(id uuid.UUID) context.Context {
		return identity.WithPrincipal(t.Context(), identity.Principal{UserID: id, Role: identity.RoleMember, SessionID: id})
	}
	if _, err := svc.Preview(as(bob), posted); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("someone else read it: %v", err)
	}
	if _, err := svc.Decide(as(bob), posted, true, s[posted].TextHash()); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("someone else posted it: %v", err)
	}
	shown := review.Preview{Text: "Grace wrote: 4 seats."}
	if _, err := svc.Decide(as(ada), posted, true, shown.TextHash()); !errors.Is(err, assistant.ErrConflict) || len(c.posted) != 0 {
		t.Errorf("another text was posted: %v", err)
	}
	pv, err := svc.Decide(as(ada), posted, true, s[posted].TextHash())
	if err != nil || pv.Decision != review.Posted || c.posted[posted] != "Grace wrote: 40 seats." {
		t.Fatalf("%+v %v %v", pv, err, c.posted)
	}
	if _, err := svc.Decide(as(ada), posted, false, s[posted].TextHash()); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("decided twice: %v", err)
	}
	if pv, err := svc.Decide(as(ada), kept, false, s[kept].TextHash()); err != nil || pv.Decision != review.Private || !c.kept[kept] {
		t.Errorf("kept: %+v %v", pv, err)
	}
	if pv, err := svc.Preview(as(ada), kept); err != nil || pv.Text != "Your salary is …" {
		t.Errorf("the kept text: %+v %v", pv, err)
	}
	if e := rec.Last(t); e.Action != audit.AssistantAnswerReviewed || e.Details["decision"] != "private" || e.Actor != ada {
		t.Errorf("audit %+v", e)
	}
}
