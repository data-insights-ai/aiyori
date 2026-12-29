// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"context"
	"errors"
	"uuid"
)

// RootOf refuses a thread root that was not found (err) or that is no
// message of channelID to reply to (ErrNoThread), and a system message.
func RootOf(root Message, err error, channelID uuid.UUID) error {
	if err != nil || root.ChannelID != channelID || root.Reply() || root.Deleted() {
		return ErrNoThread
	}
	if root.System != nil {
		return ErrSystemMessage
	}
	return nil
}

// InChannel refuses a thread that is not one of the channel the caller
// reads (ErrNoThread); none is fine. One whose first message was deleted
// may still be read, as for an assistant's summary: who posts into it asks
// CanPost.
func (s *Service) InChannel(ctx context.Context, channelID, root uuid.UUID) error {
	if root == (uuid.UUID{}) {
		return nil
	}
	m, _, err := s.readMessage(ctx, root)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if err != nil || m.ChannelID != channelID || m.Reply() {
		return ErrNoThread
	}
	return nil
}
