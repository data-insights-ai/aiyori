// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// The upgrade to 0.5.0 copies every incoming and outgoing webhook into a
// workflow of the webhook's id (docs/explanation/workflows.md, "Integrations, event rules and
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

// MarkCopiedAsRead marks i copied only while it is as the copy read it
// (Uncopied): one changed through its own operations meanwhile is a
// conflict and stays uncopied, so the next round copies it from what it is
// now. One marked before is ErrConflict too: another replica copied it.
// ErrNotFound when it is gone.
func (s *Service) MarkCopiedAsRead(ctx context.Context, i Integration) error {
	marked, err := s.p.Store.MarkCopiedAsRead(ctx, i, s.p.Now())
	if err != nil || marked {
		return err
	}
	if _, err := s.p.Store.IntegrationByID(ctx, i.ID); err != nil {
		return err
	}
	return fmt.Errorf("%w: %s changed or was copied meanwhile", ErrConflict, i.ID)
}

// CopiedSources are up to limit copied webhooks and commands, paused or
// not, by id after after.
func (s *Service) CopiedSources(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return s.p.Store.CopiedSources(ctx, after, limit)
}

// CopySource says what the webhook or command of id is for its copy: a
// command that became its workflow's endpoint is paused. Another id is
// gone.
func (s *Service) CopySource(ctx context.Context, id uuid.UUID) (module.CopySource, error) {
	i, err := s.p.Store.IntegrationByID(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return module.CopySourceGone, nil
	}
	if err != nil {
		return module.CopySourceGone, err
	}
	switch {
	case i.Kind == KindEndpoint && i.WorkflowID == i.ID && i.CopiedAt != nil:
		return module.CopySourcePaused, nil
	case i.Kind != KindIncoming && i.Kind != KindOutgoing && i.Kind != KindCommand:
		return module.CopySourceGone, nil
	case i.CopiedAt == nil:
		return module.CopySourceUncopied, nil
	case i.PausedAt != nil && i.Kind != KindCommand:
		return module.CopySourcePaused, nil
	case i.Privileged:
		return module.CopySourcePrivileged, nil
	}
	return module.CopySourceActive, nil
}

// SetCopySource makes the webhook or command of id what its copy says
// (docs/explanation/workflows.md, "Rollback widens nothing"), marked copied, so after a
// rollback the release before fires it as the workflow fires: active
// resumes a webhook as by, who owns the workflow, as the release
// before's own resume makes them its creator, reaching internal hosts
// only with mayReachInternal (the workflow may), and makes a command one
// again with the visibility it was copied with; paused pauses a webhook
// and makes a command its workflow's endpoint, as the release before
// runs every command row whatever its pause; gone removes it with the
// workflow's rows. Another id changes nothing.
func (s *Service) SetCopySource(ctx context.Context, id uuid.UUID, to module.CopySource, by uuid.UUID, mayReachInternal bool) error {
	now := s.p.Now()
	switch to {
	case module.CopySourceActive:
		if err := s.resumeCopied(ctx, id, by, mayReachInternal); err != nil {
			return err
		}
		return s.p.Store.RestoreCopiedCommand(ctx, id)
	case module.CopySourcePaused:
		if err := s.p.Store.PauseCopied(ctx, id, now); err != nil {
			return err
		}
		return s.p.Store.RetireCopiedCommand(ctx, id, now)
	case module.CopySourceGone:
		return s.RemoveWorkflow(ctx, id)
	}
	return fmt.Errorf("%w: a copied source is set active, paused or gone, not %q", ErrInvalidInput, to)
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

// CopiedPost is what a copied incoming webhook's old URL takes beside its
// message, as the release before took it (ADR 0037: nothing outside
// notices): a thread, files, a display name where the webhook allows
// one, and the mentions as written. This module checks each before.
type CopiedPost struct {
	ThreadRootID uuid.UUID
	Persona      *chat.Persona
	// Mentions keeps the message's mentions, as the webhook's account
	// posted them; MayNotify refused a channel's before.
	Mentions bool
	// Once is the request's Idempotency-Key (chat.NewMessage.Once).
	Once chat.Once
	// Attach fetches the files and uploads them to the place as the
	// poster in ctx; nil when there are none.
	Attach func(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error)
}

// WorkflowPosts posts what a copied incoming webhook's old URL received
// through its workflow, in the request, and answers with the message. The
// workflows module answers it; it is set at start (UseWorkflowPosts), as
// WorkflowPrivileges is.
type WorkflowPosts interface {
	PostCopied(ctx context.Context, workflowID uuid.UUID, body []byte, with CopiedPost) (chat.MessageView, error)
}

type postsOf struct{ WorkflowPosts }

// UseWorkflowPosts sets who posts for a copied incoming webhook.
func (s *Service) UseWorkflowPosts(p WorkflowPosts) { s.posts.Store(&postsOf{p}) }

// PostCopied posts through the copied webhook id's workflow; unavailable
// while no workflows module answers.
func (s *Service) PostCopied(ctx context.Context, id uuid.UUID, body []byte, with CopiedPost) (chat.MessageView, error) {
	p := s.posts.Load()
	if p == nil {
		return chat.MessageView{}, fmt.Errorf("%w: the webhook's workflow does not run here", ErrUnavailable)
	}
	return p.PostCopied(ctx, id, body, with)
}

// resumeCopied resumes a copied webhook as by and settles the notices its
// pause sent the channel's owners before it was copied: its workflow runs,
// and nobody has a webhook left to resume, as the release before's own
// resume settled them.
func (s *Service) resumeCopied(ctx context.Context, id, by uuid.UUID, mayReachInternal bool) error {
	// The channel never changes; the pause is read under the resume's lock,
	// so one that comes between is never left told.
	i, err := s.p.Store.IntegrationByID(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		ended, err := tx.ResumeCopied(ctx, id, by, mayReachInternal, s.p.Now())
		if err != nil || ended.At == nil {
			return err
		}
		for _, o := range ended.Told {
			err := tx.Notify(ctx, notify.Gone{UserID: o, ChannelID: i.ChannelID, RequestID: PausedNotice(id, *ended.At, o)})
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// PausedNotice is the notification of the pause at of webhook id for
// owner: one per pause and owner, which the copy's resume settles.
func PausedNotice(id uuid.UUID, at time.Time, owner uuid.UUID) uuid.UUID {
	return notify.DerivedID(id, "webhookPaused "+at.UTC().Format(time.RFC3339Nano), owner)
}
