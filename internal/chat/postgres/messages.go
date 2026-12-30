// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"encoding/json/v2"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

// InsertMessage implements chat.Store.
func (s *Store) InsertMessage(ctx context.Context, m chat.Message) error {
	return schema.Err(s.q(ctx).InsertMessage(ctx, messageRow(m)))
}

// InsertSystemLines implements channels.Store.
func (s *Store) InsertSystemLines(ctx context.Context, lines []chat.Message) error {
	return inOneTrip(ctx, len(lines), func(ctx context.Context, i int) error {
		return s.q(ctx).InsertMessage(ctx, messageRow(lines[i]))
	})
}

func messageRow(m chat.Message) gen.InsertMessageParams {
	return gen.InsertMessageParams{
		ID: m.ID, ChannelID: m.ChannelID, AuthorID: m.AuthorID, CreatedAt: m.CreatedAt, AlsoInChannel: m.AlsoInChannel,
		ThreadRootID: nullable(m.ThreadRootID), AnswerState: ptr(string(m.Answer.State)), AnswerProblem: ptr(string(m.Answer.Problem)),
		AnswerFor: nullable(m.Answer.For), AnswerTo: nullable(m.Answer.To), AnswerEventRule: nullable(m.Answer.EventRule), QuoteOf: nullable(m.Quote.MessageID),
		QuoteAuthorID: nullable(m.Quote.AuthorID), QuoteCreatedAt: quotedAt(m.Quote), AgentDepth: safecast.IntToInt16(m.AgentDepth),
		OriginID: nullable(m.Origin.ID), OriginAuthorID: nullable(m.Origin.AuthorID), OriginAuthorName: originName(m.Origin),
		OriginChangedAt: originChangedAt(m.Origin), EditedAt: m.EditedAt, Imported: m.Imported, System: toJSON(m.System), Persona: toJSON(m.Persona),
		Automation: toJSON(m.Automation), Command: toJSON(m.Command),
		Cards: cardsJSON(m.Cards), Priority: ptr(string(m.Priority.Level)), RequestAck: m.Priority.RequestAck,
		NoPreviews: m.NoPreviews, AnswerWorkflowRun: nullable(m.Answer.WorkflowRun),
		ReadGrant: ptr(string(m.ReadGrant.Reach)), ReadGrantDocuments: readGrantDocuments(m.ReadGrant),
	}
}

// readGrantDocuments is whether a reply's grant reads documents; NULL
// without a grant, as the column's check wants.
func readGrantDocuments(g chat.Grant) pgtype.Bool {
	return pgtype.Bool{Bool: g.Documents, Valid: g.Reach != ""}
}

// toJSON is an object column; nil for NULL.
func toJSON[T any](v *T) []byte {
	if v == nil {
		return nil
	}
	raw, _ := json.Marshal(v) // structs of strings and UUIDs always marshal
	return raw
}

// quotedAt is when the quoted message was posted; nil for no quote.
func quotedAt(q chat.Quote) *time.Time {
	if q.AuthorID == (uuid.UUID{}) {
		return nil
	}
	return &q.CreatedAt
}

// MessageByID implements chat.Store.
func (s *Store) MessageByID(ctx context.Context, id uuid.UUID) (chat.Message, error) {
	m, err := s.q(ctx).MessageByID(ctx, id)
	return schema.Message(m), schema.Err(err)
}

// MessagesByID implements chat.Store.
func (s *Store) MessagesByID(ctx context.Context, ids []uuid.UUID) ([]chat.Message, error) {
	rows, err := s.q(ctx).MessagesByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]chat.Message, len(rows))
	for i, r := range rows {
		out[i] = schema.Message(r)
	}
	return out, nil
}

// MessageForUpdate implements chat.Store.
func (s *Store) MessageForUpdate(ctx context.Context, id uuid.UUID) (chat.Message, error) {
	m, err := s.q(ctx).MessageForUpdate(ctx, id)
	return schema.Message(m), schema.Err(err)
}

