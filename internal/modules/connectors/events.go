// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"encoding/json/v2"
	"uuid"
)

// EventType names what changed, in the past tense.
type EventType string

// The changes other screens hear of; the web app maps them to the
// queries it refetches (web/src/realtime/).
const (
	// ServerUpdated: an entry of the catalog.
	ServerUpdated EventType = "connector_server.updated"
	// ConnectorUpdated: a connector bound to a scope, or its import.
	ConnectorUpdated EventType = "connector.updated"
	// ConnectionUpdated: a connection to a server of the catalog.
	ConnectionUpdated EventType = "connector_connection.updated"
	// AppUpdated: a person's own app.
	AppUpdated EventType = "connector_app.updated"
)

// Removed is the module event a removed connector writes
// (module.Provides.Emits), on identity.ServerTopic alone, which no
// browser follows: the assistant module hears it and removes the skills
// the connector imported. It is written for each connector that goes,
// with its server or its person too. Screens learn of the removal from
// the change's own event to the scope's audience (ConnectorUpdated, or
// ServerUpdated for a server), never from this one.
const Removed = "connector.removed"

// Event tells whoever manages a server, a connector or a connection that
// it changed. It carries the thing's id, scope and owner, never a token,
// and goes into the outbox in the change's transaction, once per topic.
// A change without topics goes nowhere.
type Event struct {
	Type  EventType
	ID    uuid.UUID
	Scope string
	// OwnerID is the channel, person or assistant; zero for the
	// organization's.
	OwnerID uuid.UUID
	// Topics are the realtime channels (chat.UserTopic, chat.PublicChannels).
	Topics []string
	// Module is an event only modules hear, written with it on
	// identity.ServerTopic (module.Provides.Emits); nil for none.
	Module *ModuleEvent
}

// ModuleEvent is a module event by its name, with its payload.
type ModuleEvent struct {
	Name    string
	Payload []byte
}

// idKeys name the id of each event in its payload.
var idKeys = map[EventType]string{ServerUpdated: "serverId", ConnectorUpdated: "connectorId", ConnectionUpdated: "connectionId", AppUpdated: "appId"}

// Payload is the change as the browser receives it:
// {"type":"connector.updated","connectorId":"…","scope":"channel","ownerId":"…"}.
func (e Event) Payload() ([]byte, error) {
	out := map[string]string{"type": string(e.Type)}
	if idKey, ok := idKeys[e.Type]; ok {
		out[idKey] = e.ID.String()
	}
	if e.Scope != "" {
		out["scope"] = e.Scope
	}
	if e.OwnerID != (uuid.UUID{}) {
		out["ownerId"] = e.OwnerID.String()
	}
	return json.Marshal(out, json.Deterministic(true))
}

// RemovedPayload is Removed's payload, for the modules: {"type":"connector.removed","connectorId":"…"}.
func RemovedPayload(connectorID uuid.UUID) ([]byte, error) {
	return json.Marshal(map[string]string{"type": Removed, "connectorId": connectorID.String()}, json.Deterministic(true))
}
