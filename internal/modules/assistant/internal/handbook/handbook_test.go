// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package handbook

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"uuid"

	"github.com/data-insights-ai/aiyori/docs"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

var (
	ada   = uuid.NewV7() // a member
	admin = uuid.NewV7() // an admin
)

func handbook(t *testing.T) *Service {
	t.Helper()
	s, err := NewService(docs.Handbook)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func as(t *testing.T, p identity.Principal) context.Context {
	return identity.WithPrincipal(t.Context(), p)
}

func find(t *testing.T, s *Service, ctx context.Context, q Query) Result {
	t.Helper()
	r, err := s.Search(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// A question finds the section that answers it, with its link on the
// website. The handbook is English only: no page lies under a language's
// folder.
func TestAQuestionFindsTheSectionThatAnswersItWithItsLink(t *testing.T) {
	s := handbook(t)
	member := as(t, identity.Principal{UserID: ada, Role: identity.RoleMember})
	r := find(t, s, member, Query{Q: "translate a message"})
	if len(r.Sections) == 0 || len(r.Sections) > DefaultLimit {
		t.Fatalf("result %+v", r)
	}
	top := r.Sections[0]
	if top.Link != "/docs/how-to/use/assistants#translate-a-message" || top.Page != "Assistants" || top.Heading != "Translate a message" || top.Text == "" {
		t.Errorf("top section %+v", top)
	}
	for _, sec := range s.sections {
		if !strings.HasPrefix(sec.link, "/docs/how-to/") {
			t.Errorf("a section outside the English handbook: %s", sec.link)
		}
	}
}

// The administration pages are found only by a caller who acts as admin;
// an admin's key acts as admin only with the area's admin scope.
func TestOnlyAnAdminFindsTheAdministrationPages(t *testing.T) {
	s := handbook(t)
	question := Query{Q: "billing policy who pays AI keys monthly limit", Limit: MaxLimit}
	adminPage := func(r Result) bool {
		for _, sec := range r.Sections {
			if strings.Contains(sec.Link, "/administer/") {
				return true
			}
		}
		return false
	}
	callers := map[string]struct {
		p     identity.Principal
		finds bool
	}{
		"member":                        {identity.Principal{UserID: ada, Role: identity.RoleMember}, false},
		"guest":                         {identity.Principal{UserID: ada, Role: identity.RoleGuest}, false},
		"admin":                         {identity.Principal{UserID: admin, Role: identity.RoleAdmin, SessionID: uuid.NewV7()}, true},
		"admin's key without admin":     {adminKey(nil, identity.ScopeAssistantRead), false},
		"admin's key with admin-read":   {adminKey(nil, identity.ScopeAssistantRead, identity.ScopeAssistantAdminRead), true},
		"admin's key limited to a room": {adminKey([]uuid.UUID{uuid.NewV7()}, identity.ScopeAssistantRead, identity.ScopeAssistantAdminRead), false},
	}
	for name, c := range callers {
		if got := adminPage(find(t, s, as(t, c.p), question)); got != c.finds {
			t.Errorf("%s finds an administration page: %v", name, got)
		}
	}
}

func TestAQueryOutOfBoundsIsRefused(t *testing.T) {
	s := handbook(t)
	ctx := as(t, identity.Principal{UserID: ada, Role: identity.RoleMember})
	for _, q := range []Query{{Q: " "}, {Q: strings.Repeat("a", MaxQuery+1)}, {Q: "keys", Limit: MaxLimit + 1}, {Q: "keys", Limit: -1}} {
		if _, err := s.Search(ctx, q); !errors.Is(err, assistant.ErrInvalidInput) {
			t.Errorf("%+v: %v", q, err)
		}
	}
	if _, err := s.Search(t.Context(), Query{Q: "keys"}); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("without a caller: %v", err)
	}
}

// Links between handbook pages become paths on the website, a link out of
// it keeps its text; the anchors are those VitePress gives the headings.
func TestLinksBecomePathsOnTheWebsite(t *testing.T) {
	pages := fstest.MapFS{"how-to/use/write.md": {Data: []byte("# Write\n\nIntro [Reminder](later.md#set-a-reminder), " +
		"[Admin](../administer/set-up.md), [here](#groups), [ADR](../../adr/0022-x.md), [Ops](../../../deploy/OPERATIONS.md), [Web](https://example.org)\n\n" +
		"```\n## no heading\n```\n\n## Confirm the café's groups: 2 steps\n\nText\n")}}
	s, err := NewService(pages)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.sections) != 2 {
		t.Fatalf("sections %+v", s.sections)
	}
	intro, groups := s.sections[0], s.sections[1]
	want := "Intro [Reminder](/docs/how-to/use/later#set-a-reminder), [Admin](/docs/how-to/administer/set-up), [here](/docs/how-to/use/write#groups), " +
		"[ADR](/docs/adr/0022-x), Ops, [Web](https://example.org)\n\n```\n## no heading\n```"
	if intro.text != want || intro.page != "Write" || intro.link != "/docs/how-to/use/write" || intro.admin {
		t.Errorf("intro %+v", intro)
	}
	if groups.link != "/docs/how-to/use/write#confirm-the-cafe-s-groups-2-steps" || groups.heading != "Confirm the café's groups: 2 steps" {
		t.Errorf("section %+v", groups)
	}
	if anchor("1. Start") != "_1-start" {
		t.Errorf("anchor %q", anchor("1. Start"))
	}
}

// Every anchor the handbook links within itself names a section the
// search links to, so a link the assistant gives lands on its heading.
func TestTheHandbooksOwnAnchorsAreTheSearchsAnchors(t *testing.T) {
	s := handbook(t)
	links := map[string]bool{}
	for _, sec := range s.sections {
		links[sec.link] = true
	}
	inner := regexp.MustCompile(`\]\((/docs/how-to/(?:use|administer)/[^)#]+#[^)]+)\)`)
	checked := 0
	for _, sec := range s.sections {
		for _, m := range inner.FindAllStringSubmatch(sec.text, -1) {
			checked++
			if !links[m[1]] {
				t.Errorf("%s links %s, which no section has", sec.link, m[1])
			}
		}
	}
	if checked < 10 {
		t.Errorf("only %d anchors checked", checked)
	}
}

// adminKey is the admin's API key with scopes, limited to channels when
// there are any, calling an operation that needs assistant:read.
func adminKey(channels []uuid.UUID, scopes ...string) identity.Principal {
	p := identity.Principal{UserID: admin, Role: identity.RoleAdmin, KeyID: uuid.NewV7(), Scopes: scopes, Channels: channels}
	return p.ForOperation(identity.ScopeAssistantRead)
}
