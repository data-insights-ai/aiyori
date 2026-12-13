// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package digest

import (
	"strings"
	"uuid"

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

type digestParts struct {
	inbox    inbox.Inbox
	names    map[uuid.UUID]string
	language string
	base     string
	hour     int
	zone     string
	// missed is the interval in minutes of a missed mail; 0 for the digest.
	missed int
}

// digestText writes the digest: counts and links, never message text, so
// no body of any channel, encrypted or not, leaves in a mail.
func digestText(p digestParts) string {
	var b strings.Builder
	line := func(s string) { b.WriteString(s + "\n") }
	if p.missed > 0 {
		line(texts.Say(p.language, "missed.intro"))
	} else {
		line(texts.Say(p.language, "digest.intro"))
	}
	conversations := func(title string, list []notify.Conversation) {
		if len(list) == 0 {
			return
		}
		line("\n" + texts.Say(p.language, title))
		for _, c := range list[:min(len(list), digestListed)] {
			name, ok := p.names[c.ChannelID]
			if !ok {
				name = texts.Say(p.language, "digest.place")
			}
			line(texts.Say(p.language, "digest.unread", name, c.Unread, p.base+"/channels/"+c.ChannelID.String()))
		}
		if len(list) > digestListed {
			line(texts.Say(p.language, "digest.more", len(list)-digestListed))
		}
	}
	conversations("digest.channels", p.inbox.Channels)
	conversations("digest.direct", p.inbox.Direct)
	counts := []struct {
		key string
		n   int
	}{
		{"digest.mentions", len(p.inbox.Mentions)}, {"digest.threads", len(p.inbox.Threads)}, {"digest.others", len(p.inbox.Notifications)},
	}
	header := false
	for _, c := range counts {
		if c.n == 0 {
			continue
		}
		if !header {
			line("\n" + texts.Say(p.language, "digest.notifications"))
			header = true
		}
		line(texts.Say(p.language, c.key, c.n))
	}
	line("\n" + texts.Say(p.language, "digest.open", p.base+"/"))
	if p.missed > 0 {
		line("\n-- \n" + texts.Say(p.language, "missed.footer", p.missed, p.base+"/settings/notifications"))
	} else {
		line("\n-- \n" + texts.Say(p.language, "digest.footer", p.hour, p.zone, p.base+"/settings/notifications"))
	}
	return b.String()
}
