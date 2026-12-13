// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webpush

import "time"

// Seal is seal for the test of RFC 8291's example.
var Seal = seal

// SetClock fixes the time of the VAPID token.
func (s *Sender) SetClock(now func() time.Time) { s.now = now }

// Audience is audience, for its test.
var Audience = audience
