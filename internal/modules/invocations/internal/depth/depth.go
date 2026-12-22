// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package depth bounds chains of agents asking agents (docs/explanation/agents.md, "Hops
// and loops"): every message has a depth, and an invocation one more,
// up to chat.MaxAgentDepth, for every runtime.
package depth

import (
	"errors"
	"slices"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// ErrTooDeep refuses an invocation past chat.MaxAgentDepth.
var ErrTooDeep = errors.New("invocations: the chain of agents is too deep")

// OfMessage is a message's depth: 0 for a person's; for an agent's the
// highest hops of its open invocations in that conversation, and at
// least 1, so an agent's message never counts as a person's.
func OfMessage(byAgent bool, openHops []int) int {
	if !byAgent {
		return 0
	}
	return max(1, slices.Max(append([]int{0}, openHops...)))
}

// Next is the hops of an invocation a message of depth starts: one more,
// refused past chat.MaxAgentDepth.
func Next(depth int) (int, error) {
	hops := depth + 1
	if hops > chat.MaxAgentDepth {
		return 0, ErrTooDeep
	}
	return hops, nil
}
