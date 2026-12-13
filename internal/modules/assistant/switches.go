// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant

// The parts of the assistants' outside work an admin may switch off alone
// at runtime (module.Module.Switches), beside the whole module: new runs
// (answers, observers' readings, slash commands), web search and fetch,
// the remote connectors' tools, and the sandboxes (run, skill scripts, the
// browser). What runs already finishes.
const (
	SwitchRuns       = "runs"
	SwitchWebSearch  = "web-search"
	SwitchConnectors = "connectors"
	SwitchSandboxes  = "sandboxes"
)

// Switches are the parts, in the order admins see them.
var Switches = []string{SwitchRuns, SwitchWebSearch, SwitchConnectors, SwitchSandboxes}
