// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"errors"
	"log/slog"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/record"
)

// pollClosed hears poll.closed with closed, the record's PollClosed. A
// record full of entries or proposals (record.ErrFull) takes no decision
// until a person makes room, so trying again would change nothing: it is
// logged as a warning, with ids only, and the job ends.
func pollClosed(logger *slog.Logger, closed func(context.Context, uuid.UUID) error) module.Hear {
	return func(ctx context.Context, payload []byte) error {
		ids, err := module.ParseEventIDs(payload)
		if err != nil {
			return err
		}
		err = closed(ctx, ids.MessageID)
		if errors.Is(err, record.ErrFull) {
			logger.WarnContext(ctx, "memory: a poll's decision not recorded, the channel's record is full",
				slog.String("channel", ids.ChannelID.String()), slog.String("message", ids.MessageID.String()))
			return nil
		}
		return err
	}
}
