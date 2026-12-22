// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package meetings is the meeting transcripts module
// (docs/adr/0018-feature-modules.md): an admin sets up a meeting tool
// with the workspace's app at it, a channel's owner connects the channel
// to an account there (a feed), and each meeting's transcript comes into
// the channel, posted by the feed's own service account and summarized by
// an assistant of the channel if the feed names one.
package meetings

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Tool names a meeting tool: one whose transcripts Aiyori brings into
// channels (a Client), or one it creates video calls at (a Provider).
type Tool string

// The meeting tools Aiyori knows.
const (
	// ToolZoom is Zoom, through a Zoom app of the workspace.
	ToolZoom Tool = "zoom"
	// ToolGoogle is Google Meet, through an OAuth client of the
	// organization at Google.
	ToolGoogle Tool = "google"
)

// toolNames are the names the tools' accounts post under.
var toolNames = map[Tool]string{ToolZoom: "Zoom", ToolGoogle: "Google Meet"}

// Name is the name the tool's accounts post under.
func (t Tool) Name() string { return toolNames[t] }

// App is a meeting tool whose transcripts come into channels (a Client)
// that an admin set up: the workspace's app at the tool, its client ID,
// and its client and webhook secrets sealed (Sealed, an AppSecrets bound
// to the tool and client ID). A call provider's app is the connectors
// module's (CallApps).
type App struct {
	Tool      Tool
	ClientID  string
	Sealed    []byte
	UpdatedBy uuid.UUID
	UpdatedAt time.Time
}

// AppInput is what an admin enters for a meeting tool.
type AppInput struct {
	ClientID      string
	ClientSecret  string
	WebhookSecret string
}

// AppSecrets are a meeting app's secrets as they are sealed.
type AppSecrets struct {
	ClientSecret  string `json:"clientSecret"`
	WebhookSecret string `json:"webhookSecret"`
}

// Tokens are a feed's OAuth tokens as they are sealed.
type Tokens struct {
	Access  string    `json:"access"`
	Refresh string    `json:"refresh,omitempty"`
	Expiry  time.Time `json:"expiry,omitzero"`
	// Scope is what the tool granted, space-separated, when it said.
	Scope string `json:"scope,omitempty"`
}

// Feed is a channel connected to an account at a meeting tool:
// the transcripts of that account's meetings (or of MeetingID's only)
// come into the channel, posted by AccountID, and AssistantID, if any,
// summarizes each, with AssistantKeyID when an API key chose it (zero for
// a browser session). Sealed holds its Tokens bound to its id,
// issued at RefreshedAt; RefusedAt is when the tool refused to renew
// them, and the channel must be connected again.
type Feed struct {
	ID             uuid.UUID
	ChannelID      uuid.UUID
	Tool           Tool
	AccountID      uuid.UUID
	AssistantID    uuid.UUID
	AssistantKeyID uuid.UUID
	MeetingID      string
	RemoteUserID   string
	Sealed         []byte
	ExpiresAt      *time.Time
	RefreshedAt    time.Time
	RefusedAt      *time.Time
	CreatedBy      uuid.UUID
	CreatedAt      time.Time
}

// FeedSettings are what a feed's managers change.
type FeedSettings struct {
	AssistantID uuid.UUID
	MeetingID   string
}

// Takes tells whether the feed takes a meeting, by its ID or an
// occurrence's UUID: every one, or the one it is limited to.
func (f Feed) Takes(meeting, instance string) bool {
	return f.MeetingID == "" || f.MeetingID == meeting || f.MeetingID == instance
}

// ImportStatus is where an import stands.
type ImportStatus string

// The statuses of an import.
const (
	ImportPending  ImportStatus = "pending"
	ImportImported ImportStatus = "imported"
	ImportFailed   ImportStatus = "failed"
	ImportSkipped  ImportStatus = "skipped"
)

