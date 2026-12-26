// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Owners describe their channel; the audit log names the field, not the text.
func TestAChannelHasADescription(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // a member who does not own it
	v, err := h.Channels.UpdateChannel(ada, c.ID, channels.ChannelChange{Description: new("  Where we plan the release.  ")})
	if err != nil || v.Description != "Where we plan the release." {
		t.Fatalf("%+v %v", v, err)
	}
	if _, err := h.Channels.UpdateChannel(ada, c.ID, channels.ChannelChange{Description: new(strings.Repeat("x", 1001))}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("a long description: %v", err)
	}
	if _, err := h.Channels.UpdateChannel(bob, c.ID, channels.ChannelChange{Description: new("mine")}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a member describes it: %v", err)
	}
	entries := h.Audit.Entries()
	last := entries[len(entries)-1]
	if last.Action != audit.ChannelUpdated || last.Details["fields"] != "description" || strings.Contains(last.Details["fields"], "release") {
		t.Errorf("audit %+v", last)
	}
}

// A public channel becomes private, for good: its readers who are no
// members lose it, and the way back is refused.
func TestAPublicChannelBecomesPrivateOneWay(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	eve, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // a member who does not own it
	private := chat.KindPrivate
	if _, err := h.Channels.UpdateChannel(bob, c.ID, channels.ChannelChange{Kind: &private}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a member makes it private: %v", err)
	}
	v, err := h.Channels.UpdateChannel(ada, c.ID, channels.ChannelChange{Kind: &private})
	if err != nil || v.Kind != chat.KindPrivate {
		t.Fatalf("%+v %v", v, err)
	}
	if _, err := h.Service.Channel(eve, c.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("an outsider still reads it: %v", err)
	}
	if _, err := h.Service.Channel(bob, c.ID); err != nil {
		t.Errorf("a member lost it: %v", err)
	}
	public := chat.KindPublic
	if _, err := h.Channels.UpdateChannel(ada, c.ID, channels.ChannelChange{Kind: &public}); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("back to public: %v", err)
	}
	direct := chat.KindDirect
	if _, err := h.Channels.UpdateChannel(ada, c.ID, channels.ChannelChange{Kind: &direct}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("to direct: %v", err)
	}
	events := h.Store.Events()
	if !slices.ContainsFunc(events, func(e chat.Event) bool { return e.Type == chat.ChannelsChanged && e.Topic == chat.PublicChannels }) {
		t.Errorf("the public list is not told: %+v", events)
	}
	// The api drops the subscriptions to it, once: those who are no members
	// may not follow it again.
	madePrivate := 0
	for _, e := range events {
		if e.Type == chat.ChannelMadePrivate && e.Topic == chat.ChannelTopic(c.ID) && e.Seq > 0 {
			madePrivate++
		}
	}
	if madePrivate != 1 {
		t.Errorf("%d channel.private events, want one", madePrivate)
	}
}

// Admins choose default channels, public ones; a new person joins them.
func TestANewPersonJoinsTheDefaultChannels(t *testing.T) {
	h := newHarness(t)
	admin, _ := h.Person(identity.RoleAdmin)
	ada, _ := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	news := h.Channel(ada, "news", chat.KindPublic)
	old := h.Channel(ada, "old", chat.KindPublic)
	secret := h.Channel(admin, "secret", chat.KindPrivate)
	on := true
	if _, err := h.Channels.UpdateChannel(ada, general.ID, channels.ChannelChange{Default: &on}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("an owner who is no admin: %v", err)
	}
	for _, c := range []chat.ChannelView{general, news, old} {
		if v, err := h.Channels.UpdateChannel(admin, c.ID, channels.ChannelChange{Default: &on}); err != nil || !v.Default {
			t.Fatalf("%s: %+v %v", c.Name, v, err)
		}
	}
	if _, err := h.Channels.UpdateChannel(admin, secret.ID, channels.ChannelChange{Default: &on}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("a private default: %v", err)
	}
	if _, err := h.Channels.UpdateChannel(admin, old.ID, channels.ChannelChange{Archived: &on}); err != nil {
		t.Fatal(err)
	}
	private := chat.KindPrivate
	if v, err := h.Channels.UpdateChannel(ada, news.ID, channels.ChannelChange{Kind: &private}); err != nil || v.Default {
		t.Errorf("made private, still default: %+v %v", v, err)
	}

	carla, carlaID := h.Member()
	for range 2 { // a second run, as the outbox may send again, changes nothing
		if err := h.Channels.JoinDefaults(t.Context(), carlaID); err != nil {
			t.Fatal(err)
		}
	}
	mine, err := h.Channels.MyChannels(carla, uuid.UUID{}, 0, nil)
	if err != nil || len(mine.Items) != 1 || mine.Items[0].ID != general.ID || mine.Items[0].Role != chat.RoleMember {
		t.Errorf("carla's channels: %+v %v", mine.Items, err)
	}
}

