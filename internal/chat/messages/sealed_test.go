// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package messages_test

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// epochs is the delivery service at one epoch, which forbids or admits.
type epochs struct{ current int64 }

func (e *epochs) Admits(ctx context.Context, _ uuid.UUID, epoch int64, then func(context.Context, int32) error) error {
	if epoch != e.current {
		return chat.ErrStaleEpoch
	}
	return then(ctx, 0)
}

// forbidding is a legal hold that forbids encrypted channels.
type forbidding bool

func (f forbidding) ForbidsEncryptedChannels(context.Context) (bool, error) { return bool(f), nil }

// workspace is a workspace whose admins turned encrypted channels on
// (true) or left them off.
type workspace struct{ on *bool }

func (w workspace) Workspace(context.Context) (identity.Workspace, error) {
	return identity.Workspace{ChannelCreation: identity.WhoEveryone, EncryptedChannels: *w.on}, nil
}

var sealedText = base64.StdEncoding.EncodeToString([]byte("an MLS PrivateMessage"))

// encrypted is a stack with the delivery service at epoch 3 and an
// encrypted channel of ada, with bob in it.
func encrypted(t *testing.T) (*chattest.Stack, context.Context, context.Context, chat.ChannelView) {
	t.Helper()
	h := chattest.NewStack(t, chat.WithWorkspace(workspace{new(true)}))
	h.Service.SetEpochs(&epochs{current: 3})
	ada, _ := h.Member()
	bob, bobID := h.Member()
	c, err := h.Channels.CreateChannel(ada, channels.NewChannel{Name: "vault", Kind: chat.KindPrivate, Encrypted: true})
	if err != nil || !c.Encrypted {
		t.Fatalf("create: %+v, %v", c, err)
	}
	if _, err := h.Channels.AddMember(ada, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	return h, ada, bob, c
}

func TestAnEncryptedChannelIsPrivateAndAllowed(t *testing.T) {
	on := new(false)
	h := chattest.NewStack(t, chat.WithWorkspace(workspace{on}))
	ada, _ := h.Member()
	ask := func(kind chat.Kind) error {
		_, err := h.Channels.CreateChannel(ada, channels.NewChannel{Name: "vault", Kind: kind, Encrypted: true})
		return err
	}
	if err := ask(chat.KindPrivate); !errors.Is(err, chat.ErrEncryptionUnavailable) {
		t.Errorf("without the delivery service: %v", err)
	}
	h.Service.SetEpochs(&epochs{})
	if err := ask(chat.KindPrivate); !errors.Is(err, chat.ErrEncryptionOff) || !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("before an admin turned them on: %v", err)
	}
	*on = true
	if err := ask(chat.KindPublic); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("public: %v", err)
	}
	h.Service.SetEncryptionPolicy(forbidding(true))
	if err := ask(chat.KindPrivate); !errors.Is(err, chat.ErrEncryptionForbidden) || !errors.Is(err, chat.ErrConflict) {
		t.Errorf("under a legal hold that forbids them: %v", err)
	}
	h.Service.SetEncryptionPolicy(forbidding(false))
	if err := ask(chat.KindPrivate); err != nil {
		t.Fatal(err)
	}
	if got := h.Audit.Entries(); len(got) == 0 || got[len(got)-1].Details["encrypted"] != "true" {
		t.Errorf("audit: %+v", got)
	}
}

