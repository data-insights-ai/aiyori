// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package demo is the demo module (docs/adr/0018-feature-modules.md): the
// one-time visits of a demo instance, the sweep that erases a visit once it
// ended, and the role that resets the instance and seeds it through the
// public API. Demo mode itself (DEMO_MODE) is the installation's mode,
// which shapes the core before any module builds: identity's visitor
// accounts and personas, no audit log, nothing sent out. The module is
// switched off with it; on a workspace it starts no sweep, its visit
// answers 404 and its role refuses to run.
package demo

import "time"

// Settings are the module's own (docs/reference/configuration.md, Demo
// mode): how often ended visits are looked for, and how the reset's seed
// reaches the public API.
type Settings struct {
	// SweepEvery is how often the api looks for ended visits that no
	// sign-out reported (DEMO_SWEEP_INTERVAL).
	SweepEvery time.Duration
	// APIAddr is where the seed connects instead of the public host, the
	// web proxy inside Compose (DEMO_API_ADDR); empty: the public host.
	APIAddr string
	// APICAFile holds the certificate authority of the public host
	// besides the system's, Caddy's local one (DEMO_API_CA_FILE).
	APICAFile string
}

// DefaultSettings are the settings while none is set.
var DefaultSettings = Settings{SweepEvery: time.Minute}
