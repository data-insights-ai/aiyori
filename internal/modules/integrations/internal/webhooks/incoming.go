// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// ErrPaused: the webhook paused with its creator's access (paused.go) and
// takes no posts until an owner resumes it.
var ErrPaused = fmt.Errorf("%w: the webhook is paused until an owner of the channel resumes it", integrations.ErrConflict)

// MaxWebhookFiles bounds the files an incoming message names.
const MaxWebhookFiles = 4

// IncomingMessage is what an outside tool posts through an incoming webhook.
type IncomingMessage struct {
	Markdown     string
	ThreadRootID uuid.UUID
	Files        []FileRef
	// Interaction gives the message buttons and a form; their answers go
	// to the webhook's action URL.
	Interaction *chat.NewInteraction
	// Persona is the display name and emoji the message asks to show
	// under; it applies only where the webhook allows overrides.
	Persona chat.Persona
	// Cards are the message attachments of Mattermost and Slack, shown
	// under the text.
	Cards []rich.Card
	// Once is the request's Idempotency-Key (chat.NewMessage.Once).
	Once chat.Once
}

// FileRef names a file by URL, fetched under the egress rules.
type FileRef struct {
	URL  string
	Name string
}

// VerifyToken checks an incoming webhook's token, the only credential of
// a request that posts through it (the endpoint's Verify): a wrong token
// and an unknown webhook both answer ErrBadToken.
func (s *Service) VerifyToken(ctx context.Context, id uuid.UUID, token string) error {
	i, err := s.Store.IntegrationByID(ctx, id)
	if errors.Is(err, integrations.ErrNotFound) || err == nil && (i.Kind != integrations.KindIncoming || !egress.TokenMatches(token, i.TokenHash)) {
		return integrations.ErrBadToken
	}
	return err
}

// Receive posts a message through an incoming webhook whose token
// VerifyToken accepted, as its account; each webhook may post as often
// as the Limiter lets it.
func (s *Service) Receive(ctx context.Context, id uuid.UUID, in IncomingMessage) (chat.MessageView, error) {
	i, err := s.Store.IntegrationByID(ctx, id)
	if errors.Is(err, integrations.ErrNotFound) || err == nil && i.Kind != integrations.KindIncoming {
		return chat.MessageView{}, integrations.ErrBadToken // deleted since it verified
	}
	if err != nil {
		return chat.MessageView{}, err
	}
	// From 0.5.0 on a copied webhook receives only as its workflow
	// (ADR 0037), whose owner's access decides; the endpoint sends it there.
	if i.CopiedAt != nil {
		return chat.MessageView{}, fmt.Errorf("%w: the webhook is a workflow now", integrations.ErrConflict)
	}
	if i.PausedAt != nil {
		return chat.MessageView{}, ErrPaused
	}
	if in.Once != nil && in.Once.Posted() != (uuid.UUID{}) {
		// A retry of a message posted already: its files were fetched.
		return s.Post(ctx, i, i.ChannelID, chat.NewMessage{Once: in.Once})
	}
	allowed, _, err := s.Limiter.Allow(ctx, "webhook:"+id.String())
	if err != nil {
		return chat.MessageView{}, fmt.Errorf("rate limit: %w", err)
	}
	if !allowed {
		return chat.MessageView{}, integrations.ErrRateLimited
	}
	if len(in.Files) > MaxWebhookFiles {
		return chat.MessageView{}, integrations.Invalid("files", fmt.Sprintf("at most %d", MaxWebhookFiles))
	}
	if err := integrations.MayNotify(i, in.Markdown); err != nil {
		return chat.MessageView{}, err // before any file is fetched
	}
	as := integrations.AsAccount(ctx, i.AccountID)
	ids, err := s.fetchFiles(as, i.ChannelID, in.Files)
	if err != nil {
		return chat.MessageView{}, err
	}
	persona, err := integrations.PersonaOf(i.Overrides, in.Persona)
	if err != nil {
		return chat.MessageView{}, err
	}
	return s.Post(ctx, i, i.ChannelID, chat.NewMessage{
		Markdown: in.Markdown, ThreadRootID: in.ThreadRootID, AttachmentIDs: ids, Interaction: in.Interaction,
		Persona: persona, Cards: in.Cards, Once: in.Once,
	})
}

