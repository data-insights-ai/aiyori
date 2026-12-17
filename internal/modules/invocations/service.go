// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"crypto/rand"
	"errors"
	"time"
	"uuid"
)

// ErrNoHolds: the service was built without the Holds port, so it cannot
// tell what a legal hold keeps and removes nothing.
var ErrNoHolds = errors.New("invocations: no Holds port")

// Service is the module's facade.
type Service struct {
	p Ports
}

// NewService returns the service on p.
func NewService(p Ports) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Random == nil {
		p.Random = rand.Reader
	}
	return &Service{p: p}
}

// Spent adds what a hosted run cost to the invocation of its reply, open
// or closed: each attempt of a run is paid, so its costs add up. A reply
// of none changes nothing.
func (s *Service) Spent(ctx context.Context, replyID uuid.UUID, cost float64) error {
	if cost <= 0 {
		return nil
	}
	return s.p.Store.AddCost(ctx, replyID, cost)
}
