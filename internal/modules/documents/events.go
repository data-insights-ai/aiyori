// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"encoding/json/v2"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// DocumentChanged: a document was created, renamed, changed or deleted. It
// goes to its conversation's topic; screens fetch what they show again, an
// open editor the commits after its own version.
const DocumentChanged = "document.changed"

// Event is a change for other screens. It carries identifiers and the
// version, never text.
type Event struct {
	ChannelID  uuid.UUID
	DocumentID uuid.UUID
	Version    int
}

// Topic is the realtime channel the event goes to.
func (e Event) Topic() string { return chat.ChannelTopic(e.ChannelID) }

// Payload is the event as the browser receives it.
func (e Event) Payload() ([]byte, error) {
	return json.Marshal(map[string]any{
		"type": DocumentChanged, "channelId": e.ChannelID.String(), "documentId": e.DocumentID.String(), "version": e.Version,
	}, json.Deterministic(true))
}
