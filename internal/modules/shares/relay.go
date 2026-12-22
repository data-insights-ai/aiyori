// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package shares

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/mentions"

	"github.com/bds421/rho-kit/runtime/v2/batchworker"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/egress"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// What one side of a shared channel tells the other: a message to
// relay, an author removed, or the end of sharing.
const (
	eventMessage       = "message"
	eventAuthorRemoved = "author.removed"
	eventEnded         = "share.ended"
)

// ShareDeliveryKind is what a share's delivery sends.
type ShareDeliveryKind string

// The kinds: a message's current state, or that an author was removed.
const (
	ShareMessage ShareDeliveryKind = "message"
	ShareAuthor  ShareDeliveryKind = "author"
)

// ShareDelivery is one thing a share sends to the other side, with its
// outcome, never its content.
type ShareDelivery struct {
	ID        uuid.UUID
	ShareID   uuid.UUID
	Kind      ShareDeliveryKind
	SubjectID uuid.UUID
	egress.Attempt
	CreatedAt time.Time
	UpdatedAt time.Time
}

// shareEvent is what goes to the other side, signed. ID is new for every
// attempt: the receiver takes each id once, so a replayed request does
// nothing, and a retry after a lost answer is applied again, which the
// message's ChangedAt makes harmless.
type shareEvent struct {
	ID       uuid.UUID       `json:"id"`
	Version  int             `json:"protocolVersion,omitzero"`
	Type     string          `json:"type"`
	Message  *relayedMessage `json:"message,omitempty"`
	AuthorID uuid.UUID       `json:"authorId,omitzero"`
}

// relayedMessage is a message's current state as the other side copies
// it. Mentions are names, not ids (mentions.Replace); files stay on
// their side.
type relayedMessage struct {
	ID           uuid.UUID `json:"id"`
	ThreadRootID uuid.UUID `json:"threadRootId,omitzero"`
	// ThreadRootHere says the thread's first message was written on the
	// receiving side, so ThreadRootID is its id there.
	ThreadRootHere bool      `json:"threadRootHere,omitzero"`
	AuthorID       uuid.UUID `json:"authorId"`
	AuthorName     string    `json:"authorName"`
	Markdown       string    `json:"markdown,omitempty"`
	Deleted        bool      `json:"deleted,omitzero"`
	// ChangedAt is when the message was posted, last edited or deleted
	// here: the receiver applies only what is newer than its copy.
	ChangedAt time.Time `json:"changedAt"`
	// NoPreviews: the copy's links get no previews: an assistant's
	// answer, or the workspace, the channel or the author here turned them
	// off (noPreviews). A member added in protocol 1
	// (ADR 0033): a receiver that does not know it fetches as before.
	NoPreviews bool `json:"noPreviews,omitzero"`
}

// shareEnvelope is the body of a signed event: the receiver's share and
// the event as a string, so the signature covers its exact bytes.
type shareEnvelope struct {
	ShareID uuid.UUID `json:"shareId"`
	Event   string    `json:"event"`
}

// MessageChanged queues a message of a shared channel for the other side:
// the outbox relay hands it every message posted, edited or deleted and
// every answer that changed, at least once. Messages that came from the
// other side, history from before the share (crosses) and answers still
// being written are not sent; a change while one is pending sends the
// newest state once.
func (s *Service) MessageChanged(ctx context.Context, channelID, messageID uuid.UUID) error {
	sh, err := s.p.Store.ShareOfChannel(ctx, channelID)
	if errors.Is(err, ErrNotFound) || err == nil && sh.State != ShareActive {
		return nil
	}
	if err != nil {
		return err
	}
	m, err := s.p.Chat.Message(asAccount(ctx, sh.AccountID), messageID)
	if notFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if m.Relayed() || m.AuthorID == sh.AccountID || m.Answer.Open() {
		return nil
	}
	if ok, err := s.crosses(ctx, sh, m); err != nil || !ok {
		return err
	}
	return s.queueShare(ctx, sh.ID, ShareMessage, messageID)
}