// MessagesOfChannel implements chat.Store.
func (s *Store) MessagesOfChannel(ctx context.Context, channelID, before uuid.UUID, limit int, within *chat.ReadBounds) ([]chat.Message, error) {
	rows := safecast.IntToInt32(min(limit, 1000))
	if within == nil {
		found, err := s.q(ctx).MessagesOfChannel(ctx, gen.MessagesOfChannelParams{ChannelID: channelID, ID: before, Limit: rows})
		return schema.Messages(found), err
	}
	found, err := s.q(ctx).MessagesOfChannelWithin(ctx, channelWithin(channelID, before, rows, within))
	return schema.Messages(found), err
}

// channelWithin is a page of a channel from the message cursor on, of
// what within reads.
func channelWithin(channelID, cursor uuid.UUID, rows int32, within *chat.ReadBounds) gen.MessagesOfChannelWithinParams {
	b := readBounds(within)
	return gen.MessagesOfChannelWithinParams{
		ChannelID: channelID, CursorID: cursor, RowLimit: rows,
		ReadFrom: b.from, ReadTo: b.to, ReadIds: b.ids, ReadUpTo: b.upTo, ThreadRoots: b.roots, ThreadUpTos: b.upTos,
	}
}

// MessagesOfChannelAfter implements chat.Store.
func (s *Store) MessagesOfChannelAfter(ctx context.Context, channelID, after uuid.UUID, limit int, within *chat.ReadBounds) ([]chat.Message, error) {
	rows := safecast.IntToInt32(min(limit, 1000))
	if within == nil {
		found, err := s.q(ctx).MessagesOfChannelAfter(ctx, gen.MessagesOfChannelAfterParams{ChannelID: channelID, ID: after, Limit: rows})
		return schema.Messages(found), err
	}
	found, err := s.q(ctx).MessagesOfChannelAfterWithin(ctx, gen.MessagesOfChannelAfterWithinParams(channelWithin(channelID, after, rows, within)))
	return schema.Messages(found), err
}

// MarkEdited implements chat.Store.
func (s *Store) MarkEdited(ctx context.Context, id uuid.UUID, at time.Time) error {
	return s.q(ctx).MarkEdited(ctx, gen.MarkEditedParams{ID: id, EditedAt: &at})
}

// MarkDeleted implements chat.Store.
func (s *Store) MarkDeleted(ctx context.Context, id uuid.UUID, at time.Time) error {
	return s.q(ctx).MarkDeleted(ctx, gen.MarkDeletedParams{ID: id, DeletedAt: &at})
}

// InsertVersion implements chat.Store.
func (s *Store) InsertVersion(ctx context.Context, v chat.Version) error {
	return schema.Err(s.q(ctx).InsertVersion(ctx, gen.InsertVersionParams{
		MessageID: v.MessageID, Version: safecast.IntToInt32(v.Number), Markdown: v.Markdown, CreatedAt: v.CreatedAt,
	}))
}

// LatestVersions implements chat.Store.
func (s *Store) LatestVersions(ctx context.Context, channelID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]chat.Version, error) {
	rows, err := s.q(ctx).LatestVersions(ctx, gen.LatestVersionsParams{ChannelID: channelID, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]chat.Version, len(rows))
	for _, r := range rows {
		out[r.MessageID] = schema.Version(r)
	}
	return out, nil
}

// VersionsOfMessage implements chat.Store.
func (s *Store) VersionsOfMessage(ctx context.Context, id uuid.UUID) ([]chat.Version, error) {
	rows, err := s.q(ctx).VersionsOfMessage(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]chat.Version, len(rows))
	for i, r := range rows {
		out[i] = schema.Version(r)
	}
	return out, nil
}

// DeleteVersions implements chat.Store.
func (s *Store) DeleteVersions(ctx context.Context, id uuid.UUID) error {
	return s.q(ctx).DeleteVersions(ctx, id)
}

