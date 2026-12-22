// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package presence

import (
	"context"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// MaxWatched is how many people one browser names (Watch) or one request
// asks about (ListPresence): about what a screen shows at once.
const MaxWatched = 200

// State is what others may learn of a person: presence, status and do
// not disturb, as it is; View makes of it what one viewer sees. States go
// between replicas whole, never as differences, so a batch that is lost
// is repaired by the next one.
type State struct {
	UserID uuid.UUID
	// Presence is empty for an assistant, which has none.
	Presence PresenceState
	// Hidden: the person appears offline to everyone but themselves.
	Hidden       bool
	Status       *Status
	DoNotDisturb bool
}

// Grant is what a viewer may see of one person: their status always,
// their presence when they share a conversation, their do not disturb
// unless the viewer is a guest (docs/explanation/guests.md).
type Grant struct {
	UserID       uuid.UUID
	Presence     bool
	DoNotDisturb bool
}

// Watch is the people one connection's browser shows, at most MaxWatched,
// with what its account may see of each, read within Reach, that of the
// caller who named them. The replica holding the connection applies it
// only when that lies within the connection's own reach, so a session
// cannot widen what a key's connection hears.
type Watch struct {
	Connection string
	Viewer     uuid.UUID
	Reach      Reach
	People     []Grant
}

// Reach is the conversations in which grants count as shared: all of the
// account's, or for a key limited to channels (ADR 0009) those of
// Channels alone. Limited says which, never whether Channels is nil: a
// list goes between replicas as JSON, where nil and empty are one, and a
// limited reach without channels shares nothing.
type Reach struct {
	Limited  bool
	Channels []uuid.UUID
}

// ReachOf is the reach of a caller.
func ReachOf(p identity.Principal) Reach {
	return Reach{Limited: p.Limited(), Channels: p.Channels}
}

// View is a state as one viewer sees it; Presence is empty where it is
// not theirs to see.
type View struct {
	UserID       uuid.UUID
	Presence     PresenceState
	Status       *Status
	DoNotDisturb bool
}

// Seen is st as viewer sees it under g.
func (st State) Seen(viewer uuid.UUID, g Grant) View {
	v := View{UserID: st.UserID, Status: st.Status, DoNotDisturb: g.DoNotDisturb && st.DoNotDisturb}
	if g.Presence {
		v.Presence = st.Presence
		if st.Hidden && viewer != st.UserID && st.Presence != "" {
			v.Presence = Offline
		}
	}
	return v
}

// States reads the states of ids as they are now. It checks no caller:
// FlushStates asks it for the people whose state changed, and a View
// decides what each viewer sees. Without WithLive nobody has a presence.
func (s *Service) States(ctx context.Context, ids []uuid.UUID) ([]State, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	now := s.k.Now()
	var people []uuid.UUID
	var live map[uuid.UUID]Liveness
	if s.live != nil {
		var err error
		if people, err = s.withoutAssistants(ctx, ids); err != nil {
			return nil, err
		}
		if live, err = s.live.Liveness(ctx, people, now); err != nil {
			return nil, fmt.Errorf("read presence: %w", err)
		}
	}
	hidden, err := s.appearingOffline(ctx, people)
	if err != nil {
		return nil, err
	}
	statuses, err := s.store.StatusesOf(ctx, ids, now)
	if err != nil {
		return nil, fmt.Errorf("read statuses: %w", err)
	}
	var away []uuid.UUID
	if s.dnd != nil {
		if away, err = s.dnd.DoNotDisturb(ctx, ids); err != nil {
			return nil, fmt.Errorf("read do not disturb: %w", err)
		}
	}
	out := make([]State, len(ids))
	for i, id := range ids {
		out[i] = State{UserID: id, Hidden: slices.Contains(hidden, id), DoNotDisturb: slices.Contains(away, id)}
		if slices.Contains(people, id) {
			out[i].Presence = live[id].state()
		}
		if j := slices.IndexFunc(statuses, func(st Status) bool { return st.UserID == id }); j >= 0 {
			out[i].Status = &statuses[j]
		}
	}
	return out, nil
}

// Grants says what viewer may see of each of ids, at most MaxWatched; a
// guest sees only those it shares a conversation with and nobody's do not
// disturb, so they are left out. Sharing counts within reach: for a key
// limited to channels the people of the account's other conversations
// are beyond it (ADR 0009); their status and do not disturb, open to
// everyone, are not.
func (s *Service) Grants(ctx context.Context, viewer uuid.UUID, guest bool, reach Reach, ids []uuid.UUID) ([]Grant, error) {
	ids = slices.Compact(slices.SortedFunc(slices.Values(ids), func(a, b uuid.UUID) int { return a.Compare(b) }))
	if len(ids) > MaxWatched {
		return nil, fmt.Errorf("%w: userIds: at most %d", chat.ErrInvalidInput, MaxWatched)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	sharing, err := s.store.SharingWith(ctx, viewer, ids, reach)
	if err != nil {
		return nil, fmt.Errorf("who shares a conversation: %w", err)
	}
	sharing = append(sharing, viewer)
	var out []Grant
	for _, id := range ids {
		shares := slices.Contains(sharing, id)
		if guest && !shares {
			continue
		}
		out = append(out, Grant{UserID: id, Presence: shares, DoNotDisturb: !guest})
	}
	return out, nil
}

// ListPresence is what the caller may see of ids now, at most
// MaxWatched: for an API key or an agent, which hold no watch.
func (s *Service) ListPresence(ctx context.Context, ids []uuid.UUID) ([]View, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("%w: userIds: 1 to %d", chat.ErrInvalidInput, MaxWatched)
	}
	// A call with an invocation's read handle sees as a guest does: no
	// more than its grant (identity.Principal.ReadsPublic).
	grants, err := s.Grants(ctx, p.UserID, !p.ReadsPublic(), ReachOf(p), ids)
	if err != nil {
		return nil, err
	}
	return s.views(ctx, p.UserID, grants)
}

// Watch names the people the browser of connection shows, in place of
// those it named before: from now on that connection hears each change
// of their state that the caller may see (Grants), and the answer is how
// they stand now. The connection is the caller's own; another one, or
// none open, makes the watch go nowhere. An empty list watches nobody.
func (s *Service) Watch(ctx context.Context, connection string, ids []uuid.UUID) ([]View, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	if s.watchers == nil {
		return nil, errNoLive
	}
	if connection == "" || len(connection) > maxConnectionID {
		return nil, fmt.Errorf("%w: connectionId: the realtime connection's client id", chat.ErrInvalidInput)
	}
	grants, err := s.Grants(ctx, p.UserID, !p.ReadsPublic(), ReachOf(p), ids)
	if err != nil {
		return nil, err
	}
	if err := s.watchers.Watch(ctx, Watch{Connection: connection, Viewer: p.UserID, Reach: ReachOf(p), People: grants}); err != nil {
		return nil, fmt.Errorf("watch: %w", err)
	}
	return s.views(ctx, p.UserID, grants)
}

// maxConnectionID bounds a connection id: Centrifuge's are UUIDs.
const maxConnectionID = 64

// views reads the states of grants and returns what viewer sees of them.
func (s *Service) views(ctx context.Context, viewer uuid.UUID, grants []Grant) ([]View, error) {
	ids := make([]uuid.UUID, len(grants))
	for i, g := range grants {
		ids[i] = g.UserID
	}
	states, err := s.States(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]View, len(states))
	for i, st := range states {
		out[i] = st.Seen(viewer, grants[i])
	}
	return out, nil
}
