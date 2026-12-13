// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
)

func TestParseSearch(t *testing.T) {
	id := uuid.NewV7()
	day := func(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }
	for q, want := range map[string]search.SearchQuery{
		`release "go live" https://example.org`: {Words: []string{"release", "go live", "https://example.org"}},
		"in:#Engineering in:" + id.String():     {ChannelNames: []string{"engineering"}, ChannelIDs: []uuid.UUID{id}},
		`from:@bob from:"Ada Lovelace" from:me`: {AuthorNames: []string{"bob", "Ada Lovelace"}, FromMe: true},
		"from:" + id.String():                   {AuthorIDs: []uuid.UUID{id}},
		"after:2026-11-01 before:2026-11-10":    {Since: day(2), Until: day(10)},
		"on:2026-11-03 after:2026-11-01":        {Since: day(3), Until: day(4)},
		"HAS:FILE is:thread x -- !!":            {Words: []string{"x"}, HasFile: true, InThread: true},
		"in: re:plan":                           {Words: []string{"in:", "re:plan"}},
	} {
		got, err := search.ParseSearch(q)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("ParseSearch(%q) = %+v, %v; want %+v", q, got, err, want)
		}
	}
	for _, bad := range []string{
		"", "  ", "!!", "has:link", "is:open", "after:yesterday",
		strings.Repeat("a", 501), strings.Repeat("w ", 17), strings.Repeat("in:#a ", 9) + strings.Repeat("from:b ", 8),
	} {
		if _, err := search.ParseSearch(bad); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("ParseSearch(%q): %v, want ErrInvalidInput", bad, err)
		}
	}
}
