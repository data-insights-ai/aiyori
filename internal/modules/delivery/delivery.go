// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package delivery sends what reaches a person outside an open tab (V2-3):
// web push to the browsers they subscribed and the daily email digest of
// their inbox. It hears notify's new notifications and chat's new
// messages as River jobs (module.Provides.Hears) and implements notify's
// Delivery port, through which notify shows the person's choice
// (docs/adr/0018-feature-modules.md, README.md).
package delivery

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/inbox"
)

// The errors the service returns; the HTTP adapter maps each to a status.
var (
	// ErrNotFound: the subscription or person does not exist, or the
	// caller may not see it.
	ErrNotFound = errors.New("delivery: not found")
	// ErrInvalidInput: a field is malformed.
	ErrInvalidInput = errors.New("delivery: invalid input")
	// ErrConflict: the server cannot do it as configured (no web push, no
	// mail, a recipient not on MAIL_RECIPIENT_ALLOWLIST) or the account
	// lacks what it needs (an address).
	ErrConflict = errors.New("delivery: conflict")
	// ErrRefused: the address is refused for good: no address, not on
	// MAIL_RECIPIENT_ALLOWLIST, or the mail server answered that the mailbox does not exist.
	// Sending it again does not help.
	ErrRefused = errors.New("delivery: the address is refused")
	// ErrPushGone: a push service no longer knows the subscription (404,
	// 410); it is deleted.
	ErrPushGone = errors.New("delivery: push subscription gone")
	// ErrRateLimited: the caller sent more test pushes than their limit.
	ErrRateLimited = errors.New("delivery: too many test pushes")
)

// Pusher sends one web push (RFC 8030) with a payload encrypted for the
// subscription (RFC 8291), signed with the server's VAPID key (RFC 8292).
type Pusher interface {
	// PublicKey is the VAPID application server key, base64url.
	PublicKey() string
	// Send delivers payload at high urgency, so a phone asleep shows it at
	// once: a person is pushed only what they chose to hear of. ErrPushGone
	// when the push service no longer knows the subscription.
	Send(ctx context.Context, sub Subscription, payload []byte) error
}

// Presence tells who uses Aiyori right now.
type Presence interface {
	// Attending returns those of ids with a focused window that they used
	// within the last two minutes; a window without focus or an API key
	// counts for nobody.
	Attending(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
}

// Messages is what a push asks chat of a new message, and a missed mail
// of a conversation.
type Messages interface {
	// Posted is when the message became news, its post or for an
	// assistant's answer its closing, its priority and its author; an
	// error wrapping chat.ErrNotFound when it is gone.
	Posted(ctx context.Context, id uuid.UUID) (chat.News, error)
	// Unread tells whether the person has not read the message yet, in its
	// conversation or, for a reply, in the thread of threadRootID; false
	// when they are no member.
	Unread(ctx context.Context, userID, channelID, threadRootID, messageID uuid.UUID) (bool, error)
	// UnreadIn tells whether the caller, userID, has not read a message
	// that someone else posted in the conversation in (since, until].
	UnreadIn(ctx context.Context, userID, channelID uuid.UUID, since, until time.Time) (bool, error)
}

// Later runs a push again at a time, for the person's other devices: a
// River job scheduled then, which carries ids only.
type Later interface {
	Schedule(ctx context.Context, at time.Time, payload []byte) error
}

// Confirmations queues the mail of a person's digest confirmation: a River
// job sends it, with retries, so no request waits for the SMTP server.
// The job carries the person's id only; the link's token is made when it
// is sent.
type Confirmations interface {
	Queue(ctx context.Context, userID uuid.UUID) error
}

// Limiter bounds how often a key may act; rho-kit's keyed rate limiter
// satisfies it.
type Limiter interface {
	Allow(ctx context.Context, key string) (allowed bool, retryAfter time.Duration, err error)
}

// unlimited is the Limiter when none is configured, in tests.
type unlimited struct{}

func (unlimited) Allow(context.Context, string) (bool, time.Duration, error) { return true, 0, nil }

// Mailer sends a mail through the operator's SMTP server.
type Mailer interface {
	// Send fails with ErrRefused for an address no other attempt reaches.
	Send(ctx context.Context, m Mail) error
}

// Mail is one message to one address: its plain text and, when HTML is
// set, the same as HTML with the images it shows inline (internal/letter
// writes both).
type Mail struct {
	To string
	// FromName is the sender's name beside SMTP_FROM's address: the
	// workspace's, unless the operator named one in SMTP_FROM.
	FromName string
	Subject  string
	Text     string
	HTML     string
	Inline   []Inline
}

// Inline is an image of a mail's HTML, which shows it as cid:ContentID;
// never a remote one.
type Inline struct {
	ContentID string
	Type      string
	Data      []byte
}

// Brand is how a mail shows the workspace: its name and its logo, a small
// PNG (pictures.MailLogo); nil without one.
type Brand struct {
	Name string
	Logo []byte
}

// Directory is what a mail or a push asks identity and chat.
type Directory interface {
	// Contact is an enabled person's address, language and role; it
	// wraps ErrNotFound for anyone else.
	Contact(ctx context.Context, userID uuid.UUID) (Contact, error)
	// Language is the language of a mail to any account, enabled or not,
	// for a notice to an address that is no longer the account's.
	Language(ctx context.Context, userID uuid.UUID) (string, error)
	// Places names conversations as the person sees them: "#general", or
	// the other people of a direct conversation. One they may not read is
	// left out.
	Places(ctx context.Context, userID uuid.UUID, channelIDs []uuid.UUID) (map[uuid.UUID]string, error)
	// Actors names accounts as the person sees them, for a push's title:
	// a person, an assistant or a service account; a disabled one keeps
	// its name, as in Places. An erased account, and one they may not
	// see, is left out.
	Actors(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]Actor, error)
	// WorkspaceName is the workspace's name, which no sender's title may
	// pass for.
	WorkspaceName(ctx context.Context) (string, error)
	// Brand is the workspace's name and mail logo, which every mail shows.
	Brand(ctx context.Context) (Brand, error)
}

