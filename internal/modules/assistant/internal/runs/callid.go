// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// callMark and ownLength random characters after it are Aiyori's part of a
// call's id. They are ones every provider takes in an id and few, since a
// release that sends the whole id must be understood too: OpenAI's chat
// API refuses more than 40 characters, and its own ids have 29.
const (
	callMark  = "-ai"
	ownLength = 7
	ownPart   = len(callMark) + ownLength
	// maxCallID is the longest id sent whole or stored.
	maxCallID = 64
)

// Owned gives each of calls an id of Aiyori's own behind the provider's,
// which is unique in one round only (Gemini's calls have none, and
// rho-llm counts them anew in every round): what a call queued, such as
// its sandbox run, is found by its id for the whole answer.
func Owned(calls []ToolCall) []ToolCall {
	out := make([]ToolCall, len(calls))
	for i, c := range calls {
		c.ID = shortened(c.ID) + callMark + rand.Text()[:ownLength]
		out[i] = c
	}
	return out
}

// shortened is a provider's id that leaves room for Aiyori's part: a
// longer one (rho-llm names Gemini's after the tool) ends in its digest,
// and the provider reads that one at the call and its result alike.
func shortened(id string) string {
	if len(id) <= maxCallID-ownPart {
		return id
	}
	const digest = 16
	sum := sha256.Sum256([]byte(id))
	return id[:maxCallID-ownPart-digest-1] + "-" + hex.EncodeToString(sum[:digest/2])
}

// ProviderCallID is the id of a call as its provider reads it: id without
// Aiyori's own part (Owned), or id itself when it has none.
func ProviderCallID(id string) string {
	cut := len(id) - ownPart
	if cut < 0 || !strings.HasPrefix(id[cut:], callMark) {
		return id
	}
	for _, c := range id[cut+len(callMark):] {
		if !strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZ234567", c) {
			return id
		}
	}
	return id[:cut]
}
