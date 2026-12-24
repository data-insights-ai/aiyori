// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package encryptiontest

import (
	"encoding/binary"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/devices"
)

// What the server reads of MLS: the cleartext headers of a commit and a
// GroupInfo (internal/mlsgroups/framing.go), made here for tests, with
// nothing after them that a browser would need.

func vector(b []byte) []byte {
	// QUIC's variable-length integer, one or two bytes for what tests
	// make (under 16384 bytes).
	switch n := len(b); {
	case n < 64:
		return append([]byte{byte(n)}, b...)
	default:
		return append([]byte{0x40 | byte(n>>8), byte(n)}, b...) //nolint:gosec // under 16384, the low byte wanted
	}
}

func u64(n int64) []byte { return binary.BigEndian.AppendUint64(nil, uint64(max(n, 0))) }

// Commit is the header of a commit of the channel's first group made
// from epoch: a PrivateMessage of a member, or a PublicMessage of a new
// member when external.
func Commit(channelID uuid.UUID, epoch int64, external bool) []byte {
	return CommitOf(channelID.String(), epoch, external)
}

// CommitOf is Commit of the MLS group groupID (groups.GroupID).
func CommitOf(groupID string, epoch int64, external bool) []byte {
	group := vector([]byte(groupID))
	if external {
		out := append([]byte{0, 1, 0, 1}, group...)
		out = append(out, u64(epoch)...)
		return append(out, 4, 0, 3)
	}
	out := append([]byte{0, 1, 0, 2}, group...)
	out = append(out, u64(epoch)...)
	return append(out, 3, 0)
}

// JoinOf is the external commit d joins the MLS group groupID with from
// epoch, up to the credential of its leaf.
func JoinOf(groupID string, epoch int64, d devices.Device) []byte {
	out := append(CommitOf(groupID, epoch, true), vector([]byte("proposals"))...)
	out = append(append(out, 1), vector([]byte("encryption key"))...)
	out = append(append(out, vector(d.SignatureKey)...), 0, 1)
	return append(out, vector([]byte(d.UserID.String()+":"+d.ID.String()))...)
}

// GroupInfo is the header of the GroupInfo of the channel's first group
// at epoch.
func GroupInfo(channelID uuid.UUID, epoch int64) []byte {
	return GroupInfoOf(channelID.String(), epoch)
}

// GroupInfoOf is GroupInfo of the MLS group groupID.
func GroupInfoOf(groupID string, epoch int64) []byte {
	out := append([]byte{0, 1, 0, 4, 0, 1, 0, 1}, vector([]byte(groupID))...)
	return append(out, u64(epoch)...)
}
