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
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// searchHarness is a harness whose service resolves from: by names.
func searchHarness(t *testing.T) (*harness, chattest.Names) {
	names := chattest.Names{}
	h := newHarness(t, search.WithNames(names))
	return h, names
}

func (h *harness) search(ctx context.Context, q string) search.SearchPage {
	h.T.Helper()
	page, err := h.service.Search(ctx, q, search.Relevance, "", 0)
	if err != nil {
		h.T.Fatalf("search %q: %v", q, err)
	}
	return page
}

func idsOf(page search.SearchPage) []uuid.UUID {
	out := make([]uuid.UUID, len(page.Items))
	for i, r := range page.Items {
		out[i] = r.ID
	}
	return out
}

func TestSearchFindsWordsAsPrefixesIgnoringCaseAndAccents(t *testing.T) {
	h, _ := searchHarness(t)
	ada, _ := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	deploy := h.Post(ada, general.ID, "The **Deployment** of v0.4 went fine; deploying again tomorrow.")
	german := h.Post(ada, general.ID, "Die Überprüfung der Straße ist fertig.")
	h.Post(ada, general.ID, "Nothing to see here.")

	if got := idsOf(h.search(ada, "deploy")); !slices.Equal(got, []uuid.UUID{deploy.ID}) {
		t.Errorf("deploy: %v", got)
	}
	if got := idsOf(h.search(ada, "uberprufung STRASSE")); !slices.Equal(got, []uuid.UUID{german.ID}) {
		t.Errorf("folded German: %v", got)
	}
	if got := idsOf(h.search(ada, "deploy strasse")); len(got) != 0 {
		t.Errorf("every word must match: %v", got)
	}

	page := h.search(ada, "deploy")
	want := []search.SnippetPart{
		{Text: "The "}, {Text: "Deployment", Match: true}, {Text: " of v0.4 went fine; "}, {Text: "deploying", Match: true}, {Text: " again tomorrow."},
	}
	if got := page.Items[0].Snippet; !slices.Equal(got, want) {
		t.Errorf("snippet: %+v", got)
	}
	if page.Items[0].Markdown != deploy.Markdown || len(page.Channels) != 1 || page.Channels[0].ID != general.ID || page.Channels[0].Role != chat.RoleOwner {
		t.Errorf("result: %+v, channels %+v", page.Items[0], page.Channels)
	}
}

func TestSearchNeverShowsAPrivateChannelToANonMemberAdminsIncluded(t *testing.T) {
	h, _ := searchHarness(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	admin, _ := h.Person(identity.RoleAdmin)
	secret := h.Channel(ada, "secret", chat.KindPrivate)
	m := h.Post(ada, secret.ID, "the launch date is secret")
	vault := h.Channel(ada, "vault", chat.KindPublic)
	h.Post(ada, vault.ID, "the launch code is ciphertext")
	h.Store.SetEncrypted(vault.ID)

	for name, ctx := range map[string]context.Context{"member": bob, "admin": admin} {
		for _, q := range []string{"launch", "in:#secret", "in:" + secret.ID.String(), "launch in:#secret is:thread", "from:me launch"} {
			if page := h.search(ctx, q); len(page.Items) != 0 || len(page.Channels) != 0 {
				t.Errorf("%s searching %q got %+v", name, q, page)
			}
		}
	}
	if got := idsOf(h.search(ada, "launch")); !slices.Equal(got, []uuid.UUID{m.ID}) {
		t.Errorf("the member, without the encrypted channel: %v", got)
	}
	if _, err := h.Channels.AddMember(ada, secret.ID, bobID); err != nil {
		t.Fatal(err)
	}
	if got := idsOf(h.search(bob, "launch")); !slices.Equal(got, []uuid.UUID{m.ID}) {
		t.Errorf("bob after being added: %v", got)
	}
}

func TestSearchFilters(t *testing.T) {
	h, names := searchHarness(t)
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	names[adaID], names[bobID] = "Ada Lovelace", "Bob Builder"
	general := h.Channel(ada, "general", chat.KindPublic)
	random := h.Channel(bob, "random", chat.KindPublic)
	if _, err := h.Channels.Join(bob, general.ID); err != nil {
		t.Fatal(err)
	}
	h.Now = time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	early := h.Post(ada, general.ID, "plan one")
	h.Now = time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	root := h.Post(bob, general.ID, "plan two")
	reply := h.Reply(ada, root, "plan three", false)
	other := h.Post(bob, random.ID, "plan four")
	file := h.Upload(ada, general.ID, "plan.txt", "x")
	withFile, err := h.Messages.Post(ada, general.ID, chat.NewMessage{AttachmentIDs: []uuid.UUID{file.ID}})
	if err != nil {
		t.Fatal(err)
	}

	for q, want := range map[string][]uuid.UUID{
		"plan in:#random":                  {other.ID},
		"plan in:#random in:#general":      {other.ID, reply.ID, root.ID, early.ID},
		"plan from:@bob":                   {other.ID, root.ID},
		`plan from:"ada love"`:             {reply.ID, early.ID},
		"plan from:@nobody":                {},
		"plan from:@nobody from:@bob":      {other.ID, root.ID},
		"plan in:#nosuch":                  {},
		"plan in:#nosuch in:#random":       {other.ID},
		"plan from:me":                     {reply.ID, early.ID},
		"plan before:2026-11-05":           {early.ID},
		"plan after:2026-11-02":            {other.ID, reply.ID, root.ID},
		"plan on:2026-11-02":               {early.ID},
		"is:thread":                        {reply.ID, root.ID},
		"has:file":                         {withFile.ID},
		"from:@bob after:2026-11-04":       {other.ID, root.ID},
		"plan in:#general on:2026-11-05 x": {},
	} {
		if got := idsOf(h.search(ada, q)); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", q, got, want)
		}
	}
}

