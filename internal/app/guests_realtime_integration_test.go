// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package app

import (
	"context"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A guest follows its own channel, public or not, and is refused a public
// channel it is not in and the public list, the directory and people,
// against PostgreSQL with identity telling chat who is a guest (docs/explanation/guests.md).
func TestAGuestIsRefusedThePublicTopicsAgainstPostgreSQL(t *testing.T) {
	s := newChatWorld(t)
	rt, address := liveRealtime(t, s)
	gus := s.account("Gus", identity.RoleGuest)
	gusP, err := identity.PrincipalFrom(gus)
	if err != nil {
		t.Fatal(err)
	}
	adaP, _ := identity.PrincipalFrom(s.ada)
	adaP.Role = identity.RoleAdmin
	admin := identity.WithPrincipal(context.Background(), adaP)
	general := must(s.rooms.CreateChannel(s.ada, channels.NewChannel{Name: "general", Kind: chat.KindPublic}))(t)
	lobby := must(s.rooms.CreateChannel(s.ada, channels.NewChannel{Name: "lobby", Kind: chat.KindPublic}))(t)
	project := must(s.rooms.CreateChannel(s.ada, channels.NewChannel{Name: "project", Kind: chat.KindPrivate}))(t)
	for _, c := range []uuid.UUID{lobby.ID, project.ID} {
		must(s.rooms.AddMember(admin, c, gusP.UserID))(t)
	}
	c := dialRealtime(t, address)
	current, _ := token(t, rt.Tokens, gusP)
	// Its own topic comes from the server; the rest it asks for.
	f := c.call("connect", map[string]any{"token": current})
	if f.Error != nil || f.Connect == nil || len(f.Connect.Subs) != 1 {
		t.Fatalf("connect: %+v %+v, want the guest's own topic alone", f.Error, f.Connect)
	}
	if _, own := f.Connect.Subs[chat.UserTopic(gusP.UserID)]; !own {
		t.Errorf("the server subscribed the guest to %v", f.Connect.Subs)
	}
	for channel, allowed := range map[string]bool{
		chat.ChannelTopic(project.ID): true,
		chat.ChannelTopic(lobby.ID):   true,
		chat.ChannelTopic(general.ID): false,
		chat.PublicChannels:           false,
		identity.DirectoryTopic:       false,
	} {
		if err := c.call("subscribe", map[string]any{"channel": channel}).Error; (err == nil) != allowed {
			t.Errorf("%s: allowed = %v, want %v (%+v)", channel, err == nil, allowed, err)
		}
	}
}