// Only members post ciphertext, only in the current epoch; the server
// keeps it apart from the text and hands no reader of text anything.
func TestSealedMessagesAreCiphertextOnly(t *testing.T) {
	h, ada, bob, c := encrypted(t)
	outsider, _ := h.Member()
	sealed := func(epoch int64) chat.NewMessage {
		return chat.NewMessage{Sealed: &chat.Sealed{Ciphertext: sealedText, Epoch: epoch}}
	}
	if _, err := h.Messages.Post(outsider, c.ID, sealed(3)); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("an outsider: %v", err)
	}
	if _, err := h.Messages.Post(ada, c.ID, sealed(2)); !errors.Is(err, chat.ErrStaleEpoch) {
		t.Errorf("a past epoch: %v", err)
	}
	if _, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "in the clear"}); !errors.Is(err, chat.ErrEncrypted) {
		t.Errorf("text: %v", err)
	}
	for _, bad := range []chat.NewMessage{
		{Markdown: "both", Sealed: &chat.Sealed{Ciphertext: sealedText, Epoch: 3}},
		{Sealed: &chat.Sealed{Ciphertext: "not base64!", Epoch: 3}},
		{Sealed: &chat.Sealed{Epoch: 3}},
	} {
		if _, err := h.Messages.Post(ada, c.ID, bad); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	m, err := h.Messages.Post(ada, c.ID, sealed(3))
	if err != nil || m.Ciphertext != sealedText || m.Markdown != "" {
		t.Fatalf("post: %+v, %v", m, err)
	}
	// Newest first: the message, then bob's joining (a system message).
	page, err := h.History.Messages(bob, c.ID, uuid.UUID{}, 0)
	if err != nil || len(page.Items) != 2 || page.Items[0].Ciphertext != sealedText || page.Items[0].Markdown != "" {
		t.Errorf("listed: %+v, %v", page.Items, err)
	}
	if _, err := h.Service.Bodies(t.Context(), c.ID, []uuid.UUID{m.ID}); !errors.Is(err, chat.ErrEncrypted) {
		t.Errorf("the body reader: %v", err)
	}
	if _, err := h.History.History(bob, m.ID); !errors.Is(err, chat.ErrEncrypted) {
		t.Errorf("versions: %v", err)
	}
	// Ciphertext belongs only in an encrypted channel.
	open := h.Channel(ada, "open", chat.KindPublic)
	if _, err := h.Messages.Post(ada, open.ID, sealed(3)); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("ciphertext in a plain channel: %v", err)
	}
}

func TestOnlyTheAuthorEditsASealedMessage(t *testing.T) {
	h, ada, bob, c := encrypted(t)
	m, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Sealed: &chat.Sealed{Ciphertext: sealedText, Epoch: 3}})
	if err != nil {
		t.Fatal(err)
	}
	next := base64.StdEncoding.EncodeToString([]byte("the edit"))
	if _, err := h.Messages.EditSealed(bob, m.ID, &chat.Sealed{Ciphertext: next, Epoch: 3}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("someone else: %v", err)
	}
	if _, err := h.Messages.EditSealed(ada, m.ID, &chat.Sealed{Ciphertext: next, Epoch: 1}); !errors.Is(err, chat.ErrStaleEpoch) {
		t.Errorf("a past epoch: %v", err)
	}
	if _, err := h.Messages.Edit(ada, m.ID, new("in the clear")); !errors.Is(err, chat.ErrEncrypted) {
		t.Errorf("text: %v", err)
	}
	edited, err := h.Messages.EditSealed(ada, m.ID, &chat.Sealed{Ciphertext: next, Epoch: 3})
	if err != nil || edited.Ciphertext != next || edited.EditedAt == nil {
		t.Errorf("edit: %+v, %v", edited, err)
	}
}

// v7At is a UUIDv7 of a time.
func v7At(at time.Time) uuid.UUID {
	id := uuid.NewV7()
	ms := binary.BigEndian.AppendUint64(nil, uint64(at.UnixMilli()))
	copy(id[:6], ms[2:])
	return id
}

// A sealed message's id is the browser's, and messages are ordered by it:
// one dated more than a few minutes from now is refused, so no member
// places a message elsewhere in the history.
func TestASealedMessagesIDIsOfNow(t *testing.T) {
	h, ada, _, c := encrypted(t)
	post := func(id uuid.UUID) error {
		_, err := h.Messages.Post(ada, c.ID, chat.NewMessage{ID: id, Sealed: &chat.Sealed{Ciphertext: sealedText, Epoch: 3}})
		return err
	}
	now := h.Now
	for name, at := range map[string]time.Time{"backdated": now.Add(-time.Hour), "future": now.Add(messages.SealedIDSkew + time.Minute)} {
		if err := post(v7At(at)); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := post(v7At(now.Add(-time.Minute))); err != nil {
		t.Errorf("a minute off: %v", err)
	}
}