func TestSearchSortsAndPages(t *testing.T) {
	h, _ := searchHarness(t)
	ada, _ := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	once := h.Post(ada, general.ID, "a release")
	twice := h.Post(ada, general.ID, "release after release")
	newer := h.Post(ada, general.ID, "another release")

	for order, want := range map[search.Order][]uuid.UUID{
		"":               {newer.ID, twice.ID, once.ID},
		search.Newest:    {newer.ID, twice.ID, once.ID},
		search.Relevance: {twice.ID, newer.ID, once.ID},
	} {
		if got := h.pages(ada, order); !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", order, got, want)
		}
	}
	first, err := h.service.Search(ada, "release", search.Relevance, "", 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		order  search.Order
		cursor string
	}{
		{search.Newest, "not-a-cursor"},
		{search.Relevance, "not-a-cursor"},
		{search.Newest, first.Next},
		{search.Relevance, newer.ID.String()},
		{"oldest", ""},
	} {
		if _, err := h.service.Search(ada, "release", c.order, c.cursor, 1); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%s %q: %v", c.order, c.cursor, err)
		}
	}
}

// pages searches "release" in this order a hit per page, following the cursor.
func (h *harness) pages(ctx context.Context, order search.Order) []uuid.UUID {
	t := h.T
	t.Helper()
	var got []uuid.UUID
	cursor := ""
	for range 4 {
		page, err := h.service.Search(ctx, "release", order, cursor, 1)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, idsOf(page)...)
		if cursor = page.Next; cursor == "" {
			break
		}
	}
	return got
}

func TestSearchLeavesOutDeletedAndEditedAwayText(t *testing.T) {
	h, _ := searchHarness(t)
	ada, _ := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	gone := h.Post(ada, general.ID, "typo here")
	edited := h.Post(ada, general.ID, "typo there")
	if err := h.Messages.Delete(ada, gone.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Messages.Edit(ada, edited.ID, new("fixed there")); err != nil {
		t.Fatal(err)
	}
	if got := idsOf(h.search(ada, "typo")); len(got) != 0 {
		t.Errorf("typo: %v", got)
	}
	if got := idsOf(h.search(ada, "fixed")); !slices.Equal(got, []uuid.UUID{edited.ID}) {
		t.Errorf("fixed: %v", got)
	}
}

func TestSearchNeedsACaller(t *testing.T) {
	h, _ := searchHarness(t)
	if _, err := h.service.Search(t.Context(), "x", search.Newest, "", 0); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("anonymous: %v", err)
	}
}

// A webhook's cards are searched as its text is and show in the snippet,
// until the message is deleted.
func TestSearchFindsAMessageByItsCards(t *testing.T) {
	h, _ := searchHarness(t)
	ada, _ := h.Person(identity.RoleMember)
	c := h.Channel(ada, "deploys", chat.KindPublic)
	card := rich.Card{Title: "Pipeline green", Fields: []rich.CardField{{Title: "Branch", Value: "main"}}}
	m, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Cards: []rich.Card{card}})
	if err != nil {
		t.Fatal(err)
	}
	got := h.search(ada, "pipeline")
	if !slices.Equal(idsOf(got), []uuid.UUID{m.ID}) || len(got.Items[0].Snippet) == 0 {
		t.Errorf("search %+v", got)
	}
	if err := h.Messages.Delete(ada, m.ID); err != nil {
		t.Fatal(err)
	}
	if got := h.search(ada, "pipeline"); len(got.Items) != 0 {
		t.Errorf("a deleted message's cards are found: %+v", got)
	}
}
