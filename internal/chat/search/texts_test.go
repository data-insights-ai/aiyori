// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// kept is a module's source of texts that finds all it has, whatever is
// asked, and notes the channels it was asked for: the search itself must
// keep out what the caller does not read.
type kept struct {
	kind  search.TextKind
	hits  []search.TextHit
	asked []uuid.UUID
}

func (k *kept) Kind() search.TextKind { return k.kind }

func (k *kept) Scope() string {
	if k.kind == search.TextDocument {
		return identity.ScopeChannelDocumentsRead
	}
	return identity.ScopeMemoryRead
}

func (k *kept) FindTexts(_ context.Context, q search.TextQuery) ([]search.TextHit, error) {
	k.asked = q.ChannelIDs
	return k.hits, nil
}

// texts is a harness with a document and an entry in every channel.
type texts struct {
	*harness
	documents, entries *kept
}

func newTexts(t *testing.T) *texts {
	h := &texts{newHarness(t), &kept{kind: search.TextDocument}, &kept{kind: search.TextEntry}}
	h.service.SetTexts(func() []search.Texts { return []search.Texts{h.documents, h.entries} })
	return h
}

// document keeps a document as ctx whose message is in the channel.
func (h *texts) document(ctx context.Context, channelID uuid.UUID, text string) search.TextHit {
	h.T.Helper()
	m := h.Post(ctx, channelID, "Plan")
	d := search.TextHit{Kind: search.TextDocument, ID: uuid.NewV7(), ChannelID: channelID, MessageID: m.ID, Title: "Plan", Block: new(1), Text: text, At: h.Now}
	h.documents.hits = append(h.documents.hits, d)
	return d
}

func (h *texts) entry(channelID uuid.UUID, text string) search.TextHit {
	e := search.TextHit{Kind: search.TextEntry, ID: uuid.NewV7(), ChannelID: channelID, EntryKind: "decision", Text: text, At: h.Now}
	h.entries.hits = append(h.entries.hits, e)
	return e
}

// found are the ids of the texts a search finds, in their order.
func (h *texts) found(ctx context.Context, q string, order search.Order) []uuid.UUID {
	h.T.Helper()
	page, err := h.service.Search(ctx, q, order, "", 0)
	if err != nil {
		h.T.Fatal(err)
	}
	return textIDs(page)
}

func textIDs(page search.SearchPage) []uuid.UUID {
	out := make([]uuid.UUID, len(page.Texts))
	for i, x := range page.Texts {
		out[i] = x.ID
	}
	return out
}

func same(got []uuid.UUID, want ...uuid.UUID) bool {
	return len(got) == len(want) && !slices.ContainsFunc(want, func(id uuid.UUID) bool { return !slices.Contains(got, id) })
}

