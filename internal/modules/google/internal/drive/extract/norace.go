// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build !race

package extract

// raceBuild is true in a test binary built with -race.
const raceBuild = false
