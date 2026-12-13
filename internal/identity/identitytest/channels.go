// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"context"
	"slices"
	"uuid"
)

// Readable is a fake of identity.Channels: who reads which channels.
type Readable map[uuid.UUID][]uuid.UUID

// CanRead implements identity.Channels.
func (r Readable) CanRead(_ context.Context, userID, channelID uuid.UUID) (bool, error) {
	return slices.Contains(r[channelID], userID), nil
}

// Invitable implements identity.Channels: a channel the fake holds is no
// direct conversation, so it is CanRead.
func (r Readable) Invitable(ctx context.Context, userID, channelID uuid.UUID) (bool, error) {
	return r.CanRead(ctx, userID, channelID)
}

// CoMembers implements identity.Channels: everyone in a channel with userID.
func (r Readable) CoMembers(_ context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	out := []uuid.UUID{userID}
	for _, readers := range r {
		if slices.Contains(readers, userID) {
			for _, id := range readers {
				if !slices.Contains(out, id) {
					out = append(out, id)
				}
			}
		}
	}
	return out, nil
}
