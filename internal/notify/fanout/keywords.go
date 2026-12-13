// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package fanout

import (
	"context"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// keywordMatches are the conversation's members, other than the actor
// and the people already named, whose keywords the message's text holds
// (watching). The text comes through chat's body reader, read only when
// someone watches; a message without text on the server (end-to-end
// encrypted) matches nobody.
func (s *Service) keywordMatches(ctx context.Context, r notify.Request, named []notify.Recipient) ([]notify.Recipient, error) {
	skip := slices.Concat(named, []notify.Recipient{{UserID: r.ActorID}}, recipientsOf(r.Skip))
	watching, err := s.watching(ctx, r.ChannelID, skip)
	if err != nil || len(watching) == 0 {
		return nil, err
	}
	text, ok, err := s.kernel.Conversations().Text(ctx, r.ChannelID, r.MessageID)
	if err != nil || !ok {
		return nil, err
	}
	var out []notify.Recipient
	for _, id := range matchKeywords(text, watching) {
		out = append(out, notify.Recipient{UserID: id, Source: notify.SourceKeyword})
	}
	return out, nil
}

func recipientsOf(ids []uuid.UUID) []notify.Recipient {
	out := make([]notify.Recipient, len(ids))
	for i, id := range ids {
		out[i] = notify.Recipient{UserID: id}
	}
	return out
}

// watching are the settings of the conversation's members who have
// keywords and are not among skip, read from the smaller side
// (notify.SmallerSide): the conversation's members and their settings,
// or the people who have keywords and which of them are members. An
// import gives keywords to everyone, so a direct message still costs its
// two people. A conversation without members, one that is gone, matches
// nobody.
func (s *Service) watching(ctx context.Context, channelID uuid.UUID, skip []notify.Recipient) ([]notify.Settings, error) {
	if channelID == (uuid.UUID{}) { // Reachable would keep everyone enabled
		return nil, nil
	}
	members := func(ctx context.Context, most int) (int, error) {
		return s.kernel.Conversations().MemberCount(ctx, channelID, most)
	}
	side, err := notify.SmallerSide(ctx, members, s.kernel.Store().KeywordHolders)
	switch side {
	case notify.SideMembers:
		return s.watchingMembers(ctx, channelID, skip)
	case notify.SideHolders:
		return s.watchingHolders(ctx, channelID, skip)
	}
	return nil, err
}

// watchingMembers reads the conversation's members and the settings of
// those not among skip; when all are, as in a direct conversation whose
// other person is named, it reads no settings.
func (s *Service) watchingMembers(ctx context.Context, channelID uuid.UUID, skip []notify.Recipient) ([]notify.Settings, error) {
	members, err := s.kernel.Conversations().Members(ctx, channelID)
	if err != nil {
		return nil, err
	}
	members = slices.DeleteFunc(slices.Clone(members), func(id uuid.UUID) bool { return includes(skip, id) })
	if len(members) == 0 {
		return nil, nil
	}
	settings, err := s.kernel.Store().SettingsOf(ctx, members)
	if err != nil {
		return nil, err
	}
	var out []notify.Settings
	for _, id := range members {
		if st, ok := settings[id]; ok && len(st.Keywords) > 0 {
			out = append(out, st)
		}
	}
	return out, nil
}

// watchingHolders reads the settings of everyone who has keywords and
// keeps those who may be told about the conversation now
// (Conversations.Reachable) and are not among skip, by person.
func (s *Service) watchingHolders(ctx context.Context, channelID uuid.UUID, skip []notify.Recipient) ([]notify.Settings, error) {
	settings, err := s.kernel.Store().KeywordSettings(ctx)
	if err != nil {
		return nil, err
	}
	settings = slices.DeleteFunc(settings, func(st notify.Settings) bool { return includes(skip, st.UserID) })
	if len(settings) == 0 {
		return nil, nil
	}
	ids := make([]uuid.UUID, len(settings))
	for i, st := range settings {
		ids[i] = st.UserID
	}
	in, err := s.kernel.Conversations().Reachable(ctx, channelID, ids)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(settings, func(st notify.Settings) bool { return !slices.Contains(in, st.UserID) }), nil
}

// matchKeywords returns, in watching's order, the people one of whose
// keywords the text holds as whole words. The text is split into words
// once; every keyword of every watcher is one entry of a single index, and
// each run of up to the longest keyword's number of words is looked up
// there, so the cost grows with the text, not with watchers × keywords.
func matchKeywords(text string, watching []notify.Settings) []uuid.UUID {
	ids, _ := matchCounting(text, watching)
	return ids
}

// matchCounting is matchKeywords that also returns how many lookups it
// made, which its test bounds by the text instead of by a clock.
func matchCounting(text string, watching []notify.Settings) ([]uuid.UUID, int) {
	index := map[string][]int{}
	longest := 0
	for i, st := range watching {
		for _, k := range st.Keywords {
			index[k] = append(index[k], i)
			longest = max(longest, strings.Count(k, " ")+1)
		}
	}
	norm, starts, ends := preferences.Words(text)
	hit := make([]bool, len(watching))
	lookups := 0
	for i := range starts {
		for j := i; j < min(len(starts), i+longest); j++ {
			lookups++
			for _, w := range index[norm[starts[i]:ends[j]]] {
				hit[w] = true
			}
		}
	}
	var out []uuid.UUID
	for i, st := range watching {
		if hit[i] {
			out = append(out, st.UserID)
		}
	}
	return out, lookups
}
