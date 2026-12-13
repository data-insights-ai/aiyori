// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package paging_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/paging"
)

// A page holds the default without a size and at most the largest.
func TestLimit(t *testing.T) {
	for in, want := range map[int]int{-1: 50, 0: 50, 1: 1, 200: 200, 201: 200} {
		if got := paging.Limit(in); got != want {
			t.Errorf("Limit(%d) = %d, want %d", in, got, want)
		}
	}
}

// No cursor is the first page; an id is read; anything else is the
// caller's invalid input.
func TestCursor(t *testing.T) {
	invalid := errors.New("invalid")
	if id, err := paging.Cursor(nil, invalid); err != nil || id != (uuid.UUID{}) {
		t.Errorf("Cursor(nil) = %v, %v", id, err)
	}
	empty := ""
	if id, err := paging.Cursor(&empty, invalid); err != nil || id != (uuid.UUID{}) {
		t.Errorf("Cursor(\"\") = %v, %v", id, err)
	}
	want := uuid.New()
	raw := want.String()
	if id, err := paging.Cursor(&raw, invalid); err != nil || id != want {
		t.Errorf("Cursor(id) = %v, %v", id, err)
	}
	bad := "x"
	if _, err := paging.Cursor(&bad, invalid); !errors.Is(err, invalid) || err.Error() != "invalid: cursor: not one this API gave" {
		t.Errorf("Cursor(bad) = %v", err)
	}
}
