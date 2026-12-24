// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
)

// InsertChannel implements chat.Store.
func (s *Store) InsertChannel(ctx context.Context, c chat.Channel) error {
	return schema.Err(s.q(ctx).InsertChannel(ctx, gen.InsertChannelParams{
		ID: c.ID, Kind: string(c.Kind), Name: ptr(c.Name), Topic: c.Topic, DirectKey: ptr(c.DirectKey),
		CreatedBy: c.CreatedBy, CreatedAt: c.CreatedAt, Encrypted: c.Encrypted,
	}))
}

// ChannelByID implements chat.Store.
func (s *Store) ChannelByID(ctx context.Context, id uuid.UUID) (chat.Channel, error) {
	c, err := s.q(ctx).ChannelByID(ctx, id)
	return schema.Channel(c), schema.Err(err)
}

// ChannelForUpdate implements chat.Store.
func (s *Store) ChannelForUpdate(ctx context.Context, id uuid.UUID) (chat.Channel, error) {
	c, err := s.q(ctx).ChannelForUpdate(ctx, id)
	return schema.Channel(c), schema.Err(err)
}

// ChannelForKeyShare implements chat.Store.
func (s *Store) ChannelForKeyShare(ctx context.Context, id uuid.UUID) (chat.Channel, error) {
	c, err := s.q(ctx).ChannelForKeyShare(ctx, id)
	return schema.Channel(c), schema.Err(err)
}

// ChannelByDirectKey implements chat.Store.
func (s *Store) ChannelByDirectKey(ctx context.Context, key string) (chat.Channel, error) {
	c, err := s.q(ctx).ChannelByDirectKey(ctx, &key)
	return schema.Channel(c), schema.Err(err)
}

// UpdateChannel implements chat.Store.
func (s *Store) UpdateChannel(ctx context.Context, c chat.Channel) error {
	return schema.One(s.q(ctx).UpdateChannel(ctx, gen.UpdateChannelParams{
		ID: c.ID, Name: ptr(c.Name), Topic: c.Topic, ArchivedAt: c.ArchivedAt, Kind: string(c.Kind), Description: c.Description, IsDefault: c.Default,
		AssistantMode: string(c.AssistantMode), ObserverID: nullable(c.ObserverID), ObservePausedUntil: ptr(c.ObservePause.Until),
		ObservePauseReason:   ptr(string(c.ObservePause.Reason)),
		ObservePauseLiftedAt: ptr(c.ObservePauseLiftedAt),
		PostingMode:          string(c.Posting.Mode), ReaderReactions: c.Posting.ReaderReactions, ReaderReplies: c.Posting.ReaderReplies,
		LinkPreviews: c.LinkPreviews, Autonomy: ptr(string(c.Autonomy)),
	}))
}

// ReadableChannels implements chat.Store.
func (s *Store) ReadableChannels(ctx context.Context, userID uuid.UUID, ids []uuid.UUID, publicReads bool) ([]chat.ChannelView, error) {
	rows, err := s.q(ctx).ReadableChannels(ctx, gen.ReadableChannelsParams{UserID: userID, Ids: ids, PublicReads: publicReads})
	if err != nil {
		return nil, schema.Err(err)
	}
	out := make([]chat.ChannelView, len(rows))
	for i, r := range rows {
		out[i] = chat.ChannelView{Channel: schema.Channel(r.ChatChannel), Role: chat.Role(r.CallerRole)}
	}
	return out, nil
}

// ChannelsOfUser implements chat.Store.
func (s *Store) ChannelsOfUser(ctx context.Context, l channels.Memberships) ([]chat.ChannelView, error) {
	rows, err := s.q(ctx).ChannelsOfUser(ctx, gen.ChannelsOfUserParams{
		UserID: l.User, Reach: l.Reach, ReadableBy: l.ReadableBy, PublicReads: l.PublicReads, After: l.After,
		RowLimit: safecast.IntToInt32(min(l.Limit, 1000)),
	})
	if err != nil {
		return nil, err
	}
	out := make([]chat.ChannelView, len(rows))
	for i, r := range rows {
		out[i] = chat.ChannelView{
			Channel: schema.Channel(r.ChatChannel), Role: chat.Role(r.Role), Unread: r.UnreadChannel || r.UnreadCount > 0,
			UnreadCount: int(r.UnreadCount), Mentions: int(r.Mentions), Broadcasts: int(r.Broadcasts),
			LastActivityAt: r.LastActivityAt, HiddenAt: r.HiddenAt,
			Head: chat.Head{
				ChannelID: r.ChatChannel.ID, Seq: r.Seq, LastMsgSeq: r.LastMsgSeq,
				LastBroadcastSeq: r.LastBroadcastSeq, LastMetaSeq: r.LastMetaSeq, ReadSeq: r.ReadSeq,
			},
		}
	}
	return out, nil
}

