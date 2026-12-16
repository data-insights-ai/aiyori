// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memory

// SetSweepPage makes ForgetErased read and clear n ids at once, so a test
// covers more than one page with few accounts.
func SetSweepPage(s *Service, n int) { s.sweepPage = n }
