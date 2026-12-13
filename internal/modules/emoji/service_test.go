// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package emoji_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/color/palette"
	"image/gif"
	"image/png"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji/emojitest"
)

// rules are the workspace's, which a test changes.
type rules struct{ w identity.Workspace }

func (r *rules) Workspace(context.Context) (identity.Workspace, error) { return r.w, nil }

// harness is the service on in-memory adapters, with chat's transfer
// slots on the same blob store.
type harness struct {
	t       *testing.T
	store   *emojitest.Store
	blobs   *membackend.Backend
	rules   *rules
	audit   *audittest.Recorder
	now     time.Time
	service *emoji.Service
}

func newHarness(t *testing.T) *harness {
	h := &harness{t: t, store: emojitest.NewStore(), blobs: membackend.New(), audit: &audittest.Recorder{},
		rules: &rules{w: identity.Workspace{EmojiCreation: identity.WhoEveryone}}, now: time.Now()}
	h.build(h.blobs)
	return h
}

// build builds the service on blobs.
func (h *harness) build(blobs storage.Storage) {
	h.service = emoji.NewService(emoji.Ports{
		Store: h.store, Blobs: blobs, Chat: chattest.NewFiles(blobs),
		Workspace: h.rules, Audit: h.audit, Detect: http.DetectContentType, Now: func() time.Time { return h.now },
	})
}

// person is the context of a new account with role.
func (h *harness) person(role identity.Role) (context.Context, uuid.UUID) {
	id := uuid.NewV7()
	return identity.WithPrincipal(h.t.Context(), identity.Principal{UserID: id, Role: role}), id
}

func (h *harness) member() (context.Context, uuid.UUID) { return h.person(identity.RoleMember) }

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// gifOf is a square GIF of frames frames.
func gifOf(t *testing.T, side, frames int) []byte {
	t.Helper()
	anim := &gif.GIF{}
	for i := range frames {
		frame := image.NewPaletted(image.Rect(0, 0, side, side), palette.Plan9)
		frame.SetColorIndex(i%side, 0, uint8(i+1))
		anim.Image = append(anim.Image, frame)
		anim.Delay = append(anim.Delay, 10)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, anim); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func (h *harness) addEmoji(ctx context.Context, name string, data []byte) emoji.CustomEmoji {
	h.t.Helper()
	e, err := h.service.Add(ctx, name, bytes.NewReader(data))
	if err != nil {
		h.t.Fatalf("add :%s:: %v", name, err)
	}
	return e
}

// An emoji added is listed, told to everyone, audited and known to
// chat's port; deleted, its images go and the port forgets it.
func TestAMemberAddsACustomEmojiAndDeletesIt(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.member()
	e := h.addEmoji(ada, "shipit", gifOf(t, 32, 3))
	if e.ContentType != "image/gif" || !e.Animated || e.CreatedBy != adaID || e.Token() != ":shipit:" {
		t.Errorf("emoji %+v", e)
	}
	list, _, canAdd, err := h.service.List(ada, "", 0)
	if err != nil || len(list) != 1 || list[0].Name != "shipit" || !canAdd {
		t.Errorf("list %+v %v %v", list, canAdd, err)
	}
	if got := h.store.Events(); !slices.ContainsFunc(got, func(ev chat.Event) bool {
		return ev.Type == emoji.EventChanged && ev.Topic == chat.PublicChannels
	}) {
		t.Errorf("events %+v", got)
	}
	if entries := h.audit.Entries(); len(entries) == 0 || entries[len(entries)-1].Action != audit.EmojiAdded || entries[len(entries)-1].Target != "emoji/shipit" {
		t.Errorf("audit %+v", entries)
	}
	if has, err := h.service.Has(ada, "shipit"); err != nil || !has {
		t.Errorf("the port: %v, %v", has, err)
	}

	if err := h.service.Delete(ada, "shipit"); err != nil {
		t.Fatal(err)
	}
	if has, err := h.service.Has(ada, "shipit"); err != nil || has {
		t.Errorf("the port after the delete: %v, %v", has, err)
	}
	if h.blobs.Len() != 0 {
		t.Errorf("%d images outlived their emoji", h.blobs.Len())
	}
}

func TestAStillOfAnAnimatedEmojiIsServedForReducedMotion(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.member()
	h.addEmoji(ada, "spin", gifOf(t, 16, 2))
	h.addEmoji(ada, "dot", pngOf(t, 16, 16))
	for _, tc := range []struct {
		name, want string
		still      bool
	}{{"spin", "image/gif", false}, {"spin", "image/png", true}, {"dot", "image/png", true}} {
		_, contentType, body, err := h.service.Image(ada, tc.name, tc.still)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		data, _ := io.ReadAll(body)
		_ = body.Close()
		if contentType != tc.want || len(data) == 0 {
			t.Errorf("%s still=%v: %s, %d bytes", tc.name, tc.still, contentType, len(data))
		}
	}
	if _, _, _, err := h.service.Image(ada, "gone", false); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("no such emoji: %v, want ErrNotFound", err)
	}
}