// A channel's files, newest first, by kind; files of deleted messages are gone.
func TestAChannelListsItsFilesByKind(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	eve, _ := h.Member()
	secret := h.Channel(ada, "secret", chat.KindPrivate)
	attach := func(name, contentType string, body string) chat.MessageView {
		up, err := h.Files.Upload(ada, secret.ID, chat.Upload{Name: name, ContentType: contentType, Body: strings.NewReader(body)})
		if err != nil {
			t.Fatal(err)
		}
		m, err := h.Messages.Post(ada, secret.ID, chat.NewMessage{AttachmentIDs: []uuid.UUID{up.ID}})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	attach("a.png", "image/png", "xx")
	attach("b.pdf", "application/pdf", "xxx")
	attach("c.zip", "application/zip", "x")
	gone := attach("d.png", "image/png", "x")
	if err := h.Messages.Delete(ada, gone.ID); err != nil {
		t.Fatal(err)
	}
	names := func(q files.FileQuery) string { return fileNames(t, h, ada, secret.ID, q) }
	for q, want := range map[files.FileQuery]string{
		{}:                                  "c.zip,b.pdf,a.png",
		{Kind: files.FileImage}:             "a.png",
		{Kind: files.FileDocument}:          "b.pdf",
		{Kind: files.FileOther}:             "c.zip",
		{Kind: files.FileVideo}:             "",
		{Sort: files.SortByName}:            "a.png,b.pdf,c.zip",
		{Sort: files.SortBySize}:            "b.pdf,a.png,c.zip",
		{Text: "PDF"}:                       "b.pdf",
		{Text: "p", Sort: files.SortByName}: "a.png,b.pdf,c.zip",
	} {
		if got := names(q); got != want {
			t.Errorf("%+v: %s, want %s", q, got, want)
		}
	}
	refusesBadFileQueries(t, h, ada, secret.ID)
	if _, err := h.Files.Files(eve, secret.ID, files.FileQuery{}); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("an outsider lists them: %v", err)
	}
}

// fileNames pages through a channel's files one at a time, as q asks, and
// returns their names in the order the pages gave them.
func fileNames(t *testing.T, h *chattest.Stack, ctx context.Context, channelID uuid.UUID, q files.FileQuery) string {
	t.Helper()
	var out []string
	q.Limit = 1
	for range 10 {
		page, err := h.Files.Files(ctx, channelID, q)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range page.Items {
			out = append(out, f.Name)
		}
		if page.Next == "" {
			break
		}
		q.Cursor = page.Next
	}
	return strings.Join(out, ",")
}

