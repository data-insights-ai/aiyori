// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package push

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// SourceMessage is a push's source at the level all: a new message that
// is no notification.
const SourceMessage notify.Source = "message"

// push is one push to a person's browsers.
type push struct {
	RecipientID uuid.UUID
	// NotificationID is the notification it tells of; zero at the level
	// all.
	NotificationID uuid.UUID
	Source         notify.Source
	ChannelID      uuid.UUID
	MessageID      uuid.UUID
	ThreadRootID   uuid.UUID
	CreatedAt      time.Time
	// Priority is the priority of the message a notification is about.
	Priority notify.Priority
	// ActorID is who sent the message, whom the push names; zero for a
	// notice nobody sent.
	ActorID uuid.UUID
	// Fold is what a push of reactions tells of: the reactions to one
	// message within one fold window (foldReactions); zero for any other.
	Fold uuid.UUID
}

// about is what the push tells of, which goes to a person once.
func (p push) about() uuid.UUID { return cmp.Or(p.Fold, p.MessageID, p.NotificationID) }

// notification is a direct message's or a thread reply's push as the
// notification notify keeps of neither, for notify.PushHeld.
func (p push) notification() notify.Notification {
	return notify.Notification{RecipientID: p.RecipientID, Source: p.Source, ChannelID: p.ChannelID, MessageID: p.MessageID,
		ThreadRootID: p.ThreadRootID, ActorID: p.ActorID, CreatedAt: p.CreatedAt, Priority: p.Priority}
}

// Hears are the core's events the module reacts to
// (module.Provides.Hears), by name, each run as a job on the module's own
// queue: a new notification pushes when it alerts, and so does a direct
// message or a thread reply that alerted its person; a new message pushes
// to the members at the level all. A job that runs twice pushes once
// (delivery.Store.ClaimPush).
func (s *Service) Hears() map[string]func(ctx context.Context, payload []byte) error {
	return map[string]func(context.Context, []byte) error{
		string(notify.NotificationCreated): s.NotificationCreated,
		string(notify.MessageAlerted):      s.MessageAlerted,
		string(chat.MessagePosted):         s.MessagePosted,
	}
}

// MessageAlerted pushes a direct message or a thread reply to the browsers
// of the person it alerted, as NotificationCreated pushes a notification:
// notify keeps none of either (notify.Source.Kept), so the event names
// the person and the message, and their settings decide now
// (notify.Service.PushHeld).
func (s *Service) MessageAlerted(ctx context.Context, payload []byte) error {
	var m struct {
		UserID       uuid.UUID `json:"userId"`
		ChannelID    uuid.UUID `json:"channelId"`
		MessageID    uuid.UUID `json:"messageId"`
		ThreadRootID uuid.UUID `json:"threadRootId"`
	}
	if err := json.Unmarshal(payload, &m); err != nil || m.UserID == (uuid.UUID{}) || m.MessageID == (uuid.UUID{}) {
		return fmt.Errorf("delivery: message.alerted without userId or messageId: %w", err)
	}
	if s.Push == nil {
		return nil
	}
	news, err := s.Messages.Posted(ctx, m.MessageID)
	if errors.Is(err, chat.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	p := push{RecipientID: m.UserID, Source: notify.SourceDirect, ChannelID: m.ChannelID, MessageID: m.MessageID, ThreadRootID: m.ThreadRootID,
		CreatedAt: news.At, Priority: news.Priority, ActorID: news.AuthorID}
	if m.ThreadRootID != (uuid.UUID{}) {
		p.Source = notify.SourceThreadReply
	}
	if hold, err := s.Notify.PushHeld(ctx, p.notification()); err != nil || hold != "" {
		s.droppedIf(ctx, err == nil, p, string(hold))
		return err
	}
	return s.send(ctx, []push{p})
}

// NotificationCreated pushes a new notification to the browsers of its
// recipient where their push level lets it (notify.Service.Pushes), while
// push is on and they are not using Aiyori right now.
func (s *Service) NotificationCreated(ctx context.Context, payload []byte) error {
	var ids struct {
		NotificationID uuid.UUID `json:"notificationId"`
	}
	if err := json.Unmarshal(payload, &ids); err != nil || ids.NotificationID == (uuid.UUID{}) {
		return fmt.Errorf("delivery: notification.created without notificationId: %w", err)
	}
	if s.Push == nil {
		return nil
	}
	n, err := s.Notify.Notification(ctx, ids.NotificationID)
	if errors.Is(err, notify.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	p := push{
		RecipientID: n.RecipientID, NotificationID: n.ID, Source: n.Source, ChannelID: n.ChannelID,
		MessageID: n.MessageID, ThreadRootID: n.ThreadRootID, CreatedAt: n.CreatedAt, Priority: n.Priority, ActorID: n.ActorID,
	}
	if !n.Unread() {
		s.droppedIf(ctx, true, p, reasonRead)
		return nil
	}
	if hold, err := s.Notify.PushHeld(ctx, n); err != nil || hold != "" {
		s.droppedIf(ctx, err == nil, p, string(hold))
		return err
	}
	if n.Source == notify.SourceReaction {
		return s.foldReactions(ctx, p)
	}
	return s.send(ctx, []push{p})
}

// MessagePosted pushes a new message to the members whose push level for
// the conversation is all, who have push on, did not mute it and are not in
// do not disturb; never to its author. A notification about the same
// message pushes once.
func (s *Service) MessagePosted(ctx context.Context, payload []byte) error {
	var m struct {
		ChannelID    uuid.UUID `json:"channelId"`
		MessageID    uuid.UUID `json:"messageId"`
		ThreadRootID uuid.UUID `json:"threadRootId"`
		AuthorID     uuid.UUID `json:"userId"`
	}
	if err := json.Unmarshal(payload, &m); err != nil || m.MessageID == (uuid.UUID{}) {
		return fmt.Errorf("delivery: message.posted without messageId: %w", err)
	}
	if s.Push == nil {
		return nil
	}
	news, err := s.Messages.Posted(ctx, m.MessageID)
	if errors.Is(err, chat.ErrNotFound) || err == nil && s.Now().Sub(news.At) > delivery.PushMaxAge {
		return nil
	}
	if err != nil {
		return err
	}
	wanted, err := s.wantingAll(ctx, m.ChannelID, m.AuthorID)
	if err != nil || len(wanted) == 0 {
		return err
	}
	pushes := make([]push, len(wanted))
	for i, id := range wanted {
		pushes[i] = push{RecipientID: id, Source: SourceMessage, ChannelID: m.ChannelID, MessageID: m.MessageID, ThreadRootID: m.ThreadRootID, CreatedAt: news.At,
			ActorID: m.AuthorID}
	}
	return s.send(ctx, pushes)
}

// wantingAll are the members of a conversation but its author who have
// push on and are alerted of every message now. It narrows notify's
// candidates (the members, or the few who chose all in a large
// conversation), so a message costs those who may want it, not the
// conversation's size.
func (s *Service) wantingAll(ctx context.Context, channelID, authorID uuid.UUID) ([]uuid.UUID, error) {
	ids, err := s.Notify.PushAllCandidates(ctx, channelID)
	if err != nil {
		return nil, err
	}
	ids = slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return id == authorID })
	if len(ids) == 0 {
		return nil, nil
	}
	choices, err := s.Store.ChoicesOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	ids = slices.DeleteFunc(ids, func(id uuid.UUID) bool { return !choices[id].Push })
	if len(ids) == 0 {
		return nil, nil
	}
	return s.Notify.PushingAll(ctx, channelID, ids)
}

