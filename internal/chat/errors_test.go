// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Not found and forbidden, wrapped or not, are unreadable; nothing else is.
func TestUnreadable(t *testing.T) {
	t.Parallel()
	for err, want := range map[error]bool{
		chat.ErrNotFound:                          true,
		chat.ErrForbidden:                         true,
		fmt.Errorf("read: %w", chat.ErrForbidden): true,
		chat.ErrArchived:                          false,
		chat.ErrConflict:                          false,
		errors.New("chat: not found"):             false,
	} {
		got := chat.Unreadable(err)
		if got != want {
			t.Errorf("Unreadable(%v) = %t, want %t", err, got, want)
		}
	}
	got := chat.Unreadable(nil)
	if got {
		t.Error("nil is unreadable")
	}
}
