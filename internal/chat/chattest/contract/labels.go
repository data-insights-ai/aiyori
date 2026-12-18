// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/labels"
)

// labelsCases are what a labels.Store holds of the channel labels (ADR
// 0037).
var labelsCases = cases{
	{"a label's name is unique ignoring case; labels list by name", labelNames},
	{"a label goes on a channel once and comes off; a deleted one comes off every channel", labelsOnChannels},
	{"the directory lists the channels with a label", labelledDirectory},
}

func newLabel(t *testing.T, s Store, name string, minute int) labels.Label {
	t.Helper()
	l := labels.Label{ID: uuid.NewV7(), Name: name, CreatedAt: at(minute)}
	if err := s.InsertLabel(t.Context(), l); err != nil {
		t.Fatalf("insert %s: %v", name, err)
	}
	return l
}

func labelNamesOf(ls []labels.Label) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = l.Name
	}
	return out
}

func labelNames(t *testing.T, s Store) {
	ctx := t.Context()
	project := newLabel(t, s, "project", 1)
	newLabel(t, s, "Customer", 2)
	err := s.InsertLabel(ctx, labels.Label{ID: uuid.NewV7(), Name: "CUSTOMER", CreatedAt: at(3)})
	if !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a name taken ignoring case: %v", err)
	}
	err = s.RenameLabel(ctx, project.ID, "customer")
	if !errors.Is(err, chat.ErrConflict) {
		t.Errorf("renamed to a name taken: %v", err)
	}
	err = s.RenameLabel(ctx, uuid.NewV7(), "other")
	if !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("renamed a label that is not there: %v", err)
	}
	if err := s.RenameLabel(ctx, project.ID, "Project"); err != nil {
		t.Errorf("renamed in another case: %v", err)
	}
	if got := labelNamesOf(must(s.Labels(ctx))(t)); !slices.Equal(got, []string{"Customer", "Project"}) {
		t.Errorf("by name ignoring case: %v", got)
	}
	if got := must(s.CountLabels(ctx))(t); got != 2 {
		t.Errorf("count %d", got)
	}
	if got := must(s.LabelForUpdate(ctx, project.ID))(t); got.Name != "Project" || !got.CreatedAt.Equal(at(1)) {
		t.Errorf("the label: %+v", got)
	}
	_, err = s.Label(ctx, uuid.NewV7())
	if !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("no label: %v", err)
	}
}

func labelsOnChannels(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	acme, globex := channel(t, s, chat.KindPublic, "acme", ada, 1), channel(t, s, chat.KindPrivate, "globex", ada, 1)
	customer, project := newLabel(t, s, "customer", 2), newLabel(t, s, "project", 2)
	for _, c := range []struct {
		channel, label uuid.UUID
		want           bool
	}{{acme.ID, customer.ID, true}, {acme.ID, customer.ID, false}, {acme.ID, project.ID, true}, {globex.ID, customer.ID, true}} {
		if got := must(s.AddChannelLabel(ctx, c.channel, c.label, at(3)))(t); got != c.want {
			t.Errorf("put on %v: %v, want %v", c, got, c.want)
		}
	}
	if got := labelNamesOf(must(s.LabelsOfChannel(ctx, acme.ID))(t)); !slices.Equal(got, []string{"customer", "project"}) {
		t.Errorf("acme's labels: %v", got)
	}
	if got := must(s.LabelPlaces(ctx, customer.ID))(t); !slices.Equal(got, sorted(acme.ID, globex.ID)) {
		t.Errorf("the places of customer: %v", got)
	}
	archived := globex
	archived.ArchivedAt = new(at(4))
	if err := s.UpdateChannel(ctx, archived); err != nil {
		t.Fatal(err)
	}
	if got := must(s.LabelPlaces(ctx, customer.ID))(t); !slices.Equal(got, []uuid.UUID{acme.ID}) {
		t.Errorf("an archived channel is no place: %v", got)
	}
	if got := must(s.RemoveChannelLabel(ctx, acme.ID, project.ID))(t); !got {
		t.Error("taken off: false")
	}
	if got := must(s.RemoveChannelLabel(ctx, acme.ID, project.ID))(t); got {
		t.Error("taken off twice: true")
	}
	if got := must(s.DeleteLabel(ctx, customer.ID))(t); !slices.Equal(got, sorted(acme.ID, globex.ID)) {
		t.Errorf("deleted from %v", got)
	}
	for _, c := range []uuid.UUID{acme.ID, globex.ID} {
		if got := must(s.LabelsOfChannel(ctx, c))(t); len(got) != 0 {
			t.Errorf("still on %v: %v", c, got)
		}
	}
	_, err := s.DeleteLabel(ctx, customer.ID)
	if !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
	_, err = s.LabelForKeyShare(ctx, customer.ID)
	if !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a deleted label: %v", err)
	}
}

func labelledDirectory(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	acme := channel(t, s, chat.KindPublic, "acme", ada, 1)
	channel(t, s, chat.KindPublic, "general", ada, 2)
	customer := newLabel(t, s, "customer", 3)
	must(s.AddChannelLabel(ctx, acme.ID, customer.ID, at(4)))(t)
	for _, sort := range []channels.DirectorySort{channels.SortByName, channels.SortNewest, channels.SortByMembers} {
		got, err := s.Directory(ctx, channels.DirectoryListing{
			Sort: sort, Type: channels.TypeAll, Show: channels.ShowAll, PublicReads: true, Caller: ada, Limit: 10, Label: customer.ID,
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].ID != acme.ID {
			t.Errorf("%s: %v", sort, got)
		}
	}
}