// send sends the pushes to the browsers of people not using Aiyori right
// now. For someone attending (chat's presence: a focused tab with input
// in the last two minutes) the focused window in front of them tells them, so their
// push waits for their push delay and goes to all their browsers only if
// it is still unread then (later). One that waited longer than
// delivery.PushMaxAge is dropped. Failures of single browsers come back
// joined, after the others were tried; the job that is tried again then
// pushes nothing twice.
func (s *Service) send(ctx context.Context, pushes []push) error {
	now := s.Now()
	pushes = slices.DeleteFunc(pushes, func(p push) bool {
		old := now.Sub(p.CreatedAt) > delivery.PushMaxAge
		s.droppedIf(ctx, old, p, reasonOld)
		return old
	})
	if len(pushes) == 0 {
		return nil
	}
	people := make([]uuid.UUID, 0, len(pushes))
	for _, p := range pushes {
		people = append(people, p.RecipientID)
	}
	slices.SortFunc(people, func(a, b uuid.UUID) int { return a.Compare(b) })
	attending, err := s.Presence.Attending(ctx, slices.Compact(people))
	if err != nil {
		return err
	}
	var errs []error
	for _, p := range pushes {
		if slices.Contains(attending, p.RecipientID) {
			errs = append(errs, s.later(ctx, p))
		} else {
			errs = append(errs, s.sendPush(ctx, p))
		}
	}
	return errors.Join(errs...)
}

