// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package opensandbox

import (
	"context"
	"fmt"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
)

// Servers runs each script on a server of the network its skill
// declared, the one admission chose. OpenSandbox puts all sandboxes of a
// server on one network, and each server runs one sandbox at a time, so
// no sandbox shares its network with another (docs/explanation/agent-tools.md).
type Servers map[string][]*Client

var _ sandbox.Sandbox = Servers(nil)

// Run runs spec on its server and refuses a network or server there is
// none of, so an offline script never gets a route out.
func (s Servers) Run(ctx context.Context, spec sandbox.SandboxSpec) (sandbox.SandboxResult, error) {
	servers := s[spec.Network]
	if spec.Slot < 0 || spec.Slot >= len(servers) {
		return sandbox.SandboxResult{}, fmt.Errorf("opensandbox: no server %d runs %q sandboxes", spec.Slot, spec.Network)
	}
	return servers[spec.Slot].Run(ctx, spec)
}

// Count is how many servers run sandboxes per network.
func (s Servers) Count() map[string]int {
	out := make(map[string]int, len(s))
	for network, servers := range s {
		out[network] = len(servers)
	}
	return out
}
