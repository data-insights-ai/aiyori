// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search

import (
	"context"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// audience is who must read a hit: the caller, or every account in the
// conversation within but its assistants, which the caller must read: a
// service account in it reads the answer too, so it is asked like a
// person (its key may read on). Nobody is asked when only assistants are
// in it.
// Anyone but a guest may read a public conversation, members or not, so
// an answer there reads public channels alone, never a private one,
// whoever its members are. A guest reads no public channel it is not in,
// so with a guest in the conversation only the public channels every
// member is in count.
//
// The caller's access to within comes along: an agent that is no member
// searches for the conversation's people by an invocation whose grant is
// the conversation (Access.SearchesFor), and of within itself finds and
// cites only what it reads (readHits, readable).
func (s *Service) audience(ctx context.Context, p identity.Principal, within uuid.UUID) (Audience, chat.Access, error) {
	if within == (uuid.UUID{}) {
		return Audience{IDs: []uuid.UUID{p.UserID}, PublicReads: p.ReadsPublic()}, chat.Access{}, nil
	}
	a, err := s.k.ReadAccess(ctx, within)
	if err != nil {
		return Audience{}, chat.Access{}, err
	}
	if !a.SearchesFor() {
		return Audience{}, chat.Access{}, chat.ErrNotFound
	}
	audience, err := s.audienceOf(ctx, a)
	return audience, a, err
}

// audienceOf is the audience of a's conversation: every account in it
// but its assistants.
func (s *Service) audienceOf(ctx context.Context, a chat.Access) (Audience, error) {
	members, err := s.k.Store().MembersOfChannel(ctx, a.Channel.ID)
	if err != nil {
		return Audience{}, err
	}
	ids := make([]uuid.UUID, len(members))
	for i, m := range members {
		ids[i] = m.UserID
	}
	kinds, err := s.k.Accounts().Kinds(ctx, ids)
	if err != nil {
		return Audience{}, err
	}
	ids = slices.DeleteFunc(ids, func(id uuid.UUID) bool { return kinds[id] == identity.KindAssistant })
	guests, err := s.k.Accounts().Guests(ctx, ids)
	if err != nil {
		return Audience{}, fmt.Errorf("check guests: %w", err)
	}
	return Audience{IDs: ids, PublicOnly: a.Channel.Kind == chat.KindPublic, PublicReads: len(guests) == 0}, nil
}

// readHits drops of hits those in the conversation a is the caller's
// access to that the caller does not read there: past the message that
// asked an agent that is no member. A search without a conversation (a's
// zero channel) keeps every hit.
func readHits(a chat.Access, hits []SearchHit) []SearchHit {
	return slices.DeleteFunc(hits, func(h SearchHit) bool {
		return h.ChannelID == a.Channel.ID && a.Channel.ID != (uuid.UUID{}) && !a.Reads(h.Message)
	})
}

// readable keeps of ids those an agent that is no member of a's
// conversation may cite: elsewhere what the audience reads, there only
// what its grant reads (Access.Reads).
func (s *Service) readable(ctx context.Context, a chat.Access, ids []uuid.UUID) ([]uuid.UUID, error) {
	messages, err := s.k.Store().MessagesByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := ids[:0:0]
	for _, id := range ids {
		i := slices.IndexFunc(messages, func(m chat.Message) bool { return m.ID == id })
		if i >= 0 && (messages[i].ChannelID != a.Channel.ID || a.Reads(messages[i])) {
			out = append(out, id)
		}
	}
	return out, nil
}
