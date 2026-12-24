// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package templatestest

import "embed"

// Project holds the template project-channel, whose channel part the
// module's tests apply.
//
//go:embed project-channel.yaml
var Project embed.FS
