// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package review

import (
	"crypto/sha256"
	"encoding/hex"
	"time"
	"uuid"
)

// Preview is the finished text of an answer held for the person it is
// for (chat.Answer.HeldFor): its run read their own calendar, Drive or
// mail where others read, so they post it or keep it (docs/explanation/assistants.md#who-pays). For,
// AssistantID and ChannelID are its run's grant's, which the api wrote.
type Preview struct {
	ReplyID     uuid.UUID
	Text        string
	CreatedAt   time.Time
	For         uuid.UUID
	AssistantID uuid.UUID
	ChannelID   uuid.UUID
	Decision    Decision
	DecidedAt   time.Time
}

// Decision is what the person chose: posted, private, or nothing yet.
type Decision string

// The decisions on a preview.
const (
	Posted  Decision = "posted"
	Private Decision = "private"
)

// TextHash names the text as the person saw it: SHA-256, in hex. Their
// decision echoes it, so a text other than the one shown is not posted.
func (p Preview) TextHash() string {
	sum := sha256.Sum256([]byte(p.Text))
	return hex.EncodeToString(sum[:])
}
