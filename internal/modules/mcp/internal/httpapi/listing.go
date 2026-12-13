// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import "log/slog"

// ToolNeeds maps each task tool the endpoint offers for catalog to the
// operations it calls; call_api and describe_api reach any and need none.
// The documentation site checks its listing against it and links each
// tool's operations.
func ToolNeeds(catalog []Tool, tasks Tasks) map[string][]string {
	o := newOps(catalog, nil, Settings{})
	needs := map[string][]string{}
	for _, t := range tasks(o, slog.Default()) {
		if o.hasAll(t.Needs) {
			needs[t.Name] = t.Needs
		}
	}
	return needs
}
