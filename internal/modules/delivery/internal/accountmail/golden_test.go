// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package accountmail_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/accountmail"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/letter"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/letter/lettertest"
)

// mails are every mail about an account, as each is written: the link
// mails and each notice with the args it takes.
func mails() map[string]func(brand delivery.Brand, language string) letter.Letter {
	until := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	out := map[string]func(delivery.Brand, string) letter.Letter{}
	for _, key := range []string{"invitation", "recovery"} {
		out[key] = func(b delivery.Brand, l string) letter.Letter {
			return accountmail.Link(b, "chat.example", l, key, "https://chat.example/join#token", until)
		}
	}
	for kind, args := range map[identity.NoticeKind][]any{
		identity.NoticePasskeyAdded: {"Laptop"}, identity.NoticeAPIKeyCreated: {"CI"}, identity.NoticeSignOnLinked: {"Okta"},
		identity.NoticeAddressChanged: nil, identity.NoticeSignOnRefused: {"Okta", "carol@example.org"},
		identity.NoticeOAuthConsented: {"Claude"}, identity.NoticeOAuthScopesAdded: {"Claude"},
		identity.NoticeOwnerAccessRequested: {"Claude"}, identity.NoticeOwnerAccessStanding: {"Claude"},
		identity.NoticeOAuthClientRegistered: {"Claude"}, identity.NoticeOAuthClientChanged: {"Claude"},
	} {
		out[string(kind)] = func(b delivery.Brand, l string) letter.Letter {
			return accountmail.Notice(b, "chat.example", l, string(kind), args...)
		}
	}
	return out
}

// Every mail about an account reads as its golden file: the subject and
// plain text in each language under either brand, and the HTML in
// English under either (testdata/<mail>.<brand>.html, to open in a
// browser).
func TestEveryAccountMailReadsAsItsGoldenFile(t *testing.T) {
	brands := lettertest.Brands(t)
	all := mails()
	for _, name := range slices.Sorted(maps.Keys(all)) {
		write := all[name]
		var text strings.Builder
		for _, b := range slices.Sorted(maps.Keys(brands)) {
			for _, l := range lettertest.Languages {
				m := write(brands[b], l).Mail("person@example.org")
				fmt.Fprintf(&text, "=== %s, %s\nFrom: %s\nSubject: %s\n\n%s\n", b, l, m.FromName, m.Subject, m.Text)
				if strings.Contains(m.Subject+m.Text+m.HTML, "%!") {
					t.Errorf("%s %s %s: a placeholder without its value", name, b, l)
				}
				if l == "en" {
					lettertest.Golden(t, "testdata/"+name+"."+b+".html", m.HTML)
				}
			}
		}
		lettertest.Golden(t, "testdata/"+name+".txt", text.String())
	}
}
