// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

var noticesCases = cases{
	{"notices wait in order, count their attempts and go", pendingNotices},
	{"an erasure takes the person's notices", erasedNotices},
}

func pendingNotices(t *testing.T, s Store) {
	ctx := t.Context()
	ada, bob := person(t, s, "Ada", 1), person(t, s, "Bob", 2)
	key := identity.Notice{ID: uuid.NewV7(), UserID: ada.ID, Kind: identity.NoticeAPIKeyCreated, Name: "CI", CreatedAt: at(4)}
	moved := identity.Notice{ID: uuid.NewV7(), UserID: ada.ID, Kind: identity.NoticeAddressChanged, Previous: "ada.old@example.org", CreatedAt: at(3)}
	for _, n := range []identity.Notice{key, moved, {
		// A kind a later migration admitted.
		ID: uuid.NewV7(), UserID: bob.ID, Kind: identity.NoticeSignOnRefused, Name: "Okta", Previous: "carol@example.org", CreatedAt: at(3),
	}} {
		if err := s.InsertNotice(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	got := must(s.ClaimNotices(ctx, ada.ID))(t)
	if len(got) != 2 || got[0].ID != moved.ID || got[1].ID != key.ID || got[0].Previous != moved.Previous || got[1].Name != key.Name {
		t.Fatalf("ada's notices %+v, want the address's then the key's", got)
	}
	for want := 1; want <= 2; want++ {
		if n := must(s.CountNoticeAttempt(ctx, key.ID))(t); n != want {
			t.Errorf("attempt %d counted as %d", want, n)
		}
	}
	if err := s.DeleteNotice(ctx, key.ID); err != nil {
		t.Fatal(err)
	}
	_, err := s.CountNoticeAttempt(ctx, key.ID)
	notFound(t, "a sent notice's attempt", err)
	if got := must(s.ClaimNotices(ctx, ada.ID))(t); len(got) != 1 || got[0].ID != moved.ID {
		t.Errorf("after sending %+v, want the address's", got)
	}
}

func erasedNotices(t *testing.T, s Store) {
	ctx := t.Context()
	bob := person(t, s, "Bob", 1)
	n := identity.Notice{ID: uuid.NewV7(), UserID: bob.ID, Kind: identity.NoticePasskeyAdded, Name: "Laptop", CreatedAt: at(2)}
	if err := s.InsertNotice(ctx, n); err != nil {
		t.Fatal(err)
	}
	if _, err := s.EraseUser(ctx, bob.ID, at(3)); err != nil {
		t.Fatal(err)
	}
	if got := must(s.ClaimNotices(ctx, bob.ID))(t); len(got) != 0 {
		t.Errorf("an erased person's notices %+v", got)
	}
}