// Directory implements chat.Store.
func (s *Store) Directory(ctx context.Context, l channels.DirectoryListing) ([]channels.ListedChannel, error) {
	pattern := ""
	if l.Text != "" {
		pattern = "%" + schema.Like(l.Text) + "%"
	}
	var after channels.DirectoryKey
	if l.After != nil {
		after = *l.After
	}
	f := directoryFilter{caller: l.Caller, reach: l.Reach, reads: l.PublicReads, pattern: pattern, kind: string(l.Type), show: string(l.Show),
		limit: safecast.IntToInt32(min(l.Limit, 1000)), continues: l.After != nil}
	if l.Label != (uuid.UUID{}) {
		f.label = &l.Label
	}
	switch l.Sort {
	case channels.SortNewest:
		rows, err := s.q(ctx).DirectoryNewest(ctx, gen.DirectoryNewestParams{
			Caller: f.caller, Reach: f.reach, PublicReads: f.reads, Pattern: f.pattern, ChannelType: f.kind, Show: f.show, RowLimit: f.limit,
			Continues: f.continues, AfterID: after.ID, Label: f.label,
		})
		return toListed(rows), err
	case channels.SortByMembers:
		rows, err := s.q(ctx).DirectoryByMembers(ctx, gen.DirectoryByMembersParams{
			Caller: f.caller, Reach: f.reach, PublicReads: f.reads, Pattern: f.pattern, ChannelType: f.kind, Show: f.show, RowLimit: f.limit,
			Continues: f.continues, AfterName: after.Name, AfterMembers: safecast.IntToInt32(min(after.Members, 1<<30)), Label: f.label,
		})
		return toListed(rows), err
	default:
		rows, err := s.q(ctx).DirectoryByName(ctx, gen.DirectoryByNameParams{
			Caller: f.caller, Reach: f.reach, PublicReads: f.reads, Pattern: f.pattern, ChannelType: f.kind, Show: f.show, RowLimit: f.limit,
			Continues: f.continues, AfterName: after.Name, Label: f.label,
		})
		return toListed(rows), err
	}
}

// directoryFilter is what the three orders of the directory share.
type directoryFilter struct {
	caller    uuid.UUID
	reach     []uuid.UUID
	reads     bool
	pattern   string
	kind      string
	show      string
	limit     int32
	continues bool
	label     *uuid.UUID
}

// toListed converts the rows of any order of the directory, which
// sqlc generates as types of their own with the same fields.
func toListed[R ~struct {
	ChatChannel gen.ChatChannel
	MemberCount int32
	CallerRole  string
}](rows []R) []channels.ListedChannel {
	out := make([]channels.ListedChannel, len(rows))
	for i, r := range rows {
		row := gen.DirectoryByNameRow(r)
		out[i] = channels.ListedChannel{Channel: schema.Channel(row.ChatChannel), Role: chat.Role(row.CallerRole), Members: int(row.MemberCount)}
	}
	return out
}

func toMember(m gen.ChatMember) chat.Member {
	out := chat.Member{ChannelID: m.ChannelID, UserID: m.UserID, Role: chat.Role(m.Role), JoinedAt: m.JoinedAt}
	if m.LastReadID != nil {
		out.LastReadID = *m.LastReadID
	}
	if m.AddedBy != nil {
		out.AddedBy = *m.AddedBy
	}
	out.HiddenAt, out.Looked = m.HiddenAt, m.ReadAt != nil || !m.FirstLook.Bool
	return out
}

// HideConversation implements chat.Store.
func (s *Store) HideConversation(ctx context.Context, channelID, userID uuid.UUID, at time.Time) error {
	rows, err := s.q(ctx).HideConversation(ctx, gen.HideConversationParams{ChannelID: channelID, UserID: userID, HiddenAt: &at})
	return schema.One(rows, err)
}

// ShowConversation implements chat.Store.
func (s *Store) ShowConversation(ctx context.Context, channelID, userID uuid.UUID) (bool, error) {
	rows, err := s.q(ctx).ShowConversation(ctx, gen.ShowConversationParams{ChannelID: channelID, UserID: userID})
	return rows > 0, err
}

// InsertMember implements chat.Store.
func (s *Store) InsertMember(ctx context.Context, m chat.Member) error {
	_, err := s.InsertNewMember(ctx, m)
	return err
}

// InsertNewMember implements chat.Store.
func (s *Store) InsertNewMember(ctx context.Context, m chat.Member) (bool, error) {
	n, err := s.q(ctx).InsertMember(ctx, gen.InsertMemberParams{
		ChannelID: m.ChannelID, UserID: m.UserID, Role: string(m.Role), JoinedAt: m.JoinedAt, AddedBy: nullable(m.AddedBy),
	})
	return n > 0, schema.Err(err)
}

// Member implements chat.Store.
func (s *Store) Member(ctx context.Context, channelID, userID uuid.UUID) (chat.Member, error) {
	m, err := s.q(ctx).Member(ctx, gen.MemberParams{ChannelID: channelID, UserID: userID})
	return toMember(m), schema.Err(err)
}

// CountMembers implements chat.Store.
func (s *Store) CountMembers(ctx context.Context, channelID uuid.UUID) (int, error) {
	n, err := s.q(ctx).CountMembers(ctx, channelID)
	return int(n), err
}

