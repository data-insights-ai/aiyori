// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package imports_test

import (
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/imports"
)

// rerunLines are a channel with a post that asks to be acknowledged, two
// reactions to it and bob's acknowledgement: export A of a gradual
// migration. rerunNewer is export B, taken later: a reaction and a post
// new at the source.
var (
	rerunLines = []string{
		`{"type":"version","version":1}`,
		`{"type":"team","team":{"name":"acme","display_name":"Acme","type":"O"}}`,
		`{"type":"channel","channel":{"team":"acme","name":"town-square","display_name":"Town Square","type":"O"}}`,
		`{"type":"user","user":{"username":"alice","email":"alice@example.org","teams":[{"name":"acme","channels":[{"name":"town-square",` +
			`"roles":"channel_user"}]}]}}`,
		`{"type":"user","user":{"username":"bob","email":"bob@example.org","teams":[{"name":"acme","channels":[{"name":"town-square","roles":"channel_user"}]}]}}`,
		`{"type":"post","post":{"team":"acme","channel":"town-square","user":"alice","message":"Read the plan","create_at":1700000000000,` +
			`"metadata":{"priority":{"priority":"important","requested_ack":true}},"reactions":[{"user":"alice","emoji_name":"+1",` +
			`"create_at":1700000001000},{"user":"bob","emoji_name":"+1","create_at":1700000002000}],"acknowledgements":[{"user":"bob",` +
			`"acknowledged_at":1700000003000}]}}`,
	}
	rerunNewer = []string{
		rerunLines[0], rerunLines[1], rerunLines[2], rerunLines[3], rerunLines[4],
		`{"type":"post","post":{"team":"acme","channel":"town-square","user":"alice","message":"Read the plan","create_at":1700000000000,` +
			`"metadata":{"priority":{"priority":"important","requested_ack":true}},"reactions":[{"user":"alice","emoji_name":"+1",` +
			`"create_at":1700000001000},{"user":"bob","emoji_name":"+1","create_at":1700000002000},{"user":"bob","emoji_name":"tada",` +
			`"create_at":1700000004000}],"acknowledgements":[{"user":"bob","acknowledged_at":1700000003000},{"user":"alice",` +
			`"acknowledged_at":1700000005000}]}}`,
		`{"type":"post","post":{"team":"acme","channel":"town-square","user":"bob","message":"Done","create_at":1700000100000}}`,
	}
)

func rerunZip(t *testing.T, lines []string) []byte {
	return zipOf(t, [2]string{"export.jsonl", strings.Join(lines, "\n") + "\n"})
}

// A run again, of the same export or a newer one, brings no reaction or
// acknowledgement back that a person withdrew here since, and brings what
// is new at the source.
func TestARunAgainLeavesWithdrawnReactionsAndAcknowledgementsWithdrawn(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	h.run(rerunZip(t, rerunLines), "acme")
	alice, bob := h.people.byEmail["alice@example.org"], h.people.byEmail["bob@example.org"]
	plan := h.messageNamed(alice, "Read the plan")
	if got := h.given(plan); !slices.Equal(got, sorted("ack "+bob.String(), "👍 "+alice.String(), "👍 "+bob.String())) {
		t.Fatalf("the first run gave %v", got)
	}
	// Alice takes her reaction back and bob his acknowledgement.
	if _, err := h.chatStore.DeleteReaction(t.Context(), plan, "👍", alice); err != nil {
		t.Fatal(err)
	}
	if _, err := h.chatStore.DeleteAcknowledgement(t.Context(), plan, bob); err != nil {
		t.Fatal(err)
	}
	again := h.run(rerunZip(t, rerunLines), "acme")
	if again.Counts.Reactions != 0 || len(h.given(plan)) != 1 {
		t.Errorf("the same export again: %+v, %v", again.Counts, h.given(plan))
	}
	newer := h.run(rerunZip(t, rerunNewer), "acme")
	want := sorted("ack "+alice.String(), "👍 "+bob.String(), "🎉 "+bob.String())
	if got := h.given(plan); !slices.Equal(got, want) {
		t.Errorf("after the newer export %v, want %v", got, want)
	}
	if newer.Counts.Messages != 1 || newer.Counts.Reactions != 1 || h.messageNamed(alice, "Done") == (uuid.UUID{}) {
		t.Errorf("the newer export: %+v", newer.Counts)
	}
}

