// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/outbox"
	"github.com/data-insights-ai/aiyori/internal/outbox/outboxtest"
)

// A command's answer is told through the outbox on its caller's own
// topic, which only they may subscribe to, by its id alone.
func TestACommandAnswerIsToldOnTheCallersTopicByIDOnly(t *testing.T) {
	t.Parallel()
	events, written := outboxtest.Writer(nil)
	user, answer := uuid.NewV7(), uuid.NewV7()
	if err := newCommandLive(fakeTx{}, events).CommandAnswerUpdated(t.Context(), user, answer); err != nil {
		t.Fatal(err)
	}
	want := `{"answerId":"` + answer.String() + `","type":"command.answer.updated"}`
	got := written.All()
	if len(got) != 1 || got[0].Topic != outbox.Realtime || got[0].RoutingKey != identity.UserTopic(user) ||
		string(got[0].Payload) != want {
		t.Errorf("written %+v, want %s", got, want)
	}
}

// A change of the assistants' commands goes to every composer on
// public-channels.
func TestChangedCommandsAreToldToEveryComposer(t *testing.T) {
	t.Parallel()
	events, written := outboxtest.Writer(nil)
	if err := newCommandLive(fakeTx{}, events).CommandsChanged(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := written.All()
	if len(got) != 1 || got[0].RoutingKey != chat.PublicChannels || got[0].MessageType != module.SlashCommandsChanged ||
		string(got[0].Payload) != `{"type":"commands.changed"}` {
		t.Errorf("written %+v", got)
	}
}

// fakeTx runs each write in a transaction nobody commits.
type fakeTx struct{}

func (fakeTx) InTx(ctx context.Context, fn func(context.Context) error) error {
	return fn(outboxtest.InTx(ctx))
}
