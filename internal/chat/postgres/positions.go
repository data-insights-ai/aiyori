// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	kitoutbox "github.com/bds421/rho-kit/infra/outbox/postgres/v2"
	"github.com/bds421/rho-kit/infra/v2/outbox"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/maybe"
)

// together are how many of events, from the first, take their positions at
// once: members leaving one conversation, which keep nothing else at theirs.
func together(events []chat.Event) int {
	n := 1
	for n < len(events) && events[n].Type == chat.MemberRemoved && events[n] == (chat.Event{
		Type: events[0].Type, Topic: events[0].Topic, ChannelID: events[0].ChannelID, Meta: events[0].Meta, UserID: events[n].UserID,
	}) {
		n++
	}
	return n
}

// position takes the conversation's next positions for changes told on
// its own topic (chat.Event.Positioned; together) and keeps the changes; a
// message keeps the position it was posted at. It returns the head after
// the last. The head's row is locked from here to the commit, which
// Events.flush makes as short as it can.
func (s *Store) position(ctx context.Context, events []chat.Event) (chat.Advance, error) {
	e := events[0]
	head, err := s.q(ctx).AdvanceChannel(ctx, gen.AdvanceChannelParams{
		ChannelID: e.ChannelID, Steps: int64(len(events)), News: e.News, Broadcast: e.Broadcast, Meta: e.Meta,
	})
	if err != nil {
		return chat.Advance{}, fmt.Errorf("advance the conversation: %w", err)
	}
	seq := head.Seq
	err = inOneTrip(ctx, len(events), func(ctx context.Context, i int) error {
		return s.q(ctx).InsertChannelChange(ctx, gen.InsertChannelChangeParams{
			ChannelID: e.ChannelID, Seq: seq - int64(len(events)-1-i), Kind: string(e.Type),
			MessageID: nullable(e.MessageID), ThreadRootID: nullable(e.ThreadRootID),
		})
	})
	if err != nil {
		return chat.Advance{}, fmt.Errorf("keep the change: %w", err)
	}
	if e.Type == chat.MessagePosted {
		if err := s.q(ctx).SetMessageSeq(ctx, gen.SetMessageSeqParams{ID: e.MessageID, Seq: seq}); err != nil {
			return chat.Advance{}, fmt.Errorf("keep the message's position: %w", err)
		}
	}
	// News in a thread is its position too, for its followers' sync.
	if e.ThreadNews && e.ThreadRootID != (uuid.UUID{}) {
		err := s.q(ctx).AdvanceThread(ctx, gen.AdvanceThreadParams{Seq: seq, RootID: e.ThreadRootID, ChannelID: e.ChannelID})
		if err != nil {
			return chat.Advance{}, fmt.Errorf("advance the thread: %w", err)
		}
	}
	// The author (UserID, a person's post) has read their own message when
	// they had read what came before it.
	if e.Type == chat.MessagePosted && e.News && e.UserID != (uuid.UUID{}) {
		err := s.q(ctx).ReadOwnMessage(ctx, gen.ReadOwnMessageParams{ChannelID: e.ChannelID, UserID: e.UserID, Seq: seq, ReadBefore: head.PrevMsgSeq})
		if err != nil {
			return chat.Advance{}, fmt.Errorf("move the author's read position: %w", err)
		}
	}
	out := chat.Advance{Seq: seq, LastMsgSeq: head.LastMsgSeq, LastBroadcastSeq: head.LastBroadcastSeq, LastMetaSeq: head.LastMetaSeq,
		Large: head.Large, LargeSince: maybe.Value(head.LargeSince)}
	// A member came or went: the conversation may be large now, or small
	// again. The head is locked, so members at once are counted in turn.
	if e.Type == chat.MemberAdded || e.Type == chat.MemberRemoved {
		size, err := s.q(ctx).SizeChannel(ctx, gen.SizeChannelParams{ChannelID: e.ChannelID, LargeFrom: chat.LargeFrom, SmallBelow: chat.SmallBelow})
		if err != nil {
			return chat.Advance{}, fmt.Errorf("size the conversation: %w", err)
		}
		out.Large, out.LargeSince = size.Large, maybe.Value(size.LargeSince)
	}
	return out, nil
}

// ChangesSince implements changes.Store: the head and the changes in one
// statement, so a prune between two reads cannot hide a gap.
func (s *Store) ChangesSince(ctx context.Context, channelID uuid.UUID, since int64, limit int) (changes.Since, error) {
	rows, err := s.q(ctx).ChannelChangesSince(ctx, gen.ChannelChangesSinceParams{
		ChannelID: channelID, Since: since, MaxRows: safecast.IntToInt32(limit),
	})
	if err != nil {
		return changes.Since{}, err
	}
	if len(rows) == 0 { // no head: the conversation never changed
		return changes.After(since, 0, nil), nil
	}
	var items []changes.Change
	for _, r := range rows {
		if r.Seq != 0 {
			items = append(items, changes.Change{
				Seq: r.Seq, Kind: chat.EventType(r.Kind), MessageID: maybe.Value(r.MessageID), ThreadRootID: maybe.Value(r.ThreadRootID),
			})
		}
	}
	return changes.After(since, rows[0].Head, items), nil
}

