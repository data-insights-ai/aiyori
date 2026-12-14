// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package digest

import (
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/letter"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/inbox"
)

// digestListed is how many conversations of each kind a digest names;
// the rest it counts.
const digestListed = 20

// empty reports whether nothing waits in the inbox.
func empty(in inbox.Inbox) bool {
	return len(in.Channels)+len(in.Direct)+len(in.Mentions)+len(in.Threads)+len(in.Notifications) == 0
}

// listed are the conversations a digest names.
func listed(in inbox.Inbox) []uuid.UUID {
	var ids []uuid.UUID
	for _, list := range [][]notify.Conversation{in.Channels, in.Direct} {
		for _, c := range list[:min(len(list), digestListed)] {
			ids = append(ids, c.ChannelID)
		}
	}
	return ids
}

// DigestParts are what a digest or missed mail lists.
type DigestParts struct {
	Inbox    inbox.Inbox
	Names    map[uuid.UUID]string
	Language string
	Brand    delivery.Brand
	// Base is the public URL, Host its host.
	Base, Host string
	Hour       int
	Zone       string
	// Missed is the interval in minutes of a missed mail; 0 for the digest.
	Missed int
}

// DigestLetter writes the digest or a missed mail: counts and links,
// never message text, so no body of any channel, encrypted or not,
// leaves in a mail.
func DigestLetter(p DigestParts) letter.Letter {
	name := letter.Name(p.Brand.Name)
	l := letter.Letter{
		Language: p.Language, Brand: p.Brand, Host: p.Host,
		Action: &letter.Action{
			Lead: texts.Say(p.Language, "digest.lead"), Label: texts.Say(p.Language, "digest.action"), URL: p.Base + "/",
		},
		Manage: &letter.Item{Text: texts.Say(p.Language, "digest.manage"), URL: p.Base + "/settings/notifications"},
	}
	if p.Missed > 0 {
		l.Subject = texts.Say(p.Language, "missed.subject", name)
		l.Intro = []string{texts.Say(p.Language, "missed.intro")}
		l.Footer = []string{texts.Say(p.Language, "missed.footer", p.Missed)}
	} else {
		l.Subject = texts.Say(p.Language, "digest.subject", name)
		l.Intro = []string{texts.Say(p.Language, "digest.intro", name)}
		l.Footer = []string{texts.Say(p.Language, "digest.footer", p.Hour, p.Zone)}
	}
	conversations := func(title string, list []notify.Conversation) {
		if len(list) == 0 {
			return
		}
		out := letter.List{Title: texts.Say(p.Language, title)}
		for _, c := range list[:min(len(list), digestListed)] {
			place, ok := p.Names[c.ChannelID]
			if !ok {
				place = texts.Say(p.Language, "digest.place")
			}
			out.Items = append(out.Items, letter.Item{
				Text: texts.Say(p.Language, "digest.unread", place, c.Unread), URL: p.Base + "/channels/" + c.ChannelID.String(),
			})
		}
		if len(list) > digestListed {
			out.Items = append(out.Items, letter.Item{Text: texts.Say(p.Language, "digest.more", len(list)-digestListed)})
		}
		l.Lists = append(l.Lists, out)
	}
	conversations("digest.channels", p.Inbox.Channels)
	conversations("digest.direct", p.Inbox.Direct)
	counts := letter.List{Title: texts.Say(p.Language, "digest.notifications")}
	for _, c := range []struct {
		key string
		n   int
	}{
		{"digest.mentions", len(p.Inbox.Mentions)}, {"digest.threads", len(p.Inbox.Threads)}, {"digest.others", len(p.Inbox.Notifications)},
	} {
		if c.n > 0 {
			counts.Items = append(counts.Items, letter.Item{Text: texts.Say(p.Language, c.key, c.n)})
		}
	}
	if len(counts.Items) > 0 {
		l.Lists = append(l.Lists, counts)
	}
	return l
}
