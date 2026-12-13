// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtime

import (
	"context"
	"slices"
	"testing"

	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// holder is a person's connection and its topics, for endNonMembers.
type holder struct {
	follower
	user string
}

func (h *holder) UserID() string { return h.user }

// A conversation made private: each replica ends the head of the
// connections whose person is no member; should chat not answer, it ends
// every one, members' included, as the token refresh brings members'
// back.
func TestAConversationMadePrivateEndsTheHeadOfNonMembers(t *testing.T) {
	t.Parallel()
	topic := chat.HeadTopic(uuid.NewV7())
	member, outsider := uuid.NewV7(), uuid.NewV7()
	holders := func() (*holder, *holder, *holder) {
		at := func(user uuid.UUID, topics ...string) *holder {
			return &holder{follower{topics: topics}, user.String()}
		}
		return at(member, topic), at(outsider, "user:x", topic), at(uuid.NewV7(), "user:y")
	}
	holds := func(h *holder) bool { return slices.Contains(h.topics, topic) }

	m, o, other := holders()
	endNonMembers([]*holder{m, o, other}, topic, func(users []uuid.UUID) ([]uuid.UUID, error) {
		if len(users) != 2 {
			t.Errorf("chat was asked of %v, want the two who hold the head", users)
		}
		return []uuid.UUID{member}, nil
	})
	if !holds(m) || holds(o) || !slices.Equal(o.topics, []string{"user:x"}) || !slices.Equal(other.topics, []string{"user:y"}) {
		t.Errorf("member %v, outsider %v, other %v", m.topics, o.topics, other.topics)
	}

	// Chat does not answer: the member's head ends as well.
	m, o, _ = holders()
	endNonMembers([]*holder{m, o}, topic, func([]uuid.UUID) ([]uuid.UUID, error) {
		return nil, context.DeadlineExceeded
	})
	if holds(m) || holds(o) {
		t.Errorf("without an answer: member %v, outsider %v", m.topics, o.topics)
	}

	// Nobody here holds the head: chat is not asked.
	_, _, other = holders()
	endNonMembers([]*holder{other}, topic, func([]uuid.UUID) ([]uuid.UUID, error) {
		t.Error("membership was read for no holder")
		return nil, nil
	})
}
