// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package delivery

import (
	"context"
	"log/slog"
	"net/url"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Store keeps the module's data: people's choices, their browsers'
// subscriptions and which pushes went; internal/postgres implements it.
type Store interface {
	AlertStore

	// InTx runs fn with a Store whose writes commit together or not at all.
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	// Emit writes a realtime event of notify's; only inside InTx, so it
	// commits with the change it reports.
	Emit(ctx context.Context, e notify.Event) error

	// ChoiceOf returns a person's choice, the defaults when none is stored.
	ChoiceOf(ctx context.Context, userID uuid.UUID) (Choice, error)
	// ChoicesOf returns the stored choices of those of ids that have one.
	ChoicesOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Choice, error)
	// LockChoice returns a person's choice and holds it against other
	// changes until the transaction ends; only inside InTx.
	LockChoice(ctx context.Context, userID uuid.UUID, at time.Time) (Choice, error)
	SaveChoice(ctx context.Context, c Choice, at time.Time) error
	// DigestsOn lists the choices with the digest on and an address
	// confirmed.
	DigestsOn(ctx context.Context) ([]Choice, error)
	// ClaimDigest records that the person's digest of day goes; false when
	// it went already (another replica).
	ClaimDigest(ctx context.Context, userID uuid.UUID, day time.Time) (bool, error)
	// ReleaseDigest undoes a claim of day whose mail failed.
	ReleaseDigest(ctx context.Context, userID uuid.UUID, day, previous time.Time) error
	// ClaimMissed records that the person's missed mail covers up to
	// until; false when another replica did.
	ClaimMissed(ctx context.Context, userID uuid.UUID, until time.Time) (bool, error)
	// RestartMissed moves the end of the missed window of each of userIDs
	// to at, unless it is later: what came before is no news to mail.
	RestartMissed(ctx context.Context, userIDs []uuid.UUID, at time.Time) error
	// ReleaseMissed undoes a claim whose mail failed.
	ReleaseMissed(ctx context.Context, userID uuid.UUID, until, previous time.Time) error

	// SavePushSubscription stores sub, or renews the one of its endpoint
	// of the same person (which keeps its id), and keeps only the person's
	// keep newest renewed; it returns what is stored. An endpoint another
	// person holds is ErrConflict and stays theirs.
	SavePushSubscription(ctx context.Context, sub Subscription, keep int) (Subscription, error)
	// PushSubscriptionsOf lists a person's, newest renewal first.
	PushSubscriptionsOf(ctx context.Context, userID uuid.UUID) ([]Subscription, error)
	// DeletePushSubscription deletes one of the person's; ErrNotFound when
	// they have none with the id.
	DeletePushSubscription(ctx context.Context, userID, id uuid.UUID) error
	// DeletePushEndpoint deletes a subscription its push service forgot.
	DeletePushEndpoint(ctx context.Context, id uuid.UUID) error
	// PrunePushSubscriptions deletes at most limit of those renewed before
	// renewedBefore and returns how many.
	PrunePushSubscriptions(ctx context.Context, renewedBefore time.Time, limit int) (int, error)

	// ClaimPush records that the person's browsers get the push about a
	// message (or a notification without one); false when they got it
	// before, so a mention at the level all and a job that runs twice
	// push once.
	ClaimPush(ctx context.Context, userID, about uuid.UUID, at time.Time) (bool, error)
	// ReleasePush undoes a claim whose push reached no browser.
	ReleasePush(ctx context.Context, userID, about uuid.UUID) error
	// PrunePushed forgets at most limit of the claims made before before
	// and returns how many.
	PrunePushed(ctx context.Context, before time.Time, limit int) (int, error)

	// EraseUser deletes a person's choice, subscriptions, alerts and the
	// record of the pushes sent to them.
	EraseUser(ctx context.Context, userID uuid.UUID) error
}

