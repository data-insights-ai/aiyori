// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package labels_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/labels"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

type harness struct {
	*chattest.Stack
	labels *labels.Service
	admin  context.Context
}

func newHarness(t *testing.T) harness {
	h := harness{Stack: chattest.NewStack(t, chat.WithWorkspace(chattest.OpenWorkspace(50)))}
	h.labels = labels.New(h.Service, h.Store)
	h.admin, _ = h.Person(identity.RoleAdmin)
	return h
}

func (h harness) label(name string) labels.Label {
	h.T.Helper()
	l, err := h.labels.Create(h.admin, name)
	if err != nil {
		h.T.Fatalf("create %s: %v", name, err)
	}
	return l
}

func (h harness) names(ctx context.Context, channelID uuid.UUID) []string {
	h.T.Helper()
	ls, err := h.labels.OfChannel(ctx, channelID)
	if err != nil {
		h.T.Fatal(err)
	}
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = l.Name
	}
	return out
}

func TestOnlyAdminsKeepTheSetOfLabels(t *testing.T) {
	h := newHarness(t)
	member, _ := h.Member()
	_, err := h.labels.Create(member, "customer")
	if !errors.Is(err, chat.ErrForbidden) {
		t.Fatalf("a member creates a label: %v", err)
	}
	customer := h.label(" Customer ")
	if customer.Name != "Customer" {
		t.Errorf("the name keeps no spaces around it: %q", customer.Name)
	}
	_, err = h.labels.Create(h.admin, "customer")
	if !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a name taken ignoring case: %v", err)
	}
	for _, name := range []string{"", "   ", strings.Repeat("x", 41), "a\nb"} {
		_, err = h.labels.Create(h.admin, name)
		if !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("name %q: %v", name, err)
		}
	}
	_, err = h.labels.Rename(member, customer.ID, "client")
	if !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a member renames a label: %v", err)
	}
	renamed, err := h.labels.Rename(h.admin, customer.ID, "client")
	if err != nil || renamed.Name != "client" {
		t.Errorf("renamed: %+v, %v", renamed, err)
	}
	project := h.label("project")
	_, err = h.labels.Rename(h.admin, project.ID, "CLIENT")
	if !errors.Is(err, chat.ErrConflict) {
		t.Errorf("renamed to a name taken: %v", err)
	}
	all, err := h.labels.Labels(member)
	if err != nil || len(all) != 2 || all[0].Name != "client" || all[1].Name != "project" {
		t.Errorf("everyone lists the labels by name: %+v, %v", all, err)
	}
	err = h.labels.Delete(member, project.ID)
	if !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a member deletes a label: %v", err)
	}
	want := []audit.Action{audit.LabelCreated, audit.LabelRenamed, audit.LabelCreated}
	if got := h.Audit.Actions(); !slices.Equal(got, want) {
		t.Errorf("audited %v, want %v", got, want)
	}
}

func TestAGuestReadsNoLabel(t *testing.T) {
	h := newHarness(t)
	customer := h.label("customer")
	guest, _ := h.Person(identity.RoleGuest)
	_, err := h.labels.Labels(guest)
	if !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a guest lists the labels: %v", err)
	}
	_, err = h.labels.Label(guest, customer.ID)
	if !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a guest reads a label: %v", err)
	}
	member, _ := h.Member()
	ls, err := h.labels.Labels(chattest.LimitedKey(member, uuid.NewV7()))
	if err != nil || len(ls) != 1 {
		t.Errorf("a key limited to channels lists them: %v, %v", ls, err)
	}
}

func TestAWorkspaceHasAtMostAHundredLabels(t *testing.T) {
	h := newHarness(t)
	for i := range labels.MaxLabels {
		h.label("label " + strconv.Itoa(i))
	}
	_, err := h.labels.Create(h.admin, "one more")
	if !errors.Is(err, chat.ErrConflict) {
		t.Errorf("label %d: %v", labels.MaxLabels+1, err)
	}
}

func TestOwnersAndAdminsPutALabelOnAndTakeItOff(t *testing.T) {
	h := newHarness(t)
	owner, _ := h.Member()
	member, memberID := h.Member()
	outsider, _ := h.Member()
	customer := h.label("customer")
	public := h.Channel(owner, "acme", chat.KindPublic)
	private := h.Channel(owner, "secret", chat.KindPrivate)
	if _, err := h.Channels.AddMember(owner, private.ID, memberID); err != nil {
		t.Fatal(err)
	}
	h.Channels.Join(member, public.ID) //nolint:errcheck // a member either way
	for _, c := range []struct {
		name    string
		ctx     context.Context
		channel uuid.UUID
		want    error
	}{
		{"a member of a public channel", member, public.ID, chat.ErrForbidden},
		{"someone not in a private channel", outsider, private.ID, chat.ErrNotFound},
		{"an admin not in a private channel", h.admin, private.ID, chat.ErrNotFound},
		{"a key of another channel", chattest.LimitedKey(owner, private.ID), public.ID, chat.ErrNotFound},
	} {
		err := h.labels.Add(c.ctx, c.channel, customer.ID)
		if !errors.Is(err, c.want) {
			t.Errorf("%s puts a label on: %v, want %v", c.name, err, c.want)
		}
	}
	err := h.labels.Add(owner, private.ID, customer.ID)
	if err != nil {
		t.Fatalf("the owner: %v", err)
	}
	err = h.labels.Add(h.admin, public.ID, customer.ID)
	if err != nil {
		t.Fatalf("an admin: %v", err)
	}
	if got := h.names(member, public.ID); !slices.Equal(got, []string{"customer"}) {
		t.Errorf("a member reads the labels: %v", got)
	}
	err = h.labels.Remove(member, public.ID, customer.ID)
	if !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a member takes a label off: %v", err)
	}
	err = h.labels.Remove(owner, public.ID, customer.ID)
	if err != nil {
		t.Fatalf("the owner takes it off: %v", err)
	}
	if got := h.names(owner, public.ID); len(got) != 0 {
		t.Errorf("taken off: %v", got)
	}
	err = h.labels.Add(owner, public.ID, uuid.NewV7())
	if !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a label that is not there: %v", err)
	}
}

