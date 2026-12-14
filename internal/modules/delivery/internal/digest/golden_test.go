// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package digest_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/digest"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/letter"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/letter/lettertest"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/inbox"
)

// Every mail of the digest reads as its golden file: the confirmation,
// the daily digest and the missed mail, as subject and plain text in each
// language under either brand, and as HTML in English under either.
func TestEveryDigestMailReadsAsItsGoldenFile(t *testing.T) {
	general, direct := uuid.MustParse("0193a1b2-0000-7000-8000-000000000001"), uuid.MustParse("0193a1b2-0000-7000-8000-000000000002")
	in := inbox.Inbox{
		Channels: []notify.Conversation{{ChannelID: general, Unread: 3}},
		Direct:   []notify.Conversation{{ChannelID: direct, Direct: true, Unread: 1}},
		Mentions: []notify.Notification{{}}, Threads: []inbox.ThreadActivity{{}, {}},
	}
	names := map[uuid.UUID]string{general: "#general", direct: "Ben <Berger>"}
	mails := map[string]func(delivery.Brand, string) letter.Letter{
		"confirm": func(b delivery.Brand, l string) letter.Letter {
			return digest.ConfirmLetter(b, "chat.example", l, "https://chat.example/settings/notifications#digest=token")
		},
		"digest": func(b delivery.Brand, l string) letter.Letter {
			return digest.DigestLetter(digest.DigestParts{
				Inbox: in, Names: names, Language: l, Brand: b, Base: "https://chat.example", Host: "chat.example", Hour: 8, Zone: "Europe/Vienna",
			})
		},
		"missed": func(b delivery.Brand, l string) letter.Letter {
			return digest.DigestLetter(digest.DigestParts{
				Inbox: in, Names: names, Language: l, Brand: b, Base: "https://chat.example", Host: "chat.example", Missed: 15,
			})
		},
	}
	brands := lettertest.Brands(t)
	for name, write := range mails {
		var text strings.Builder
		for _, b := range slices.Sorted(maps.Keys(brands)) {
			for _, l := range lettertest.Languages {
				m := write(brands[b], l).Mail("person@example.org")
				fmt.Fprintf(&text, "=== %s, %s\nFrom: %s\nSubject: %s\n\n%s\n", b, l, m.FromName, m.Subject, m.Text)
				if strings.Contains(m.Subject+m.Text+m.HTML, "%!") || strings.Contains(m.HTML, "<Berger>") {
					t.Errorf("%s %s %s: a placeholder without its value, or a name as markup", name, b, l)
				}
				if l == "en" {
					lettertest.Golden(t, "testdata/"+name+"."+b+".html", m.HTML)
				}
			}
		}
		lettertest.Golden(t, "testdata/"+name+".txt", text.String())
	}
}
