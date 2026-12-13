// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	stdpng "image/png"
	"io"
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji/emojitest"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji/internal/httpapi"
)

type everyone struct{}

func (everyone) Workspace(_ context.Context) (identity.Workspace, error) {
	return identity.Workspace{EmojiCreation: identity.WhoEveryone}, nil
}

func service() *emoji.Service {
	blobs := membackend.New()
	return emoji.NewService(emoji.Ports{
		Store: emojitest.NewStore(), Blobs: blobs, Chat: chattest.NewFiles(blobs),
		Workspace: everyone{}, Detect: http.DetectContentType,
	})
}

func square(t *testing.T) []byte {
	t.Helper()
	var img bytes.Buffer
	if err := stdpng.Encode(&img, image.NewRGBA(image.Rect(0, 0, 16, 16))); err != nil {
		t.Fatal(err)
	}
	return img.Bytes()
}

// A custom emoji goes in as bytes whose type the service detects, lists,
// comes back inline with the headers of an attachment, and goes.
func TestCustomEmojiThroughTheHandlers(t *testing.T) {
	h := httpapi.NewHandlers(service())
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleMember})
	img := square(t)
	added, err := h.AddCustomEmoji(ctx, api.AddCustomEmojiRequestObject{Name: "shipit", Body: bytes.NewReader(img)})
	apitest.Answer(t, added)
	if e, ok := added.(api.AddCustomEmoji201JSONResponse); err != nil || !ok || e.Name != "shipit" || e.ContentType != "image/png" || e.Animated {
		t.Fatalf("add: %+v, %v", added, err)
	}
	listed, err := h.ListCustomEmoji(ctx, api.ListCustomEmojiRequestObject{})
	apitest.Answer(t, listed)
	if list, ok := listed.(api.ListCustomEmoji200JSONResponse); err != nil || !ok || len(list.Items) != 1 || !list.CanAdd {
		t.Errorf("list: %+v, %v", listed, err)
	}
	got, err := h.GetCustomEmojiImage(ctx, api.GetCustomEmojiImageRequestObject{Name: "shipit", Params: api.GetCustomEmojiImageParams{Still: new(true)}})
	apitest.Answer(t, got)
	r, ok := got.(api.GetCustomEmojiImage200AsteriskResponse)
	if err != nil || !ok {
		t.Fatalf("image: %+v, %v", got, err)
	}
	body, _ := io.ReadAll(r.Body)
	if c, ok := r.Body.(io.Closer); ok {
		_ = c.Close()
	}
	if r.ContentType != "image/png" || r.Headers.XContentTypeOptions != "nosniff" || r.Headers.ContentSecurityPolicy == "" || !bytes.Equal(body, img) {
		t.Errorf("image: %s %+v", r.ContentType, r.Headers)
	}
	deleteCustomEmoji, err := h.DeleteCustomEmoji(ctx, api.DeleteCustomEmojiRequestObject{Name: "shipit"})
	apitest.Answer(t, deleteCustomEmoji)
	if err != nil {
		t.Errorf("delete: %v", err)
	}
	getCustomEmojiImage, err := h.GetCustomEmojiImage(ctx, api.GetCustomEmojiImageRequestObject{Name: "shipit"})
	apitest.Answer(t, getCustomEmojiImage)
	if !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("deleted: %v", err)
	}
}

// A person's export lists the custom emoji they added, as the contract
// describes them; their erasure keeps them, a demo visitor's removes them.
func TestThePersonalPartExportsAndErasesTheEmoji(t *testing.T) {
	s := service()
	person := uuid.NewV7()
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: person, Role: identity.RoleMember})
	if _, err := s.Add(ctx, "shipit", bytes.NewReader(square(t))); err != nil {
		t.Fatal(err)
	}
	part := httpapi.Personal(s)
	if part.Stage != module.StageData {
		t.Error("an emoji acts in nobody's name: it erases after the core")
	}
	got := moduletest.Export(t, "emoji", part, person)
	if len(got.CustomEmoji) != 1 || got.CustomEmoji[0].Name != "shipit" || got.CustomEmoji[0].ContentType != "image/png" ||
		got.CustomEmoji[0].CreatedAt.After(time.Now()) {
		t.Errorf("exported %+v", got.CustomEmoji)
	}
	if err := part.Erase(t.Context(), module.Erasure{Person: person}); err != nil {
		t.Fatal(err)
	}
	if got := moduletest.Export(t, "emoji", part, person); len(got.CustomEmoji) != 1 {
		t.Errorf("a person's erasure took the workspace's emoji: %+v", got.CustomEmoji)
	}
	if err := part.Erase(t.Context(), module.Erasure{Person: person, Visitor: true}); err != nil {
		t.Fatal(err)
	}
	if got := moduletest.Export(t, "emoji", part, person); len(got.CustomEmoji) != 0 {
		t.Errorf("after a visitor's erasure %+v", got.CustomEmoji)
	}
}
