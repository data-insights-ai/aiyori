// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package egress

import "time"

// WithReceiverSlow sets the receiver breaker's Slow, so a test sees a slow
// answer without waiting half a timeout.
func WithReceiverSlow(slow time.Duration) Option {
	return func(s *settings) { s.slow = slow }
}
