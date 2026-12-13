// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package moduletest

import "github.com/data-insights-ai/aiyori/internal/module"

// ToolGroups word every group of the modules' tools as a provider Acme
// would (module.ToolGroup), for a fake source's offer: the assistant
// takes a group's words from the module that provides it.
var ToolGroups = []module.ToolGroup{
	toolGroup(module.ToolGroupCalendar), toolGroup(module.ToolGroupDrive),
	toolGroup(module.ToolGroupDocuments), toolGroup(module.ToolGroupMail),
}

func toolGroup(name string) module.ToolGroup {
	return module.ToolGroup{
		Name: name, Does: "The person's " + name + " at Acme (" + name + "_*)",
		NotConnected: "they have not connected an Acme account with their " + name + "; they connect one under Settings → Connectors",
		Disabled:     "their organization has not set Acme up; an admin turns it on under Administration → AI → Connectors",
	}
}
