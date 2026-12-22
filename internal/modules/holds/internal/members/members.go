// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package members keeps the membership history of the conversations the
// legal holds in force cover (docs/explanation/legal-holds.md): who was added to or removed
// from them, when and by whom. The audit log records each change, but its
// retention prunes it; so the hold copies a conversation's membership
// entries into its own table, idempotently by the entry's id, before the
// audit log could lose them: on every retention sweep and whenever an
// export reads them. The audit log keeps an entry at least
// audit.MinRetention, far longer than a sweep's interval, so no change a
// hold needs is lost. The conversations are those the export writes
// (chat's HeldConversations, the holds' one rule); a conversation no
// active hold covers any more loses its copy.
package members

import (
	"context"
	"iter"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Change is one membership change of a conversation, as the audit log
// recorded it; ID is the audit entry's.
type Change struct {
	ID        string
	ChannelID uuid.UUID
	UserID    uuid.UUID
	Added     bool
	At        time.Time
	By        uuid.UUID
}

// Store keeps the copied changes in the schema holds.
type Store interface {
	// SaveChanges adds changes, skipping those already kept by their ID.
	SaveChanges(ctx context.Context, changes []Change) error
	// Changes lists a conversation's kept changes, oldest first.
	Changes(ctx context.Context, channelID uuid.UUID) ([]Change, error)
	// DropExcept removes the changes of every conversation but keep's and
	// counts them.
	DropExcept(ctx context.Context, keep []uuid.UUID) (int, error)
}

// AuditLog reads the entries that name an id, newest first
// (audit.Service.About).
type AuditLog interface {
	About(ctx context.Context, id uuid.UUID) (iter.Seq2[audit.Event, error], error)
}

// Holds names the holds in force (the holds service's Held).
type Holds interface {
	Held(ctx context.Context) (chat.Held, error)
}

// Chats names the conversations a hold covers, as its export does.
type Chats interface {
	HeldConversations(ctx context.Context, hold chat.Hold) ([]uuid.UUID, error)
}

// Ports are what the service is built on.
type Ports struct {
	Store Store
	Log   AuditLog
	Holds Holds
	Chats Chats
}

// Service copies and reads the membership history holds keep.
type Service struct{ p Ports }

// NewService returns the service on p.
func NewService(p Ports) *Service { return &Service{p: p} }

// History copies the conversation's membership entries the audit log
// still has, then returns every change kept of it, oldest first: what the
// audit log pruned since an earlier copy stays. It checks no caller; the
// export does.
func (s *Service) History(ctx context.Context, channelID uuid.UUID) ([]Change, error) {
	if err := s.copy(ctx, channelID); err != nil {
		return nil, err
	}
	return s.p.Store.Changes(ctx, channelID)
}

// Keep copies the membership entries of every conversation the holds in
// force cover and drops the copies no hold needs any more; it returns how
// many it dropped. The retention sweep runs it.
func (s *Service) Keep(ctx context.Context) (int, error) {
	held, err := s.p.Holds.Held(ctx)
	if err != nil {
		return 0, err
	}
	covered := []uuid.UUID{} // never nil: no hold in force drops every copy
	for _, h := range held {
		ids, err := s.p.Chats.HeldConversations(ctx, h)
		if err != nil {
			return 0, err
		}
		covered = append(covered, ids...)
	}
	slices.SortFunc(covered, uuid.UUID.Compare)
	covered = slices.Compact(covered)
	for _, id := range covered {
		if err := s.copy(ctx, id); err != nil {
			return 0, err
		}
	}
	return s.p.Store.DropExcept(ctx, covered)
}

// copy saves the conversation's membership entries in the audit log.
func (s *Service) copy(ctx context.Context, channelID uuid.UUID) error {
	events, err := s.p.Log.About(ctx, channelID)
	if err != nil {
		return err
	}
	var changes []Change
	for e, err := range events {
		if err != nil {
			return err
		}
		if c, ok := changeOf(channelID, e); ok {
			changes = append(changes, c)
		}
	}
	if len(changes) == 0 {
		return nil
	}
	return s.p.Store.SaveChanges(ctx, changes)
}

// changeOf reads a membership change of the channel from an audit entry:
// a member added or removed with success, whose target names the member,
// that the api recorded.
func changeOf(channelID uuid.UUID, e audit.Event) (Change, bool) {
	if e.Details[audit.HandedBy] != "" { // the work role's statement, no membership the api made
		return Change{}, false
	}
	if (e.Action != audit.MemberAdded && e.Action != audit.MemberRemoved) || e.Outcome == audit.OutcomeFailure {
		return Change{}, false
	}
	user, ok := strings.CutPrefix(e.Target, chat.ChannelTarget(channelID)+"/members/")
	if !ok {
		return Change{}, false
	}
	id, err := uuid.Parse(user)
	if err != nil {
		return Change{}, false
	}
	return Change{ID: e.ID, ChannelID: channelID, UserID: id, Added: e.Action == audit.MemberAdded, At: e.At, By: e.Actor}, true
}