// fetchFiles downloads each file and uploads it to the channel as the
// webhook's account, so the message can attach it.
func (s *Service) fetchFiles(ctx context.Context, channelID uuid.UUID, refs []FileRef) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, 0, len(refs))
	for n, ref := range refs {
		field := fmt.Sprintf("files[%d].url", n)
		raw, err := integrations.CheckURL(field, ref.URL)
		if err != nil {
			return nil, err
		}
		att, err := s.fetchFile(ctx, channelID, raw, ref.Name)
		if err != nil {
			return nil, err
		}
		ids = append(ids, att.ID)
	}
	return ids, nil
}

func (s *Service) fetchFile(ctx context.Context, channelID uuid.UUID, raw, name string) (chat.Attachment, error) {
	f, err := s.Fetcher.Fetch(ctx, raw)
	if err != nil {
		// Which check refused an address, or that it was refused at all, is
		// nothing an outside caller needs: it would map the private network.
		return chat.Attachment{}, fmt.Errorf("%w: files: %s could not be fetched", integrations.ErrInvalidInput, redactedURL(raw))
	}
	defer func() { _ = f.Body.Close() }() // the upload read what it needed
	if name == "" {
		name = f.Name
	}
	return s.Chat.Upload(ctx, channelID, chat.Upload{Name: name, ContentType: f.ContentType, Body: f.Body})
}

// redactedURL keeps scheme, host and the file name: a URL may carry a
// token in its query.
func redactedURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "the URL"
	}
	return u.Scheme + "://" + u.Host + "/…/" + path.Base(u.Path)
}

// Copied reports whether the incoming webhook rawID was copied into a
// workflow (ADR 0037): a post to it then starts that workflow's runs
// (ReceiveWorkflow) instead of posting itself. An id that is none is no
// copy; VerifyToken refused it before.
func (s *Service) Copied(ctx context.Context, rawID string) (bool, error) {
	id, err := uuid.Parse(rawID)
	if err != nil {
		return false, nil //nolint:nilerr // VerifyToken refused it
	}
	i, err := s.Store.IntegrationByID(ctx, id)
	if errors.Is(err, integrations.ErrNotFound) {
		return false, nil
	}
	return err == nil && i.CopiedAt != nil, err
}

// ReceiveCopied posts a message through an incoming webhook the upgrade
// copied into a workflow, as Receive posted it before (ADR 0037: nothing
// outside notices): the workflow's leading post runs in the request, with
// the thread, the files, the display name where the webhook allows one
// and the mentions the message names, checked here as before. body is
// the request's, which the workflow's run keeps.
func (s *Service) ReceiveCopied(ctx context.Context, id uuid.UUID, body []byte, in IncomingMessage) (chat.MessageView, error) {
	i, err := s.Store.IntegrationByID(ctx, id)
	if errors.Is(err, integrations.ErrNotFound) || err == nil && (i.Kind != integrations.KindIncoming || i.CopiedAt == nil) {
		return chat.MessageView{}, integrations.ErrBadToken // deleted since it verified
	}
	if err != nil {
		return chat.MessageView{}, err
	}
	allowed, _, err := s.Limiter.Allow(ctx, "webhook:"+id.String())
	if err != nil {
		return chat.MessageView{}, fmt.Errorf("rate limit: %w", err)
	}
	if !allowed {
		return chat.MessageView{}, integrations.ErrRateLimited
	}
	if len(in.Files) > MaxWebhookFiles {
		return chat.MessageView{}, integrations.Invalid("files", fmt.Sprintf("at most %d", MaxWebhookFiles))
	}
	if err := integrations.MayNotify(i, in.Markdown); err != nil {
		return chat.MessageView{}, err
	}
	persona, err := integrations.PersonaOf(i.Overrides, in.Persona)
	if err != nil {
		return chat.MessageView{}, err
	}
	with := integrations.CopiedPost{ThreadRootID: in.ThreadRootID, Persona: persona, Mentions: true, Once: in.Once}
	if len(in.Files) > 0 {
		with.Attach = func(as context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
			return s.fetchFiles(as, channelID, in.Files)
		}
	}
	return s.PostCopied(ctx, id, body, with)
}
