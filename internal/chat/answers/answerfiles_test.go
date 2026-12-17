// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answers_test

import (
	"bytes"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
)

// An assistant attaches a file its run made to its own open answer, which
// readers then see with it; nobody else does, and a closed answer takes
// none, its upload discarded.
func TestAnAssistantAttachesAFileToItsOpenAnswer(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" show me", uuid.UUID{})
	reply := a.Store.Jobs()[0].ReplyID
	bot := a.As(a.Bot)
	shot := func() chat.Upload {
		return chat.Upload{Name: "screenshot-1.jpeg", ContentType: "image/jpeg", Body: bytes.NewReader([]byte{0xff, 0xd8, 0xff})}
	}
	if _, err := a.Writing.AttachToAnswer(a.Ada, reply, shot()); err == nil {
		t.Error("someone else attached to the answer")
	}
	att, err := a.Writing.AttachToAnswer(bot, reply, shot())
	if err != nil {
		t.Fatal(err)
	}
	got, err := a.Service.Message(a.Ada, reply)
	if err != nil || len(got.Attachments) != 1 || got.Attachments[0].ID != att.ID || got.Attachments[0].Name != "screenshot-1.jpeg" {
		t.Fatalf("answer %+v, %v", got.Attachments, err)
	}
	if err := a.Writing.WriteAnswer(bot, reply, "Here.", chat.Answer{State: chat.AnswerDone}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Writing.AttachToAnswer(bot, reply, shot()); !errors.Is(err, chat.ErrAnswerClosed) {
		t.Errorf("a closed answer took a file: %v", err)
	}
}
