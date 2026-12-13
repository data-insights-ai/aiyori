// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package directory_test

import (
	"errors"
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

// member is a person of the workspace, a member, with email and name.
func member(email, name string) identity.User {
	return identity.User{
		ID: uuid.NewV7(), Kind: identity.KindPerson, Email: email, DisplayName: name, Role: identity.RoleMember, CreatedAt: time.Now(),
	}
}