// AuthorRemoved tells every shared channel's other side that an account
// was deleted here, so it clears that author's name from its copies
// (docs/adr/0016-retention-and-personal-data.md). It checks no caller.
func (s *Service) AuthorRemoved(ctx context.Context, userID uuid.UUID) error {
	shares, err := s.p.Store.Shares(ctx)
	if err != nil {
		return err
	}
	for _, sh := range shares {
		if sh.State != ShareActive {
			continue
		}
		if err := s.queueShare(ctx, sh.ID, ShareAuthor, userID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) queueShare(ctx context.Context, shareID uuid.UUID, kind ShareDeliveryKind, subject uuid.UUID) error {
	now := s.now()
	d := ShareDelivery{ID: uuid.NewV7(), Status: egress.DeliveryPending, NextAttemptAt: &now, CreatedAt: now, UpdatedAt: now,
		ShareID: shareID, Kind: kind, SubjectID: subject}
	if err := s.p.Store.QueueShareDelivery(ctx, d); err != nil {
		return err
	}
	s.p.Wake()
	return nil
}

// The worker's bounds: a claim leases one delivery for its attempt (a
// request takes at most 10 seconds, the egress client's), and a call
// claims at most deliveryBatch.
const (
	lease         = time.Minute
	deliveryBatch = 20
)

// DeliverDue sends up to deliveryBatch due deliveries, each claimed alone
// with a lease for one attempt (batchworker.DrainLeased), and returns how
// many it took.
func (s *Service) DeliverDue(ctx context.Context) (int, error) {
	claim := func(ctx context.Context, now, until time.Time) (ShareDelivery, bool, error) {
		return s.p.Store.ClaimShareDelivery(ctx, now, until)
	}
	attempt := func(ctx context.Context, d ShareDelivery) attempted {
		d, channelID := s.attemptShare(ctx, d)
		return attempted{d, channelID}
	}
	finish := func(ctx context.Context, claimed ShareDelivery, a attempted, until time.Time) error {
		if egress.Unchanged(claimed.Attempt, a.delivery.Attempt) {
			a.channelID = uuid.UUID{} // a pause that changes nothing seen tells no one
		}
		return s.finishShare(ctx, a.delivery, a.channelID, until)
	}
	return batchworker.DrainLeased(ctx, batchworker.Lease{Duration: lease, Batch: deliveryBatch, Now: s.p.Now}, claim, attempt, finish)
}

// attempted is a delivery with its outcome and its share's channel, zero
// when the share is gone.
type attempted struct {
	delivery  ShareDelivery
	channelID uuid.UUID
}

// finishShare stores the outcome while the lease holds, with an event to
// the share's channel, whose view counts the failed deliveries; a share
// gone has no channel to tell. When the lease ran out and another worker
// took the delivery, that outcome counts.
func (s *Service) finishShare(ctx context.Context, d ShareDelivery, channelID uuid.UUID, lease time.Time) error {
	d.UpdatedAt = s.now()
	store := func(ctx context.Context, tx Store) error { return tx.FinishShareDelivery(ctx, d, lease) }
	if channelID == (uuid.UUID{}) {
		return store(ctx, s.p.Store)
	}
	return s.emit(ctx, channelID, store)
}

// attemptShare sends a delivery once and returns it with its outcome and
// the share's channel, zero when the share is gone.
func (s *Service) attemptShare(ctx context.Context, d ShareDelivery) (ShareDelivery, uuid.UUID) {
	sh, err := s.p.Store.ShareByID(ctx, d.ShareID)
	if err != nil {
		d.Attempt = s.outcome(d.Attempt, d.CreatedAt, 0, err)
		return d, sh.ChannelID
	}
	if !knows(sh, kindEvents[d.Kind]) {
		// Waiting is no attempt: the claim counted one, given back so the
		// retries stay for failures once the other side has updated.
		next := s.now().Add(waitForUpdate)
		d.Attempts, d.Status, d.NextAttemptAt, d.StatusCode, d.Error = d.Attempts-1, egress.DeliveryPending, &next, 0, WaitingForUpdate
		return d, sh.ChannelID
	}
	ev, err := s.eventOf(ctx, sh, d)
	if notFound(err) {
		d.Status, d.NextAttemptAt, d.Error = egress.DeliverySkipped, nil, "nothing to send"
		return d, sh.ChannelID
	}
	if err != nil {
		d.Attempt = s.outcome(d.Attempt, d.CreatedAt, 0, err)
		return d, sh.ChannelID
	}
	resp, err := s.sendEvent(ctx, sh, ev, d.ID)
	if resp.Status == 409 {
		// The other side waits for the thread's first message, or for an
		// update that knows this event's version; a retry may find it.
		d.Attempt = s.outcome(d.Attempt, d.CreatedAt, 0, ErrUnavailable)
		d.StatusCode, d.Error = resp.Status, "the other side asks to send it again later"
		return d, sh.ChannelID
	}
	d.Attempt = s.outcome(d.Attempt, d.CreatedAt, resp.Status, err)
	if d.Status == egress.DeliveryDelivered {
		_ = s.learnVersion(ctx, sh, resp.Body) // a failure is learned again from the next answer
	}
	return d, sh.ChannelID
}

// sendEvent signs ev with the share's secret and POSTs it to the other
// side through the egress client, public https only, in the version both
// sides speak; errUnknownToPeer when the other side's is too old for it.
func (s *Service) sendEvent(ctx context.Context, sh Share, ev shareEvent, deliveryID uuid.UUID) (egress.Response, error) {
	if !knows(sh, ev.Type) {
		return egress.Response{}, errUnknownToPeer
	}
	secret, err := s.shareSecret(ctx, sh)
	if err != nil {
		return egress.Response{}, err
	}
	return s.sendSigned(ctx, sh, secret, ev, deliveryID)
}

// sendSigned is sendEvent with the share's secret at hand.
func (s *Service) sendSigned(ctx context.Context, sh Share, secret string, ev shareEvent, deliveryID uuid.UUID) (egress.Response, error) {
	ev.ID, ev.Version = uuid.NewV7(), spoken(sh)
	event, err := json.Marshal(ev)
	if err != nil {
		return egress.Response{}, err
	}
	body, err := json.Marshal(shareEnvelope{ShareID: sh.PeerShareID, Event: string(event)})
	if err != nil {
		return egress.Response{}, err
	}
	headers, err := egress.Signed(secret, event, s.now, deliveryID.String())
	if err != nil {
		return egress.Response{}, err
	}
	return s.deliver(ctx, egress.Request{URL: sh.PeerURL + eventsPath, Body: body, Headers: headers, Receiver: sh.ID.String()})
}

// eventOf builds what d sends, reading the message as the share's
// account, so one that lost the channel sends nothing; ErrNotFound when
// there is nothing to send (the message is gone, has no text or is
// history from before the share).
func (s *Service) eventOf(ctx context.Context, sh Share, d ShareDelivery) (shareEvent, error) {
	if d.Kind == ShareAuthor {
		return shareEvent{Type: eventAuthorRemoved, AuthorID: d.SubjectID}, nil
	}
	as := asAccount(ctx, sh.AccountID)
	m, err := s.p.Chat.Message(as, d.SubjectID)
	if err != nil {
		return shareEvent{}, err
	}
	if ok, err := s.crosses(ctx, sh, m); err != nil || !ok {
		return shareEvent{}, cmp.Or(err, ErrNotFound)
	}
	out := relayedMessage{ID: m.ID, AuthorID: m.AuthorID, Deleted: m.Deleted(), ChangedAt: changedAt(m.Message)}
	if !out.Deleted {
		if out, err = s.relayed(as, sh, m, out); err != nil {
			return shareEvent{}, err
		}
		if out.NoPreviews, err = s.noPreviews(as, sh, m); err != nil {
			return shareEvent{}, err
		}
	}
	return shareEvent{Type: eventMessage, Message: &out}, nil
}

// relayed fills in the text, author name and thread of m.
func (s *Service) relayed(ctx context.Context, sh Share, m chat.MessageView, out relayedMessage) (relayedMessage, error) {
	bodies, err := s.p.Bodies.Bodies(ctx, sh.ChannelID, []uuid.UUID{m.ID})
	if err != nil {
		return out, err
	}
	if bodies[m.ID] == "" {
		return out, ErrNotFound
	}
	names, err := s.names(ctx, bodies[m.ID], m.AuthorID)
	if err != nil {
		return out, err
	}
	out.AuthorName = names.person(m.AuthorID)
	out.Markdown = mentions.Replace(bodies[m.ID], names.token)
	if m.Reply() {
		root, err := s.p.Chat.Message(ctx, m.ThreadRootID)
		if err != nil {
			return out, err
		}
		switch {
		case root.Relayed() && root.AuthorID == sh.AccountID:
			out.ThreadRootID, out.ThreadRootHere = root.Origin.ID, true
		case root.Relayed(): // of a former share: this other side never had it
		case crossed(sh, root):
			out.ThreadRootID = root.ID
		}
	}
	return out, nil
}

// crosses reports whether a change of m goes to the other side: m was
// written after the share connected, or the other side has it already.
// Everything else is history, which stays on its side whatever happens to
// it (docs/explanation/shared-channels.md).
func (s *Service) crosses(ctx context.Context, sh Share, m chat.MessageView) (bool, error) {
	if since(sh, m) {
		return true, nil
	}
	return s.p.Store.ShareMessageSent(ctx, sh.ID, m.ID)
}

// since reports whether m was written after the share connected.
func since(sh Share, m chat.MessageView) bool {
	return sh.ConnectedAt != nil && !m.CreatedAt.Before(*sh.ConnectedAt)
}

// crossed reports whether the thread's first message went to the other
// side: written here after the share connected, with text, not deleted.
// A reply to one that did not (an older thread, a message of files only)
// goes there as a message of its own, not into a thread it has not got.
func crossed(sh Share, root chat.MessageView) bool {
	return root.Markdown != "" && !root.Deleted() && since(sh, root)
}

// changedAt is when m was posted, last edited or deleted.
func changedAt(m chat.Message) time.Time {
	switch {
	case m.DeletedAt != nil:
		return *m.DeletedAt
	case m.EditedAt != nil:
		return *m.EditedAt
	}
	return m.CreatedAt
}

// Hears are the core's events the module reacts to, each a durable job
// (module.Provides.Hears): every message posted, edited or deleted and
// every answer that changed goes to MessageChanged, which queues it once
// however often it hears of it.
func (s *Service) Hears() map[module.CoreEvent]module.Hear {
	changed := func(ctx context.Context, payload []byte) error {
		ids, err := module.ParseEventIDs(payload)
		if err == nil && ids.MessageID == (uuid.UUID{}) {
			err = errors.New("shares: an event without messageId")
		}
		if err != nil {
			return err
		}
		return s.MessageChanged(ctx, ids.ChannelID, ids.MessageID)
	}
	out := map[module.CoreEvent]module.Hear{}
	for _, e := range []chat.EventType{chat.MessagePosted, chat.MessageEdited, chat.MessageDeleted, chat.AnswerUpdated} {
		out[module.CoreEvent(e)] = changed
	}
	return out
}

// Sweep drops the delivery log older than keep (except what tells which
// history crossed, Store.DeleteShareDeliveriesBefore) and the receipts past
// twice the signature's window, for the worker's round.
func (s *Service) Sweep(ctx context.Context) error {
	_, err := s.p.Store.DeleteShareDeliveriesBefore(ctx, s.now().Add(-keep))
	_, receiptErr := s.p.Store.DeleteShareReceiptsBefore(ctx, s.now().Add(-2*egress.ReplayWindow))
	return errors.Join(err, receiptErr)
}

// keep is how long the delivery log is kept.
const keep = 30 * 24 * time.Hour

// Work is one round of the module's worker (rho-kit's batchworker, woken
// when a delivery is queued): it sends what is due until fewer than a
// batch are left, then sweeps. While the module is switched off it only
// sweeps (module.Open): the log goes at its time whatever a switch says.
func (s *Service) Work(ctx context.Context) error {
	var errs []error
	for module.Open(ctx) {
		n, err := s.DeliverDue(ctx)
		if err != nil {
			errs = append(errs, err)
		}
		if err != nil || n < deliveryBatch || ctx.Err() != nil {
			break
		}
	}
	return errors.Join(append(errs, s.Sweep(ctx))...)
}