// RepliesOf implements chat.Store.
func (s *Store) RepliesOf(ctx context.Context, rootID, before uuid.UUID, limit int, within *chat.ReadBounds) ([]chat.Message, error) {
	rows := safecast.IntToInt32(min(limit, 1000))
	if within == nil {
		found, err := s.q(ctx).RepliesOf(ctx, gen.RepliesOfParams{ThreadRootID: &rootID, ID: before, Limit: rows})
		return schema.Messages(found), err
	}
	found, err := s.q(ctx).RepliesOfWithin(ctx, repliesWithin(rootID, before, rows, within))
	return schema.Messages(found), err
}

// repliesWithin is channelWithin for a thread's replies.
func repliesWithin(rootID, cursor uuid.UUID, rows int32, within *chat.ReadBounds) gen.RepliesOfWithinParams {
	b := readBounds(within)
	return gen.RepliesOfWithinParams{
		RootID: &rootID, CursorID: cursor, RowLimit: rows,
		ReadFrom: b.from, ReadTo: b.to, ReadIds: b.ids, ReadUpTo: b.upTo, ThreadRoots: b.roots, ThreadUpTos: b.upTos,
	}
}

// RepliesOfAfter implements chat.Store.
func (s *Store) RepliesOfAfter(ctx context.Context, rootID, after uuid.UUID, limit int, within *chat.ReadBounds) ([]chat.Message, error) {
	rows := safecast.IntToInt32(min(limit, 1000))
	if within == nil {
		found, err := s.q(ctx).RepliesOfAfter(ctx, gen.RepliesOfAfterParams{ThreadRootID: &rootID, ID: after, Limit: rows})
		return schema.Messages(found), err
	}
	found, err := s.q(ctx).RepliesOfAfterWithin(ctx, gen.RepliesOfAfterWithinParams(repliesWithin(rootID, after, rows, within)))
	return schema.Messages(found), err
}

// Threads implements chat.Store.
func (s *Store) Threads(ctx context.Context, rootIDs []uuid.UUID) (map[uuid.UUID]chat.Thread, error) {
	rows, err := s.q(ctx).ThreadSummaries(ctx, rootIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]chat.Thread, len(rows))
	for _, r := range rows {
		out[r.RootID] = chat.Thread{Replies: int(r.Replies), LastReplyAt: r.LastReplyAt}
	}
	return out, nil
}

// nullable is NULL for the zero UUID.
func nullable(id uuid.UUID) *uuid.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return &id
}

// ThreadParticipants implements chat.Store.
func (s *Store) ThreadParticipants(ctx context.Context, rootID uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).ThreadParticipants(ctx, rootID)
}

// originChangedAt is when a relayed message last changed on the other
// side; nil for a message written here.
func originChangedAt(o chat.Origin) *time.Time {
	if o.ID == (uuid.UUID{}) {
		return nil
	}
	return &o.ChangedAt
}

// originName is a relayed message's author name; nil for a message
// written here.
func originName(o chat.Origin) *string {
	if o.ID == (uuid.UUID{}) {
		return nil
	}
	return &o.AuthorName
}

// cardsJSON is the cards column; NULL for none.
func cardsJSON(cards []rich.Card) []byte {
	if len(cards) == 0 {
		return nil
	}
	raw, _ := json.Marshal(cards) // strings and booleans always marshal
	return raw
}

// MessageState is whether a message was edited or deleted.
type MessageState struct {
	ID      uuid.UUID
	Edited  bool
	Deleted bool
}

// MessageStates is the state of those of ids that are stored, deleted or
// not, reading no text: what the api's kept answers check
// (internal/app/idempotency).
func (s *Store) MessageStates(ctx context.Context, ids []uuid.UUID) ([]MessageState, error) {
	rows, err := s.q(ctx).MessageStates(ctx, ids)
	out := make([]MessageState, len(rows))
	for i, r := range rows {
		out[i] = MessageState{ID: r.ID, Edited: r.EditedAt != nil, Deleted: r.DeletedAt != nil}
	}
	return out, err
}
