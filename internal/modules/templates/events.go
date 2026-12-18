// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package templates

import (
	"encoding/json/v2"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// EventAppliedChanged is the realtime event that an applied template was
// applied or removed. It goes to its owner, or to the admins for one
// without owner, and to the one who applied it, with its id only; the
// web app refetches (listAppliedAssistantTemplates,
// getAppliedAssistantTemplate).
const EventAppliedChanged = "applied-assistant-template.changed"

// AppliedEvent is an applied template's change for other screens.
type AppliedEvent struct {
	AppliedID uuid.UUID
	// OwnerID is the person it belongs to; zero for the organization's.
	OwnerID uuid.UUID
	// AppliedBy is who applied it; zero once their account was erased.
	AppliedBy uuid.UUID
}

// Topics are the owner's topic, or the admins', and the applier's when
// another: everyone whose list of applied templates shows it.
func (e AppliedEvent) Topics() []string {
	owner := identity.AdminsTopic
	if e.OwnerID != (uuid.UUID{}) {
		owner = identity.UserTopic(e.OwnerID)
	}
	if e.AppliedBy == (uuid.UUID{}) || e.AppliedBy == e.OwnerID {
		return []string{owner}
	}
	return []string{owner, identity.UserTopic(e.AppliedBy)}
}

// Payload is the event as the browser receives it.
func (e AppliedEvent) Payload() ([]byte, error) {
	return json.Marshal(map[string]string{"type": EventAppliedChanged, "appliedId": e.AppliedID.String()}, json.Deterministic(true))
}
