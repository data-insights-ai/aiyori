// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

// The upgrade to 0.5.0 copies every incoming and outgoing webhook into a
// workflow of the webhook's id (ADR 0037, "Integrations, event rules and
// recurring tasks become workflows"); the workflows module copies, this
// module hands over its rows. The workflow keeps the webhook's row as its
// own (WorkflowStore.WorkflowRow): the URL, the token and the salt its
// signing secret is derived from stay, and what the workflow rotates
// lands where the release before reads after a rollback.

// Uncopied are up to limit incoming and outgoing webhooks not copied
// yet, by id after after.
func (s *Service) Uncopied(ctx context.Context, after uuid.UUID, limit int) ([]Integration, error) {
	return s.p.Store.Uncopied(ctx, after, limit)
}

// MarkCopied marks a webhook copied once its workflow is stored: from
// then on it fires only as that workflow. Marking it again changes
// nothing.
func (s *Service) MarkCopied(ctx context.Context, id uuid.UUID) error {
	return s.p.Store.MarkCopied(ctx, id, s.p.Now())
}

// ActiveCopies are up to limit copied webhooks that would fire after a
// rollback, by id after after.
func (s *Service) ActiveCopies(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return s.p.Store.ActiveCopies(ctx, after, limit)
}

// RetireCopy pauses the copied webhook of a workflow that stopped, or
// removes it with the workflow's rows when the workflow went, so the
// release before fires it no more after a rollback. Another id changes
// nothing.
func (s *Service) RetireCopy(ctx context.Context, id uuid.UUID, deleted bool) error {
	if deleted {
		return s.RemoveWorkflow(ctx, id)
	}
	return s.p.Store.PauseCopied(ctx, id, s.p.Now())
}

// rotateCopied gives a copied webhook's row a new salt, so its workflow
// and, after a rollback, the release before sign with the new secret.
func (s *Service) rotateCopied(ctx context.Context, i Integration) (string, error) {
	salt, err := egress.NewSalt(s.p.Random)
	if err != nil {
		return "", err
	}
	if err := s.p.Store.UpdateSecret(ctx, i.ID, i.TokenHash, salt); err != nil {
		return "", err
	}
	return s.p.SecretOf(salt), nil
}
