// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package push_test

import (
	"cmp"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery/deliverytest"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// fillers are members who changed no setting, which make a conversation
// larger than the first probe (notify.SmallerSide).
func fillers(n int) []uuid.UUID {
	ids := make([]uuid.UUID, n)
	for i := range ids {
		ids[i] = uuid.NewV7()
	}
	return ids
}

// pushedTo is whom the pushes went to.
func pushedTo(pushed []deliverytest.Pushed) []string {
	out := make([]string, len(pushed))
	for i, p := range pushed {
		out[i] = p.Endpoint[strings.LastIndex(p.Endpoint, "/")+1:]
	}
	return out
}

// choice is one combination of what decides whether a person gets every
// message of a conversation.
type choice struct {
	level, pushLevel, channelLevel, channelPush notify.Level
	muted, dnd, off                             bool
}

// wanted is the rule written out: push on, not muted, not in do not
// disturb, and the first level set of the override's push level, the
// person's push level, the override's level and the person's level is all.
func (c choice) wanted() bool {
	return !c.muted && !c.dnd && !c.off && cmp.Or(c.channelPush, c.pushLevel, c.channelLevel, c.level) == notify.LevelAll
}

// choices are every combination.
func choices() []choice {
	following := []notify.Level{"", notify.LevelAll, notify.LevelMentions, notify.LevelNothing}
	var out []choice
	for _, level := range following[1:] {
		for _, pushLevel := range following {
			for _, channelLevel := range following {
				for _, channelPush := range following {
					for flags := range 8 {
						out = append(out, choice{level, pushLevel, channelLevel, channelPush, flags&1 != 0, flags&2 != 0, flags&4 != 0})
					}
				}
			}
		}
	}
	return out
}

// Who gets every message is the same on both sides: in a small
// conversation, read through its members, and in a large one, read
// through the few who may have chosen all, for every combination of the
// level, the push level (empty follows the level), the conversation's
// overrides of both, mute, do not disturb and push off. People who chose
// all but are no members get nothing.
func TestEveryMessagePushesAlikeOnBothSides(t *testing.T) {
	for _, c := range choices() {
		checkBothSides(t, c)
	}
}

// checkBothSides posts to anna's direct message and to a channel of a
// hundred more, with three people who chose all elsewhere, so the first
// is read through its members and the second through those who may have
// chosen all.
func checkBothSides(t *testing.T, c choice) {
	t.Helper()
	h := newHarness(t)
	o := h.Outside()
	for range 3 {
		ctx, _, _ := h.pushPerson(o, "en")
		h.Update(ctx, preferences.SettingsChange{Level: notify.LevelAll, Keywords: []string{}, TimeZone: "UTC"})
	}
	ctx, anna, _ := h.pushPerson(o, "en")
	_, ben := h.Person()
	small := h.Channel(anna, ben)
	large := h.Channel(append([]uuid.UUID{anna, ben}, fillers(100)...)...)
	h.Update(ctx, preferences.SettingsChange{Level: c.level, PushLevel: c.pushLevel, Keywords: []string{}, TimeZone: "UTC"})
	for _, id := range []uuid.UUID{small, large} {
		_, err := h.Parts.Preferences.SetChannel(ctx, notify.ChannelSettings{ChannelID: id, Level: c.channelLevel, PushLevel: c.channelPush, Muted: c.muted})
		if err != nil {
			t.Fatal(err)
		}
	}
	if c.dnd {
		if _, err := h.Parts.Preferences.SetDND(ctx, h.Now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if c.off {
		if err := h.service.SetPush(ctx, false); err != nil {
			t.Fatal(err)
		}
	}
	for channel, listed := range map[uuid.UUID]int{small: 1, large: 0} {
		before := h.Conversations.Listed
		h.posted(o, channel, uuid.NewV7(), ben)
		got := pushedTo(o.Pushed())
		if pushed := len(got) == 1 && got[0] == anna.String(); pushed != c.wanted() || len(got) > 1 {
			t.Errorf("%+v in %d members: pushed to %v, want anna %t", c, len(h.Conversations.MembersOf[channel]), got, c.wanted())
		}
		if n := h.Conversations.Listed - before; n != listed {
			t.Errorf("%+v in %d members: the member list was read %d times, want %d", c, len(h.Conversations.MembersOf[channel]), n, listed)
		}
	}
}

// A message in a channel of thousands costs the few who chose all: their
// member list is never read, and only they are pushed to.
func TestALargeChannelPushesThroughTheFewWhoChoseAll(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, anna, _ := h.pushPerson(o, "en")
	_, ben, _ := h.pushPerson(o, "en")
	_, carl := h.Person()
	general := h.Channel(append([]uuid.UUID{anna, ben, carl}, fillers(5000)...)...)
	h.Update(ctx, preferences.SettingsChange{Level: notify.LevelMentions, PushLevel: notify.LevelAll, Keywords: []string{}, TimeZone: "UTC"})
	h.posted(o, general, uuid.NewV7(), carl)
	if got := pushedTo(o.Pushed()); len(got) != 1 || got[0] != anna.String() {
		t.Errorf("pushed to %v, want anna alone", got)
	}
	if h.Conversations.Listed != 0 {
		t.Errorf("the member list of a large channel was read %d times", h.Conversations.Listed)
	}
}

// A direct message reads its two people, however many chose all
// elsewhere; a conversation where nobody may have chosen all reads
// nothing.
func TestASmallConversationPushesThroughItsMembers(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	annaCtx, anna, _ := h.pushPerson(o, "en")
	_, ben := h.Person()
	dm := h.Channel(anna, ben)
	h.posted(o, dm, uuid.NewV7(), ben)
	if got, listed := o.Pushed(), h.Conversations.Listed; len(got) != 0 || listed != 0 {
		t.Errorf("nobody chose all: pushed %v, read the member list %d times", got, listed)
	}
	for range 70 {
		ctx, _, _ := h.pushPerson(o, "en")
		h.Update(ctx, preferences.SettingsChange{Level: notify.LevelAll, Keywords: []string{}, TimeZone: "UTC"})
	}
	h.Update(annaCtx, preferences.SettingsChange{Level: notify.LevelAll, Keywords: []string{}, TimeZone: "UTC"})
	h.posted(o, dm, uuid.NewV7(), ben)
	if got := pushedTo(o.Pushed()); len(got) != 1 || got[0] != anna.String() {
		t.Errorf("pushed to %v, want anna alone", got)
	}
	if h.Conversations.Listed != 1 {
		t.Errorf("the member list was read %d times, want once: the members are the smaller side", h.Conversations.Listed)
	}
}
