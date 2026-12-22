// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package directory_test

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"maps"
	"net/url"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	idpeople "github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/directory"
)

func TestTheDirectoryNamesPlacesAsThePersonSeesThem(t *testing.T) {
	accounts := identitytest.NewStore()
	ada := member("ada@example.org", "Ada")
	bob := member("bob@example.org", "Bob Berger")
	for _, u := range []identity.User{ada, bob} {
		if err := accounts.InsertUser(t.Context(), u); err != nil {
			t.Fatal(err)
		}
	}
	core, err := identity.NewService(accounts, identitytest.NewCeremonies(), &identitytest.Authenticator{},
		identity.Settings{PublicURL: &url.URL{Scheme: "https", Host: "chat.example"}, Limits: identitytest.Limits})
	if err != nil {
		t.Fatal(err)
	}
	people := idpeople.New(core, accounts)
	store := chattest.NewStore()
	chats := chattest.WithParts(chat.NewService(store, core, membackend.New()), store)
	asAda := identity.WithPrincipal(t.Context(), identity.Principal{UserID: ada.ID, Role: ada.Role, SessionID: uuid.NewV7()})
	general, err := chats.CreateChannel(asAda, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	secret, err := chats.CreateChannel(asAda, channels.NewChannel{Name: "secret", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	dm, err := chats.OpenDirect(asAda, []uuid.UUID{bob.ID})
	if err != nil {
		t.Fatal(err)
	}
	d := directory.Directory{People: people, Chats: chats}
	names, err := d.Places(t.Context(), ada.ID, []uuid.UUID{general.ID, dm.ID})
	if err != nil || names[general.ID] != "#general" || names[dm.ID] != "Bob Berger" {
		t.Errorf("ada sees %v, %v", names, err)
	}
	if names, err := d.Places(t.Context(), bob.ID, []uuid.UUID{secret.ID, dm.ID}); err != nil || len(names) != 1 || names[dm.ID] != "Ada" {
		t.Errorf("bob sees %v, %v; not the private channel", names, err)
	}
	c, err := d.Contact(t.Context(), bob.ID)
	if err != nil || c.Email != "bob@example.org" || c.Language != "en" {
		t.Errorf("contact %+v, %v", c, err)
	}
	if _, err := d.Contact(t.Context(), uuid.NewV7()); !errors.Is(err, delivery.ErrNotFound) {
		t.Errorf("nobody: %v", err)
	}
}

// A push names who sent it as the person sees them: a person, an
// assistant or a service account, and a disabled account by its name,
// as its conversations are named; an erased account is named by nobody.
func TestTheDirectoryNamesSendersAsThePersonSeesThem(t *testing.T) {
	accounts := identitytest.NewStore()
	ada := member("ada@example.org", "Ada")
	bob := member("bob@example.org", "Bob Berger")
	helper := identity.User{ID: uuid.NewV7(), Kind: identity.KindAssistant, DisplayName: "Helper", Role: identity.RoleMember,
		OwnerID: &bob.ID, CreatedAt: time.Now()}
	carl := member("carl@example.org", "Carl Castro")
	carl.Disabled = true
	dora := member("dora@example.org", "Dora Diaz")
	for _, u := range []identity.User{ada, bob, helper, carl, dora} {
		if err := accounts.InsertUser(t.Context(), u); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := accounts.EraseUser(t.Context(), dora.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	d := directory.Directory{People: idpeople.New(newCore(t, accounts), accounts)}
	names, err := d.Actors(t.Context(), ada.ID, []uuid.UUID{bob.ID, helper.ID, carl.ID, dora.ID})
	want := map[uuid.UUID]delivery.Actor{
		bob.ID:    {Name: "Bob Berger", Kind: identity.KindPerson},
		helper.ID: {Name: "Helper", Kind: identity.KindAssistant},
		carl.ID:   {Name: "Carl Castro", Kind: identity.KindPerson},
	}
	if err != nil || !maps.Equal(names, want) {
		t.Errorf("ada sees %v, %v; want %v", names, err, want)
	}
	_, err = d.Actors(t.Context(), dora.ID, []uuid.UUID{bob.ID})
	if err == nil {
		t.Error("an erased account was told a name")
	}
}

// A guest sees only the people it shares a channel with (docs/explanation/guests.md), so a
// push to a guest names nobody else: the directory asks as the guest, not
// as anyone who sees more.
func TestTheDirectoryNamesAGuestOnlyItsCoMembers(t *testing.T) {
	accounts := identitytest.NewStore()
	gina := member("gina@example.org", "Gina Guest")
	gina.Role = identity.RoleGuest
	ada := member("ada@example.org", "Ada")
	bob := member("bob@example.org", "Bob Berger")
	for _, u := range []identity.User{gina, ada, bob} {
		if err := accounts.InsertUser(t.Context(), u); err != nil {
			t.Fatal(err)
		}
	}
	shared := identitytest.Readable{uuid.NewV7(): {gina.ID, ada.ID}, uuid.NewV7(): {ada.ID, bob.ID}}
	d := directory.Directory{People: idpeople.New(newCore(t, accounts, identity.WithChannels(shared)), accounts)}
	names, err := d.Actors(t.Context(), gina.ID, []uuid.UUID{ada.ID, bob.ID})
	if err != nil || len(names) != 1 || names[ada.ID].Name != "Ada" {
		t.Errorf("the guest sees %v, %v; want Ada only, not Bob", names, err)
	}
}

// newCore is identity's core on accounts.
func newCore(t *testing.T, accounts *identitytest.Store, opts ...identity.Option) *identity.Service {
	t.Helper()
	core, err := identity.NewService(accounts, identitytest.NewCeremonies(), &identitytest.Authenticator{},
		identity.Settings{PublicURL: &url.URL{Scheme: "https", Host: "chat.example"}, Limits: identitytest.Limits}, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return core
}

// member is a person of the workspace, a member, with email and name.
func member(email, name string) identity.User {
	return identity.User{
		ID: uuid.NewV7(), Kind: identity.KindPerson, Email: email, DisplayName: name, Role: identity.RoleMember, CreatedAt: time.Now(),
	}
}

func TestTheBrandIsTheWorkspacesNameAndMailLogo(t *testing.T) {
	store := identitytest.NewStore()
	core, err := identity.NewService(store, identitytest.NewCeremonies(), &identitytest.Authenticator{},
		identity.Settings{PublicURL: &url.URL{Scheme: "https", Host: "chat.example"}, Limits: identitytest.Limits})
	if err != nil {
		t.Fatal(err)
	}
	d := directory.Directory{Workspace: core, Logos: pictures.New(core, store)}
	plain, err := d.Brand(t.Context())
	if err != nil || plain.Name == "" || plain.Logo != nil {
		t.Errorf("brand without a logo %+v, %v", plain, err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 200, 100))
	var stored bytes.Buffer
	if err := png.Encode(&stored, img); err != nil {
		t.Fatal(err)
	}
	if err := store.SetWorkspaceLogo(t.Context(), pictures.Logo{PNG: stored.Bytes(), UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	branded, err := d.Brand(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(branded.Logo))
	if err != nil || cfg.Width != pictures.MailLogoSide {
		t.Errorf("mail logo %dx%d, %v", cfg.Width, cfg.Height, err)
	}
}
