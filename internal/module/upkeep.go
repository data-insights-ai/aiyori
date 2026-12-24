// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Upkeep is an assistant's run that keeps a channel's record and document
// up to date (Provides.Upkeep, docs/explanation/documents-and-polls.md,
// "Upkeep"): it reads the channel, writes through its tools and a digest,
// and posts nothing. The workflows module, whose built-in workflow says
// when, starts it.
type Upkeep interface {
	// KeepUp starts the run u once, by its id, and says how it stands:
	// open while it runs, or how it ended. The problem of a run that may not
	// start is its end. It checks no caller: the workflows module does.
	KeepUp(ctx context.Context, u UpkeepRun) (chat.Answer, error)
	// EndUpkeep ends the run id while it is open, when nobody waits for it
	// any more; any other id is left alone.
	EndUpkeep(ctx context.Context, id uuid.UUID) error
	// ChannelDigest is the digest the assistant's last run in the channel
	// wrote, false when there is none (any more), and to a caller who does
	// not read every message it was written from. The workflows module
	// checks that the caller reads the channel.
	ChannelDigest(ctx context.Context, assistantID, channelID uuid.UUID) (ChannelDigest, bool, error)
}

// UpkeepRun is a run of a channel's upkeep.
type UpkeepRun struct {
	ID          uuid.UUID
	AssistantID uuid.UUID
	ChannelID   uuid.UUID
	// For is whom it works for, the workflow's owner: what it writes is in
	// effect only as far as they may post there.
	For uuid.UUID
	// DocumentID is the channel document, zero for none.
	DocumentID uuid.UUID
	// Since is when the last run that ended well started: what was written
	// before was seen; zero for the first.
	Since time.Time
	// WorkflowID, WorkflowRunID and RunDepth are the workflow's run it is a
	// step of.
	WorkflowID    uuid.UUID
	WorkflowRunID uuid.UUID
	RunDepth      int
}

// ChannelDigest is what an upkeep run wrote of a channel's last days, in
// Markdown as in messages.
type ChannelDigest struct {
	Text      string
	WrittenAt time.Time
}
