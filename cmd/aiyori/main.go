// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Command aiyori is the single Aiyori binary. Its first argument names
// the role to run: serve, work, migrate or certs (see internal/app).
package main

import (
	"os"

	"github.com/data-insights-ai/aiyori/internal/app"
)

// version is set at build time: -ldflags "-X main.version=v1.2.3".
var version string

func main() {
	app.Main(os.Args[1:], version, os.Stderr)
}