// Ports are what the service is built on. Push and Mail are nil when the
// operator configured none (no VAPID key, no SMTP server).
type Ports struct {
	Store     Store
	Notify    Notifications
	Messages  Messages
	Push      Pusher
	Presence  Presence
	Mail      Mailer
	Directory Directory
	// Later schedules the delayed pushes; nil without push.
	Later Later
	// Withdrawals queues the closing of alerts read elsewhere; nil without
	// push.
	Withdrawals Withdrawals
	// Confirmations queues the mails of digest confirmations; nil without
	// mail.
	Confirmations Confirmations
	// TestPushes bounds the test pushes each person sends; nil is
	// unlimited.
	TestPushes Limiter
	// Logger records each dropped push and why, never what it is about.
	Logger *slog.Logger
	// PublicURL is where people open Aiyori, for the links of mails.
	PublicURL string
	Now       func() time.Time
}

// Service is the module's facade: notify's port, the options and the
// personal data, on the ports the push and digest parts send through.
// Methods for a person act for the caller in the context
// (identity.PrincipalFrom).
type Service struct{ Ports }

var _ notify.Delivery = (*Service)(nil)

// NewService builds the service on p.
func NewService(p Ports) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Logger == nil {
		p.Logger = slog.New(slog.DiscardHandler)
	}
	if p.TestPushes == nil {
		p.TestPushes = unlimited{}
	}
	return &Service{Ports: p}
}

// Caller is the person a request acts for.
func Caller(ctx context.Context) (uuid.UUID, error) {
	p, err := identity.PrincipalFrom(ctx)
	return p.UserID, err
}

// Of implements notify.Delivery: it tells the person whether the address
// of their account now is the one they confirmed, and when the mail server
// refused it.
func (s *Service) Of(ctx context.Context, userID uuid.UUID) (notify.DeliveryView, error) {
	c, err := s.Store.ChoiceOf(ctx, userID)
	if err != nil {
		return notify.DeliveryView{}, err
	}
	v := notify.DeliveryView{Push: c.Push, PushDelay: c.PushDelay, DigestHour: c.DigestHour, MissedEvery: c.MissedEvery}
	if c.AddressHash == nil && c.RefusedAt.IsZero() {
		return v, nil
	}
	contact, err := s.Directory.Contact(ctx, userID)
	if err != nil {
		return v, err
	}
	v.DigestConfirmed = contact.Email != "" && string(AddressHash(contact.Email)) == string(c.AddressHash)
	v.MailRefusedAt = c.Refused(contact.Email)
	return v, nil
}

// Change applies edit to the caller's choice, locked so that two changes
// at once both hold, and tells their tabs that their notification
// settings changed.
func (s *Service) Change(ctx context.Context, edit func(*Choice) error) error {
	me, err := Caller(ctx)
	if err != nil {
		return err
	}
	return s.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		c, err := tx.LockChoice(ctx, me, s.Now())
		if err != nil {
			return err
		}
		if err := edit(&c); err != nil {
			return err
		}
		if err := tx.SaveChoice(ctx, c, s.Now()); err != nil {
			return err
		}
		return tx.Emit(ctx, SettingsChanged(me))
	})
}

// SettingsChanged tells a person's tabs that their notification settings
// changed.
func SettingsChanged(userID uuid.UUID) notify.Event {
	return notify.Event{Type: notify.SettingsChanged, Topic: notify.UserTopic(userID)}
}

// Options is what the server offers outside an open tab.
type Options struct {
	Push      bool
	PublicKey string
	Mail      bool
}

// Options answers anyone signed in.
func (s *Service) Options(ctx context.Context) (Options, error) {
	if _, err := Caller(ctx); err != nil {
		return Options{}, err
	}
	o := Options{Push: s.Push != nil, Mail: s.Mail != nil}
	if o.Push {
		o.PublicKey = s.Push.PublicKey()
	}
	return o, nil
}

// Host is the server's host name, which a mail names so its reader knows
// which Aiyori it comes from.
func (s *Service) Host() string {
	if u, err := url.Parse(s.PublicURL); err == nil && u.Host != "" {
		return u.Host
	}
	return s.PublicURL
}
