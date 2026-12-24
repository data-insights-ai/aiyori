// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"encoding/json/v2"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
)

const (
	// DocumentChanged is the realtime event of a document created, renamed,
	// changed or deleted, on its conversation's topic; screens fetch what
	// they show again, an open editor the commits after its own version.
	DocumentChanged = "document.changed"
	// DocumentCaret is the realtime event of where a person is in a
	// document: the whole news, not stored.
	DocumentCaret = "document.caret"
	// DocumentSaved is the module event of a version kept, once each
	// (module.Provides.Emits). It goes on identity.ServerTopic alone, which
	// no browser follows: the workflows module hears it for its
	// recordChanged trigger. Screens learn of the version from
	// document.changed beside it.
	DocumentSaved = "document.saved"
)

// Event is a change for other screens, or with Causes a version kept, for
// the modules. It carries identifiers and the version, never text.
type Event struct {
	ChannelID  uuid.UUID
	DocumentID uuid.UUID
	Version    int
	Change     Change
	// Causes makes it DocumentSaved.
	Causes *Causes
	// Decide makes it waiting.EventChanged: a suggestion waits for whoever
	// posts in the conversation, or no longer.
	Decide bool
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
	// EditsMoved: automation wrote or suggested something, or a person
	// decided about it or undid it.
	EditsMoved Change = "edits"
	// ChannelSet is a document that became its channel's (SetChannelDocument).
	ChannelSet Change = "channel"
)

// Type is the event's name.
func (e Event) Type() string {
	if e.Decide {
		return waiting.EventChanged
	}
	if e.Causes != nil {
		return DocumentSaved
	}
	return DocumentChanged
}

// Topic is the realtime channel the event goes to: the conversation's for
// screens, the modules' alone for DocumentSaved.
func (e Event) Topic() string {
	if e.Causes != nil {
		return identity.ServerTopic
	}
	return chat.ChannelTopic(e.ChannelID)
}

// Payload is the event as its hearers receive it; a DocumentSaved names
// runDepth and workflowId only when they are set.
func (e Event) Payload() ([]byte, error) {
	if e.Decide {
		return json.Marshal(map[string]string{"type": e.Type(), "channelId": e.ChannelID.String()}, json.Deterministic(true))
	}
	out := map[string]any{"type": e.Type(), "channelId": e.ChannelID.String(), "documentId": e.DocumentID.String(), "version": e.Version}
	if e.Causes == nil {
		out["change"] = string(e.Change)
		return json.Marshal(out, json.Deterministic(true))
	}
	if e.Causes.RunDepth != nil {
		out["runDepth"] = *e.Causes.RunDepth
	}
	if e.Causes.WorkflowID != (uuid.UUID{}) {
		out["workflowId"] = e.Causes.WorkflowID.String()
	}
	return json.Marshal(out, json.Deterministic(true))
}

// decisionEvents tell that a suggestion in d waits now, or no longer.
func decisionEvents(d Document) []Event {
	return []Event{d.event(EditsMoved), {ChannelID: d.ChannelID, Decide: true}}
}
