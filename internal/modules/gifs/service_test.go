// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package gifs_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/crypto/v2/envelope"
	"github.com/bds421/rho-kit/crypto/v2/envelope/kekstatic"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/gifs"
	"github.com/data-insights-ai/aiyori/internal/modules/gifs/gifstest"
)

type harness struct {
	service  *gifs.Service
	store    *gifstest.Store
	provider *gifstest.Provider
	log      *audittest.Recorder
	member   context.Context
	admin    context.Context
}

func newHarness(t *testing.T, found ...gifs.Gif) harness {
	t.Helper()
	kek, err := kekstatic.NewKEK("test", bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	h := harness{store: &gifstest.Store{}, provider: &gifstest.Provider{Found: found}, log: &audittest.Recorder{}}
	h.service = gifs.NewService(gifs.Ports{
		Store: h.store, Providers: map[string]gifs.Provider{gifs.DefaultProvider: h.provider},
		Sealer: envelope.NewBox(kek, "test"), Audit: h.log,
	})
	h.member = identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleMember})
	h.admin = identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin})
	return h
}

func (h harness) enable(t *testing.T) {
	t.Helper()
	on, key := true, "giphy-key-1234"
	if _, err := h.service.Update(h.admin, gifs.Change{Enabled: &on, Key: &key}); err != nil {
		t.Fatal(err)
	}
}

