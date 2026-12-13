// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"maps"
	"uuid"

	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/commands"
	assistantredis "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/redis"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// commandAnswerUpdated is the realtime event that one of a person's command
// answers changed; the browser fetches it (getCommandAnswer).
const commandAnswerUpdated = "command.answer.updated"

// commandAnswers keeps the answers of slash commands in Redis for the
// configured time after their last change: serve creates them, the work
// role writes them as they stream.
func commandAnswers(redis goredis.Cmdable, cfg aiConfig) *assistantredis.Answers {
	return assistantredis.NewAnswers(redis, assistantredis.AnswerPrefix, cfg.answerTTL)
}

// commandLive tells browsers of the commands through the outbox, which
// the api's relay publishes: a person's command answers from the work
// role on their user:<id>, and that the assistants' commands may have
// changed on public-channels. Each write is a transaction of its own on
// db, since the answer is in Redis and a change of the commands is stored
// already: the outbox writes only in a transaction.
type commandLive struct {
	db     transactions
	events *outbox.Writer
}

// transactions runs fn in a transaction its ctx carries; pgxbackend.Pool
// implements it.
type transactions interface {
	InTx(ctx context.Context, fn func(context.Context) error) error
}

func newCommandLive(db transactions, events *outbox.Writer) commandLive {
	return commandLive{db: db, events: events}
}

// CommandAnswerUpdated implements assistant.Live.
func (l commandLive) CommandAnswerUpdated(ctx context.Context, userID, answerID uuid.UUID) error {
	return l.write(ctx, identity.UserTopic(userID), commandAnswerUpdated, map[string]string{"answerId": answerID.String()})
}

// CommandsChanged implements assistant.Menus: every composer refetches
// its menu (module.SlashCommandsChanged).
func (l commandLive) CommandsChanged(ctx context.Context) error {
	return l.write(ctx, chat.PublicChannels, module.SlashCommandsChanged, nil)
}

func (l commandLive) write(ctx context.Context, topic, event string, ids map[string]string) error {
	fields := map[string]string{"type": event}
	maps.Copy(fields, ids)
	payload, err := json.Marshal(fields, json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	return l.db.InTx(ctx, func(ctx context.Context) error { return l.events.Write(ctx, outbox.Live(topic, event, payload)) })
}

var (
	_ commands.Live   = commandLive{}
	_ assistant.Menus = commandLive{}
)
