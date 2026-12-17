// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// CoreEvent names an outbox event of the core, as its package's
// EventType does: CoreEvent(identity.SessionEnded).
type CoreEvent string

// Hear reacts to one core event, its payload (ids only) as the browser
// receives it.
//
// It runs as a River job on a queue of the module's own, which the api
// works with the modules' queues: after the core's own reactions to an
// outbox entry, the relay inserts one job per module that hears it, from
// its one canonical copy, unique by the entry and the module, and keeps
// the entry to send again should the insert fail. Delivery is therefore
// durable and at least once: a job that fails is tried again by River with
// its backoff, apart from every other module's, and one may run twice
// after a crash. A handler is idempotent and quick; its error only has its
// own job tried again. The retries rest on the work role's leading River
// client, whose maintenance moves a retryable job back to its queue when
// its wait is over and cleans the completed ones; the api's client of the
// modules' queues never leads (rho-kit's periodic.Registry.QueueClient).
type Hear func(ctx context.Context, payload []byte) error

// CoreEvents are the core's outbox events a module may hear, each by the
// kind of topic of its one canonical copy (a topic's name up to its
// colon). An event with no canonical copy, a fan-out to many people, is
// left out; BuildAll refuses a module that hears a name not listed.
func CoreEvents() map[CoreEvent]string {
	out := map[CoreEvent]string{}
	add := func(name string, kind string) {
		if kind != "" {
			out[CoreEvent(name)] = kind
		}
	}
	for t, kind := range identity.Emitted {
		add(string(t), kind)
	}
	for t, kind := range chat.Emitted {
		add(string(t), kind)
	}
	for t, kind := range notify.Emitted {
		add(string(t), kind)
	}
	return out
}

// EventIDs are the ids a core event's payload carries; those it does not
// name stay zero.
type EventIDs struct {
	ChannelID uuid.UUID `json:"channelId"`
	MessageID uuid.UUID `json:"messageId"`
	UserID    uuid.UUID `json:"userId"`
	LabelID   uuid.UUID `json:"labelId"`
}

// ParseEventIDs reads the ids of a core event's payload, as a Hear gets it.
func ParseEventIDs(payload []byte) (EventIDs, error) {
	var ids EventIDs
	if err := json.Unmarshal(payload, &ids); err != nil {
		return EventIDs{}, fmt.Errorf("core event: %w", err)
	}
	return ids, nil
}
