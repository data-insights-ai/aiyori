// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package oauth

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// The owner's message to their tool offers reading for the answer
// (docs/explanation/mcp-oauth.md): offered when the message commits, asked
// for by the tool with the
// message's id, ended when the tool posts in the channel.

// Mentioned offers the reading of the owner's message to their tool: when
// author owns account, which a person wrote to directly or mentioned in
// channelID, every live grant of account is offered reading with
// author's memberships, within its read scopes, under the message's id as
// its handle, until it posts in channelID or MentionReading passed. The
// tool reads nothing before it asks with the handle (RequestOwnerAccess).
// A message from anyone else offers nothing, so nothing a teammate
// triggers runs with the owner's rights. The chat core calls it after the
// message committed (identity's port).
func (s *Service) Mentioned(ctx context.Context, author, account, channelID, messageID uuid.UUID) error {
	u, err := s.store.UserByID(ctx, account)
	if err != nil || u.Kind != identity.KindService || u.OwnerID == nil || *u.OwnerID != author || u.Disabled {
		return nil //nolint:nilerr // an account that is gone or not the author's offers nothing
	}
	w, err := s.store.Workspace(ctx)
	if err != nil || !w.MCPOwnerReading {
		return err
	}
	now := s.kernel.Now()
	grants, err := s.store.LiveGrantsOfUser(ctx, account, now)
	if err != nil || len(grants) == 0 {
		return err
	}
	return identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		for _, keyID := range grants {
			key, err := tx.APIKeyByID(ctx, keyID)
			if err != nil {
				return err
			}
			scopes := slices.DeleteFunc(slices.Clone(key.Scopes), func(scope string) bool { return !identity.IsReadScope(scope) })
			if len(scopes) == 0 {
				continue
			}
			if err := tx.InsertOwnerAccess(ctx, identity.OwnerAccess{
				ID: uuid.NewV7(), KeyID: keyID, OwnerID: author, Kind: identity.OwnerAccessMention, Scopes: scopes,
				ChannelID: &channelID, MessageID: &messageID, State: identity.OwnerAccessOffered, CreatedAt: now,
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

// Answered ends what the owner's messages in channelID opened for
// account, which posted there: the tool answered.
func (s *Service) Answered(ctx context.Context, account, channelID uuid.UUID) error {
	u, err := s.store.UserByID(ctx, account)
	if err != nil || u.Kind != identity.KindService || u.OwnerID == nil {
		return nil //nolint:nilerr // only a person's own service account has grants that read for its owner
	}
	now := s.kernel.Now()
	grants, err := s.store.LiveGrantsOfUser(ctx, account, now)
	if err != nil || len(grants) == 0 {
		return err
	}
	return s.store.EndMentionAccess(ctx, grants, channelID, *u.OwnerID, now)
}

// answering is what the owner's message messageID offered key, moving on:
// granted until MentionReading after the message (or the tool's answer)
// when the owner chose that their message is the yes, waiting for the
// owner otherwise. Only scopes the message offered may be asked for.
func (s *Service) answering(ctx context.Context, key identity.APIKey, messageID uuid.UUID, scopes []string, now time.Time) (identity.OwnerAccess, error) {
	a, err := s.store.OfferedOwnerAccess(ctx, key.ID, messageID, now.Add(-MentionReading))
	switch {
	case errors.Is(err, identity.ErrNotFound):
		return identity.OwnerAccess{}, fmt.Errorf("%w: messageId: no message of the owner to this tool waits for its answer", identity.ErrInvalidInput)
	case err != nil:
		return identity.OwnerAccess{}, err
	}
	for _, scope := range scopes {
		if !slices.Contains(a.Scopes, scope) {
			return identity.OwnerAccess{}, fmt.Errorf("%w: scopes: the message offers no %q", identity.ErrInvalidInput, scope)
		}
	}
	a.State = identity.OwnerAccessWaiting
	if key.OwnerMessageYes {
		a.State, a.DecidedAt, a.Until = identity.OwnerAccessGranted, &now, new(minTime(a.CreatedAt.Add(MentionReading), key.ExpiresAt))
	}
	return a, nil
}
