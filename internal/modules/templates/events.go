// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package templates

import (
	"encoding/json/v2"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// EventAppliedChanged is the realtime event that an applied template was
// applied (later: updated or removed). It goes to its owner, or to the
// admins for one without owner, with its id only; the web app refetches
// (listAppliedAssistantTemplates, getAppliedAssistantTemplate).
const EventAppliedChanged = "applied-assistant-template.changed"

// AppliedEvent is an applied template's change for other screens.
type AppliedEvent struct {
	AppliedID uuid.UUID
	// OwnerID is the person it belongs to; zero for the organization's.
	OwnerID uuid.UUID
}

// Topic is the owner's topic, or the admins'.
func (e AppliedEvent) Topic() string {
	if e.OwnerID == (uuid.UUID{}) {
		return identity.AdminsTopic
	}
	return identity.UserTopic(e.OwnerID)
}

// Payload is the event as the browser receives it.
func (e AppliedEvent) Payload() ([]byte, error) {
	return json.Marshal(map[string]string{"type": EventAppliedChanged, "appliedId": e.AppliedID.String()}, json.Deterministic(true))
}
