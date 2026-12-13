// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
)

// presenceCases are what a presence.Store holds of statuses and of whose
// presence a person sees.
var presenceCases = cases{
	{"a status is set, kept until it ends and deleted", statuses},
	{"a person sees who shares a conversation within the reach", sharing},
}

func statuses(t *testing.T, s Store) {
	ctx, ada, bob, eve := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	until := at(10)
	if err := s.SetStatus(ctx, presence.Status{UserID: ada, Emoji: "🌴", Text: "Away", Until: &until, UpdatedAt: at(1)}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetStatus(ctx, presence.Status{UserID: bob, Text: "Focus", UpdatedAt: at(1)}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetStatus(ctx, presence.Status{UserID: bob, Text: "Lunch", UpdatedAt: at(2)}); err != nil {
		t.Fatal(err)
	}
	got := must(s.StatusesOf(ctx, []uuid.UUID{ada, bob, eve}, at(5)))(t)
	if len(got) != 2 {
		t.Fatalf("statuses at minute 5: %+v", got)
	}
	for _, st := range got {
		if st.UserID == bob && st.Text != "Lunch" || st.UserID == ada && (st.Emoji != "🌴" || st.Until == nil || !st.Until.Equal(until)) {
			t.Errorf("status: %+v", st)
		}
	}
	if got := must(s.StatusesOf(ctx, []uuid.UUID{ada, bob}, at(10)))(t); len(got) != 1 || got[0].UserID != bob {
		t.Errorf("at minute 10 ada's has ended: %+v", got)
	}
	if set := must(s.SetStatusIfNone(ctx, presence.Status{UserID: bob, Text: "Meeting", UpdatedAt: at(11)}))(t); set {
		t.Error("set over bob's status")
	}
	if set := must(s.SetStatusIfNone(ctx, presence.Status{UserID: ada, Text: "Meeting", UpdatedAt: at(11)}))(t); !set {
		t.Error("not set over ada's ended status")
	}
	if set := must(s.SetStatusIfNone(ctx, presence.Status{UserID: eve, Text: "Meeting", UpdatedAt: at(11)}))(t); !set {
		t.Error("not set for eve without one")
	}
	if err := s.DeleteStatus(ctx, bob); err != nil {
		t.Fatal(err)
	}
	if got := must(s.StatusesOf(ctx, []uuid.UUID{ada, bob, eve}, at(12)))(t); !sameSet(statusUsers(got), []uuid.UUID{ada, eve}) {
		t.Errorf("after deleting bob's: %+v", got)
	}
}

func sharing(t *testing.T, s Store) {
	ctx, ada, bob, eve, stranger := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	c, other := channel(t, s, chat.KindPrivate, "team", ada, 1), channel(t, s, chat.KindPublic, "other", eve, 1)
	join(t, s, c.ID, bob, chat.RoleMember, 1)
	join(t, s, other.ID, ada, chat.RoleMember, 1)
	asked := []uuid.UUID{ada, bob, eve, stranger}
	if got := must(s.SharingWith(ctx, ada, asked, presence.Reach{}))(t); !sameSet(got, []uuid.UUID{ada, bob, eve}) {
		t.Errorf("whom ada sees: %v", got)
	}
	if got := must(s.SharingWith(ctx, ada, asked, presence.Reach{Limited: true, Channels: []uuid.UUID{other.ID}}))(t); !sameSet(got, []uuid.UUID{ada, eve}) {
		t.Errorf("whom ada sees within other: %v", got)
	}
	if got := must(s.SharingWith(ctx, ada, asked, presence.Reach{Limited: true}))(t); len(got) != 0 {
		t.Errorf("whom ada sees within no channel: %v", got)
	}
	if large := must(s.Large(ctx, c.ID))(t); large {
		t.Error("a channel of two is large")
	}
}

func statusUsers(sts []presence.Status) []uuid.UUID {
	out := make([]uuid.UUID, len(sts))
	for i, st := range sts {
		out[i] = st.UserID
	}
	return out
}