// Import is one transcript a feed brings: the queue and its log,
// without content. MessageID is the transcript's message, fixed at the
// first attempt, so a retry posts it once. KeyID is the API key that queued
// it by hand; zero for a browser session or a meeting event.
type Import struct {
	ID        uuid.UUID
	FeedID    uuid.UUID
	ChannelID uuid.UUID
	MeetingID string
	KeyID     uuid.UUID
	Status    ImportStatus
	Attempts  int
	Error     string
	MessageID uuid.UUID
	// Instance is the occurrence the tool answered with, once it did.
	Instance      string
	NextAttemptAt *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Credentials are a meeting app's client ID and secret.
type Credentials struct {
	ClientID     string
	ClientSecret string
}

// Transcript is a meeting's transcript as its tool gives it: the
// meeting's ID, the instance (the occurrence's UUID), its topic, start
// and length, and the WebVTT file.
type Transcript struct {
	Meeting  string
	Instance string
	Topic    string
	Start    time.Time
	Minutes  int
	VTT      []byte
}

// SignedEvent is an event a meeting tool sent, as it came: its headers
// (an http.Header), of which the tool's own carry what signs it, which
// only its Client reads (Client.Verify), and its body.
type SignedEvent struct {
	Header map[string][]string
	Body   []byte
}

// ToolEvent is what a verified event says: an Answer the tool waits
// for (a URL validation), or that a meeting's transcript is Ready, with
// the meeting's host, its ID and the instance.
type ToolEvent struct {
	Answer   []byte
	Ready    bool
	HostID   string
	Meeting  string
	Instance string
}

// ModuleName is the module's name: its schema, fragment and settings.
const ModuleName = "meetings"

// The realtime events, on the channel, to the person they concern or to
// everyone signed in; the web app refetches what they name (web/src/realtime/events.ts).
const (
	// EventFeedsChanged: a channel's feeds were connected, changed or
	// disconnected.
	EventFeedsChanged = "meeting_feeds.changed"
	// EventImportUpdated: a feed's import was queued or changed status.
	EventImportUpdated = "meeting_import.updated"
	// EventAppsChanged: an admin set up a meeting tool, replaced its
	// credentials or removed it; everyone signed in lists the tools.
	EventAppsChanged = "meeting_apps.changed"
)

// Change is a realtime event of the module, with identifiers only: on
// the channel, else to everyone signed in.
type Change struct {
	Type      string
	ChannelID uuid.UUID
	FeedID    uuid.UUID
}

// FeedsChanged is the event of a change to a channel's feeds.
func FeedsChanged(channelID uuid.UUID) Change {
	return Change{Type: EventFeedsChanged, ChannelID: channelID}
}

// AppsChanged is the event of a change to the meeting tools set up.
func AppsChanged() Change {
	return Change{Type: EventAppsChanged}
}

// ImportUpdated is the event of a change to an import.
func ImportUpdated(i Import) Change {
	return Change{Type: EventImportUpdated, ChannelID: i.ChannelID, FeedID: i.FeedID}
}

// The errors the service returns; the HTTP adapter maps each to a status.
// Errors of chat and identity pass through unchanged.
var (
	// ErrNotFound: the feed or app does not exist, or the caller may not
	// see it.
	ErrNotFound = errors.New("meetings: not found")
	// ErrForbidden: the caller sees it but may not do this.
	ErrForbidden = errors.New("meetings: not allowed")
	// ErrInvalidInput: a field is malformed; the text names the field.
	ErrInvalidInput = errors.New("meetings: invalid input")
	// ErrConflict: the change clashes with the current state, such as a
	// tool a channel is still connected to.
	ErrConflict = errors.New("meetings: conflict")
	// ErrBadToken: an event that does not verify, or of a tool nobody set
	// up (the two look the same).
	ErrBadToken = errors.New("meetings: the event does not verify")
	// ErrUnavailable: the meeting tool did not answer as it should; an
	// import retries it.
	ErrUnavailable = errors.New("meetings: the meeting tool did not answer")
	// ErrNoTranscript: the meeting is not the account's or has no transcript.
	ErrNoTranscript = errors.New("meetings: the meeting has no transcript")
	// ErrTranscriptPending: the tool still makes the transcript.
	ErrTranscriptPending = errors.New("meetings: the transcript is not ready yet")
	// ErrGrantRefused: the tool refused the feed's tokens; it must be
	// connected again.
	ErrGrantRefused = errors.New("meetings: the meeting tool refused the connection")
	// ErrOtherMeeting: the transcript is of a meeting the feed does not take.
	ErrOtherMeeting = errors.New("meetings: not the feed's meeting")
	// ErrFeedOrphaned: the person who connected the feed is disabled or no
	// longer reads its channel, so the feed was removed.
	ErrFeedOrphaned = errors.New("meetings: the feed's creator lost access")
)

// ErrSignIn: the sign-in was refused, is not this session's, was used or
// expired; it says nothing more.
var ErrSignIn = fmt.Errorf("%w: the sign-in at the meeting tool failed or expired; start it again", ErrInvalidInput)

// Client speaks to one meeting tool through the egress guard
// (docs/adr/0013-egress.md); internal/zoom answers it. Signing in,
// exchanging the code and refreshing go through rho-kit's OAuth Connector
// at the tool's authorization server (Grants).
type Client interface {
	Grants
	// User is the id of the account the token is for.
	User(ctx context.Context, access string) (string, error)
	// Transcript fetches a meeting's transcript, by its ID (the newest
	// instance) or an instance's UUID.
	Transcript(ctx context.Context, access, meeting string) (Transcript, error)
	// Verify checks an event's signature with the app's webhook secret at
	// now; egress.ErrBadSignature when it does not verify.
	Verify(secret string, e SignedEvent, now time.Time) error
	// Event reads a verified event's body; the secret answers a URL
	// validation.
	Event(secret string, body []byte) (ToolEvent, error)
}

// Kinds tell what accounts are, so a feed's assistant is one; the
// identity service answers it.
type Kinds interface {
	Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error)
}

