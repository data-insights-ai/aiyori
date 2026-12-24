// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mentions

import (
	"context"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"
)

// MaxMentions is how many people one message mentions at most, counted
// among those it can reach (not the author, enabled readers of the
// channel); further tokens stay text.
const MaxMentions = 50

// Mentioned is who a text in the channel mentions and may read it: anyone
// enabled for a public channel, members otherwise. Everyone else is
// dropped without a word, so a mention neither reaches nor reveals them.
// A group reaches its members after those named (withGroups). The author's own mention counts for nobody. A broadcast the caller may
// not send refuses the text (ErrNotifyAllRefused), unless the message had
// it already (had, for an edit): a channel that grew past the limit keeps
// its older messages editable, and only a wider reach is checked.
func (s *Service) Mentioned(ctx context.Context, a chat.Access, markdown string, had chat.Broadcast) (Set, error) {
	parsed := Parse(markdown)
	if reach(parsed.Broadcast) > reach(had) {
		ok, err := s.k.MayNotifyAll(ctx, a)
		if err != nil {
			return Set{}, err
		}
		if !ok {
			return Set{}, chat.ErrNotifyAllRefused
		}
	}
	ids := slices.DeleteFunc(parsed.People, func(id uuid.UUID) bool { return id == a.Caller.UserID })
	reach, err := s.withGroups(ctx, a, ids, parsed.Groups)
	if err != nil {
		return Set{}, err
	}
	readers, err := s.readers(ctx, a, reach)
	if err != nil || parsed.Broadcast != chat.BroadcastHere {
		return Set{People: readers, Named: ids, Broadcast: parsed.Broadcast}, err
	}
	people, broadcast, err := s.here(ctx, a, readers)
	return Set{People: people, Named: ids, Broadcast: broadcast}, err
}

// MaxAnswerMentions is how many people one answer of an assistant
// mentions at most: the few an answer hands something to, far below a
// person's message (MaxMentions), so text smuggled into a run pings no
// crowd.
const MaxAnswerMentions = 10

// OfAnswer is who an assistant's answer in the channel mentions: the
// first MaxAnswerMentions people its tokens name who are members of the
// channel, even of a public one. Groups and broadcasts reach nobody,
// whatever the assistant may send: a model's text is no person's choice
// to notify a crowd. The assistant module names only members already
// (runs.Roster.Mentions); chat holds to it whoever writes the answer.
func (s *Service) OfAnswer(ctx context.Context, a chat.Access, markdown string) (Set, error) {
	ids := slices.DeleteFunc(Parse(markdown).People, func(id uuid.UUID) bool { return id == a.Caller.UserID })
	if len(ids) == 0 {
		return Set{}, nil
	}
	members, err := s.store.MembersAmong(ctx, a.Channel.ID, ids)
	if err != nil {
		return Set{}, err
	}
	people := slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return !slices.Contains(members, id) })
	return Set{People: people[:min(len(people), MaxAnswerMentions)], Named: ids}, nil
}

// readers keeps the first MaxMentions of ids who may read the channel:
// its members, or for a public channel every enabled account but a guest
// that is not a member (docs/explanation/guests.md), looked up at once. It asks for the
// memberships of ids only, so a channel of thousands costs the people a
// message names.
func (s *Service) readers(ctx context.Context, a chat.Access, ids []uuid.UUID) ([]uuid.UUID, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	members, err := s.store.MembersAmong(ctx, a.Channel.ID, ids)
	if err != nil {
		return nil, err
	}
	if a.Channel.Kind == chat.KindPublic {
		return s.publicReaders(ctx, members, ids)
	}
	ids = slices.DeleteFunc(ids, func(id uuid.UUID) bool { return !slices.Contains(members, id) })
	return ids[:min(len(ids), MaxMentions)], nil
}

// publicReaders keeps the enabled accounts of ids, a guest only when it
// is one of the members.
func (s *Service) publicReaders(ctx context.Context, members, ids []uuid.UUID) ([]uuid.UUID, error) {
	enabled, err := s.k.Accounts().ActiveOf(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("check accounts: %w", err)
	}
	guests, err := s.k.Accounts().Guests(ctx, enabled)
	if err != nil {
		return nil, fmt.Errorf("check guests: %w", err)
	}
	enabled = slices.DeleteFunc(enabled, func(id uuid.UUID) bool {
		return slices.Contains(guests, id) && !slices.Contains(members, id)
	})
	return enabled[:min(len(enabled), MaxMentions)], nil
}

