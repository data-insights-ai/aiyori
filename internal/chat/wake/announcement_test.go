// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wake_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
)

// In an announcement channel an assistant writes only as a named poster:
// a mention does not ask it (notPoster), a wake (follow-up, task, event
// rule, meeting) opens no answer, a long job's answer opens none, and one
// taken off the list stops writing its open answer.
func TestAnAssistantWritesInAnAnnouncementChannelOnlyAsAPoster(t *testing.T) {
	a := assistants.NewAnswers(t)
	if _, err := a.Channels.UpdateChannel(a.Ada, a.General, channels.ChannelChange{PostingMode: new(chat.PostingAnnouncement)}); err != nil {
		t.Fatal(err)
	}
	asked := a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" summarize the week", uuid.UUID{})
	if len(asked.Answers) != 0 || len(asked.NotAsked) != 1 || asked.NotAsked[0].Reason != chat.NotAskedNotPoster {
		t.Fatalf("a mention of a non-poster: %+v", asked)
	}
	req := wake.Request{
		ReplyID: uuid.NewV7(), AssistantID: a.Bot, For: a.AdaID, ChannelID: a.General,
		Asked: chat.AskedByMention, Wake: wakes.Wake{Kind: wakes.WakeFollowUp, ItemID: uuid.NewV7(), Instruction: "look again"},
	}
	if err := a.Wakes.WakeAssistant(t.Context(), req); !errors.Is(err, chat.ErrNotPoster) {
		t.Errorf("a wake of a non-poster: %v", err)
	}

	if _, err := a.Channels.SetPosters(a.Ada, a.General, []chat.Poster{{Kind: chat.PosterAccount, ID: a.Bot}}); err != nil {
		t.Fatal(err)
	}
	asked = a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" summarize the week", uuid.UUID{})
	if len(asked.Answers) != 1 {
		t.Fatalf("a mention of a poster: %+v", asked)
	}
	if err := a.Wakes.WakeAssistant(t.Context(), req); err != nil {
		t.Errorf("a wake of a poster: %v", err)
	}
	if _, err := a.Channels.SetPosters(a.Ada, a.General, nil); err != nil {
		t.Fatal(err)
	}
	if err := a.Writing.WriteAnswer(a.As(a.Bot), asked.Answers[0], "half", chat.Answer{State: chat.AnswerWriting}); !errors.Is(err, chat.ErrNotPoster) {
		t.Errorf("writing once off the list: %v", err)
	}
	if _, err := a.Wakes.OpenTaskAnswer(a.As(a.Bot), asked.Answers[0], a.General, uuid.UUID{}, a.AdaID); !errors.Is(err, chat.ErrNotPoster) {
		t.Errorf("a long job's answer: %v", err)
	}
}
