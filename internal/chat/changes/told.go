// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changes

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// The outbox headers of a change of a conversation that someone who does
// not look at it is told of (ADR 0032). The change itself goes to the
// conversation's topic; the relay reads these and tells the rest on their
// own topics.
const (
	// headerAdvance is the conversation's head after a change that moved
	// what a list of conversations shows of it, for its members.
	headerAdvance = "advance"
	// headerThread is the thread a change can be unread in, for the
	// members who follow it.
	headerThread = "thread"
)

// Told is who beyond a conversation's own topic hears of a change of it.
type Told struct {
	// Members says the conversation's members hear how its head stands now
	// (Advance): what a list shows of it changed.
	Members bool
	Advance chat.Advance
	// Thread is the thread whose followers hear it got news; zero for none.
	Thread uuid.UUID
}

// Headers are the outbox headers that say who is told of e, whose
// conversation stands at head after it; nil when nobody is.
func Headers(e chat.Event, head chat.Advance) map[string]string {
	out := map[string]string{}
	if e.ListChanged() {
		large := "0"
		if head.Large {
			large = "1"
		}
		var since int64
		if !head.LargeSince.IsZero() {
			since = head.LargeSince.Unix()
		}
		out[headerAdvance] = strings.Join([]string{
			strconv.FormatInt(head.Seq, 10), strconv.FormatInt(head.LastMsgSeq, 10),
			strconv.FormatInt(head.LastBroadcastSeq, 10), strconv.FormatInt(head.LastMetaSeq, 10),
			large, strconv.FormatInt(since, 10),
		}, ".")
	}
	if e.ThreadNews && e.ThreadRootID != (uuid.UUID{}) {
		out[headerThread] = e.ThreadRootID.String()
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ParseHeaders reads who is told from an outbox entry's headers; the zero
// Told for an entry without them.
func ParseHeaders(headers map[string]string) (Told, error) {
	var told Told
	if raw, ok := headers[headerAdvance]; ok {
		// Four positions, whether the conversation is large and since when.
		parts := strings.Split(raw, ".")
		if len(parts) != 6 {
			return Told{}, fmt.Errorf("changes: advance header %q", raw)
		}
		var n [6]int64
		for i, p := range parts {
			v, err := strconv.ParseInt(p, 10, 64)
			if err != nil {
				return Told{}, fmt.Errorf("changes: advance header %q: %w", raw, err)
			}
			n[i] = v
		}
		told.Members, told.Advance = true, chat.Advance{Seq: n[0], LastMsgSeq: n[1], LastBroadcastSeq: n[2], LastMetaSeq: n[3], Large: n[4] == 1}
		if n[5] != 0 {
			told.Advance.LargeSince = time.Unix(n[5], 0)
		}
	}
	if raw, ok := headers[headerThread]; ok {
		id, err := uuid.Parse(raw)
		if err != nil {
			return Told{}, fmt.Errorf("changes: thread header %q: %w", raw, err)
		}
		told.Thread = id
	}
	return told, nil
}

// AdvancedPayload is ChannelAdvanced as a member's browser receives it:
// the conversation and its positions.
func AdvancedPayload(channelID uuid.UUID, head chat.Advance) []byte {
	return fmt.Appendf(nil, `{"channelId":%q,"lastBroadcastSeq":%d,"lastMetaSeq":%d,"lastMsgSeq":%d,"seq":%d,"type":%q}`,
		channelID.String(), head.LastBroadcastSeq, head.LastMetaSeq, head.LastMsgSeq, head.Seq, string(chat.ChannelAdvanced))
}

// ThreadAdvancedPayload is ThreadAdvanced as a follower's browser
// receives it: the conversation and the thread.
func ThreadAdvancedPayload(channelID, rootID uuid.UUID) []byte {
	return fmt.Appendf(nil, `{"channelId":%q,"threadRootId":%q,"type":%q}`, channelID.String(), rootID.String(), string(chat.ThreadAdvanced))
}

// Members lists who is told how a conversation stands (ChannelAdvanced):
// its members now, so a person removed before the telling hears nothing.
// Their ids alone are read. It checks no caller; the relay asks it.
func (s *Service) Members(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
	return s.store.MemberIDsOfChannel(ctx, channelID)
}

// MembersIfSmall lists who is told in person that a proposal in a
// conversation came or went (waiting.EventChanged): its members now, and
// nobody of a large one (chat.LargeFrom), where each would refetch at
// once; they read the list anew when they open it. It checks no caller;
// the relay asks it.
func (s *Service) MembersIfSmall(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
	large, err := s.store.Large(ctx, channelID)
	if err != nil || large {
		return nil, err
	}
	return s.store.MemberIDsOfChannel(ctx, channelID)
}

// Followers lists who is told that a thread of a conversation got news
// (ThreadAdvanced): those who follow it and are members of the
// conversation now; nobody when the thread is not one of that
// conversation, whatever the change's headers say. It checks no caller;
// the relay asks it.
func (s *Service) Followers(ctx context.Context, channelID, rootID uuid.UUID) ([]uuid.UUID, error) {
	root, err := s.store.MessageByID(ctx, rootID)
	if errors.Is(err, chat.ErrNotFound) || err == nil && (root.ChannelID != channelID || root.Reply()) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.store.ThreadParticipants(ctx, rootID)
}

// WithoutTold is an outbox entry's headers without those that say who is
// told (Headers): chat's own store writes them, and what any other writer
// hands the outbox loses them, so only chat decides whom the relay tells.
func WithoutTold(headers []byte) ([]byte, error) {
	if len(headers) == 0 {
		return headers, nil
	}
	var all map[string]string
	if err := json.Unmarshal(headers, &all); err != nil {
		return nil, fmt.Errorf("changes: outbox headers: %w", err)
	}
	if _, advance := all[headerAdvance]; !advance {
		if _, thread := all[headerThread]; !thread {
			return headers, nil
		}
	}
	delete(all, headerAdvance)
	delete(all, headerThread)
	if len(all) == 0 {
		return nil, nil
	}
	return json.Marshal(all, json.Deterministic(true))
}

// MaxHeadTopics is how many head topics a connection follows: a person in
// more large conversations hears of the rest, those read longest ago,
// from Sync.
const MaxHeadTopics = 1000

// HeadTopics lists the conversations whose head topic a connection of
// userID follows: the person's large ones, those read most recently
// first, MaxHeadTopics at most; for a key limited to channels (reach not
// nil) those of its channels the person is in, whatever their size, as it
// has no topic of its own to hear of them on. It checks no caller; the
// realtime connection asks it as it opens and at each token refresh.
func (s *Service) HeadTopics(ctx context.Context, userID uuid.UUID, reach []uuid.UUID) ([]uuid.UUID, error) {
	return s.store.HeadTopicsOf(ctx, userID, reach, MaxHeadTopics)
}
