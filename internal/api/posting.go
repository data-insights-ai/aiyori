// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package api

import (
	"context"
	"uuid"
)

// Posting is the message a request with an Idempotency-Key posts: the
// handler gives it to the post (chat.NewMessage.Once), which names the
// message in its own transaction, so a retry finds it even when the server
// was lost before the answer was kept. A nil one, of a request without a
// key, does nothing.
type Posting struct {
	key     string
	message uuid.UUID
	note    func(ctx context.Context, messageID uuid.UUID) error
}

type postingKey struct{}

// WithPosting returns ctx with room for the key's Posting; the
// idempotency middleware's route sets it, its store begins it.
func WithPosting(ctx context.Context) context.Context {
	return context.WithValue(ctx, postingKey{}, new(Posting))
}

// PostingOf is the Posting of the request of ctx, nil for one whose route
// takes no key.
func PostingOf(ctx context.Context) *Posting {
	p, _ := ctx.Value(postingKey{}).(*Posting)
	return p
}

// Begin says under which key the store keeps the request, which message an
// earlier request with it posted, zero for none, and how to note the one
// this request posts.
func (p *Posting) Begin(key string, posted uuid.UUID, note func(ctx context.Context, messageID uuid.UUID) error) {
	if p != nil {
		p.key, p.message, p.note = key, posted, note
	}
}

// Key names the request to its retries: the Idempotency-Key with the route
// and the caller; "" without one.
func (p *Posting) Key() string {
	if p == nil {
		return ""
	}
	return p.key
}

// Posted is the message an earlier request with the key posted; zero for
// none.
func (p *Posting) Posted() uuid.UUID {
	if p == nil {
		return uuid.UUID{}
	}
	return p.message
}

// Note names the message the request posts, in the post's transaction; an
// error, and the post fails with it, when another request with the key
// named one meanwhile.
func (p *Posting) Note(ctx context.Context, messageID uuid.UUID) error {
	if p == nil || p.note == nil {
		return nil
	}
	return p.note(ctx, messageID)
}
