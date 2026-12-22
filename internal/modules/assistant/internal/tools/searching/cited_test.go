// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package searching_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools/searching"
)

// citable is a search that lets the audience read ids, or fails.
type citable struct {
	runs.Searcher
	ids  []uuid.UUID
	fail error
}

func (c citable) Citable(context.Context, uuid.UUID, []uuid.UUID) ([]uuid.UUID, error) {
	return c.ids, c.fail
}

// An answer links only what its audience reads. When that cannot be
// checked nobody knows it, so no link stays, and the caller hears why.
func TestACitationThatCannotBeCheckedLosesItsLinkAndSaysSo(t *testing.T) {
	read, hidden := uuid.NewV7(), uuid.NewV7()
	text := "See [the notes](/messages/" + read.String() + ") and [the plan](/messages/" + hidden.String() + ")."
	down := errors.New("the database is down")
	for _, tc := range []struct {
		search citable
		want   string
	}{
		{citable{ids: []uuid.UUID{read}}, "See [the notes](/messages/" + read.String() + ") and the plan."},
		{citable{ids: []uuid.UUID{read}, fail: down}, "See the notes and the plan."},
	} {
		got, err := searching.Cited(t.Context(), tc.search, uuid.UUID{}, text)
		if !errors.Is(err, tc.search.fail) || got != tc.want {
			t.Errorf("cited with %v: %q, %v, want %q", tc.search.fail, got, err, tc.want)
		}
	}
}
