// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/chat/sidebar"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// A sidebar is stored, read back and replaced, and lists only the
// conversations its person is in, as the app login.
func TestASidebarAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true, bob: true}, membackend.New(),
		chat.WithClock(func() time.Time { return time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC) }))
	rooms := channels.New(service, store)
	sidebars := sidebar.New(service, store)
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	asBob := identity.WithPrincipal(context.Background(), identity.Principal{UserID: bob, Role: identity.RoleMember})
	general := must(rooms.CreateChannel(asAda, channels.NewChannel{Name: "general", Kind: chat.KindPublic}))(t)
	bobs := must(rooms.CreateChannel(asBob, channels.NewChannel{Name: "bobs", Kind: chat.KindPrivate}))(t)

	if sb := must(sidebars.MySidebar(asAda))(t); len(sb.Sections) != 3 {
		t.Fatalf("a new sidebar %+v", sb)
	}
	sections := sidebar.DefaultSections()
	sections[0].ChannelIDs = []uuid.UUID{general.ID, bobs.ID}
	sections[1].Collapsed = true
	sections = append(sections, sidebar.Section{Kind: sidebar.SectionCustom, Name: "Later", Sort: sidebar.SortUnread})
	set := must(sidebars.SetMySidebar(asAda, sections, nil))(t)
	if _, err := sidebars.SetMySidebar(asAda, sections, nil); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a second first sidebar: %v, want ErrConflict", err)
	}
	got := must(sidebars.MySidebar(asAda))(t)
	if !slices.Equal(got.Sections[0].ChannelIDs, []uuid.UUID{general.ID}) || !got.Sections[1].Collapsed ||
		got.Sections[3].ID != set.Sections[3].ID || got.Sections[3].Name != "Later" || got.Sections[3].Sort != sidebar.SortUnread {
		t.Errorf("read back %+v, want %+v without bob's channel", got.Sections, set.Sections)
	}
	sections = set.Sections[:3]
	sections[0].ChannelIDs = nil
	replaced := must(sidebars.SetMySidebar(asAda, sections, &got.UpdatedAt))(t)
	if _, err := sidebars.SetMySidebar(asAda, sections, &got.UpdatedAt); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a change of the version before: %v, want ErrConflict", err)
	}
	if !replaced.UpdatedAt.After(got.UpdatedAt) {
		t.Errorf("version %v after %v", replaced.UpdatedAt, got.UpdatedAt)
	}
	if got := must(sidebars.MySidebar(asAda))(t); len(got.Sections) != 3 || len(got.Sections[0].ChannelIDs) != 0 {
		t.Errorf("replaced %+v", got.Sections)
	}
}
