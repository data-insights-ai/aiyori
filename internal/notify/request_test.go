// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notify_test

import (
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
)

// The relay delivers the entries of one key in their order and different
// keys at once, so a Gone has the key of every request it settles, as
// each producer writes them, and one person's readings go apart from
// another's.
func TestAGoneHasTheKeyOfTheRequestsItSettles(t *testing.T) {
	channel, message, ada, bob, request := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	about := func(r notify.Request) notify.Request {
		r.ID, r.ChannelID, r.MessageID = request, channel, message
		return r
	}
	alone := notify.Request{ID: request, Recipients: []notify.Recipient{{UserID: ada}}}
	both := notify.Request{Recipients: []notify.Recipient{{UserID: ada}, {UserID: bob}}}
	linked := alone
	linked.ChannelID = channel
	for name, settled := range map[string][2]notify.Message{
		// chat: a message, a mention or an answer, settled by its deletion
		// or by the answer going on, or by leaving the conversation.
		"message deleted":  {about(both), notify.Gone{MessageID: message, ChannelID: channel}},
		"answer goes on":   {about(alone), notify.Gone{MessageID: message, ChannelID: channel}},
		"left":             {about(alone), notify.Gone{UserID: ada, ChannelID: channel}},
		"group link ended": {linked, notify.Gone{UserID: ada, ChannelID: channel}},
		// reminders and action items, about a message or not, settled by
		// their request id.
		"reminder of a message":    {about(alone), notify.Gone{UserID: ada, RequestID: request, ChannelID: channel}},
		"reminder":                 {alone, notify.Gone{UserID: ada, RequestID: request}},
		"action item of a message": {about(alone), notify.Gone{UserID: ada, RequestID: request, ChannelID: channel}},
		// a skill proposal: no conversation.
		"skill proposal": {alone, notify.Gone{UserID: ada, RequestID: request}},
	} {
		if settled[0].Key() != settled[1].Key() {
			t.Errorf("%s: %+v and %+v go apart: %q, %q", name, settled[0], settled[1], settled[0].Key(), settled[1].Key())
		}
	}
	if a, b := (notify.Seen{UserID: ada, ChannelID: channel}).Key(), (notify.Seen{UserID: bob, ChannelID: channel}).Key(); a == b {
		t.Errorf("readings of two people share the key %q", a)
	}
	if key := about(notify.Request{}).Key(); key == "channel:"+channel.String() {
		t.Errorf("a request has the conversation's realtime topic %q, which chat's outbox takes for its own", key)
	}
}

// A producer's line says what happened in the person's language, English
// when it has none of theirs, with the conversation's name in its place.
func TestALineSaysItInThePersonsLanguage(t *testing.T) {
	line := notify.Line{"en": "A group added you to {place}", "de": "Eine Gruppe hat Sie zu {place} hinzugefügt"}
	for language, want := range map[string]string{
		"de": "Eine Gruppe hat Sie zu Dev hinzugefügt",
		"es": "A group added you to Dev",
	} {
		if got := line.Say(language, "Dev"); got != want {
			t.Errorf("%s: %q, want %q", language, got, want)
		}
	}
}

// A source is the producer's name in the form the notifications' check
// holds, so a new producer needs no change of notify.
func TestASourceIsAShortCamelCaseName(t *testing.T) {
	for source, valid := range map[notify.Source]bool{
		"mention": true, "groupJoined": true, "": false, "Mention": false, "group-joined": false, "a1": false,
		notify.Source(strings.Repeat("a", 41)): false,
	} {
		if source.Valid() != valid {
			t.Errorf("%q valid: %v, want %v", source, source.Valid(), valid)
		}
	}
}

// A link is a plain path of the web app: never another host, a scheme,
// control characters or a long string, which a push would open.
func TestALinkIsAPlainLocalPath(t *testing.T) {
	for link, valid := range map[string]bool{
		"/reminders": true, "/": true, "/settings/ai/skill-proposals?x=1": true,
		"": false, "reminders": false, "//evil.example": false, `/\evil.example`: false,
		"https://evil.example": false, "javascript:alert(1)": false, "/a\nb": false, "/" + strings.Repeat("a", 200): false,
	} {
		if notify.ValidLink(link) != valid {
			t.Errorf("%q valid: %v, want %v", link, notify.ValidLink(link), valid)
		}
	}
}
