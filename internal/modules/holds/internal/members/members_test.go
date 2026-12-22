// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package members_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/holds"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/holdstest"
)

// A held channel's membership changes outlive the audit log's pruning:
// the sweep copies them first, the hold reads its copy, and a copy runs
// again without doubling. Released, the next sweep drops what no hold
// covers any more.
func TestTheMembershipHistoryOutlivesTheAuditLog(t *testing.T) {
	h := holdstest.NewHarness(t)
	clara, _ := h.Compliance()
	ada, _ := h.Person(identity.RoleMember, "Ada")
	_, bob := h.Person(identity.RoleMember, "Bob")
	deal := h.Channel(ada, "deal", chat.KindPrivate)
	if _, err := h.Channels.AddMember(ada, deal.ID, bob); err != nil {
		t.Fatal(err)
	}
	if err := h.Channels.RemoveMember(ada, deal.ID, bob); err != nil {
		t.Fatal(err)
	}
	hold, err := h.Holds.Create(clara, holds.Definition{Matter: "m", Channels: []uuid.UUID{deal.ID}}, "r")
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := h.Members.Keep(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	h.Log.Prune()
	history, err := h.Members.History(t.Context(), deal.ID)
	if err != nil || len(history) != 2 || history[0].UserID != bob || !history[0].Added || history[1].Added || history[0].By == (uuid.UUID{}) {
		t.Fatalf("after the audit log was pruned the hold keeps %+v, %v", history, err)
	}
	if _, err := h.Holds.Release(clara, hold.ID, "done"); err != nil {
		t.Fatal(err)
	}
	if dropped, err := h.Members.Keep(t.Context()); err != nil || dropped != 2 {
		t.Errorf("after the release the sweep dropped %d, %v", dropped, err)
	}
}

// A conversation is kept by the holds' one rule, as the export reads
// it: a channel a custodian wrote in is, also one they only joined, whose
// system message is theirs (docs/explanation/system-messages.md); one
// someone else wrote in is not.
func TestOnlyTheConversationsAHoldCoversAreKept(t *testing.T) {
	h := holdstest.NewHarness(t)
	clara, _ := h.Compliance()
	ada, adaID := h.Person(identity.RoleMember, "Ada")
	bob, _ := h.Person(identity.RoleMember, "Bob")
	wrote, joined := h.Channel(bob, "wrote", chat.KindPublic), h.Channel(bob, "joined", chat.KindPublic)
	quiet := h.Channel(bob, "quiet", chat.KindPublic)
	h.Post(bob, quiet.ID, "not ada's")
	for _, c := range []chat.ChannelView{wrote, joined} {
		if _, err := h.Channels.Join(ada, c.ID); err != nil {
			t.Fatal(err)
		}
	}
	h.Post(ada, wrote.ID, "held")
	if _, err := h.Holds.Create(clara, holds.Definition{Matter: "m", Custodians: []uuid.UUID{adaID}}, "r"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Members.Keep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.MemberStore.Changes(t.Context(), wrote.ID); len(got) != 1 || got[0].UserID != adaID {
		t.Errorf("the channel the custodian wrote in kept %+v", got)
	}
	if got, _ := h.MemberStore.Changes(t.Context(), joined.ID); len(got) != 1 || got[0].UserID != adaID {
		t.Errorf("the channel the custodian joined kept %+v", got)
	}
	if got, _ := h.MemberStore.Changes(t.Context(), quiet.ID); len(got) != 0 {
		t.Errorf("a channel the hold does not cover kept %+v", got)
	}
}
