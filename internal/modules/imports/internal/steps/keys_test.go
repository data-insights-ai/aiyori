// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package steps

import (
	"testing"
	"time"
	"uuid"
)

// A step that runs again after a crash finds what it made by its key: the
// same key gives the same id, another key another, and a message's id
// sorts by its time.
func TestKeysGiveStableIDs(t *testing.T) {
	at := millis(1_700_000_000_000)
	first, again := messageID(at, "town-square", "ada", "1"), messageID(at, "town-square", "ada", "1")
	if first != again {
		t.Error("the same post gave two ids")
	}
	if messageID(at, "town-square", "ada", "1") == messageID(at, "town-square", "ada", "2") {
		t.Error("two posts gave one id")
	}
	// The parts of a key stay apart: "a"+"bc" is not "ab"+"c".
	if objectID("a", "bc") == objectID("ab", "c") {
		t.Error("keys of other parts gave one id")
	}
	id := messageID(at, "k")
	if version(id) != 7 || id[8]>>6 != 0b10 {
		t.Errorf("message id %v: want version 7 of RFC 9562", id)
	}
	if later := messageID(at.Add(time.Millisecond), "a"); later.Compare(messageID(at, "z")) <= 0 {
		t.Error("a later post sorts before an earlier one")
	}
	if v := version(objectID("k")); v != 8 {
		t.Errorf("object id version %d, want 8", v)
	}
}

// A conversation is the same whatever order its members come in, and a
// member named twice counts once.
func TestMembersKeyIgnoresOrder(t *testing.T) {
	a, b := uuid.NewV7(), uuid.NewV7()
	if membersKey([]uuid.UUID{a, b}) != membersKey([]uuid.UUID{b, a, a}) {
		t.Error("the order or a repeat of members changed the key")
	}
	if membersKey([]uuid.UUID{a}) == membersKey([]uuid.UUID{a, b}) {
		t.Error("two conversations gave one key")
	}
}

// version is the version of id: the high bits of its seventh byte.
func version(id uuid.UUID) byte { return id[6] >> 4 }
