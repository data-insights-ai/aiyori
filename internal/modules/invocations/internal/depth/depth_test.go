// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package depth_test

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/depth"
)

// A person's message is 0 deep, an agent's as deep as its deepest open
// invocation there and at least 1.
func TestAMessagesDepth(t *testing.T) {
	for _, tc := range []struct {
		name    string
		byAgent bool
		hops    []int
		want    int
	}{
		{"a person's", false, []int{3}, 0},
		{"an agent's without an open invocation", true, nil, 1},
		{"an agent's from a person's mention", true, []int{1}, 1},
		{"an agent's in a chain", true, []int{1, 3, 2}, 3},
		{"an agent's of a membership delivery", true, []int{0}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := depth.OfMessage(tc.byAgent, tc.hops)
			if got != tc.want {
				t.Errorf("%d, want %d", got, tc.want)
			}
		})
	}
}

// An invocation is one deeper than its message, and refused past
// chat.MaxAgentDepth.
func TestAnInvocationPastTheMaximumIsRefused(t *testing.T) {
	for d := range chat.MaxAgentDepth {
		got, err := depth.Next(d)
		if err != nil || got != d+1 {
			t.Errorf("from %d: %d, %v", d, got, err)
		}
	}
	for _, d := range []int{chat.MaxAgentDepth, chat.MaxAgentDepth + 5} {
		_, err := depth.Next(d)
		if !errors.Is(err, depth.ErrTooDeep) {
			t.Errorf("from %d: %v", d, err)
		}
	}
}
