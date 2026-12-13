// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package transcripts

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/runtime/v2/batchworker"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

// ReceiveCallTranscript queues a transcript a tool announced for the
// call at its space, or else of its subscription, once; a call nobody
// follows is nothing to do. The transcript is read later with the
// person's grant and checked to be of the call's space, never taken from
// the event.
func (s *Service) ReceiveCallTranscript(ctx context.Context, ev meetings.CallEvent) error {
	c, err := s.Store.CallBySpace(ctx, ev.Tool, ev.Space)
	if errors.Is(err, meetings.ErrNotFound) && ev.Subscription != "" {
		c, err = s.Store.CallBySubscription(ctx, ev.Tool, ev.Subscription)
	}
	if errors.Is(err, meetings.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	now := s.Now()
	fresh, err := s.Store.InsertCallImport(ctx, meetings.CallImport{ID: uuid.NewV7(), CallID: c.ID, Transcript: ev.Transcript, NextAttemptAt: &now})
	if errors.Is(err, meetings.ErrNotFound) {
		return nil // the call went meanwhile
	}
	if fresh {
		s.Wake()
	}
	return err
}

// ImportCallsDue imports up to importBatch due transcripts of followed
// calls, each claimed alone with a lease, as ImportDue does a feed's.
func (s *Service) ImportCallsDue(ctx context.Context) (int, error) {
	claim := func(ctx context.Context, now, until time.Time) (meetings.CallImport, bool, error) {
		return s.Store.ClaimDueCallImport(ctx, now, until, rootID())
	}
	finish := func(ctx context.Context, _ meetings.CallImport, out meetings.CallImport, until time.Time) error {
		out.UpdatedAt = s.Now()
		return s.Store.FinishCallImport(ctx, out, until)
	}
	return batchworker.DrainLeased(ctx, batchworker.Lease{Duration: lease, Batch: importBatch, Now: s.Now}, claim, s.importCallOnce, finish)
}

// importCallOnce reads the transcript with the person's grant, while they
// still read the call's channel, posts it there as the app's account and
// wakes the channel's observer, if it has one, to summarize it for them.
func (s *Service) importCallOnce(ctx context.Context, i meetings.CallImport) meetings.CallImport {
	d, t, err := s.callTranscript(ctx, i)
	if err == nil {
		text, terr := transcriptText(t.VTT)
		posted, summarized := s.publish(ctx, d, i.MessageID, t, text)
		err = errors.Join(terr, posted)
		if err == nil && summarized != nil {
			i.Status, i.NextAttemptAt, i.Error = meetings.ImportImported, nil, notSummarized
			return i
		}
	}
	i.Status, i.NextAttemptAt, i.Error = s.outcome(i.Attempts, err)
	return i
}

// callTranscript is the call's transcript and where it goes.
func (s *Service) callTranscript(ctx context.Context, i meetings.CallImport) (destination, meetings.Transcript, error) {
	c, err := s.Store.CallByID(ctx, i.CallID)
	if err != nil {
		return destination{}, meetings.Transcript{}, err
	}
	settings, err := s.Store.CallSettings(ctx, c.Tool)
	if err != nil {
		return destination{}, meetings.Transcript{}, err
	}
	follower, ok := s.FollowerOf(c.Tool)
	if !ok || settings.AccountID == (uuid.UUID{}) {
		return destination{}, meetings.Transcript{}, meetings.Invalid("tool", "a meeting tool whose calls' transcripts come in")
	}
	// The person still reads the channel, as a feed's creator must.
	p, err := s.Principals.PrincipalOf(ctx, c.UserID, uuid.UUID{})
	if errors.Is(err, identity.ErrNotFound) {
		return destination{}, meetings.Transcript{}, meetings.ErrNotFound
	}
	if err == nil {
		_, err = s.Chat.Channel(identity.WithPrincipal(ctx, p), c.ChannelID)
	}
	if err != nil {
		return destination{}, meetings.Transcript{}, err
	}
	channel, err := s.Chat.Channel(meetings.AsAccount(ctx, settings.AccountID), c.ChannelID)
	if err != nil {
		return destination{}, meetings.Transcript{}, err
	}
	as, err := s.conns.ActorOf(ctx, c.UserID, c.Tool, c.Account)
	if err != nil {
		return destination{}, meetings.Transcript{}, err
	}
	t, err := follower.CallTranscript(ctx, as, c.Space, i.Transcript)
	if err != nil {
		return destination{}, meetings.Transcript{}, err
	}
	t.Topic = c.Title
	if t.Topic == "" {
		t.Topic = c.Tool.Name()
	}
	d := destination{ChannelID: c.ChannelID, AccountID: settings.AccountID, AssistantID: channel.ObserverID, For: c.UserID, KeyID: c.KeyID, ItemID: i.ID}
	return d, t, nil
}
