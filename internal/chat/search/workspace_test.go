// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search_test

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

const testModel = "fake/embed"

// embedAll gives every queued message the vector of its text, as the work
// role does: one component per known word.
func (h *harness) embedAll() {
	h.T.Helper()
	queued, err := h.service.QueuedEmbeddings(h.T.Context(), nil, 100)
	if err != nil {
		h.T.Fatal(err)
	}
	es := make([]search.Embedding, 0, len(queued))
	for _, q := range queued {
		m, err := h.Store.MessageByID(h.T.Context(), q.MessageID)
		if err != nil {
			h.T.Fatal(err)
		}
		es = append(es, search.Embedding{Queued: q, Model: testModel, Vector: vectorOf(h.textOf(m.ID))})
	}
	if err := h.service.SaveEmbeddings(h.T.Context(), es, testModel); err != nil {
		h.T.Fatal(err)
	}
}

func (h *harness) textOf(id uuid.UUID) string {
	versions, err := h.Store.VersionsOfMessage(h.T.Context(), id)
	if err != nil || len(versions) == 0 {
		return ""
	}
	return versions[len(versions)-1].Markdown
}

// vectorOf is a vector by meaning for tests: words of a topic share an
// axis, so "holiday" is near "vacation" without sharing a word.
func vectorOf(text string) []float32 {
	topics := [][]string{{"vacation", "holiday", "leave"}, {"invoice", "billing", "payment"}, {"launch", "release"}}
	v := make([]float32, len(topics)+1)
	v[len(topics)] = 0.01
	for i, words := range topics {
		for _, w := range words {
			if search.MatchCount(text, []string{w}) > 0 {
				v[i]++
			}
		}
	}
	return v
}

func (h *harness) ask(ctx context.Context, q string, within uuid.UUID) []uuid.UUID {
	h.T.Helper()
	page, err := h.service.SearchWorkspace(ctx, search.WorkspaceQuery{Q: q, Vector: vectorOf(q), Model: testModel, Within: within})
	if err != nil {
		h.T.Fatalf("search %q: %v", q, err)
	}
	return idsOf(page)
}

func TestWorkspaceSearchFindsByMeaningOnlyWhatTheAskerReads(t *testing.T) {
	h, _ := searchHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	admin, _ := h.Person(identity.RoleAdmin)
	general := h.Channel(ada, "general", chat.KindPublic)
	secret := h.Channel(ada, "secret", chat.KindPrivate)
	public := h.Post(ada, general.ID, "My vacation starts Monday.")
	private := h.Post(ada, secret.ID, "The holiday plan for the board.")
	h.Post(ada, general.ID, "Invoices go out on Friday.")
	h.embedAll()

	if got := h.ask(bob, "when is the leave", uuid.UUID{}); len(got) == 0 || got[0] != public.ID || slices.Contains(got, private.ID) {
		t.Errorf("bob, not in #secret, found %v, want the public message first and never the private one", got)
	}
	if got := h.ask(admin, "holiday", uuid.UUID{}); slices.Contains(got, private.ID) {
		t.Errorf("being admin opens no private channel: %v", got)
	}
	got := h.ask(ada, "holiday", uuid.UUID{})
	if len(got) == 0 || got[0] != private.ID {
		t.Errorf("ada, found by words and meaning first: %v", got)
	}
	if ids, err := h.service.Citable(bob, uuid.UUID{}, []uuid.UUID{public.ID, private.ID}); err != nil || !slices.Equal(ids, []uuid.UUID{public.ID}) {
		t.Errorf("bob may cite %v (%v), want the public message alone", ids, err)
	}
}

func TestWorkspaceSearchWithinAConversationReadsWhatEveryPersonInItReads(t *testing.T) {
	h, _ := searchHarness(t)
	ada, _ := h.Member()
	_, bobID := h.Member()
	secret := h.Channel(ada, "secret", chat.KindPrivate)
	team := h.Channel(ada, "team", chat.KindPrivate)
	general := h.Channel(ada, "general", chat.KindPublic)
	hidden := h.Post(ada, secret.ID, "launch on Tuesday")
	public := h.Post(ada, general.ID, "release notes are ready")
	h.embedAll()
	if _, err := h.Channels.AddMember(ada, team.ID, bobID); err != nil {
		t.Fatal(err)
	}

	if got := h.ask(ada, "launch", team.ID); !slices.Equal(got, []uuid.UUID{public.ID}) {
		t.Errorf("in #team, which bob is in, found %v, want only the public message", got)
	}
	if ids, _ := h.service.Citable(ada, team.ID, []uuid.UUID{hidden.ID, public.ID}); !slices.Equal(ids, []uuid.UUID{public.ID}) {
		t.Errorf("citable in #team: %v", ids)
	}
	if got := h.ask(ada, "launch", secret.ID); !slices.Contains(got, hidden.ID) {
		t.Errorf("in #secret itself: %v", got)
	}
}

func TestWorkspaceSearchForgetsDeletedAndEditedTexts(t *testing.T) {
	h, _ := searchHarness(t)
	ada, _ := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	gone := h.Post(ada, general.ID, "holiday in August")
	edited := h.Post(ada, general.ID, "vacation in July")
	h.embedAll()
	if h.Store.Embedded(edited.ID) != testModel {
		t.Fatal("the message was not embedded")
	}

	if err := h.Messages.Delete(ada, gone.ID); err != nil {
		t.Fatal(err)
	}
	text := "the invoice is paid"
	if _, err := h.Messages.Edit(ada, edited.ID, &text); err != nil {
		t.Fatal(err)
	}
	if h.Store.Embedded(gone.ID) != "" || h.Store.Embedded(edited.ID) != "" {
		t.Error("a deleted or edited message kept its vector")
	}
	if got := h.ask(ada, "holiday", uuid.UUID{}); len(got) != 0 {
		t.Errorf("found %v by a text that is gone", got)
	}
	h.embedAll()
	if got := h.ask(ada, "billing", uuid.UUID{}); !slices.Equal(got, []uuid.UUID{edited.ID}) {
		t.Errorf("the new text by meaning: %v", got)
	}
}