// Record records now as the message's mentions, tells each newly
// mentioned person on their own topic and returns them. A broadcast is one row for the
// message, not one per member: the count query reads it for every member
// after their read position, and members learn of it from the message's
// own event on the channel topic, so a channel of thousands costs no more
// than one of three.
func Record(ctx context.Context, tx chat.Store, events *chat.Events, m chat.Message, now Set) ([]uuid.UUID, error) {
	if err := tx.SetBroadcast(ctx, m, now.Broadcast); err != nil {
		return nil, err
	}
	if now.Broadcast != "" {
		events.Broadcast(m.ChannelID)
	}
	before, err := tx.MentionsOfMessage(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	added := slices.DeleteFunc(slices.Clone(now.People), func(id uuid.UUID) bool { return slices.Contains(before, id) })
	gone := slices.DeleteFunc(before, func(id uuid.UUID) bool { return slices.Contains(now.People, id) })
	if len(gone) > 0 {
		if err := tx.DeleteMentions(ctx, m.ID, gone); err != nil {
			return nil, err
		}
	}
	return added, add(ctx, tx, events, m, added)
}

// RecordAnswer records the people an assistant's answer mentions
// (OfAnswer) as it closes done, tells each on their own topic and returns
// them. An answer closes once and never broadcasts, so there is no
// broadcast and no earlier mention to replace: the work role that writes
// answers only inserts mentions and follows the thread for them.
func RecordAnswer(ctx context.Context, tx chat.Store, events *chat.Events, m chat.Message, now Set) ([]uuid.UUID, error) {
	return now.People, add(ctx, tx, events, m, now.People)
}

// RecordWithin records the people mentioned in what a module keeps by the
// message, beside those it mentions already, and returns the new ones. A
// broadcast there reaches nobody.
func RecordWithin(ctx context.Context, tx chat.Store, events *chat.Events, m chat.Message, now Set) ([]uuid.UUID, error) {
	before, err := tx.MentionsOfMessage(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	added := slices.DeleteFunc(slices.Clone(now.People), func(id uuid.UUID) bool { return slices.Contains(before, id) })
	return added, add(ctx, tx, events, m, added)
}

// add records the new mentions of people in m: each follows its thread
// and hears of it on their own topic.
func add(ctx context.Context, tx chat.Store, events *chat.Events, m chat.Message, people []uuid.UUID) error {
	if len(people) == 0 {
		return nil
	}
	if err := reading.FollowMentioned(ctx, tx, m, people); err != nil {
		return err
	}
	for _, id := range people {
		events.Add(chat.Event{Type: chat.MentionAdded, Topic: chat.UserTopic(id), ChannelID: m.ChannelID, MessageID: m.ID, ThreadRootID: m.ThreadRootID})
	}
	return tx.InsertMentions(ctx, m, people)
}

// here turns <@here> into the members online, other than the author and
// those who ignore broadcasts in the channel (chat.BroadcastIgnorers),
// when presence is known: a person mention each, as many as are online.
// With presence unknown it stays a broadcast and reaches every member
// but those who ignore it, whose channel list counts none
// (channels.MyChannels).
func (s *Service) here(ctx context.Context, a chat.Access, people []uuid.UUID) ([]uuid.UUID, chat.Broadcast, error) {
	members, err := s.store.MembersOfChannel(ctx, a.Channel.ID)
	if err != nil {
		return nil, "", err
	}
	ids := make([]uuid.UUID, 0, len(members))
	for _, m := range members {
		if m.UserID != a.Caller.UserID {
			ids = append(ids, m.UserID)
		}
	}
	online, known, err := s.k.Presence().Online(ctx, ids)
	if err != nil {
		return nil, "", fmt.Errorf("presence: %w", err)
	}
	if !known {
		return people, chat.BroadcastHere, nil
	}
	ignoring, err := s.k.BroadcastIgnorers().IgnoringBroadcasts(ctx, a.Channel.ID, online)
	if err != nil {
		return nil, "", fmt.Errorf("broadcast ignorers: %w", err)
	}
	for _, id := range online {
		if !slices.Contains(ignoring, id) && !slices.Contains(people, id) {
			people = append(people, id)
		}
	}
	return people, "", nil
}

// reach orders broadcasts by whom they notify: nobody, the members online,
// every member.
func reach(b chat.Broadcast) int {
	switch b {
	case chat.BroadcastChannel:
		return 2
	case chat.BroadcastHere:
		return 1
	default:
		return 0
	}
}

// OfChannel reports whether markdown mentions a whole channel
// (<@channel> or <@here>), read as Post reads it. Integrations ask it
// before they post: only those an admin created may notify a channel.
func OfChannel(markdown string) bool { return Parse(markdown).Broadcast != "" }

// BroadcastHad is the widest broadcast the message has: the one stored,
// or the one its current text names. With presence known, <@here> is
// stored as person mentions of who was online and no broadcast, and an
// edit that keeps it must not be checked as adding it.
func (s *Service) BroadcastHad(ctx context.Context, messageID uuid.UUID) (chat.Broadcast, error) {
	had, err := s.store.BroadcastOf(ctx, messageID)
	if err != nil {
		return "", err
	}
	versions, err := s.store.VersionsOfMessage(ctx, messageID)
	if err != nil || len(versions) == 0 {
		return had, err
	}
	if said := Parse(versions[len(versions)-1].Markdown).Broadcast; reach(said) > reach(had) {
		return said, nil
	}
	return had, nil
}

// maxParsedGroups is how many distinct groups a text's tokens name before
// the rest are ignored; their members count toward MaxMentions.
const maxParsedGroups = 10

// withGroups is who a text reaches: the people it names, then the members
// of the groups it names, each once and the author left out.
func (s *Service) withGroups(ctx context.Context, a chat.Access, people, groups []uuid.UUID) ([]uuid.UUID, error) {
	if len(groups) == 0 {
		return slices.Clone(people), nil
	}
	members, err := s.k.GroupMembers(ctx, groups)
	if err != nil {
		return nil, fmt.Errorf("read groups: %w", err)
	}
	out := slices.Clone(people)
	for _, g := range groups {
		for _, id := range members[g] {
			if id != a.Caller.UserID && !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out, nil
}
