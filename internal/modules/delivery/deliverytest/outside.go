// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package deliverytest

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Outside fakes web push, presence, chat's messages, mail and the
// directory: it keeps what would have gone out, and sends nothing.
type Outside struct {
	mu sync.Mutex
	// Contacts are the enabled people; anyone else is not found.
	Contacts map[uuid.UUID]delivery.Contact
	// Languages are the languages of accounts that are no contact.
	Languages map[uuid.UUID]string
	// Names name conversations for everyone.
	Names map[uuid.UUID]string
	// Accounts are the accounts everyone sees, by name and kind (Actors);
	// any other is erased or unseen.
	Accounts map[uuid.UUID]delivery.Actor
	// Authors are who wrote messages.
	Authors map[uuid.UUID]uuid.UUID
	// PostedTimes are when messages became news (posted, an answer closed); another is gone.
	PostedTimes map[uuid.UUID]time.Time
	// Priorities are the priorities messages were posted with.
	Priorities map[uuid.UUID]notify.Priority
	// AtScreen are the people using Aiyori right now (Attending).
	AtScreen []uuid.UUID
	// Gone are endpoints whose push service forgot them; Failing ones
	// whose push service fails for now.
	Gone    map[string]bool
	Failing map[string]bool
	// Read are the messages each person read, by person and message.
	Read map[[2]uuid.UUID]bool
	// Talk are the times of the unread messages of conversations (UnreadIn).
	Talk map[uuid.UUID][]time.Time
	// PresenceFails makes Attending fail, as a lost Redis.
	PresenceFails bool
	// Workspace is the brand every mail shows (Brand); the zero brand is
	// a workspace with no name and no logo.
	Workspace delivery.Brand
	// MailFails makes every mail fail, as an SMTP server that refuses.
	MailFails bool
	// Mailing, when set, runs as a mail goes, before it is kept, with the
	// fake unlocked: a test looks at the store from there, or fails the
	// mail with its error.
	Mailing func(delivery.Mail) error
	// Allowance is how often each key may act (Allow); 0 is unlimited.
	Allowance int
	allowed   map[string]int
	pushed    []Pushed
	mailed    []delivery.Mail
	confirm   []uuid.UUID
	withdraw  []uuid.UUID
	// QueueFails makes Queue fail, as a database that refuses the job.
	QueueFails bool
	scheduled  []Scheduled
}

// Scheduled is one delayed push the fake was asked to run later.
type Scheduled struct {
	At      time.Time
	Payload []byte
}

// Pushed is one push the fake was asked to send.
type Pushed struct {
	Endpoint string
	Payload  string
}

// NewOutside returns a fake with no one in it.
func NewOutside() *Outside {
	return &Outside{
		Contacts: map[uuid.UUID]delivery.Contact{}, Languages: map[uuid.UUID]string{}, Names: map[uuid.UUID]string{},
		Accounts: map[uuid.UUID]delivery.Actor{}, Authors: map[uuid.UUID]uuid.UUID{},
		PostedTimes: map[uuid.UUID]time.Time{}, Priorities: map[uuid.UUID]notify.Priority{}, Gone: map[string]bool{},
		Failing: map[string]bool{}, Read: map[[2]uuid.UUID]bool{}, allowed: map[string]int{}, Talk: map[uuid.UUID][]time.Time{},
	}
}

// PublicKey implements delivery.Pusher.
func (o *Outside) PublicKey() string { return "BPublicKey" }

// Send implements delivery.Pusher.
func (o *Outside) Send(_ context.Context, sub delivery.Subscription, payload []byte) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.Gone[sub.Endpoint] {
		return delivery.ErrPushGone
	}
	if o.Failing[sub.Endpoint] {
		return errors.New("deliverytest: the push service failed")
	}
	o.pushed = append(o.pushed, Pushed{Endpoint: sub.Endpoint, Payload: string(payload)})
	return nil
}

// Posted implements delivery.Messages.
func (o *Outside) Posted(_ context.Context, id uuid.UUID) (chat.News, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	at, ok := o.PostedTimes[id]
	if !ok {
		return chat.News{}, chat.ErrNotFound
	}
	return chat.News{At: at, Priority: o.Priorities[id], AuthorID: o.Authors[id]}, nil
}

// Unread implements delivery.Messages: unread unless in Read.
func (o *Outside) Unread(_ context.Context, userID, _, _, messageID uuid.UUID) (bool, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return !o.Read[[2]uuid.UUID{userID, messageID}], nil
}

