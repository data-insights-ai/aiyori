// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
)

// A membership names who added it, so only that add is taken back
// (TakeBackAdd); one who joined names nobody.
func TestAMembershipNamesWhoAddedIt(t *testing.T) {
	e := newEmbeddings(t)
	c, err := e.service.CreateChannel(e.asAda, channels.NewChannel{Name: "adds", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	adder, added, joined := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	for _, m := range []chat.Member{
		{ChannelID: c.ID, UserID: added, Role: chat.RoleMember, AddedBy: adder},
		{ChannelID: c.ID, UserID: joined, Role: chat.RoleMember},
	} {
		if err := e.app.InsertMember(t.Context(), m); err != nil {
			t.Fatal(err)
		}
	}
	got, err := e.app.Member(t.Context(), c.ID, added)
	if err != nil || got.AddedBy != adder {
		t.Errorf("added: %+v %v", got, err)
	}
	got, err = e.app.Member(t.Context(), c.ID, joined)
	if err != nil || got.AddedBy != (uuid.UUID{}) {
		t.Errorf("joined: %+v %v", got, err)
	}
}
