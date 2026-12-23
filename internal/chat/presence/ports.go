// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package presence

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Store is what presence keeps in chat's database: the statuses, who
// shares a conversation with whom and which conversations are large; chat's postgres store implements it.
type Store interface {
	// SetStatus stores a person's status in place of an earlier one.
	SetStatus(ctx context.Context, st Status) error
	// SetStatusIfNone stores a status for a person whose status, if any,
	// has ended at st.UpdatedAt; false when they have one.
	SetStatusIfNone(ctx context.Context, st Status) (bool, error)
	DeleteStatus(ctx context.Context, userID uuid.UUID) error
	// StatusesOf lists the statuses of ids that have not ended at now.
	StatusesOf(ctx context.Context, ids []uuid.UUID, now time.Time) ([]Status, error)
	// SharingWith returns those of ids who share a conversation with the
	// account, within reach: whose presence it may see.
	SharingWith(ctx context.Context, userID uuid.UUID, ids []uuid.UUID, reach Reach) ([]uuid.UUID, error)
	// Large reports whether a conversation is large (chat.LargeFrom).
	Large(ctx context.Context, channelID uuid.UUID) (bool, error)
}

// Publisher sends typing at once on the conversation's topic, without
// the outbox: a lost one costs an indicator that is wrong for seconds, and
// the outbox would store what nobody needs later. internal/app publishes
// on the Centrifuge node.
type Publisher interface {
	Publish(ctx context.Context, e chat.Event) error
	// Send is Publish of a module's own event (Service.Tell).
	Send(ctx context.Context, topic string, payload []byte) error
}

// Connection is one realtime connection of an account.
type Connection struct {
	UserID uuid.UUID
	ID     string
}

// Liveness is what Live knows of an account: whether it has a live
// realtime connection, whether it was active lately, and whether a tab of
// it in front was used just now (Attend).
type Liveness struct {
	Connected, Active, Attending bool
}

// Live keeps who is connected and active, data that may be lost
// (docs/adr/0007-redis-and-postgres.md); internal/chat/redis implements
// it. Every entry ends at the time it is given unless renewed, so a
// replica that dies leaves nothing behind for long.
type Live interface {
	// Connect records a connection from now until until; first reports whether
	// the account had no other live one.
	Connect(ctx context.Context, c Connection, now, until time.Time) (first bool, err error)
	// Renew moves the end of live connections to until.
	Renew(ctx context.Context, conns []Connection, until time.Time) error
	// Disconnect forgets a connection; last reports whether the account
	// has no live one left.
	Disconnect(ctx context.Context, c Connection, now time.Time) (last bool, err error)
	// Touch records activity until until; wasIdle reports whether the
	// account was not active before.
	Touch(ctx context.Context, userID uuid.UUID, now, until time.Time) (wasIdle bool, err error)
	// Attend records that a tab of the account in front was used, until
	// until; an until not after now ends it, as a tab going to the
	// background does.
	Attend(ctx context.Context, userID uuid.UUID, now, until time.Time) error
	// Sweep forgets connections and activity that ended before now and
	// returns the accounts that lost their last connection and those that
	// went idle. Of replicas sweeping at once, one reports each.
	Sweep(ctx context.Context, now time.Time) (offline, idle []uuid.UUID, err error)
	// Liveness tells, for each id, what is live at now.
	Liveness(ctx context.Context, ids []uuid.UUID, now time.Time) (map[uuid.UUID]Liveness, error)
	// Allow reports whether key may act now: once per window.
	Allow(ctx context.Context, key string, window time.Duration) (bool, error)
}

// Appearance tells which people appear offline, a setting of theirs that
// notify keeps beside do not disturb; internal/app wires notify's
// service.
type Appearance interface {
	AppearingOffline(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
}

// Broadcaster hands a batch of states to every replica, each of which
// tells the connections it holds that watch one of them. internal/app
// sends it on a Redis channel of this replica's own.
type Broadcaster interface {
	Broadcast(ctx context.Context, states []State) error
}

// Watchers keeps what a connection's browser shows on the replica that
// holds the connection, which need not be the one that answers the
// request; internal/app implements it.
type Watchers interface {
	Watch(ctx context.Context, w Watch) error
}

// DoNotDisturb tells which people do not want to be disturbed now, a
// setting notify keeps; internal/app wires notify's service.
type DoNotDisturb interface {
	DoNotDisturb(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
}