// UnreadIn implements delivery.Messages: whether one of Talk's times in
// the conversation is in the window.
func (o *Outside) UnreadIn(_ context.Context, _, channelID uuid.UUID, since, until time.Time) (bool, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.ContainsFunc(o.Talk[channelID], func(at time.Time) bool { return at.After(since) && !at.After(until) }), nil
}

// Schedule implements delivery.Later: it keeps the push for Scheduled.
func (o *Outside) Schedule(_ context.Context, at time.Time, payload []byte) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.scheduled = append(o.scheduled, Scheduled{At: at, Payload: payload})
	return nil
}

// Scheduled returns the delayed pushes scheduled and forgets them.
func (o *Outside) Scheduled() []Scheduled {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := o.scheduled
	o.scheduled = nil
	return out
}

// Attending implements delivery.Presence.
func (o *Outside) Attending(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.PresenceFails {
		return nil, errors.New("presence: unreachable")
	}
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return !slices.Contains(o.AtScreen, id) }), nil
}

// Contact implements delivery.Directory.
func (o *Outside) Contact(_ context.Context, userID uuid.UUID) (delivery.Contact, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	c, ok := o.Contacts[userID]
	if !ok {
		return delivery.Contact{}, delivery.ErrNotFound
	}
	return c, nil
}

// Language implements delivery.Directory: a contact's, else one of
// Languages, which holds the disabled, else English.
func (o *Outside) Language(_ context.Context, userID uuid.UUID) (string, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if c, ok := o.Contacts[userID]; ok {
		return c.Language, nil
	}
	if l, ok := o.Languages[userID]; ok {
		return l, nil
	}
	return "en", nil
}

// Places implements delivery.Directory.
func (o *Outside) Places(_ context.Context, _ uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := map[uuid.UUID]string{}
	for _, id := range ids {
		if name, ok := o.Names[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}

// Actors implements delivery.Directory: those of Accounts.
func (o *Outside) Actors(_ context.Context, _ uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]delivery.Actor, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := map[uuid.UUID]delivery.Actor{}
	for _, id := range ids {
		if name, ok := o.Accounts[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}

// WorkspaceName implements delivery.Directory: Workspace's.
func (o *Outside) WorkspaceName(context.Context) (string, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.Workspace.Name, nil
}

// Brand implements delivery.Directory.
func (o *Outside) Brand(context.Context) (delivery.Brand, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.Workspace, nil
}

// mailer is the fake as a delivery.Mailer.
type mailer struct{ o *Outside }

func (m mailer) Send(_ context.Context, mail delivery.Mail) error {
	m.o.mu.Lock()
	mailing := m.o.Mailing
	m.o.mu.Unlock()
	if mailing != nil {
		if err := mailing(mail); err != nil {
			return err
		}
	}
	m.o.mu.Lock()
	defer m.o.mu.Unlock()
	if m.o.MailFails {
		return errors.New("deliverytest: the mail server refused")
	}
	m.o.mailed = append(m.o.mailed, mail)
	return nil
}

// Mailer is the fake as a delivery.Mailer.
func (o *Outside) Mailer() delivery.Mailer { return mailer{o} }

// Pushed returns the pushes sent and forgets them.
func (o *Outside) Pushed() []Pushed {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := o.pushed
	o.pushed = nil
	return out
}

// Mailed returns the mails sent and forgets them.
func (o *Outside) Mailed() []delivery.Mail {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := o.mailed
	o.mailed = nil
	return out
}

// Allow implements delivery.Limiter: each key acts Allowance times.
func (o *Outside) Allow(_ context.Context, key string) (bool, time.Duration, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.allowed[key]++
	if o.Allowance > 0 && o.allowed[key] > o.Allowance {
		return false, time.Minute, nil
	}
	return true, 0, nil
}

// Queue implements delivery.Confirmations: it keeps whom a confirmation
// was queued for, which Confirming hands to the test to send.
func (o *Outside) Queue(_ context.Context, userID uuid.UUID) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.QueueFails {
		return errors.New("deliverytest: the queue refused the job")
	}
	o.confirm = append(o.confirm, userID)
	return nil
}

// Withdraw implements delivery.Withdrawals: it keeps whom a withdrawal was
// queued for, which Withdrawing hands to the test to send.
func (o *Outside) Withdraw(_ context.Context, userID uuid.UUID) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.withdraw = append(o.withdraw, userID)
	return nil
}

// Withdrawing returns those whose withdrawal was queued and forgets them.
func (o *Outside) Withdrawing() []uuid.UUID {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := o.withdraw
	o.withdraw = nil
	return out
}

// Confirming returns those whose confirmation was queued and forgets them.
func (o *Outside) Confirming() []uuid.UUID {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := o.confirm
	o.confirm = nil
	return out
}