// Actor is an account as a push names it: its display name and kind.
type Actor struct {
	Name string
	Kind identity.Kind
}

// Contact is how to reach a person.
type Contact struct {
	Email string
	// Language is en, de or es: their own choice, else the workspace's.
	Language string
	Role     identity.Role
}

// Notifications is what the module asks notify's service.
type Notifications interface {
	Notification(ctx context.Context, id uuid.UUID) (notify.Notification, error)
	PushAllCandidates(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error)
	PushingAll(ctx context.Context, channelID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error)
	PushHeld(ctx context.Context, n notify.Notification) (notify.Hold, error)
	Told(ctx context.Context, n notify.Notification) (bool, error)
	SettingsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]notify.Settings, error)
	// Inbox is the caller's inbox, which a digest lists.
	Inbox(ctx context.Context) (inbox.Inbox, error)
	// OpenItems is how many of its items ask for the caller, which a push
	// brings the app's icon.
	OpenItems(ctx context.Context) (int, error)
}

// Choice is a person's choice of push and digest, and the digest's
// confirmation.
type Choice struct {
	UserID uuid.UUID
	Push   bool
	// DigestHour is the hour of the person's time zone the digest goes
	// at, -1 when it is off.
	DigestHour int
	// AddressHash is the SHA-256 of the confirmed address; nil before.
	AddressHash []byte
	// TokenHash and TokenAddress are the SHA-256 of the confirmation
	// token and of the address it went to, at TokenSentAt.
	TokenHash    []byte
	TokenAddress []byte
	TokenSentAt  time.Time
	// SentOn is the day of the person's zone the last digest went, as
	// midnight UTC; zero before the first.
	SentOn time.Time
	// MissedEvery is how often a mail of the mentions and direct messages
	// left unread goes (15 or 60 minutes); 0 when off. MissedUntil is the
	// end of the last window one covered; zero before the first.
	MissedEvery time.Duration
	MissedUntil time.Time
	// PushDelay is how long a notification may stay unread before it is
	// pushed to all the person's browsers, even while they use Aiyori
	// elsewhere: one of notify.PushDelayOf's.
	PushDelay time.Duration
	// RefusedAt is when the mail server last refused an address of theirs,
	// RefusedAddress its SHA-256 (AddressHash); zero while mail goes.
	RefusedAt      time.Time
	RefusedAddress []byte
}

// Refused is when the mail server refused address; zero when it did not,
// or refused another they had before.
func (c Choice) Refused(address string) time.Time {
	if address == "" || !bytes.Equal(c.RefusedAddress, AddressHash(address)) {
		return time.Time{}
	}
	return c.RefusedAt
}

// DefaultChoice is a person's until they change it: no push, no digest.
func DefaultChoice(userID uuid.UUID) Choice {
	return Choice{UserID: userID, DigestHour: -1, PushDelay: DefaultPushDelay}
}

// AddressHash is how an address is compared without being kept.
func AddressHash(email string) []byte {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return sum[:]
}

// Subscription is one browser's push subscription: the push service's
// endpoint and the keys its payloads are encrypted for.
type Subscription struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	Endpoint  string
	P256dh    []byte
	Auth      []byte
	CreatedAt time.Time
	RenewedAt time.Time
	// Withdraws: the browser's app worker closes alerts on a push that
	// shows nothing; one of a release before would show an empty alert.
	Withdraws bool
}

// How long what is pushed is kept.
const (
	// SubscriptionRetention is how long a subscription the browser does
	// not renew is kept; the web app renews its own at every start.
	SubscriptionRetention = 90 * 24 * time.Hour
	// PushMaxAge is how long a push may wait: one older is no news any
	// more, as after the api was down.
	PushMaxAge = 15 * time.Minute
	// ReactionFold is the window whose new reactions to one message go as
	// one push.
	ReactionFold = 3 * time.Minute
)

// DefaultPushDelay is a person's push delay until they choose another
// (notify.PushDelayOf): what stays unread this long reaches their other
// devices.
const DefaultPushDelay = 2 * time.Minute

// Texts are what pushes and mails say, by language and key.
type Texts map[string]map[string]string

// Say is a text in the language, English when it has none.
func (t Texts) Say(language, key string, args ...any) string {
	s, ok := t[language][key]
	if !ok {
		s = t["en"][key]
	}
	if len(args) == 0 || !strings.Contains(s, "%") { // a text without placeholders takes none of a mail's args
		return s
	}
	return fmt.Sprintf(s, args...)
}