// personal keeps what chat tells people on their own topics, for sync.
func (s *Store) personal(ctx context.Context, events []chat.Event) error {
	var rows []gen.InsertUserChangeParams
	for _, e := range events {
		if userID, ok := e.Personal(); ok {
			rows = append(rows, gen.InsertUserChangeParams{
				UserID: userID, Kind: string(e.Type), ChannelID: nullable(e.ChannelID), MessageID: nullable(e.MessageID), ThreadRootID: nullable(e.ThreadRootID),
			})
		}
	}
	err := inOneTrip(ctx, len(rows), func(ctx context.Context, i int) error { return s.q(ctx).InsertUserChange(ctx, rows[i]) })
	if err != nil {
		return fmt.Errorf("keep the person's change: %w", err)
	}
	return nil
}

// SyncPoint implements changes.Store.
func (s *Store) SyncPoint(ctx context.Context) (changes.Point, error) {
	row, err := s.q(ctx).SyncPoint(ctx)
	if err != nil {
		return changes.Point{}, err
	}
	xmin, err := strconv.ParseUint(row.Xmin, 10, 64)
	if err != nil {
		return changes.Point{}, fmt.Errorf("the oldest running transaction: %w", err)
	}
	return changes.Point{Epoch: row.Epoch.String() + "-" + row.Cluster, Xmin: xmin}, nil
}

// HeadsSince implements changes.Store.
func (s *Store) HeadsSince(ctx context.Context, userID uuid.UUID, xmin uint64, reach []uuid.UUID) ([]chat.Head, error) {
	rows, err := s.q(ctx).HeadsSince(ctx, gen.HeadsSinceParams{UserID: userID, Since: strconv.FormatUint(xmin, 10), Reach: reach})
	if err != nil {
		return nil, err
	}
	out := make([]chat.Head, len(rows))
	for i, r := range rows {
		out[i] = chat.Head{
			ChannelID: r.ChannelID, Seq: r.Seq, LastMsgSeq: r.LastMsgSeq,
			LastBroadcastSeq: r.LastBroadcastSeq, LastMetaSeq: r.LastMetaSeq, ReadSeq: r.ReadSeq,
		}
	}
	return out, nil
}

// ThreadsSince implements changes.Store.
func (s *Store) ThreadsSince(ctx context.Context, userID uuid.UUID, xmin uint64, reach []uuid.UUID) ([]chat.ThreadHead, error) {
	rows, err := s.q(ctx).ThreadsSince(ctx, gen.ThreadsSinceParams{UserID: userID, Since: strconv.FormatUint(xmin, 10), Reach: reach})
	if err != nil {
		return nil, err
	}
	out := make([]chat.ThreadHead, len(rows))
	for i, r := range rows {
		out[i] = chat.ThreadHead{ChannelID: r.ChannelID, RootID: r.RootID, Seq: r.Seq}
	}
	return out, nil
}

// PersonalSince implements changes.Store.
func (s *Store) PersonalSince(ctx context.Context, userID uuid.UUID, xmin uint64, limit int) ([]changes.Personal, error) {
	rows, err := s.q(ctx).UserChangesSince(ctx, gen.UserChangesSinceParams{
		UserID: userID, Since: strconv.FormatUint(xmin, 10), MaxRows: safecast.IntToInt32(limit),
	})
	if err != nil {
		return nil, err
	}
	out := make([]changes.Personal, len(rows))
	for i, r := range rows {
		out[i] = changes.Personal{
			Kind: chat.EventType(r.Kind), ChannelID: maybe.Value(r.ChannelID), MessageID: maybe.Value(r.MessageID),
			ThreadRootID: maybe.Value(r.ThreadRootID),
		}
	}
	return out, nil
}

// pruneBatch is how many changes one statement of PruneChanges deletes,
// so none holds many rows however much is old.
const pruneBatch = 1000

// PruneChanges implements changes.Store, a batch per statement until none
// is left; it locks no head.
func (s *Store) PruneChanges(ctx context.Context, before time.Time) (int, error) {
	total := 0
	for {
		n, err := s.q(ctx).PruneChannelChanges(ctx, gen.PruneChannelChangesParams{CreatedAt: before, Batch: pruneBatch})
		total += int(n)
		if err != nil {
			return total, fmt.Errorf("prune the conversations' changes: %w", err)
		}
		if n < pruneBatch {
			break
		}
	}
	for {
		n, err := s.q(ctx).PruneUserChanges(ctx, gen.PruneUserChangesParams{CreatedAt: before, Batch: pruneBatch})
		total += int(n)
		if err != nil {
			return total, fmt.Errorf("prune people's changes: %w", err)
		}
		if n < pruneBatch {
			return total, nil
		}
	}
}

