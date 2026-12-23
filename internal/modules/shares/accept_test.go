// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package shares_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/shares"
)

// invitation is Acme's code for a channel, and Beta with its own.
func invitation(t *testing.T) (a, b *harness, aCtx, bCtx context.Context, issued shares.IssuedShare, bChan chat.ChannelView) {
	t.Helper()
	a, b = newHarnessAt(t, "https://a.example.org", "Acme", nil), newHarnessAt(t, "https://b.example.org", "Beta", nil)
	link(t, a, b)
	link(t, b, a)
	aCtx, _ = a.admin()
	bCtx, _ = b.admin()
	issued, err := a.service.CreateShare(aCtx, a.channel(aCtx, "launch", chat.KindPublic).ID)
	if err != nil {
		t.Fatal(err)
	}
	return a, b, aCtx, bCtx, issued, b.channel(bCtx, "partner", chat.KindPublic)
}

// When the connecting side cannot store the share the other side already
// connected, it tells the other side that sharing ended, so nobody there
// writes to a channel that reaches no one.
func TestAFailedAcceptEndsTheOtherSidesShare(t *testing.T) {
	a, b, aCtx, bCtx, issued, bChan := invitation(t)
	failed := errors.New("the database is away")
	broken := b.with(func(p *shares.Ports) { p.Store = brokenInsert{b.store, failed} })
	_, err := broken.AcceptShare(bCtx, bChan.ID, shares.AcceptShare{URL: issued.URL, Code: issued.Code})
	if !errors.Is(err, failed) {
		t.Fatalf("accept: %v, want the store's failure", err)
	}
	if sh, there, err := a.service.ChannelShare(aCtx, issued.ChannelID); err != nil || there {
		t.Errorf("the inviting side still shares: %+v, %v", sh, err)
	}
}

// Whoever accepts may close the page meanwhile: the connection is made to
// the end, on both sides.
func TestAcceptingOutlivesItsRequest(t *testing.T) {
	a, b, aCtx, bCtx, issued, bChan := invitation(t)
	ctx, leave := context.WithCancel(bCtx)
	answer := b.sender.Answer
	b.sender.Answer = func(r egress.Request) (egress.Response, error) {
		leave()
		return answer(r)
	}
	b.service = b.with(func(p *shares.Ports) { p.Sender = &attentive{b.sender} })
	if _, err := b.service.AcceptShare(ctx, bChan.ID, shares.AcceptShare{URL: issued.URL, Code: issued.Code}); err != nil {
		t.Fatal(err)
	}
	if sh, there, err := a.service.ChannelShare(aCtx, issued.ChannelID); err != nil || !there || sh.State != shares.ShareActive {
		t.Errorf("the inviting side: %+v, %t, %v", sh, there, err)
	}
}

// The inviting side ends the share again when it cannot answer the
// connecting one, which then knows of no share.
func TestAnUnansweredConnectionEndsHere(t *testing.T) {
	a, _, aCtx, _, issued, _ := invitation(t)
	ctx, hangUp := context.WithCancel(t.Context())
	hangUp()
	in := shares.ShareConnect{Code: issued.Code, URL: "https://b.example.org", ShareID: uuid.NewV7(), Name: "Beta"}
	if _, err := connect(ctx, a.service, in); err == nil {
		t.Fatal("a connection nobody waits for was answered")
	}
	if sh, there, err := a.service.ChannelShare(aCtx, issued.ChannelID); err != nil || there && sh.State == shares.ShareActive {
		t.Errorf("shared with a side that knows nothing of it: %+v, %v", sh, err)
	}
}

// brokenInsert is a store that keeps no new share.
type brokenInsert struct {
	shares.Store
	err error
}

func (b brokenInsert) InTx(ctx context.Context, fn func(context.Context, shares.Store) error) error {
	return b.Store.InTx(ctx, func(ctx context.Context, tx shares.Store) error { return fn(ctx, brokenInsert{tx, b.err}) })
}

func (b brokenInsert) InsertShare(context.Context, shares.Share) error { return b.err }

// attentive is a sender that, like the egress client, gives up once its
// caller is gone.
type attentive struct{ next shares.Sender }

func (a *attentive) Send(ctx context.Context, r egress.Request) (egress.Response, error) {
	resp, err := a.next.Send(ctx, r)
	return resp, errors.Join(err, ctx.Err())
}