func TestTheSearchFindsTextsOnlyWhereTheCallerReads(t *testing.T) {
	h := newTexts(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	general, team := h.Channel(ada, "general", chat.KindPublic), h.Channel(ada, "team", chat.KindPrivate)
	plan, secret := h.document(ada, general.ID, "the launch is on Friday"), h.document(ada, team.ID, "a secret launch")
	decided, hidden := h.entry(general.ID, "Launch in May"), h.entry(team.ID, "Launch without press")

	if got := h.found(ada, "launch", search.Newest); !same(got, plan.ID, secret.ID, decided.ID, hidden.ID) {
		t.Errorf("ada finds %v", got)
	}
	if got := h.found(bob, "launch", search.Newest); !same(got, plan.ID, decided.ID) {
		t.Errorf("bob finds %v, want the public channel's", got)
	}
	if !same(h.documents.asked, general.ID) {
		t.Errorf("the source was asked for %v, want only what bob reads", h.documents.asked)
	}
	if got := h.found(ada, "in:#team launch", search.Newest); !same(got, secret.ID, hidden.ID) {
		t.Errorf("in:#team finds %v", got)
	}
	guest := identity.WithPrincipal(t.Context(), identity.Principal{UserID: bobID, Role: identity.RoleGuest})
	if got := h.found(guest, "launch", search.Newest); len(got) != 0 {
		t.Errorf("a guest in no channel finds %v", got)
	}
}

func TestAKeyFindsTextsByItsScopesAndChannels(t *testing.T) {
	h := newTexts(t)
	ada, adaID := h.Member()
	general, team := h.Channel(ada, "general", chat.KindPublic), h.Channel(ada, "team", chat.KindPrivate)
	plan, decided := h.document(ada, general.ID, "launch"), h.entry(general.ID, "launch")
	h.document(ada, team.ID, "launch")
	h.entry(team.ID, "launch")
	for _, c := range []struct {
		scopes []string
		want   []uuid.UUID
	}{
		{[]string{identity.ScopeChatRead}, nil},
		{[]string{identity.ScopeChatRead, identity.ScopeChannelDocumentsRead}, []uuid.UUID{plan.ID}},
		{[]string{identity.ScopeChatRead, identity.ScopeMemoryRead}, []uuid.UUID{decided.ID}},
	} {
		key := identity.Principal{UserID: adaID, Role: identity.RoleMember, KeyID: uuid.NewV7(), Scopes: c.scopes, Channels: []uuid.UUID{general.ID}}
		if got := h.found(identity.WithPrincipal(t.Context(), key), "launch", search.Newest); !same(got, c.want...) {
			t.Errorf("a key with %v finds %v, want %v", c.scopes, got, c.want)
		}
	}
}

func TestTextsOfADeletedMessageOrAnotherChannelStayOut(t *testing.T) {
	h := newTexts(t)
	ada, _ := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	gone := h.document(ada, general.ID, "launch")
	if err := h.Messages.Delete(ada, gone.MessageID); err != nil {
		t.Fatal(err)
	}
	h.entry(uuid.NewV7(), "launch")
	if got := h.found(ada, "launch", search.Newest); len(got) != 0 {
		t.Errorf("found %v", got)
	}
}

func TestFiltersOfMessagesAndLaterPagesHaveNoTexts(t *testing.T) {
	h := newTexts(t)
	ada, _ := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	plan := h.document(ada, general.ID, "launch")
	first := h.Post(ada, general.ID, "launch one")
	for _, q := range []string{"launch from:me", "launch has:file", "launch is:thread", "in:#general"} {
		if got := h.found(ada, q, search.Newest); len(got) != 0 {
			t.Errorf("%s finds %v", q, got)
		}
	}
	page, err := h.service.Search(ada, "launch", search.Newest, first.ID.String(), 0)
	if err != nil || len(page.Texts) != 0 {
		t.Errorf("a later page has texts %v, %v", textIDs(page), err)
	}
	page, err = h.service.Search(ada, "launch", search.Newest, "", 0)
	if err != nil || len(page.Texts) != 1 {
		t.Fatalf("texts %v, %v", textIDs(page), err)
	}
	want := []search.SnippetPart{{Text: "launch", Match: true}}
	if x := page.Texts[0]; x.ID != plan.ID || *x.Block != 1 || !slices.Equal(x.Snippet, want) || len(page.Channels) != 1 {
		t.Errorf("hit %+v in %v", x, page.Channels)
	}
}

func TestTextsComeInTheOrderAskedFor(t *testing.T) {
	h := newTexts(t)
	ada, _ := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	often := h.entry(general.ID, "launch after launch")
	h.Now = h.Now.Add(time.Hour)
	once := h.entry(general.ID, "launch")
	if got := h.found(ada, "launch", search.Newest); !slices.Equal(got, []uuid.UUID{once.ID, often.ID}) {
		t.Errorf("newest first: %v", got)
	}
	if got := h.found(ada, "launch", search.Relevance); !slices.Equal(got, []uuid.UUID{often.ID, once.ID}) {
		t.Errorf("best first: %v", got)
	}
}

// An agent that is no member of the direct conversation it is asked in
// finds documents only by a grant that takes them in, there none after the
// message that asked, and nothing of that conversation's record.
func TestAnInvokedAgentFindsTheTextsItsGrantReaches(t *testing.T) {
	h := newTexts(t)
	ada, _ := h.Member()
	eve, _ := h.Member()
	_, bobID := h.Member()
	general, own := h.Channel(ada, "general", chat.KindPublic), h.Channel(eve, "own", chat.KindPrivate)
	direct, err := h.Channels.OpenDirect(ada, []uuid.UUID{bobID})
	if err != nil {
		t.Fatal(err)
	}
	public, before := h.document(ada, general.ID, "launch"), h.document(ada, direct.ID, "launch")
	asked := h.Post(ada, direct.ID, "when is the launch?")
	h.document(ada, direct.ID, "launch")
	h.document(eve, own.ID, "launch")
	h.entry(direct.ID, "launch")
	decided := h.entry(general.ID, "launch")
	for _, c := range []struct {
		documents bool
		want      []uuid.UUID
	}{{false, []uuid.UUID{decided.ID}}, {true, []uuid.UUID{decided.ID, public.ID, before.ID}}} {
		agent := uuid.NewV7()
		h.Accounts[agent] = true
		h.Invocations.Opened(chat.Invocation{
			ID: uuid.NewV7(), AgentID: agent, ChannelID: direct.ID, MessageID: asked.ID, ReplyID: uuid.NewV7(),
			Grant: chat.Grant{Reach: chat.ReachConversation, Documents: c.documents},
		})
		run := identity.WithPrincipal(t.Context(), identity.Principal{UserID: agent, Role: identity.RoleMember})
		page, err := h.service.SearchWorkspace(run, search.WorkspaceQuery{Q: "when is the launch", Within: direct.ID})
		if err != nil || !same(textIDs(page), c.want...) {
			t.Errorf("documents granted %v: found %v, %v; want %v", c.documents, textIDs(page), err, c.want)
		}
	}
}

// An answer finds what everyone in its conversation reads, and no more than
// the scopes of the key that asked.
func TestAnAnswerFindsTheTextsItsWholeAudienceReads(t *testing.T) {
	h := newTexts(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	general, team, mine := h.Channel(ada, "general", chat.KindPublic), h.Channel(ada, "team", chat.KindPrivate), h.Channel(ada, "mine", chat.KindPrivate)
	if _, err := h.Channels.AddMember(ada, team.ID, bobID); err != nil {
		t.Fatal(err)
	}
	public, shared := h.document(ada, general.ID, "launch"), h.document(ada, team.ID, "launch")
	h.document(ada, mine.ID, "launch")
	ask := func(q search.WorkspaceQuery) []uuid.UUID {
		t.Helper()
		q.Q = "launch party"
		page, err := h.service.SearchWorkspace(bob, q)
		if err != nil {
			t.Fatal(err)
		}
		return textIDs(page)
	}
	if got := ask(search.WorkspaceQuery{Within: team.ID}); !same(got, public.ID, shared.ID) {
		t.Errorf("in team: %v", got)
	}
	if got := ask(search.WorkspaceQuery{Within: general.ID}); !same(got, public.ID) {
		t.Errorf("in public: %v, want the public channel's alone", got)
	}
	none := func(string) bool { return false }
	if got := ask(search.WorkspaceQuery{Within: team.ID, Allows: none}); len(got) != 0 {
		t.Errorf("for a key without the scopes: %v", got)
	}
}

// failing is a source that fails, or with late answers only when the search
// gave it up.
type failing struct {
	kept
	late bool
}

func (f *failing) FindTexts(ctx context.Context, _ search.TextQuery) ([]search.TextHit, error) {
	if f.late {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return nil, errors.New("the database is gone")
}

// A source that fails or is late is left out: the messages and the other
// sources' texts are found.
func TestASourceThatFailsOrIsLateIsLeftOut(t *testing.T) {
	for _, late := range []bool{false, true} {
		h := newTexts(t)
		s := search.New(h.Service, h.Store, search.WithTextsTimeout(50*time.Millisecond))
		s.SetTexts(func() []search.Texts {
			return []search.Texts{&failing{kept{kind: search.TextDocument}, late}, h.entries}
		})
		ada, _ := h.Member()
		general := h.Channel(ada, "general", chat.KindPublic)
		said, decided := h.Post(ada, general.ID, "launch"), h.entry(general.ID, "launch")
		page, err := s.Search(ada, "launch", search.Newest, "", 0)
		if err != nil || len(page.Items) != 1 || page.Items[0].ID != said.ID {
			t.Fatalf("late %v: %+v, %v", late, page, err)
		}
		if !same(textIDs(page), decided.ID) {
			t.Errorf("late %v: the other source's texts: %v", late, textIDs(page))
		}
	}
}
