// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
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

// MarkCopiedAsRead marks i copied only while it is as the copy read it
// (Uncopied): one changed through its own operations meanwhile is a
// conflict and stays uncopied, so the next round copies it from what it is
// now. One another replica marked is done.
func (s *Service) MarkCopiedAsRead(ctx context.Context, i Integration) error {
	marked, err := s.p.Store.MarkCopiedAsRead(ctx, i, s.p.Now())
	if err != nil || marked {
		return err
	}
	now, err := s.p.Store.IntegrationByID(ctx, i.ID)
	if err != nil {
		return err
	}
	if now.CopiedAt != nil {
		return nil
	}
	return fmt.Errorf("%w: %s changed while it was copied", ErrConflict, i.ID)
}

// ResumeCopy undoes RetireCopy for a copy whose workflow runs again as
// it was copied: its webhook resumes, and a command is a command again
// with the visibility it was copied with, so after a rollback the release
// before runs it as the workflow does. A webhook is by's, who enabled
// the workflow, as the release before's own resume makes it: never again
// its creator's, who may have lost access. Another id changes nothing.
func (s *Service) ResumeCopy(ctx context.Context, id, by uuid.UUID) error {
	if err := s.p.Store.ResumeCopied(ctx, id, by); err != nil {
		return err
	}
	return s.p.Store.RestoreCopiedCommand(ctx, id)
}

// ActiveCopies are up to limit copied webhooks that would fire after a
// rollback, by id after after.
func (s *Service) ActiveCopies(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return s.p.Store.ActiveCopies(ctx, after, limit)
}

// RetireCopy pauses the copied webhook of a workflow that stopped, makes
// a copied command its endpoint, or removes either with the workflow's
// rows when the workflow went, so the release before fires it no more
// after a rollback. Another id changes nothing.
func (s *Service) RetireCopy(ctx context.Context, id uuid.UUID, deleted bool) error {
	if deleted {
		return s.RemoveWorkflow(ctx, id)
	}
	if err := s.p.Store.PauseCopied(ctx, id, s.p.Now()); err != nil {
		return err
	}
	// The release before runs a command whatever its pause: it becomes
	// the workflow's endpoint, which keeps its secret and bearer token.
	return s.p.Store.RetireCopiedCommand(ctx, id, s.p.Now())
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

// CopySourceThere reports whether the webhook or command of id is there,
// copied or not: a held copy whose source went goes too.
func (s *Service) CopySourceThere(ctx context.Context, id uuid.UUID) (bool, error) {
	_, err := s.p.Store.IntegrationByID(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}
