// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package definitions holds the templates the release ships, one YAML
// file each, named after its id (docs/explanation/templates.md, "Shipped and written
// templates"). The module's README describes the format; the module's
// test checks every file as validateAssistantTemplate does.
package definitions

import "embed"

// FS holds the shipped definitions.
//
//go:embed *.yaml
var FS embed.FS
