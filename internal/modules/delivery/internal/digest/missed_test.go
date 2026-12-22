// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package digest_test

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/deliverytest"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// missedPerson has the missed mail every 15 minutes, its address
// confirmed, and shares general with ben.
type missedPerson struct {
	ctx          context.Context
	me, ben, gen uuid.UUID
}

func (h *harness) missedPerson(o *deliverytest.Outside) missedPerson {
	h.t.Helper()
	ctx, me := h.digestPerson(o, "en", 9)
	if err := h.service.SetDigest(ctx, -1, 15*time.Minute); err != nil {
		h.t.Fatal(err)
	}
	_, ben := h.Person()
	return missedPerson{ctx: ctx, me: me, ben: ben, gen: h.Channel(me, ben)}
}

// mention has ben mention the person in general now.
func (h *harness) mention(p missedPerson) {
	h.Deliver(h.Message(p.gen, p.ben, notify.Recipient{UserID: p.me, Source: notify.SourceMention}))
}

// mentions is how many mentions the one mail sent counts; -1 for none.
func mentions(t *testing.T, o *deliverytest.Outside) int {
	t.Helper()
	mails := o.Mailed()
	if len(mails) == 0 {
		return -1
	}
	if len(mails) > 1 {
		t.Fatalf("mails %+v", mails)
	}
	m := regexp.MustCompile(`Mentions and keywords: (\d+)`).FindStringSubmatch(mails[0].Text)
	if m == nil {
		t.Fatalf("no count in %s", mails[0].Text)
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// No mail goes during do not disturb; it goes once it ends.
func TestTheMissedMailWaitsForDoNotDisturb(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	p := h.missedPerson(o)
	h.mention(p)
	if _, err := h.Parts.Preferences.SetDND(p.ctx, h.Now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	h.Now = h.Now.Add(15 * time.Minute)
	if h.sendDigests() != 0 {
		t.Fatal("mailed during do not disturb")
	}
	h.Now = h.Now.Add(time.Hour)
	if h.sendDigests() != 1 || mentions(t, o) != 1 {
		t.Error("not mailed once do not disturb ended")
	}
}

// A mail that fails gives its window back, so the next round sends it.
func TestAFailedMissedMailGoesAgain(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	p := h.missedPerson(o)
	h.mention(p)
	h.Now = h.Now.Add(15 * time.Minute)
	o.MailFails = true
	if _, err := h.service.SendDigests(t.Context()); err == nil {
		t.Fatal("a failed mail went unnoticed")
	}
	o.MailFails = false
	if h.sendDigests() != 1 || mentions(t, o) != 1 {
		t.Error("not mailed after the failure")
	}
}

// A mention read within the interval, or one the person saw while
// using Aiyori, is no news; one that came after they left is.
func TestReadOrSeenMentionsAreNotMailed(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	p := h.missedPerson(o)
	h.mention(p)
	if err := h.Parts.Inbox.MarkAllRead(p.ctx, notify.Filter{}); err != nil {
		t.Fatal(err)
	}
	h.Now = h.Now.Add(15 * time.Minute)
	if h.sendDigests() != 0 {
		t.Fatal("mailed a mention read")
	}
	h.mention(p)
	h.Now = h.Now.Add(time.Minute)
	o.AtScreen = []uuid.UUID{p.me}
	if h.sendDigests() != 0 {
		t.Fatal("mailed one who is using Aiyori")
	}
	o.AtScreen = nil
	h.Now = h.Now.Add(time.Minute)
	h.mention(p)
	h.Now = h.Now.Add(time.Hour)
	if h.sendDigests() != 1 || mentions(t, o) != 1 {
		t.Error("the mention after they left is not mailed alone")
	}
}

// A direct conversation with a message every few minutes is mailed once
// one of them stayed unread for the interval, not only when the talk
// pauses; the ones after it are the next mail's.
func TestABusyDirectConversationIsMailed(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	p := h.missedPerson(o)
	dm := h.Channel(p.me, p.ben)
	var sent []int
	for minute := range 40 {
		if minute%5 == 0 {
			o.Talk[dm] = append(o.Talk[dm], h.Now)
			h.Conversations.Pending = []notify.Conversation{{ChannelID: dm, Direct: true, Unread: len(o.Talk[dm]), LastMessageAt: h.Now}}
		}
		if h.sendDigests() == 1 {
			sent = append(sent, minute)
		}
		h.Now = h.Now.Add(time.Minute)
	}
	if !slices.Equal(sent, []int{15, 30}) {
		t.Errorf("mailed at minutes %v, want 15 and 30", sent)
	}
}

// A mention in a muted conversation is not mailed, as it is not pushed.
func TestAMentionInAMutedConversationIsNotMailed(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	p := h.missedPerson(o)
	if _, err := h.Parts.Preferences.SetChannel(p.ctx, notify.ChannelSettings{ChannelID: p.gen, Muted: true}); err != nil {
		t.Fatal(err)
	}
	h.mention(p)
	h.Now = h.Now.Add(15 * time.Minute)
	if h.sendDigests() != 0 {
		t.Error("mailed a mention in a muted conversation")
	}
}

// The first window reaches at most a day back, and a mail goes only to
// the address the person confirmed.
func TestTheMissedMailReachesADayBackToTheConfirmedAddress(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	p := h.missedPerson(o)
	h.mention(p)
	h.Now = h.Now.Add(2 * time.Hour)
	h.mention(p)
	h.Now = h.Now.Add(23 * time.Hour)
	if h.sendDigests() != 1 || mentions(t, o) != 1 {
		t.Error("the window reached more than a day back")
	}
	h.mention(p)
	h.Now = h.Now.Add(time.Hour)
	o.Contacts[p.me] = delivery.Contact{Email: "new@example.org", Language: "en"}
	if h.sendDigests() != 0 || len(o.Mailed()) != 0 {
		t.Error("mailed an address not confirmed")
	}
}

// The windows of everyone using Aiyori start again in one write a round,
// and none when nobody is.
func TestTheAttendingRestartInOneWriteARound(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ada, ben := h.missedPerson(o), h.missedPerson(o)
	o.AtScreen = []uuid.UUID{ada.me, ben.me}
	h.sendDigests()
	h.sendDigests()
	if n := h.Choices.Restarts(); n != 2 {
		t.Errorf("%d writes in two rounds, want 2", n)
	}
	o.AtScreen = nil
	h.sendDigests()
	if n := h.Choices.Restarts(); n != 2 {
		t.Errorf("a round with nobody at the screen wrote: %d", n)
	}
}

// Without presence the digest still goes; only the missed mail waits for
// a round that can ask, and the round says why.
func TestAPresenceErrorHoldsOnlyTheMissedMail(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	p := h.missedPerson(o)
	_, me := h.digestPerson(o, "en", 9)
	h.Conversations.Pending = []notify.Conversation{{ChannelID: h.Channel(me), Unread: 1}}
	h.mention(p)
	h.Now = h.Now.Add(15 * time.Minute)
	o.PresenceFails = true
	n, err := h.service.SendDigests(t.Context())
	if err == nil || n != 1 || len(o.Mailed()) != 1 {
		t.Fatalf("sent %d, %v: want the digest and the error", n, err)
	}
	o.PresenceFails = false
	if h.sendDigests() != 1 || mentions(t, o) != 1 {
		t.Error("the missed mail did not follow once presence answered")
	}
}

// A mention a level of nothing silenced during do not disturb is not
// mailed, as it is not pushed; one outside do not disturb is.
func TestALevelOfNothingDuringDoNotDisturbIsNotMailed(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	p := h.missedPerson(o)
	h.Update(p.ctx, preferences.SettingsChange{Level: notify.LevelNothing, Keywords: []string{}, TimeZone: "UTC"})
	if _, err := h.Parts.Preferences.SetDND(p.ctx, h.Now.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	h.mention(p)
	h.Now = h.Now.Add(11 * time.Minute)
	h.mention(p)
	h.Now = h.Now.Add(15 * time.Minute)
	if h.sendDigests() != 1 || mentions(t, o) != 1 {
		t.Error("the mention during do not disturb was mailed, or the one after it not")
	}
}
