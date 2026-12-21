// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import "uuid"

// Copy is a workflow the upgrade to 0.5.0 copies from an incoming or
// outgoing webhook, an event rule or a recurring task (ADR 0037,
// "Integrations, event rules and recurring tasks become workflows"):
// Workflow at version 1 with its source's id, written by its owner.
// Confirmed confirms its calls as the integration's creator set them up
// in a session; Place is the channel its account (the integration's) is
// a member of already, recorded so the account leaves it with the
// workflow.
type Copy struct {
	Workflow  Workflow
	Confirmed bool
	Place     uuid.UUID
}
