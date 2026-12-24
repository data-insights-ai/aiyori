// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

// A person is in one of the groups while the workspace says so; no group
// asks nobody.
func TestInGroups(t *testing.T) {
	s := chattest.NewStack(t)
	person, group, other := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	s.Service.SetGroups(chattest.Groups{group: {person}, other: {uuid.NewV7()}})
	for name, c := range map[string]struct {
		groups []uuid.UUID
		want   bool
	}{"theirs": {[]uuid.UUID{other, group}, true}, "another": {[]uuid.UUID{other}, false}, "none": {nil, false}} {
		in, err := s.Service.InGroups(t.Context(), person, c.groups)
		if err != nil || in != c.want {
			t.Errorf("%s: %v %v, want %v", name, in, err, c.want)
		}
	}
}
