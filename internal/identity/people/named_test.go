// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package people_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

func TestNamedFindsPeopleByAWordOfTheirName(t *testing.T) {
	h := newHarness(t)
	admin := h.Admin() // "Ada Admin"
	bob := h.Member()  // "Bob"
	ctx := h.As(admin.Token)
	for name, want := range map[string]bool{"ada": true, "ADMIN": true, "ada_ad": true, "dmin": false, "bo": false, "": false} {
		ids, err := h.People.Named(ctx, []string{name})
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(ids, admin.User.ID) != want {
			t.Errorf("Named(%q) = %v, want Ada: %v", name, ids, want)
		}
	}
	if ids, _ := h.People.Named(ctx, []string{"bob", "nobody"}); !slices.Equal(ids, []uuid.UUID{bob.User.ID}) {
		t.Errorf("Named(bob) = %v", ids)
	}
	if _, err := h.People.Named(context.Background(), []string{"ada"}); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("without a caller: %v", err)
	}
}