func TestAnEmojiImageMustBeASmallSquareImage(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.member()
	h.addEmoji(ada, "taken", pngOf(t, 8, 8))
	big := append(pngOf(t, 8, 8), make([]byte, emoji.MaxSize)...)
	for name, tc := range map[string]struct {
		name string
		data []byte
		want error
	}{
		"svg":        {"logo", []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), chat.ErrInvalidInput},
		"not square": {"wide", pngOf(t, 16, 8), chat.ErrInvalidInput},
		"too wide":   {"huge", pngOf(t, 600, 600), chat.ErrInvalidInput},
		"too large":  {"heavy", big, chat.ErrTooLarge},
		"bad name":   {"Ship It", pngOf(t, 8, 8), chat.ErrInvalidInput},
		"taken":      {"taken", pngOf(t, 8, 8), chat.ErrConflict},
		"broken":     {"broken", []byte("\x89PNG\r\n\x1a\n" + strings.Repeat("x", 40)), chat.ErrInvalidInput},
	} {
		if _, err := h.service.Add(ada, tc.name, bytes.NewReader(tc.data)); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
}

func TestAdminsRestrictAndDeleteCustomEmoji(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.member()
	bob, _ := h.member()
	admin, adminID := h.person(identity.RoleAdmin)
	h.addEmoji(ada, "mine", pngOf(t, 8, 8))
	if err := h.service.Delete(bob, "mine"); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("someone else's: %v, want ErrForbidden", err)
	}

	h.rules.w.EmojiCreation = identity.WhoAdmins
	if _, err := h.service.Add(bob, "bobs", bytes.NewReader(pngOf(t, 8, 8))); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a member, admins only: %v, want ErrForbidden", err)
	}
	if _, _, canAdd, _ := h.service.List(bob, "", 0); canAdd {
		t.Error("the list offers a member to add one")
	}
	h.addEmoji(admin, "admins", pngOf(t, 8, 8))
	if err := h.service.Delete(admin, "mine"); err != nil {
		t.Errorf("an admin deletes any: %v", err)
	}
	// A key limited to channels changes nothing of the whole workspace.
	limited := identity.WithPrincipal(t.Context(), identity.Principal{UserID: adminID, Role: identity.RoleAdmin, KeyID: uuid.NewV7(),
		Scopes: []string{identity.ScopeChatAdminWrite}, Channels: []uuid.UUID{}}.ForOperation(identity.ScopeChatWrite))
	if _, err := h.service.Add(limited, "keys", bytes.NewReader(pngOf(t, 8, 8))); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a limited key adds: %v, want ErrForbidden", err)
	}
	if err := h.service.Delete(limited, "admins"); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a limited key deletes: %v, want ErrForbidden", err)
	}
}

// A GIF of one frame does not move; one of more frames does.
func TestOnlyAGifOfMoreFramesIsAnimated(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.member()
	if e := h.addEmoji(ada, "still", gifOf(t, 16, 1)); e.Animated {
		t.Error("one frame counts as animated")
	}
	if e := h.addEmoji(ada, "moving", gifOf(t, 16, 4)); !e.Animated {
		t.Error("four frames count as still")
	}
}

// The export names the emoji one added; a person's erasure keeps them, a
// demo visitor's removes them with their images.
func TestAddedByAndAVisitorsErasure(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.member()
	visitor, visitorID := h.member()
	h.addEmoji(ada, "adas", pngOf(t, 8, 8))
	h.addEmoji(visitor, "visitors", gifOf(t, 8, 2))
	if added, err := h.service.AddedBy(ada, adaID); err != nil || len(added) != 1 || added[0].Name != "adas" {
		t.Errorf("Ada's emoji %+v, %v", added, err)
	}
	for range 2 { // it may run again
		if err := h.service.EraseVisitor(t.Context(), visitorID); err != nil {
			t.Fatal(err)
		}
	}
	if left, _, _, _ := h.service.List(ada, "", 0); len(left) != 1 || left[0].Name != "adas" || h.blobs.Len() != 1 {
		t.Errorf("after the visit: %+v, %d blobs", left, h.blobs.Len())
	}
}