func TestEncryptedChannelsAreNeverEmbedded(t *testing.T) {
	h, _ := searchHarness(t)
	ada, _ := h.Member()
	vault := h.Channel(ada, "vault", chat.KindPublic)
	m := h.Post(ada, vault.ID, "vacation ciphertext")
	h.Store.SetEncrypted(vault.ID)

	queued, err := h.service.QueuedEmbeddings(t.Context(), nil, 10)
	if err != nil || len(queued) != 0 {
		t.Errorf("queued %v (%v), want none", queued, err)
	}
	forced := search.Embedding{
		Queued: search.Queued{MessageID: m.ID, ChannelID: vault.ID, AuthorID: m.AuthorID, Version: 1}, Model: testModel, Vector: vectorOf("vacation"),
	}
	if err := h.service.SaveEmbeddings(t.Context(), []search.Embedding{forced}, testModel); err != nil {
		t.Fatal(err)
	}
	if h.Store.Embedded(m.ID) != "" {
		t.Error("the store kept a vector of an encrypted channel")
	}
	if got := h.ask(ada, "vacation", uuid.UUID{}); len(got) != 0 {
		t.Errorf("found %v in an encrypted channel", got)
	}
}

func TestWorkspaceSearchUsesOnlyTheCurrentModel(t *testing.T) {
	h, _ := searchHarness(t)
	ada, _ := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	m := h.Post(ada, general.ID, "vacation in July")
	h.embedAll()

	page, err := h.service.SearchWorkspace(ada, search.WorkspaceQuery{Q: "holiday", Vector: vectorOf("holiday"), Model: "other/model"})
	if err != nil || len(page.Items) != 0 {
		t.Errorf("a vector of another model matched: %v (%v)", idsOf(page), err)
	}
	if err := h.service.ResetEmbeddings(t.Context()); err != nil {
		t.Fatal(err)
	}
	if h.Store.Embedded(m.ID) != "" {
		t.Error("a reset kept the vector")
	}
}

func TestWorkspaceSearchByAKeyLimitedToChannelsCitesOnlyThose(t *testing.T) {
	h, _ := searchHarness(t)
	ada, _ := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	other := h.Channel(ada, "other", chat.KindPublic)
	in := h.Post(ada, general.ID, "vacation in July")
	out := h.Post(ada, other.ID, "vacation in June")
	h.embedAll()
	key := chattest.LimitedKey(ada, general.ID)

	if got := h.ask(key, "vacation", uuid.UUID{}); !slices.Equal(got, []uuid.UUID{in.ID}) {
		t.Errorf("the limited key found %v", got)
	}
	if ids, _ := h.service.Citable(key, uuid.UUID{}, []uuid.UUID{in.ID, out.ID}); !slices.Equal(ids, []uuid.UUID{in.ID}) {
		t.Errorf("the limited key may cite %v", ids)
	}
}

// Anyone may read an answer in a public channel, members or not, so it
// finds and cites public channels alone, even when every member of the
// public channel reads the private one.
func TestAnAnswerInAPublicChannelNeverFindsAPrivateChannel(t *testing.T) {
	h, _ := searchHarness(t)
	ada, _ := h.Member()
	_, bobID := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	secret := h.Channel(ada, "secret", chat.KindPrivate)
	for _, c := range []uuid.UUID{general.ID, secret.ID} {
		if _, err := h.Channels.AddMember(ada, c, bobID); err != nil {
			t.Fatal(err)
		}
	}
	hidden := h.Post(ada, secret.ID, "launch on Tuesday")
	public := h.Post(ada, general.ID, "release notes are ready")
	h.embedAll()

	if got := h.ask(ada, "launch", general.ID); slices.Contains(got, hidden.ID) || !slices.Contains(got, public.ID) {
		t.Errorf("in public #general found %v", got)
	}
	if ids, _ := h.service.Citable(ada, general.ID, []uuid.UUID{hidden.ID, public.ID}); !slices.Equal(ids, []uuid.UUID{public.ID}) {
		t.Errorf("citable in public #general: %v", ids)
	}
	if got := h.ask(ada, "launch", secret.ID); !slices.Contains(got, hidden.ID) {
		t.Errorf("in #secret, whose members read it, found %v", got)
	}
}

// A vector of a model that is no longer the organization's is refused,
// and its message stays queued for the current one.
func TestAVectorOfAnOldModelIsRefused(t *testing.T) {
	h, _ := searchHarness(t)
	ada, _ := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	m := h.Post(ada, general.ID, "vacation in July")
	queued, err := h.service.QueuedEmbeddings(t.Context(), nil, 10)
	if err != nil || len(queued) != 1 {
		t.Fatalf("queued %v, %v", queued, err)
	}
	old := search.Embedding{Queued: queued[0], Model: "old/model", Vector: vectorOf("vacation")}
	if err := h.service.SaveEmbeddings(t.Context(), []search.Embedding{old}, testModel); err != nil {
		t.Fatal(err)
	}
	if h.Store.Embedded(m.ID) != "" {
		t.Error("a vector of an old model was kept")
	}
	if again, _ := h.service.QueuedEmbeddings(t.Context(), nil, 10); len(again) != 1 {
		t.Errorf("the message left the queue: %v", again)
	}
}