func TestNoLabelInADirectConversationOrAnArchivedChannel(t *testing.T) {
	h := newHarness(t)
	owner, _ := h.Member()
	_, otherID := h.Member()
	customer := h.label("customer")
	direct, err := h.Channels.OpenDirect(owner, []uuid.UUID{otherID})
	if err != nil {
		t.Fatal(err)
	}
	err = h.labels.Add(owner, direct.ID, customer.ID)
	if !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a direct conversation: %v", err)
	}
	c := h.Channel(owner, "old", chat.KindPublic)
	if err := h.labels.Add(owner, c.ID, customer.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Channels.UpdateChannel(owner, c.ID, channels.ChannelChange{Archived: new(true)}); err != nil {
		t.Fatal(err)
	}
	err = h.labels.Remove(owner, c.ID, customer.ID)
	if !errors.Is(err, chat.ErrArchived) {
		t.Errorf("an archived channel: %v", err)
	}
}

func TestALabelOnAChannelIsToldItsReadersAndAudited(t *testing.T) {
	h := newHarness(t)
	owner, ownerID := h.Member()
	c := h.Channel(owner, "acme", chat.KindPublic)
	customer := h.label("customer")
	h.Store.Events()
	for range 2 {
		if err := h.labels.Add(owner, c.ID, customer.ID); err != nil {
			t.Fatal(err)
		}
	}
	events := h.Store.Events()
	if got := chattest.Topics(events); !slices.Equal(got, []string{"channel_labels.changed " + chat.ChannelTopic(c.ID)}) {
		t.Fatalf("put on twice tells once: %v", got)
	}
	if events[0].LabelID != customer.ID || events[0].ChannelID != c.ID {
		t.Errorf("the event names the label and the channel: %+v", events[0])
	}
	e := h.Audit.Last(t)
	if e.Action != audit.ChannelLabelAdded || e.Actor != ownerID || e.Target != chat.ChannelTarget(c.ID) || e.Details["label"] != customer.ID.String() {
		t.Errorf("audited: %+v", e)
	}
	if err := h.labels.Remove(owner, c.ID, customer.ID); err != nil {
		t.Fatal(err)
	}
	if got := chattest.CountEvents(h.Store.Events(), chat.ChannelLabelsChanged); got != 1 {
		t.Errorf("taken off: %d events", got)
	}
	if got := h.Audit.Last(t).Action; got != audit.ChannelLabelRemoved {
		t.Errorf("audited %v", got)
	}
}

func TestADeletedLabelIsTakenOffEveryChannel(t *testing.T) {
	h := newHarness(t)
	owner, _ := h.Member()
	a, b := h.Channel(owner, "acme", chat.KindPublic), h.Channel(owner, "globex", chat.KindPrivate)
	customer, project := h.label("customer"), h.label("project")
	for _, c := range []uuid.UUID{a.ID, b.ID} {
		if err := h.labels.Add(owner, c, customer.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.labels.Add(owner, a.ID, project.ID); err != nil {
		t.Fatal(err)
	}
	h.Store.Events()
	err := h.labels.Delete(h.admin, customer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := h.names(owner, a.ID); !slices.Equal(got, []string{"project"}) {
		t.Errorf("acme keeps only project: %v", got)
	}
	if got := h.names(owner, b.ID); len(got) != 0 {
		t.Errorf("globex has none: %v", got)
	}
	got := chattest.Topics(h.Store.Events())
	want := []string{
		"labels.changed " + chat.PublicChannels,
		"channel_labels.changed " + chat.ChannelTopic(a.ID), "channel_labels.changed " + chat.ChannelTopic(b.ID),
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("told %v, want %v", got, want)
	}
	if e := h.Audit.Last(t); e.Action != audit.LabelDeleted || e.Details["channels"] != "2" {
		t.Errorf("audited: %+v", e)
	}
	err = h.labels.Delete(h.admin, customer.ID)
	if !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
}

func TestTheDirectoryListsTheChannelsWithALabel(t *testing.T) {
	h := newHarness(t)
	owner, _ := h.Member()
	member, _ := h.Member()
	customer := h.label("customer")
	acme, _ := h.Channel(owner, "acme", chat.KindPublic), h.Channel(owner, "general", chat.KindPublic)
	secret := h.Channel(owner, "secret", chat.KindPrivate)
	for _, c := range []uuid.UUID{acme.ID, secret.ID} {
		if err := h.labels.Add(owner, c, customer.ID); err != nil {
			t.Fatal(err)
		}
	}
	list := func(ctx context.Context) []string {
		t.Helper()
		page, err := h.Channels.Directory(ctx, channels.DirectoryQuery{Label: customer.ID})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, c := range page.Items {
			out = append(out, c.Name)
		}
		return out
	}
	if got := list(owner); !slices.Equal(got, []string{"acme", "secret"}) {
		t.Errorf("the owner: %v", got)
	}
	if got := list(member); !slices.Equal(got, []string{"acme"}) {
		t.Errorf("a private channel stays out for who is not in it: %v", got)
	}
}