// messageNamed is the id of the message of that text alice reads.
func (h *harness) messageNamed(alice uuid.UUID, text string) uuid.UUID {
	h.t.Helper()
	channels, err := h.parts.MyChannels(h.as(alice), uuid.UUID{}, 50, nil)
	if err != nil {
		h.t.Fatal(err)
	}
	for _, c := range channels.Items {
		page, err := h.parts.Messages(h.as(alice), c.ID, uuid.UUID{}, 50)
		if err != nil {
			h.t.Fatal(err)
		}
		if i := slices.IndexFunc(page.Items, func(m chat.MessageView) bool { return m.Markdown == text }); i >= 0 {
			return page.Items[i].ID
		}
	}
	return uuid.UUID{}
}

// given are a message's reactions ("emoji person") and acknowledgements
// ("ack person"), sorted.
func (h *harness) given(id uuid.UUID) []string {
	h.t.Helper()
	reactions, err := h.chatStore.ReactionsOf(h.t.Context(), []uuid.UUID{id})
	if err != nil {
		h.t.Fatal(err)
	}
	acks, err := h.chatStore.AcknowledgementsOf(h.t.Context(), []uuid.UUID{id})
	if err != nil {
		h.t.Fatal(err)
	}
	var out []string
	for _, r := range reactions[id] {
		out = append(out, r.Emoji+" "+r.UserID.String())
	}
	for _, a := range acks[id] {
		out = append(out, "ack "+a.UserID.String())
	}
	slices.Sort(out)
	return out
}

func sorted(s ...string) []string {
	slices.Sort(s)
	return s
}

// What an import gave goes with the message, deleted here (heard) or
// found gone by the retention sweep, and with the person; one message's
// records are written at once.
func TestWhatAnImportGaveGoesWithTheMessageAndThePerson(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	h.run(rerunZip(t, rerunNewer), "acme")
	alice, bob := h.people.byEmail["alice@example.org"], h.people.byEmail["bob@example.org"]
	plan := h.messageNamed(alice, "Read the plan")
	if had, _ := h.store.GivenTo(t.Context(), plan); len(had) != 5 || h.store.Writes() != 1 {
		t.Fatalf("given %v in %d writes, want 5 in one", had, h.store.Writes())
	}
	if err := h.service.EraseMember(t.Context(), bob); err != nil {
		t.Fatal(err)
	}
	if had, _ := h.store.GivenTo(t.Context(), plan); len(had) != 2 {
		t.Errorf("after bob's erasure: %v", had)
	}
	if err := h.service.ForgetMessage(t.Context(), plan); err != nil {
		t.Fatal(err)
	}
	if had, _ := h.store.GivenTo(t.Context(), plan); len(had) != 0 {
		t.Errorf("after the message was deleted: %v", had)
	}
	// The sweep: a message deleted without its event being heard yet.
	h.run(rerunZip(t, rerunNewer), "acme")
	if err := h.chatStore.MarkDeleted(t.Context(), plan, h.now); err != nil {
		t.Fatal(err)
	}
	if n, err := h.service.ForgetGone(t.Context()); err != nil || n != 1 {
		t.Errorf("the sweep forgot %d, %v", n, err)
	}
	if had, _ := h.store.GivenTo(t.Context(), plan); len(had) != 0 {
		t.Errorf("after the sweep: %v", had)
	}
}

// A run that stopped after chat stored a reaction and before it was
// recorded finds it on the run again: the reaction stays one, and is
// recorded then, so withdrawing it holds.
func TestARunAgainRecordsAReactionStoredBeforeAStop(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	h.run(rerunZip(t, rerunLines), "acme")
	alice := h.people.byEmail["alice@example.org"]
	plan := h.messageNamed(alice, "Read the plan")
	if err := h.store.ForgetGiven(t.Context(), []uuid.UUID{plan}); err != nil { // as if the run stopped before recording
		t.Fatal(err)
	}
	h.run(rerunZip(t, rerunLines), "acme")
	if got := h.given(plan); len(got) != 3 {
		t.Errorf("after the run again %v, want the three once", got)
	}
	if had, _ := h.store.GivenTo(t.Context(), plan); len(had) != 3 {
		t.Errorf("recorded %v", had)
	}
	if _, err := h.chatStore.DeleteReaction(t.Context(), plan, "👍", alice); err != nil {
		t.Fatal(err)
	}
	h.run(rerunZip(t, rerunLines), "acme")
	if got := h.given(plan); len(got) != 2 {
		t.Errorf("a withdrawn reaction came back: %v", got)
	}
}
