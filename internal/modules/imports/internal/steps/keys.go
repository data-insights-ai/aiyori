// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package steps

import (
	"crypto/sha256"
	"encoding/binary"
	"slices"
	"strings"
	"time"
	"uuid"
)

// The bulk export carries no ids, so an object's key is what Mattermost's
// own import matches it by: a channel by its team and name, a person by
// username, a conversation by its members, a post by its conversation,
// author and time. Ids derived from them make a step that runs again
// after a crash find what it made, even where it had not yet recorded it.

// messageID is a UUIDv7 at the post's time, so imported messages sort
// among others by time, its random part taken from its key.
func messageID(at time.Time, key ...string) uuid.UUID {
	h := sha256.Sum256([]byte(strings.Join(key, "\x00")))
	var id uuid.UUID
	var ms [8]byte
	binary.BigEndian.PutUint64(ms[:], uint64(at.UnixMilli()))
	copy(id[:6], ms[2:])
	copy(id[6:], h[:10])
	id[6] = 0x70 | id[6]&0x0f
	id[8] = 0x80 | id[8]&0x3f
	return id
}

// objectID is a UUIDv8 (custom) taken from the key, for a channel.
func objectID(key ...string) uuid.UUID {
	h := sha256.Sum256([]byte(strings.Join(key, "\x00")))
	var id uuid.UUID
	copy(id[:], h[:16])
	id[6] = 0x80 | id[6]&0x0f
	id[8] = 0x80 | id[8]&0x3f
	return id
}

// membersKey is a conversation's key: its members' ids here, sorted.
// Not their usernames, which would outlive an erased account in
// imports.objects.
func membersKey(ids []uuid.UUID) string {
	sorted := slices.Clone(ids)
	slices.SortFunc(sorted, uuid.UUID.Compare)
	keys := make([]string, 0, len(sorted))
	for _, id := range slices.Compact(sorted) {
		keys = append(keys, id.String())
	}
	return strings.Join(keys, ",")
}

// millis is a Mattermost time.
func millis(ms int64) time.Time { return time.UnixMilli(ms).UTC() }
