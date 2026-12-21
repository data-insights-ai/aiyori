// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations

import (
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

// Delivery is one message an outgoing webhook sends, or one call of a
// command: its outcome, never its content.
type Delivery struct {
	ID            uuid.UUID
	IntegrationID uuid.UUID
	ChannelID     uuid.UUID
	// MessageID is the message sent, or the message answered; zero for a
	// command's call.
	MessageID uuid.UUID
	// AnsweredBy is who answered the buttons or form of MessageID, for the
	// delivery of an answer to an incoming webhook's action URL.
	AnsweredBy uuid.UUID
	// InvocationID is the agent's invocation a service account's delivery
	// belongs to (ADR 0040): a member's delivery is logged as one, and an
	// external agent's envelope brings one; zero for any other.
	InvocationID uuid.UUID
	// Body is what a workflow's call sends, Answer what its receiver
	// answered (at most MaxAnswer bytes); nil for every other delivery.
	Body   []byte
	Answer []byte
	egress.Attempt
	CreatedAt time.Time
	UpdatedAt time.Time
}
