// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sandbox

// BrowserGate keeps of g what decides a browser request.
var BrowserGate = browserGate

// WithoutKey leaves a run's secrets out of a script's output.
var WithoutKey = withoutKey

// KeyLeftOut stands for a secret left out.
const KeyLeftOut = keyLeftOut

// SetPage makes the run sweep read and clear n ids at once, so a test
// covers more than one page with few accounts.
func SetPage(r *RunRecords, n int) { r.page = n }
