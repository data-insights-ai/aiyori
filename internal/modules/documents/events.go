// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"encoding/json/v2"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

const (
	// DocumentChanged is the realtime event of a document created, renamed,
	// changed or deleted, on its conversation's topic; screens fetch what
	// they show again, an open editor the commits after its own version.
	DocumentChanged = "document.changed"
	// DocumentCaret is the realtime event of where a person is in a
	// document: the whole news, not stored.
	DocumentCaret = "document.caret"
)

// Event is a change for other screens. It carries identifiers and the
// version, never text.
type Event struct {
	ChannelID  uuid.UUID
	DocumentID uuid.UUID
	Version    int
	Change     Change
}

// Change is what happened to a document, so a screen that lists documents
// need not fetch them again for each edit.
type Change string

// The changes of a document.
const (
	Created   Change = "created"
	Renamed   Change = "renamed"
	TextMoved Change = "text"
	Deleted   Change = "deleted"
	Commented Change = "comments"
	Saved     Change = "version"
	// Objected and Due ask the members' devices for a sealed document:
	// somebody's text is not the snapshot's, and it needs another snapshot.
	Objected Change = "objections"
	Due      Change = "due"
)

// Topic is the realtime channel the event goes to.
func (e Event) Topic() string { return chat.ChannelTopic(e.ChannelID) }

// Payload is the event as the browser receives it.
func (e Event) Payload() ([]byte, error) {
	return json.Marshal(map[string]any{
		"type": DocumentChanged, "channelId": e.ChannelID.String(), "documentId": e.DocumentID.String(), "version": e.Version, "change": string(e.Change),
	}, json.Deterministic(true))
}
