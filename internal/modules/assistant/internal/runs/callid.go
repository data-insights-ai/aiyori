// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"strings"
	"uuid"
)

// callMark stands between the provider's id of a call and Aiyori's own.
// Its characters are ones every provider takes in an id, so a release
// that sends the whole id is understood too.
const callMark = "_aiyori-"

// Owned gives each of calls an id of Aiyori's own behind the provider's,
// which is unique in one round only (Gemini's calls have none, and
// rho-llm counts them anew in every round): what a call queued, such as
// its sandbox run, is found by its id for the whole answer.
func Owned(calls []ToolCall) []ToolCall {
	out := make([]ToolCall, len(calls))
	for i, c := range calls {
		c.ID += callMark + uuid.NewV7().String()
		out[i] = c
	}
	return out
}

// ProviderCallID is the id of a call as its provider made it: id without
// Aiyori's own part (Owned), or id itself when it has none.
func ProviderCallID(id string) string {
	i := strings.LastIndex(id, callMark)
	if i < 0 {
		return id
	}
	if _, err := uuid.Parse(id[i+len(callMark):]); err != nil {
		return id
	}
	return id[:i]
}
