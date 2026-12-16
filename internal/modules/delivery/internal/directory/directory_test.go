// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package directory_test

import (
	"bytes"
	"errors"
	"image"
	"image/png"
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
// assistant or a service account; a disabled account, an erased one
// (gone) and one the person may not see are named by nobody.
func TestTheDirectoryNamesSendersAsThePersonSeesThem(t *testing.T) {
	accounts := identitytest.NewStore()
	ada := member("ada@example.org", "Ada")
	bob := member("bob@example.org", "Bob Berger")
	helper := identity.User{ID: uuid.NewV7(), Kind: identity.KindAssistant, DisplayName: "Helper", Role: identity.RoleMember,
		OwnerID: &bob.ID, CreatedAt: time.Now()}
	carl := member("carl@example.org", "Carl")
	carl.Disabled = true
	for _, u := range []identity.User{ada, bob, helper, carl} {
		if err := accounts.InsertUser(t.Context(), u); err != nil {
			t.Fatal(err)
		}
	}
	core, err := identity.NewService(accounts, identitytest.NewCeremonies(), &identitytest.Authenticator{},
		identity.Settings{PublicURL: &url.URL{Scheme: "https", Host: "chat.example"}, Limits: identitytest.Limits})
	if err != nil {
		t.Fatal(err)
	}
	d := directory.Directory{People: idpeople.New(core, accounts)}
	erased := uuid.NewV7()
	names, err := d.Actors(t.Context(), ada.ID, []uuid.UUID{bob.ID, helper.ID, carl.ID, erased})
	if err != nil || len(names) != 2 || names[bob.ID] != "Bob Berger" || names[helper.ID] != "Helper" {
		t.Errorf("ada sees %v, %v; want Bob and his assistant only", names, err)
	}
	if _, err := d.Actors(t.Context(), erased, []uuid.UUID{bob.ID}); err == nil {
		t.Error("an account that is gone named someone")
	}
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