// LockMember implements chat.Store.
func (s *Store) LockMember(ctx context.Context, channelID, userID uuid.UUID) error {
	return s.q(ctx).LockMember(ctx, gen.LockMemberParams{ChannelID: channelID, UserID: userID})
}

// Positioning is an outbox whose messages on a conversation's own topic
// take the conversation's next position (ADR 0032), as chat's own events
// do: the modules and cores that tell a conversation through their own
// stores (a link preview, a record entry, a webhook, a retention rule, an
// MLS commit) write through it, so listChannelChanges lists their changes
// too and their realtime messages carry seq. The position is taken in the
// writer's transaction, which the context carries, and the conversation's
// head stays locked until that commits: a writer tells a conversation as
// the last thing of a short transaction, and one conversation per
// transaction, or the conversations in the order of their ids.
//
// It holds a writer to that order: a transaction that tells a
// conversation with a lower id after one with a higher, which it has not
// locked yet, is refused, as it
// could wait for a transaction that takes them in order, and that one for
// it.
//
// A message that carries a position already (chat's own), one on any
// other topic and one whose payload is no JSON object pass without one.
// Such a change moves nothing a list of conversations shows, so only who
// looks at the conversation hears of it: the headers by which chat's own
// changes say who else is told (changes.Headers) are chat's alone and are
// taken off every message that passes here, so no other writer can have
// the relay tell members or a thread's followers.
func Positioning(inner outbox.Inserter) outbox.Inserter { return positioning{inner} }

type positioning struct{ inner outbox.Inserter }

// Insert implements outbox.Inserter.
func (p positioning) Insert(ctx context.Context, entry outbox.Entry) error {
	var err error
	if entry.Headers, err = changes.WithoutTold(entry.Headers); err != nil {
		return err
	}
	channelID, ok := conversationOf(entry.RoutingKey)
	if !ok {
		return p.inner.Insert(ctx, entry)
	}
	var payload map[string]jsontext.Value
	if err = json.Unmarshal(entry.Payload, &payload); err != nil || payload == nil {
		return p.inner.Insert(ctx, entry)
	}
	if _, positioned := payload["seq"]; positioned {
		return p.inner.Insert(ctx, entry)
	}
	tx, ok := kitoutbox.TxFromContext(ctx)
	if !ok {
		return errors.New("chat/postgres: a change of a conversation is told in the transaction that makes it")
	}
	q := gen.New(tx)
	// The conversations this transaction took a turn in, the highest last.
	// One it took already is told again freely; a new one must come after
	// them.
	taken, err := q.TakenTurns(ctx)
	if err != nil {
		return fmt.Errorf("read the conversations told: %w", err)
	}
	if !strings.Contains(taken, channelID.String()) {
		if last := taken[max(len(taken)-36, 0):]; last > channelID.String() {
			return fmt.Errorf("chat/postgres: conversation %s is told after %s: a transaction tells conversations in the order of their ids", channelID, last)
		}
		if err := q.TakeTurn(ctx, taken+","+channelID.String()); err != nil {
			return fmt.Errorf("note the conversation: %w", err)
		}
	}
	head, err := q.AdvanceChannel(ctx, gen.AdvanceChannelParams{ChannelID: channelID, Steps: 1})
	if err != nil {
		return fmt.Errorf("advance the conversation: %w", err)
	}
	err = q.InsertChannelChange(ctx, gen.InsertChannelChangeParams{
		ChannelID: channelID, Seq: head.Seq, Kind: entry.MessageType,
		MessageID: idIn(payload, "messageId"), ThreadRootID: idIn(payload, "threadRootId"),
	})
	if err != nil {
		return fmt.Errorf("keep the change: %w", err)
	}
	payload["seq"] = jsontext.Value(fmt.Appendf(nil, "%d", head.Seq))
	if entry.Payload, err = json.Marshal(payload, json.Deterministic(true)); err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	return p.inner.Insert(ctx, entry)
}

// conversationOf is the conversation whose own topic key is.
func conversationOf(key string) (uuid.UUID, bool) {
	rest, ok := strings.CutPrefix(key, "channel:")
	if !ok {
		return uuid.UUID{}, false
	}
	id, err := uuid.Parse(rest)
	return id, err == nil && chat.ChannelTopic(id) == key
}

// idIn is the id a payload names under key, nil for none.
func idIn(payload map[string]jsontext.Value, key string) *uuid.UUID {
	var raw string
	if err := json.Unmarshal(payload[key], &raw); err != nil {
		return nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil
	}
	return &id
}

// MemberIDsOfChannel implements changes.Store.
func (s *Store) MemberIDsOfChannel(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).MemberIDsOfChannel(ctx, channelID)
}

// HeadTopicsOf implements changes.Store.
func (s *Store) HeadTopicsOf(ctx context.Context, userID uuid.UUID, reach []uuid.UUID, most int) ([]uuid.UUID, error) {
	return s.q(ctx).HeadTopicsOf(ctx, gen.HeadTopicsOfParams{UserID: userID, Reach: reach, Most: safecast.IntToInt32(most)})
}