func TestGifSearchIsOffUntilAnAdminEnablesIt(t *testing.T) {
	h := newHarness(t, gifs.Gif{ID: "abc", Title: "Dancing cat", Width: 200, Height: 200}, gifs.Gif{ID: "def"})
	if s, err := h.service.Settings(h.member); err != nil || s.Enabled || s.KeySet || s.Provider != "giphy" {
		t.Errorf("a new workspace: %+v, %v", s, err)
	}
	gifsOff(t, h.service, h.member)

	on, key := true, "giphy-key-1234"
	if _, err := h.service.Update(h.member, gifs.Change{Enabled: &on, Key: &key}); !errors.Is(err, gifs.ErrForbidden) {
		t.Errorf("a member: %v, want ErrForbidden", err)
	}
	if _, err := h.service.Update(h.admin, gifs.Change{Enabled: &on}); !errors.Is(err, gifs.ErrInvalidInput) {
		t.Errorf("enabled without a key: %v, want ErrInvalidInput", err)
	}
	s, err := h.service.Update(h.admin, gifs.Change{Enabled: &on, Key: &key})
	if err != nil || !s.Enabled || !s.KeySet {
		t.Fatalf("enable: %+v, %v", s, err)
	}
	stored, _ := h.store.Config(t.Context())
	if bytes.Contains(stored.SealedKey, []byte(key)) {
		t.Error("the key is stored in the clear")
	}
	if h.store.Changes() != 1 {
		t.Errorf("changes told %d", h.store.Changes())
	}
	if entries := h.log.Entries(); len(entries) != 1 || entries[0].Action != audit.GifProviderUpdated || entries[0].Details["fields"] != "key,enabled" {
		t.Errorf("audit %+v", entries)
	}

	found, err := h.service.Search(h.member, "  cat ")
	if err != nil || len(found) != 2 || found[1].Title != "GIF" {
		t.Fatalf("search: %+v, %v", found, err)
	}
	if asked := h.provider.Searches(); len(asked) != 1 || asked[0] != (gifstest.Search{Key: key, Query: "cat", Limit: 24}) {
		t.Errorf("the provider got %+v", asked)
	}
	if body := gifImage(t, h.service, h.member, "abc"); body != "GIF89aabc still" {
		t.Errorf("image %q", body)
	}
	if _, err := h.service.Image(h.member, "../etc", false); !errors.Is(err, gifs.ErrNotFound) {
		t.Errorf("an id that is none: %v, want ErrNotFound", err)
	}

	off := false
	if _, err := h.service.Update(h.admin, gifs.Change{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	gifsOff(t, h.service, h.member)
}

// gifImage reads the still of a GIF through the service.
func gifImage(t *testing.T, s *gifs.Service, ctx context.Context, id string) string {
	t.Helper()
	img, err := s.Image(ctx, id, true)
	if err != nil {
		t.Fatal(err)
	}
	defer img.Body.Close() //nolint:errcheck // read-only
	body, _ := io.ReadAll(img.Body)
	if img.Length != int64(len(body)) {
		t.Errorf("length %d of %d bytes", img.Length, len(body))
	}
	return string(body)
}

// gifsOff checks that nothing of GIF search answers.
func gifsOff(t *testing.T, s *gifs.Service, ctx context.Context) {
	t.Helper()
	if _, err := s.Search(ctx, "cat"); !errors.Is(err, gifs.ErrNotFound) {
		t.Errorf("search while off: %v, want ErrNotFound", err)
	}
	if _, err := s.Image(ctx, "abc", false); !errors.Is(err, gifs.ErrNotFound) {
		t.Errorf("image while off: %v, want ErrNotFound", err)
	}
}

// A caller holds at most two images at once; a third is refused at once,
// not queued, and a closed one frees its slot.
func TestACallerPassesOnTwoImagesAtOnce(t *testing.T) {
	h := newHarness(t)
	h.enable(t)
	first, err := h.service.Image(h.member, "abc", false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := h.service.Image(h.member, "abc", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.Image(h.member, "abc", false); !errors.Is(err, gifs.ErrBusy) {
		t.Errorf("a third: %v, want ErrBusy", err)
	}
	if _, err := h.service.Image(h.admin, "abc", false); err != nil {
		t.Errorf("another caller: %v", err)
	}
	_ = first.Body.Close()
	if third, err := h.service.Image(h.member, "abc", false); err != nil {
		t.Errorf("after a close: %v", err)
	} else {
		_ = third.Body.Close()
	}
	_ = second.Body.Close()
}

func TestASearchNeedsText(t *testing.T) {
	h := newHarness(t)
	for _, q := range []string{"", "   ", string(bytes.Repeat([]byte("a"), 101))} {
		if _, err := h.service.Search(h.member, q); !errors.Is(err, gifs.ErrInvalidInput) {
			t.Errorf("%q: %v, want ErrInvalidInput", q, err)
		}
	}
}

// A provider's id goes into the posted Markdown, so one that is not a
// plain id never reaches the caller.
func TestResultsWithIdsThatAreNoneAreDropped(t *testing.T) {
	h := newHarness(t, gifs.Gif{ID: "ok1", Title: "kept"}, gifs.Gif{ID: "x)(javascript:alert(1)"}, gifs.Gif{ID: "a b"}, gifs.Gif{ID: ""}, gifs.Gif{ID: "../etc"})
	h.enable(t)
	found, err := h.service.Search(h.member, "cat")
	if err != nil || len(found) != 1 || found[0].ID != "ok1" {
		t.Errorf("found %+v, %v", found, err)
	}
}

// A demo instance sends nothing out: enabling is refused, and search
// answers as while off.
func TestADemoInstanceKeepsGifSearchOff(t *testing.T) {
	demo := gifs.NewService(gifs.Ports{Store: &gifstest.Store{}, Demo: true})
	h := newHarness(t)
	on := true
	if _, err := demo.Update(h.admin, gifs.Change{Enabled: &on}); !errors.Is(err, gifs.ErrForbidden) {
		t.Errorf("enable: %v, want ErrForbidden", err)
	}
	gifsOff(t, demo, h.member)
}

func TestAGifPostsAsAnImageOfTheApiWithItsTitleAndSize(t *testing.T) {
	for title, want := range map[string]string{
		"Dancing cat":       "![Dancing cat](/api/v1/gifs/abc/image)",
		"a ](x) [b\n*c*":    `![a \]\(x\) \[b \*c\*](/api/v1/gifs/abc/image)`,
		"<@user> `code` _x": "![\\<\\@user\\> \\`code\\` \\_x](/api/v1/gifs/abc/image)",
	} {
		if got := gifs.Markdown(gifs.Gif{ID: "abc", Title: title}); got != want {
			t.Errorf("%q: %s, want %s", title, got, want)
		}
	}
	if got, want := gifs.Markdown(gifs.Gif{ID: "abc", Title: "Cat", Width: 356, Height: 200}), "![Cat](/api/v1/gifs/abc/image#356x200)"; got != want {
		t.Errorf("with a size: %s, want %s", got, want)
	}
}

// The composer's menu offers /gif only while GIF search is on, not in an
// encrypted channel; running it on the server points to searchGifs.
func TestTheGifCommandIsListedOnlyWhileGifSearchIsOn(t *testing.T) {
	h := newHarness(t)
	commands := gifs.NewCommands(h.service)
	p, _ := identity.PrincipalFrom(h.member)
	at := module.SlashContext{Caller: p, Channel: chat.ChannelView{Kind: chat.KindPublic}}
	listed := func(at module.SlashContext) bool {
		list, err := commands.Commands(h.member, at)
		return err == nil && len(list) == 1 && list[0].Name == "gif"
	}
	if listed(at) {
		t.Error("/gif listed while off")
	}
	h.enable(t)
	if !listed(at) {
		t.Error("/gif missing while on")
	}
	if listed(module.SlashContext{Caller: p, Channel: chat.ChannelView{Kind: chat.KindPublic, Encrypted: true}}) {
		t.Error("/gif listed in an encrypted channel")
	}
	if _, ok, err := commands.Run(h.member, at, module.SlashRun{Name: "gif", Arguments: "cat"}); !ok || !errors.Is(err, gifs.ErrInvalidInput) {
		t.Errorf("run /gif: %v, %v, want ErrInvalidInput", ok, err)
	}
	if _, ok, _ := commands.Run(h.member, at, module.SlashRun{Name: "me"}); ok {
		t.Error("/me is not the module's")
	}
}
