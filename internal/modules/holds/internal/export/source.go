// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package export

import (
	"context"
	"errors"
	"io"
	"iter"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/members"
)

// Chats is what the export reads of chat; chat's records.Service is one.
type Chats interface {
	HeldConversations(ctx context.Context, hold chat.Hold) ([]uuid.UUID, error)
	HeldConversation(ctx context.Context, channelID uuid.UUID) (chat.Channel, []chat.Member, error)
	HeldMessages(ctx context.Context, hold chat.Hold, channelID, after uuid.UUID) iter.Seq2[records.HeldMessage, error]
	OpenHeldFile(ctx context.Context, a chat.Attachment) (io.ReadCloser, error)
}

// Accounts reads the accounts an export names (identity's
// records.Service.AccountsOf).
type Accounts interface {
	AccountsOf(ctx context.Context, ids []uuid.UUID) ([]identity.User, error)
}

// Members is the membership history the holds keep (members.Service).
type Members interface {
	History(ctx context.Context, channelID uuid.UUID) ([]members.Change, error)
}

// Sources is the Source on chat, identity, the kept membership history and
// what the modules keep of conversations (module.Core.Held, nil for none).
type Sources struct {
	Chats    Chats
	Accounts Accounts
	Members  Members
	Modules  func() []module.Held
}

// Conversations implements Source: those of chat and of the modules.
func (s Sources) Conversations(ctx context.Context, hold chat.Hold) ([]uuid.UUID, error) {
	ids, err := s.Chats.HeldConversations(ctx, hold)
	if err != nil {
		return nil, err
	}
	for _, m := range s.modules() {
		more, err := m.HeldConversations(ctx, hold)
		if err != nil {
			return nil, err
		}
		ids = append(ids, more...)
	}
	slices.SortFunc(ids, uuid.UUID.Compare)
	return slices.Compact(ids), nil
}

// Conversation implements Source. Of one that is gone the export still
// holds what a module kept, under its id.
func (s Sources) Conversation(ctx context.Context, id uuid.UUID) (chat.Channel, []chat.Member, error) {
	c, members, err := s.Chats.HeldConversation(ctx, id)
	if errors.Is(err, chat.ErrNotFound) {
		return chat.Channel{ID: id}, nil, nil
	}
	return c, members, err
}

// Kept implements Source.
func (s Sources) Kept(ctx context.Context, hold chat.Hold, channelID uuid.UUID) ([]KeptFile, error) {
	var out []KeptFile
	for _, m := range s.modules() {
		items, err := m.HeldItems(ctx, hold, channelID)
		if err != nil {
			return nil, err
		}
		if len(items) > 0 {
			out = append(out, KeptFile{Name: m.HeldFile(), Items: items})
		}
	}
	return out, nil
}

func (s Sources) modules() []module.Held {
	if s.Modules == nil {
		return nil
	}
	return s.Modules()
}

// Messages implements Source.
func (s Sources) Messages(ctx context.Context, hold chat.Hold, channelID, after uuid.UUID) iter.Seq2[records.HeldMessage, error] {
	return s.Chats.HeldMessages(ctx, hold, channelID, after)
}

// OpenFile implements Source.
func (s Sources) OpenFile(ctx context.Context, a chat.Attachment) (io.ReadCloser, error) {
	return s.Chats.OpenHeldFile(ctx, a)
}

// People implements Source.
func (s Sources) People(ctx context.Context, ids []uuid.UUID) ([]Person, error) {
	users, err := s.Accounts.AccountsOf(ctx, ids)
	out := make([]Person, len(users))
	for i, u := range users {
		out[i] = Person{ID: u.ID, Name: u.DisplayName, Email: u.Email, Kind: string(u.Kind)}
	}
	return out, err
}

// MemberHistory implements Source: who was added to or removed from the
// channel, oldest first, as the holds keep it from the audit log (docs/explanation/legal-holds.md), so a change the audit log pruned since stays.
func (s Sources) MemberHistory(ctx context.Context, channelID uuid.UUID) ([]MemberChange, error) {
	changes, err := s.Members.History(ctx, channelID)
	out := make([]MemberChange, len(changes))
	for i, c := range changes {
		out[i] = MemberChange{At: c.At, Added: c.Added, UserID: c.UserID, By: c.By}
	}
	return out, err
}
