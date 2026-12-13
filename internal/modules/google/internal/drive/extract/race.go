// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build race

package extract

// raceBuild is true in a test binary built with -race. The released
// binary is built without cgo, so never with the detector.
const raceBuild = true
