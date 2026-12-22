// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notify

import (
	"context"
	"time"
	"uuid"
)

// Service is notify's core: its store, clock and ports, which the parts
// build on (Kernel), and the reads the delivery module asks. Methods for
// a person act for the caller in the context (identity.PrincipalFrom).
type Service struct {
	store         Store
	conversations Conversations
	now           func() time.Time
	pruneBatch    int
	presenceNews  func(uuid.UUID)
	// readings opens and ends the reading of connected tools for their
	// owners (WithToolReadings); nil: none.
	readings ToolReadings
	delivery Delivery
}

// Option changes how a Service is built; tests use them.
type Option func(*Service)

// WithClock makes the service read the time from now.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

// WithPruneBatch sets how many notifications one delete of Prune removes
// at most (1000 by default).
func WithPruneBatch(n int) Option { return func(s *Service) { s.pruneBatch = n } }

// NewService builds the service.
func NewService(store Store, conversations Conversations, opts ...Option) *Service {
	s := &Service{store: store, conversations: conversations, now: time.Now, pruneBatch: 1000, delivery: noDelivery{}}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// ToolReadings is told of the messages that open or end a connected MCP
// tool's reading for its owner (docs/explanation/mcp-oauth.md): the owner writing to or
// mentioning their tool, and the tool posting. identity's oauth part
// answers it; internal/app hands it over.
type ToolReadings interface {
	Mentioned(ctx context.Context, author, account, channelID, messageID uuid.UUID) error
	Answered(ctx context.Context, account, channelID uuid.UUID) error
}

// WithToolReadings tells r of every posted message's author, direct and
// mentioned recipients.
func WithToolReadings(r ToolReadings) Option { return func(s *Service) { s.readings = r } }

// WithPresenceNews tells told whenever a person starts or stops appearing
// offline, so the presence others see changes at once; internal/app hands
// it to chat.
func WithPresenceNews(told func(userID uuid.UUID)) Option {
	return func(s *Service) { s.presenceNews = told }
}
