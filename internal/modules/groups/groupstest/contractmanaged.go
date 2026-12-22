// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package groupstest

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/groups"
)

func managed(t *testing.T, s groups.Store, rows Rows) {
	ctx := t.Context()
	ada, provider := rows.Account(), rows.Provider()
	second, first := scim("b", ada, provider, "00g2", day.Add(time.Minute)), scim("a", ada, provider, "00g1", day)
	third := scim("c", ada, provider, "00g3", day.Add(time.Minute))
	third.DisplayName = second.DisplayName
	insert(t, s, third, second, first, scim("d", ada, rows.Provider(), "00g1", day), newGroup("e", ada, day))
	tie := handles([]groups.Group{second, third})
	if second.ID.Compare(third.ID) > 0 {
		slices.Reverse(tie)
	}
	byCreation := append([]string{"a"}, tie...)
	for _, c := range []struct {
		name  string
		q     groups.ManagedQuery
		want  []string
		total int
	}{
		{"all by creation, a tie by id", groups.ManagedQuery{Limit: 10}, byCreation, 3},
		{"a page", groups.ManagedQuery{Offset: 1, Limit: 1}, byCreation[1:2], 3},
		{"the count alone", groups.ManagedQuery{Limit: 0}, []string{}, 3},
		{"past the end", groups.ManagedQuery{Offset: 5, Limit: 10}, []string{}, 3},
		{"by name", groups.ManagedQuery{DisplayName: second.DisplayName, Limit: 10}, tie, 2},
		{"by the provider's id", groups.ManagedQuery{ExternalID: "00g1", Limit: 10}, []string{"a"}, 1},
		{"of no group", groups.ManagedQuery{ExternalID: "none", Limit: 10}, []string{}, 0},
	} {
		got, total, err := s.Managed(ctx, provider, c.q)
		if err != nil || !slices.Equal(handles(got), c.want) || total != c.total {
			t.Errorf("%s: %v of %d, %v", c.name, handles(got), total, err)
		}
	}
	eve := rows.Account()
	theirs := scim("f", ada, rows.Provider(), "00g9", day)
	insert(t, s, theirs)
	for _, g := range []uuid.UUID{third.ID, first.ID, theirs.ID} {
		if _, err := s.AddMember(ctx, g, eve, day); err != nil {
			t.Fatal(err)
		}
	}
	var in []groups.Group
	err := s.InTx(ctx, func(ctx context.Context, tx groups.Store) error {
		var err error
		in, err = tx.ManagedOf(ctx, provider, eve)
		return err
	})
	want := []string{"a", "c"}
	if first.ID.Compare(third.ID) > 0 {
		slices.Reverse(want)
	}
	if err != nil || !slices.Equal(handles(in), want) {
		t.Errorf("the provider's groups Eve is in, by id: %v, %v; want %v", handles(in), err, want)
	}
}
