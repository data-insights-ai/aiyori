// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package stepcalls_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/calllog"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/stepcalls"
)

// calls is a store that holds the calls of one agent; nothing else is
// asked of it.
type calls struct {
	stepcalls.Store
	list []calllog.Invocation
}

func (c calls) StepCalls(context.Context, uuid.UUID, time.Time) ([]calllog.Invocation, error) {
	return c.list, nil
}

// A member's message answers the oldest open question in its place: one it
// started a thread of, one asked within the thread, or, at the top, one
// asked at the top; never one asked after it.
func TestAMessageAnswersTheOldestQuestionInItsPlace(t *testing.T) {
	channel, root := uuid.NewV7(), uuid.NewV7()
	question := func(thread uuid.UUID) calllog.Invocation {
		return calllog.Invocation{ID: uuid.NewV7(), Member: true, ChannelID: channel, MessageID: uuid.NewV7(), ThreadRootID: thread}
	}
	top, second, within := question(uuid.UUID{}), question(uuid.UUID{}), question(root)
	message := uuid.NewV7()
	late := question(root)
	s := stepcalls.New(stepcalls.Ports{Store: calls{list: []calllog.Invocation{top, second, within, late}}, Now: time.Now})
	for name, c := range map[string]struct{ thread, want uuid.UUID }{
		"in a question's thread":          {second.MessageID, second.ID},
		"in the thread it was asked in":   {root, within.ID},
		"at the top":                      {uuid.UUID{}, top.ID},
		"in the thread of something else": {uuid.NewV7(), uuid.UUID{}},
	} {
		got, ok, err := s.AnsweredBy(t.Context(), stepcalls.Posted{Channel: channel, Thread: c.thread, Message: message})
		if err != nil || got.ID != c.want || ok != (c.want != uuid.UUID{}) {
			t.Errorf("%s: %+v, %t, %v", name, got, ok, err)
		}
	}
}