// Principals rebuilds a person as they would sign in now (the identity
// service): identity.ErrNotFound once they are disabled or gone.
type Principals interface {
	PrincipalOf(ctx context.Context, userID, keyID uuid.UUID) (identity.Principal, error)
}

// Store keeps the meeting apps, the feeds and their imports;
// internal/postgres implements it.
type Store interface {
	CallStore
	// InTx runs fn with a Store whose writes commit together or not at all.
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	// Emit writes a realtime event; only inside InTx.
	Emit(ctx context.Context, c Change) error

	PutApp(ctx context.Context, a App) error
	App(ctx context.Context, tool Tool) (App, error)
	Apps(ctx context.Context) ([]App, error)
	// DeleteApp: ErrConflict while a feed uses the tool.
	DeleteApp(ctx context.Context, tool Tool) error

	InsertFeed(ctx context.Context, f Feed) error
	Feed(ctx context.Context, id uuid.UUID) (Feed, error)
	// FeedsOfChannel lists a channel's feeds, oldest first.
	FeedsOfChannel(ctx context.Context, channelID uuid.UUID) ([]Feed, error)
	// FeedsOfUser lists the feeds of an account at a tool.
	FeedsOfUser(ctx context.Context, tool Tool, remoteUserID string) ([]Feed, error)
	FeedsCreatedBy(ctx context.Context, creatorID uuid.UUID) ([]Feed, error)
	// UpdateFeed stores the assistant and the meeting.
	UpdateFeed(ctx context.Context, f Feed) error
	// RefreshFeed locks the feed, calls renew with it as stored and
	// stores the tokens renew returns (nil keeps them); it returns the
	// feed as stored afterwards. One refresh of a feed runs at a time, so
	// a rotating refresh token is used once.
	RefreshFeed(ctx context.Context, id uuid.UUID, renew func(Feed) (*Feed, error)) (Feed, error)
	// RefuseFeed marks the feed refused at at, once.
	RefuseFeed(ctx context.Context, id uuid.UUID, at time.Time) error
	// FeedsToRefresh lists up to limit feeds not refused whose tokens
	// were issued before t, oldest first.
	FeedsToRefresh(ctx context.Context, t time.Time, limit int) ([]Feed, error)
	// DeleteFeed removes a feed with its imports.
	DeleteFeed(ctx context.Context, id uuid.UUID) error

	// InsertImport stores i; false when the feed asked for that meeting
	// before.
	InsertImport(ctx context.Context, i Import) (bool, error)
	// ImportOf is the import of meeting the feed asked for; ErrNotFound
	// for none.
	ImportOf(ctx context.Context, feedID uuid.UUID, meeting string) (Import, error)
	// RequeueImport queues an import that ended with an error again, due
	// at at with its attempts counted anew, for keyID; false when it is
	// pending or did all it should. It keeps its message id.
	RequeueImport(ctx context.Context, id, keyID uuid.UUID, at time.Time) (bool, error)
	// ClaimDueImport takes one pending import due at now, counts an
	// attempt, leases it until leaseUntil (its NextAttemptAt) and gives it
	// messageID unless it has one.
	ClaimDueImport(ctx context.Context, now, leaseUntil time.Time, messageID uuid.UUID) (Import, bool, error)
	// FinishImport stores an attempt's outcome under lease, else
	// batchworker.ErrLeaseLost; an import that is gone is no error.
	FinishImport(ctx context.Context, i Import, lease time.Time) error
	// SetImportInstance records the occurrence an import is of;
	// ErrConflict when another import of the feed has it.
	SetImportInstance(ctx context.Context, id uuid.UUID, instance string) error
	// Imports lists a feed's imports older than the cursor id, newest
	// first.
	Imports(ctx context.Context, feedID, before uuid.UUID, limit int) ([]Import, error)
	// DeleteImportsBefore removes finished imports created before t.
	DeleteImportsBefore(ctx context.Context, t time.Time) (int64, error)
}