// CountMembersUpTo implements chat.Store.
func (s *Store) CountMembersUpTo(ctx context.Context, channelID uuid.UUID, most int) (int, error) {
	n, err := s.q(ctx).CountMembersUpTo(ctx, gen.CountMembersUpToParams{ChannelID: channelID, Most: safecast.IntToInt32(most)})
	return int(n), err
}

// MembersOfChannel implements chat.Store.
func (s *Store) MembersOfChannel(ctx context.Context, channelID uuid.UUID) ([]chat.Member, error) {
	rows, err := s.q(ctx).MembersOfChannel(ctx, channelID)
	if err != nil {
		return nil, err
	}
	out := make([]chat.Member, len(rows))
	for i, r := range rows {
		out[i] = toMember(r)
	}
	return out, nil
}

// MembersAmong implements chat.Store.
func (s *Store) MembersAmong(ctx context.Context, channelID uuid.UUID, userIDs []uuid.UUID) ([]uuid.UUID, error) {
	if len(userIDs) == 0 {
		return nil, nil
	}
	return s.q(ctx).MembersAmong(ctx, gen.MembersAmongParams{ChannelID: channelID, UserIds: userIDs})
}

// OwnersOfChannel implements chat.Store.
func (s *Store) OwnersOfChannel(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).OwnersOfChannel(ctx, channelID)
}

// ReadStates implements chat.Store.
func (s *Store) ReadStates(ctx context.Context, channelID, threadRootID, messageID uuid.UUID, userIDs []uuid.UUID) (map[uuid.UUID]bool, error) {
	out := make(map[uuid.UUID]bool, len(userIDs))
	if threadRootID != (uuid.UUID{}) {
		rows, err := s.q(ctx).ThreadReadStates(ctx, gen.ThreadReadStatesParams{MessageID: messageID, RootID: threadRootID, UserIds: userIDs})
		for _, r := range rows {
			out[r.UserID] = r.Read
		}
		return out, err
	}
	rows, err := s.q(ctx).ReadStates(ctx, gen.ReadStatesParams{MessageID: messageID, ChannelID: channelID, UserIds: userIDs})
	for _, r := range rows {
		out[r.UserID] = r.Read
	}
	return out, err
}

// DeleteMembers implements chat.Store.
func (s *Store) DeleteMembers(ctx context.Context, channelID uuid.UUID, userIDs []uuid.UUID) error {
	n, err := s.q(ctx).DeleteMembers(ctx, gen.DeleteMembersParams{ChannelID: channelID, UserIds: userIDs})
	if err == nil && n < int64(len(userIDs)) {
		return chat.ErrNotFound
	}
	return schema.Err(err)
}

// MarkRead implements chat.Store.
func (s *Store) MarkRead(ctx context.Context, channelID, userID, messageID uuid.UUID, at time.Time) error {
	return s.q(ctx).MarkRead(ctx, gen.MarkReadParams{ChannelID: channelID, UserID: userID, MessageID: &messageID, ReadAt: &at})
}

// SetReadPosition implements chat.Store.
func (s *Store) SetReadPosition(ctx context.Context, channelID, userID, messageID uuid.UUID) error {
	return s.q(ctx).SetReadPosition(ctx, gen.SetReadPositionParams{ChannelID: channelID, UserID: userID, MessageID: nullable(messageID)})
}

// ChannelNameTaken implements channels.Store.
func (s *Store) ChannelNameTaken(ctx context.Context, name string) (bool, error) {
	return s.q(ctx).ChannelNameTaken(ctx, name)
}

// DefaultChannels implements chat.Store.
func (s *Store) DefaultChannels(ctx context.Context) ([]chat.Channel, error) {
	return schema.Channels(s.q(ctx).DefaultChannels(ctx))
}

// ChannelsObservedBy implements chat.Store.
func (s *Store) ChannelsObservedBy(ctx context.Context, userID uuid.UUID) ([]chat.Channel, error) {
	return schema.Channels(s.q(ctx).ChannelsObservedBy(ctx, &userID))
}

// DirectChannelsOf implements channels.Store.
func (s *Store) DirectChannelsOf(ctx context.Context, userID uuid.UUID) ([]chat.Channel, error) {
	return schema.Channels(s.q(ctx).DirectChannelsOf(ctx, userID))
}

// LiftObservePause implements chat.Store.
func (s *Store) LiftObservePause(ctx context.Context, channelID uuid.UUID, at time.Time) error {
	return s.q(ctx).LiftObservePause(ctx, gen.LiftObservePauseParams{ID: channelID, ObservePauseLiftedAt: &at})
}

// SetObservePause implements chat.Store.
func (s *Store) SetObservePause(ctx context.Context, channelID uuid.UUID, p chat.ObservePause) error {
	return s.q(ctx).SetObservePause(ctx, gen.SetObservePauseParams{
		ID: channelID, ObservePausedUntil: ptr(p.Until), ObservePauseReason: ptr(string(p.Reason)),
	})
}

// ChannelsPausedForBilling implements chat.Store.
func (s *Store) ChannelsPausedForBilling(ctx context.Context, now time.Time) ([]chat.Channel, error) {
	return schema.Channels(s.q(ctx).ChannelsPausedForBilling(ctx, &now))
}