// sendPush sends one push to each browser of the person, while push is
// still on and they may still hear of the conversation, once per message
// (ClaimPush), and deletes what the push service no longer knows. When
// no push service took it, the claim is given back (ReleasePush), so the
// job that is tried again sends it.
func (s *Service) sendPush(ctx context.Context, p push) error {
	c, err := s.Store.ChoiceOf(ctx, p.RecipientID)
	if err != nil || !c.Push {
		s.droppedIf(ctx, err == nil, p, reasonOff)
		return err
	}
	n, err := s.told(ctx, p)
	if err != nil || n == nil {
		return err
	}
	subs, err := s.Store.PushSubscriptionsOf(ctx, p.RecipientID)
	if err != nil || len(subs) == 0 {
		s.droppedIf(ctx, err == nil, p, reasonNoSubscription)
		return err
	}
	payload, err := s.pushPayload(ctx, p, *n)
	if err != nil {
		return err
	}
	if claimed, err := s.Store.ClaimPush(ctx, p.RecipientID, p.about(), s.Now()); err != nil || !claimed {
		return err
	}
	taken := false
	var errs []error
	for _, sub := range subs {
		err := s.Push.Send(ctx, sub, payload)
		taken = taken || err == nil
		if errors.Is(err, delivery.ErrPushGone) {
			err = s.forget(ctx, sub)
		}
		errs = append(errs, err)
	}
	if err := errors.Join(errs...); err == nil || taken {
		return err
	}
	// Also when the job's time is up, which is when a push service hangs.
	errs = append(errs, s.Store.ReleasePush(context.WithoutCancel(ctx), p.RecipientID, p.about()))
	return errors.Join(errs...)
}

// told is what the push tells of, while the person may still hear of it
// (notify.Service.Told); nil when they may not, or a notification is gone.
// A notification is read again by its id: a push that waited (Delayed)
// carries ids only.
func (s *Service) told(ctx context.Context, p push) (*notify.Notification, error) {
	n := p.notification()
	if p.NotificationID != (uuid.UUID{}) {
		var err error
		if n, err = s.Notify.Notification(ctx, p.NotificationID); errors.Is(err, notify.ErrNotFound) {
			s.droppedIf(ctx, true, p, reasonLeft)
			return nil, nil
		} else if err != nil {
			return nil, err
		}
	}
	ok, err := s.Notify.Told(ctx, n)
	if err != nil || !ok {
		s.droppedIf(ctx, err == nil, p, reasonLeft)
		return nil, err
	}
	return &n, nil
}

// forget deletes a browser the push service no longer knows and tells
// the person's tabs, so one in the background of that browser stops
// leaving its alerts to a push that no longer comes.
func (s *Service) forget(ctx context.Context, sub delivery.Subscription) error {
	return s.Store.InTx(ctx, func(ctx context.Context, tx delivery.Store) error {
		if err := tx.DeletePushEndpoint(ctx, sub.ID); err != nil {
			return err
		}
		return tx.Emit(ctx, delivery.SettingsChanged(sub.UserID))
	})
}

// pushPayload is what the service worker shows: a title naming who sent
// it, as the person sees them, after an important or urgent message's
// priority; a line naming the conversation and why, never message text
// (ADR 0006); the page to open and a tag that folds pushes of one
// conversation into one alert. It is encrypted for the browser, so the
// push service reads none of it.
func (s *Service) pushPayload(ctx context.Context, p push, n notify.Notification) ([]byte, error) {
	c, err := s.Directory.Contact(ctx, p.RecipientID)
	if err != nil {
		return nil, err
	}
	place := ""
	if p.ChannelID != (uuid.UUID{}) {
		names, err := s.Directory.Places(ctx, p.RecipientID, []uuid.UUID{p.ChannelID})
		if err != nil {
			return nil, err
		}
		place = names[p.ChannelID]
	}
	sender, workspace, err := s.sender(ctx, p.RecipientID, n.ActorID)
	if err != nil {
		return nil, err
	}
	// Thread lets the browser close a reply's alert when the thread is read
	// there, not when only the conversation's main view is (worker's
	// closeAlerts).
	return json.Marshal(struct {
		Title  string    `json:"title"`
		Body   string    `json:"body"`
		URL    string    `json:"url"`
		Tag    string    `json:"tag"`
		Thread uuid.UUID `json:"thread,omitzero"`
	}{pushTitle(c.Language, p.Priority, sender, workspace), pushLine(c.Language, n, place, sender.Name), pushPath(p, n.Link), pushTag(p), p.ThreadRootID})
}

// sender is who sent what a push tells of, as the person sees them, and
// the workspace's name, which the sender's may not pass for; nobody for
// a notice nobody sent or a sender the person may not see.
func (s *Service) sender(ctx context.Context, recipientID, actorID uuid.UUID) (delivery.Actor, string, error) {
	if actorID == (uuid.UUID{}) {
		return delivery.Actor{}, "", nil
	}
	names, err := s.Directory.Actors(ctx, recipientID, []uuid.UUID{actorID})
	if err != nil || names[actorID].Name == "" {
		return delivery.Actor{}, "", err
	}
	workspace, err := s.Directory.WorkspaceName(ctx)
	return names[actorID], workspace, err
}

func pushPath(p push, link string) string {
	switch {
	case p.MessageID != (uuid.UUID{}):
		return "/messages/" + p.MessageID.String()
	case p.ChannelID != (uuid.UUID{}):
		return "/channels/" + p.ChannelID.String()
	case link != "":
		return link
	}
	return "/"
}

func pushTag(p push) string {
	if p.ChannelID != (uuid.UUID{}) {
		return p.ChannelID.String()
	}
	return p.about().String()
}