// refusesBadFileQueries checks that a kind, an order, a text or a cursor
// the API does not take is invalid input; a cursor is made for one order
// and kind.
func refusesBadFileQueries(t *testing.T, h *chattest.Stack, ctx context.Context, channelID uuid.UUID) {
	t.Helper()
	byName, err := h.Files.Files(ctx, channelID, files.FileQuery{Sort: files.SortByName, Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []files.FileQuery{
		{Kind: "spreadsheet"}, {Sort: "date"}, {Text: strings.Repeat("a", 101)}, {Text: "a\x00"},
		{Cursor: "not base64!"}, {Cursor: byName.Next}, {Cursor: byName.Next, Sort: files.SortByName, Kind: files.FileImage},
	} {
		if _, err := h.Files.Files(ctx, channelID, q); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%+v: %v, want chat.ErrInvalidInput", q, err)
		}
	}
}

// A new channel has link previews of new links on; its owners turn them
// off and on again, which is audited and announced; members may not.
// A channel follows the workspace's autonomy until its owners choose
// their own, which a member reads and the audit names; they may follow
// the workspace again. A workspace held to propose makes the channel
// propose whatever it chose.
func TestOwnersSetTheirChannelsAutonomy(t *testing.T) {
	rules := chattest.OpenWorkspace(20)
	rules.W.DefaultAutonomy = identity.AutonomyPropose
	h := chattest.NewStack(t, chat.WithWorkspace(rules))
	ada, _ := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "auto", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // a member who does not own it
	if got, err := h.Service.Autonomy(bob, c.ID); err != nil || got != identity.AutonomyPropose || c.Autonomy != "" {
		t.Fatalf("a new channel: %q (own %q), %v", got, c.Autonomy, err)
	}
	v, err := h.Channels.UpdateChannel(ada, c.ID, channels.ChannelChange{Autonomy: new(identity.AutonomyAct)})
	if err != nil || v.Autonomy != identity.AutonomyAct {
		t.Fatalf("act: %+v, %v", v.Channel, err)
	}
	last := h.Audit.Entries()[len(h.Audit.Entries())-1]
	if last.Details["fields"] != "autonomy" || last.Details["autonomy"] != "act" {
		t.Errorf("audit %+v", last)
	}
	if got, err := h.Service.Autonomy(bob, c.ID); err != nil || got != identity.AutonomyAct {
		t.Errorf("the channel's own: %q, %v", got, err)
	}
	rules.W.AutonomyHeld = true
	if got, err := h.Service.Autonomy(bob, c.ID); err != nil || got != identity.AutonomyPropose {
		t.Errorf("held: %q, %v", got, err)
	}
	if _, err := h.Channels.UpdateChannel(bob, c.ID, channels.ChannelChange{Autonomy: new(identity.AutonomyAct)}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a member: %v", err)
	}
	if _, err := h.Channels.UpdateChannel(ada, c.ID, channels.ChannelChange{Autonomy: new(identity.Autonomy("maybe"))}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("an unknown choice: %v", err)
	}
	v, err = h.Channels.UpdateChannel(ada, c.ID, channels.ChannelChange{Autonomy: new(identity.Autonomy(""))})
	if err != nil || v.Autonomy != "" {
		t.Errorf("follow the workspace: %+v, %v", v.Channel, err)
	}
}

func TestOwnersTurnLinkPreviewsOfNewLinksOff(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "links", chat.KindPublic)
	if !c.LinkPreviews {
		t.Fatal("a new channel has link previews off")
	}
	h.Channels.Join(bob, c.ID) //nolint:errcheck // a member who does not own it
	h.Store.Events()
	v, err := h.Channels.UpdateChannel(ada, c.ID, channels.ChannelChange{LinkPreviews: new(false)})
	if err != nil || v.LinkPreviews {
		t.Fatalf("%+v, %v", v.Channel, err)
	}
	if got := chattest.Topics(h.Store.Events()); !slices.Contains(got, "channel.updated channel:"+c.ID.String()) {
		t.Errorf("events %v", got)
	}
	last := h.Audit.Entries()[len(h.Audit.Entries())-1]
	if last.Action != audit.ChannelUpdated || last.Details["fields"] != "linkPreviews" || last.Details["linkPreviews"] != "false" {
		t.Errorf("audit %+v", last)
	}
	if _, err := h.Channels.UpdateChannel(bob, c.ID, channels.ChannelChange{LinkPreviews: new(true)}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a member: %v", err)
	}
	read, err := h.Service.Channel(bob, c.ID)
	if err != nil || read.LinkPreviews {
		t.Errorf("read back: %+v, %v", read.Channel, err)
	}
}

// A change made on a name and a topic that somebody changed since is
// refused and writes nothing.
func TestAChangeNamesWhatItReplaces(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "plans", chat.KindPublic)
	read := channels.Named{Name: c.Name, Topic: c.Topic}
	if _, err := h.Channels.UpdateChannel(ada, c.ID, channels.ChannelChange{Topic: new("Ours")}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Channels.UpdateChannel(ada, c.ID, channels.ChannelChange{Name: new("late"), Was: &read}); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("on the topic before: %v", err)
	}
	read.Topic = "Ours"
	v, err := h.Channels.UpdateChannel(ada, c.ID, channels.ChannelChange{Topic: new("New"), Was: &read})
	if err != nil || v.Name != "plans" || v.Topic != "New" {
		t.Errorf("on what is there: %+v %v", v.Channel, err)
	}
}
