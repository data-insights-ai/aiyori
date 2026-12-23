// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package compliancetest has in-memory fakes of the compliance module's
// ports, for the tests of the service and of its HTTP adapter.
package compliancetest

import (
	"context"
	"iter"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/compliance"
	"github.com/data-insights-ai/aiyori/internal/identity"
	idrecords "github.com/data-insights-ai/aiyori/internal/identity/records"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/inbox"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// Modules fakes the core compliance asks. It records the calls it gets;
// Fail, when set, is returned by the step it names ("identity", "chat",
// "notifications", "chat trace", "chat visitor", "forget visitor", and a
// part's "<name>" or "<name> traces").
type Modules struct {
	mu sync.Mutex
	// Channels are the channels as their callers see them.
	Channels map[uuid.UUID]chat.ChannelView
	Admins   []uuid.UUID
	// Refuse is what CheckDeletion answers.
	Refuse error
	Fail   map[string]error
	Calls  []string
	// Ended are the accounts EraseAccount ended.
	Ended []uuid.UUID
	// Expired records each ExpireMessages, Pruned each notification prune.
	Expired []records.Expiry
	Pruned  []inbox.Retention
	// ChannelPruned records PruneChannel's channels.
	ChannelPruned []uuid.UUID
	Entries       []audit.Entry
	Events        []audit.Event
	// DemoMode is what Demo answers: whether visitors are erased.
	DemoMode bool
	// Trace is what VisitorTrace returns.
	Trace records.VisitorTrace
	// Chat is what PersonalDataOf returns.
	Chat records.PersonalData
	// Access is the account's access AccountData returns.
	Access idrecords.Access
	// PrunedChanges is how many PruneChanges deletes.
	PrunedChanges int
	// Held is what HeldOf counts, Released how many ReleaseUnheld drops.
	Held     records.HeldCounts
	Released int
}

func (m *Modules) call(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Calls = append(m.Calls, name)
	return m.Fail[name]
}

// CheckDeletion implements compliance.Accounts.
func (m *Modules) CheckDeletion(context.Context, uuid.UUID) error { return m.Refuse }

// EraseAccount implements compliance.Accounts.
func (m *Modules) EraseAccount(_ context.Context, id uuid.UUID) error {
	err := m.call("identity")
	if err == nil {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.Ended = append(m.Ended, id)
	}
	return err
}

// Erased implements compliance.Accounts: whether Ended names the account.
func (m *Modules) Erased(_ context.Context, id uuid.UUID) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Contains(m.Ended, id), m.Fail["erased"]
}

// AccountData implements compliance.Accounts.
func (m *Modules) AccountData(_ context.Context, id uuid.UUID) (idrecords.AccountData, error) {
	person := identity.User{ID: id, Kind: identity.KindPerson, Email: "person@example.org", DisplayName: "Person", Role: identity.RoleMember}
	return idrecords.AccountData{User: person, Preferences: identity.DefaultPreferences, Access: m.Access}, nil
}

// AdminIDs implements compliance.Accounts.
func (m *Modules) AdminIDs(context.Context) ([]uuid.UUID, error) { return m.Admins, nil }

// Channel implements compliance.Chats.
func (m *Modules) Channel(_ context.Context, id uuid.UUID) (chat.ChannelView, error) {
	c, ok := m.Channels[id]
	if !ok {
		return chat.ChannelView{}, chat.ErrNotFound
	}
	return c, nil
}

// ExpireMessages implements compliance.Chats.
func (m *Modules) ExpireMessages(_ context.Context, e records.Expiry) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Expired = append(m.Expired, e)
	return 1, nil
}

// MessagesBy implements compliance.Chats: one message.
func (m *Modules) MessagesBy(_ context.Context, authorID uuid.UUID) iter.Seq2[records.AuthoredMessage, error] {
	return one(records.AuthoredMessage{ID: uuid.NewV7(), AuthorID: authorID, ChannelID: uuid.NewV7(), Text: "hello"})
}

// ReactionsBy implements compliance.Chats.
func (m *Modules) ReactionsBy(context.Context, uuid.UUID) ([]chat.Reaction, error) { return nil, nil }

// PersonalDataOf implements compliance.Chats: Chat.
func (m *Modules) PersonalDataOf(context.Context, uuid.UUID) (records.PersonalData, error) {
	return m.Chat, nil
}

// EraseMember implements compliance.Chats.
func (m *Modules) EraseMember(context.Context, uuid.UUID, []uuid.UUID) error { return m.call("chat") }

// Prune implements compliance.Notifications.
func (m *Modules) Prune(_ context.Context, r inbox.Retention) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Pruned = append(m.Pruned, r)
	return 0, nil
}

// PruneChannel implements compliance.Notifications.
func (m *Modules) PruneChannel(_ context.Context, channelID uuid.UUID, _ time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ChannelPruned = append(m.ChannelPruned, channelID)
	return 0, nil
}

// PreferencesOf implements compliance.Notifications.
func (m *Modules) PreferencesOf(_ context.Context, userID uuid.UUID) (preferences.Preferences, error) {
	return preferences.Preferences{Settings: notify.DefaultSettings(userID)}, nil
}

// NotificationsOf implements compliance.Notifications: none.
func (m *Modules) NotificationsOf(context.Context, uuid.UUID) iter.Seq2[notify.Notification, error] {
	return none[notify.Notification]()
}

// Erase implements compliance.Notifications.
func (m *Modules) Erase(context.Context, uuid.UUID) error { return m.call("notifications") }

// Record implements compliance.Audit.
func (m *Modules) Record(_ context.Context, e audit.Entry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Entries = append(m.Entries, e)
}

// About implements compliance.Audit: Events.
func (m *Modules) About(context.Context, uuid.UUID) (iter.Seq2[audit.Event, error], error) {
	return func(yield func(audit.Event, error) bool) {
		for _, e := range m.Events {
			if !yield(e, nil) {
				return
			}
		}
	}, nil
}

// Deps are the service's dependencies on store, m and the parts.
func (m *Modules) Deps(store *Store, parts ...*Part) compliance.Deps {
	deps := compliance.Deps{Store: store, Accounts: m, Chats: m, Notifications: m, Audit: m}
	for _, p := range parts {
		deps.Parts = append(deps.Parts, p.Registered())
	}
	return deps
}

func one[T any](v T) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) { yield(v, nil) }
}

func none[T any]() iter.Seq2[T, error] { return func(func(T, error) bool) {} }
