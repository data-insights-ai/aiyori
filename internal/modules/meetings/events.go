// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package meetings

import (
	"context"
	"errors"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

// VerifyEvent checks an event a tool's app sent with the app's webhook
// secret, the only credential of its request (the endpoint's Verify): a
// tool nobody set up and an event that does not verify both answer
// ErrBadToken.
func (s *Service) VerifyEvent(ctx context.Context, tool Tool, e SignedEvent) error {
	client, _, secrets, err := s.AppOf(ctx, tool)
	if errors.Is(err, ErrInvalidInput) {
		return ErrBadToken
	}
	if err != nil {
		return err
	}
	err = client.Verify(secrets.WebhookSecret, e, s.Now())
	if errors.Is(err, egress.ErrBadSignature) {
		return ErrBadToken
	}
	return err
}

// PushAccount is the service account a tool's push subscription
// authenticates as, the only credential of its requests: a tool nobody
// set up for transcripts answers ErrBadToken.
func (s *Service) PushAccount(ctx context.Context, tool Tool) (string, error) {
	c, err := s.Store.CallSettings(ctx, tool)
	if errors.Is(err, ErrNotFound) || err == nil && !c.Transcripts() {
		return "", ErrBadToken
	}
	return c.Push.Account, err
}