func TestAnImportedEmojiIsKeptOnceAndCheckedLikeAnUpload(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.member()
	image := gifOf(t, 32, 2)
	in := emoji.Imported{Name: "party_parrot", ContentType: "image/gif", Image: image, CreatedBy: adaID}
	for _, want := range []bool{true, false} {
		created, err := h.service.Import(t.Context(), in)
		if err != nil || created != want {
			t.Fatalf("import, created %v: %v %v", want, created, err)
		}
	}
	list, _, _, err := h.service.List(ada, "", 0)
	if err != nil || len(list) != 1 || !list[0].Animated || list[0].CreatedBy != adaID {
		t.Errorf("list %+v %v", list, err)
	}
	for name, bad := range map[string]emoji.Imported{
		"wide":     {Name: "wide", ContentType: "image/png", Image: pngOf(t, 64, 32)},
		"lying":    {Name: "lying", ContentType: "image/png", Image: image},
		"bad name": {Name: "Bad Name", ContentType: "image/gif", Image: image},
	} {
		if _, err := h.service.Import(t.Context(), bad); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A person adds custom emoji up to their cap and the workspace up to its
// own; the list pages by name.
func TestCustomEmojiAreCappedAndPaged(t *testing.T) {
	h := newHarness(t)
	h.service = emoji.NewService(emoji.Ports{
		Store: h.store, Blobs: h.blobs, Chat: chattest.NewFiles(h.blobs), Workspace: h.rules, Audit: h.audit,
		Detect: http.DetectContentType, Max: 3, MaxPerPerson: 2,
	})
	ada, _ := h.member()
	bob, _ := h.member()
	h.addEmoji(ada, "aa", pngOf(t, 8, 8))
	h.addEmoji(ada, "bb", pngOf(t, 8, 8))
	if _, err := h.service.Add(ada, "cc", bytes.NewReader(pngOf(t, 8, 8))); !errors.Is(err, emoji.ErrFull) {
		t.Errorf("Ada's third: %v", err)
	}
	h.addEmoji(bob, "cc", pngOf(t, 8, 8))
	if _, err := h.service.Add(bob, "dd", bytes.NewReader(pngOf(t, 8, 8))); !errors.Is(err, emoji.ErrFull) {
		t.Errorf("the workspace's fourth: %v", err)
	}
	page, next, _, err := h.service.List(ada, "", 2)
	if err != nil || len(page) != 2 || next != "bb" {
		t.Fatalf("first page %v, %q, %v", page, next, err)
	}
	page, next, _, err = h.service.List(ada, next, 2)
	if err != nil || len(page) != 1 || page[0].Name != "cc" || next != "" {
		t.Errorf("last page %v, %q, %v", page, next, err)
	}
}

// addedMeanwhile is a store on which, right after the service counted
// the emoji, another add of the same person stores one.
type addedMeanwhile struct {
	*emojitest.Store
	other emoji.CustomEmoji
}

func (s *addedMeanwhile) List(ctx context.Context) ([]emoji.CustomEmoji, error) {
	all, err := s.Store.List(ctx)
	if err == nil {
		err = s.Insert(ctx, s.other, func(int, int) error { return nil })
	}
	return all, err
}

// Two adds of one person that both counted below the cap store only one:
// the insert counts again.
func TestCustomEmojiCapsHoldForAddsAtOnce(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.member()
	store := &addedMeanwhile{Store: h.store, other: emoji.CustomEmoji{ID: uuid.NewV7(), Name: "other", ContentType: "image/png", CreatedBy: adaID}}
	h.service = emoji.NewService(emoji.Ports{
		Store: store, Blobs: h.blobs, Chat: chattest.NewFiles(h.blobs), Workspace: h.rules, Audit: h.audit,
		Detect: http.DetectContentType, Max: 3, MaxPerPerson: 1,
	})
	if _, err := h.service.Add(ada, "mine", bytes.NewReader(pngOf(t, 8, 8))); !errors.Is(err, emoji.ErrFull) {
		t.Errorf("the second add at once: %v, want ErrFull", err)
	}
	if _, err := h.store.ByName(t.Context(), "mine"); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("the refused emoji: %v, want ErrNotFound", err)
	}
}
