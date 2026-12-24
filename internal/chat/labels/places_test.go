// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package labels_test

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/labels"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// admitting lets every epoch through, so the stack takes encrypted
// channels.
type admitting struct{}

func (admitting) Admits(ctx context.Context, _ uuid.UUID, _ int64, then func(context.Context, int32) error) error {
	return then(ctx, 0)
}

// The workflows engine finds the channels a label is on, and a channel's
// labels, without a caller: only those that may be a place, never a
// direct, an archived or an end-to-end encrypted one (ADR 0037).
func TestTheEngineFindsTheChannelsALabelMakesPlaces(t *testing.T) {
	ws := chattest.OpenWorkspace(50)
	ws.W.EncryptedChannels = true
	h := harness{Stack: chattest.NewStack(t, chat.WithWorkspace(ws))}
	h.Service.SetEpochs(admitting{})
	h.labels = labels.New(h.Service, h.Store)
	h.admin, _ = h.Person(identity.RoleAdmin)
	owner, _ := h.Member()
	customer, other := h.label("customer"), h.label("other")
	open := h.Channel(owner, "acme", chat.KindPublic)
	secret := h.Channel(owner, "secret", chat.KindPrivate)
	old := h.Channel(owner, "old", chat.KindPublic)
	vault, err := h.Channels.CreateChannel(owner, channels.NewChannel{Name: "vault", Kind: chat.KindPrivate, Encrypted: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []uuid.UUID{open.ID, secret.ID, old.ID, vault.ID} {
		if err := h.labels.Add(owner, c, customer.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.labels.Add(owner, secret.ID, other.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Channels.UpdateChannel(owner, old.ID, channels.ChannelChange{Archived: new(true)}); err != nil {
		t.Fatal(err)
	}
	nobody := context.Background()
	places, err := h.labels.Places(nobody, customer.ID)
	want := []uuid.UUID{open.ID, secret.ID}
	slices.SortFunc(want, uuid.UUID.Compare)
	if err != nil || !slices.Equal(places, want) {
		t.Errorf("places: %v %v, want %v", places, err, want)
	}
	on, err := h.labels.PlaceLabels(nobody, secret.ID)
	if err != nil || len(on) != 2 || !slices.Contains(on, customer.ID) || !slices.Contains(on, other.ID) {
		t.Errorf("a private channel's labels: %v %v", on, err)
	}
	for name, id := range map[string]uuid.UUID{"archived": old.ID, "encrypted": vault.ID, "gone": uuid.NewV7()} {
		if on, err := h.labels.PlaceLabels(nobody, id); err != nil || len(on) != 0 {
			t.Errorf("%s: %v %v", name, on, err)
		}
	}
}
