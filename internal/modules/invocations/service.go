// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"crypto/rand"
	"errors"
	"time"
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
