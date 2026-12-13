// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package emoji is the custom emoji module (docs/adr/0018-feature-modules.md):
// images the workspace uses as emoji, written ":name:" in messages and
// reactions, their purge, and chat's EmojiNames port, through which chat
// checks a reaction's custom emoji; chat never imports it. The standard
// emoji (Unicode's table, the names other systems use) stay chat's.
package emoji

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// ModuleName is the module's name, which the modules that need it name.
const ModuleName = "emoji"

// EventChanged tells everyone signed in that a custom emoji was added or
// deleted; clients refetch the list.
const EventChanged chat.EventType = "emoji.changed"

// prefix is where custom emoji images are stored (CustomEmoji.BlobKey).
const prefix = "emoji/"

// CustomEmoji is an image the workspace uses as an emoji, written
// ":name:" in messages and reactions.
type CustomEmoji struct {
	ID          uuid.UUID
	Name        string
	ContentType string
	// Animated: a GIF of more frames or an APNG; its still is the first
	// frame as PNG, for readers who ask for reduced motion.
	Animated  bool
	CreatedBy uuid.UUID
	CreatedAt time.Time
}

// BlobKey is where its image is stored; still names the first frame of an
// animated one. Both sit under emoji/<id>/, as siblings: a file store
// cannot keep one key under another that is a file.
func (e CustomEmoji) BlobKey(still bool) string {
	if still && e.Animated {
		return prefix + e.ID.String() + "/still"
	}
	return prefix + e.ID.String() + "/image"
}

// Token is how messages and reactions write it.
func (e CustomEmoji) Token() string { return ":" + e.Name + ":" }

// Store keeps the workspace's custom emoji; internal/postgres implements
// it. Insert and Delete tell everyone (EventChanged) in the transaction of
// their change. Its errors are chat's.
type Store interface {
	// Insert stores e if room, asked how many custom emoji there are and
	// how many of them e's creator added, allows it; inserts wait for each
	// other, so the counts stay true until e is stored. chat.ErrConflict
	// when its name is taken.
	Insert(ctx context.Context, e CustomEmoji, room func(total, byCreator int) error) error
	// ByName returns chat.ErrNotFound for a name no emoji has.
	ByName(ctx context.Context, name string) (CustomEmoji, error)
	// List lists every custom emoji by name.
	List(ctx context.Context) ([]CustomEmoji, error)
	// By lists the custom emoji an account added, by name.
	By(ctx context.Context, userID uuid.UUID) ([]CustomEmoji, error)
	// Delete removes those of ids that exist and returns how many.
	Delete(ctx context.Context, ids []uuid.UUID) (int, error)
}

// Chat is what the module asks chat: one of its transfer slots, so custom
// emoji and attachments share the bounds of the blob store.
type Chat interface {
	Uploading(ctx context.Context, caller uuid.UUID, store func() error) error
	OpenBlob(ctx context.Context, caller uuid.UUID, key string) (io.ReadCloser, error)
}

// Workspace reads who may add custom emoji (identity.Workspace.EmojiCreation).
type Workspace interface {
	Workspace(ctx context.Context) (identity.Workspace, error)
}

// Audit records additions and deletions.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Ports are what the service is built on: the images go to the api's
// encrypted blob store.
type Ports struct {
	Store     Store
	Blobs     storage.Storage
	Chat      Chat
	Workspace Workspace
	Audit     Audit
	// Detect names an image's type from its first bytes (HTTP's sniffing
	// algorithm, wired by the module).
	Detect func([]byte) string
	Logger *slog.Logger
	// Now is the clock; time.Now without it.
	Now func() time.Time
	// Max caps the workspace's custom emoji, MaxPerPerson those one person
	// adds (DefaultMax and DefaultMaxPerPerson without them), so nobody
	// fills the blob store or the list everyone loads.
	Max, MaxPerPerson int
}

// The caps without configuration (EMOJI_MAX, EMOJI_MAX_PER_PERSON).
const (
	DefaultMax          = 2000
	DefaultMaxPerPerson = 200
)

// Service is what the module does. Its methods act for the caller in the
// context (identity.PrincipalFrom), except where they say they check none.
type Service struct{ p Ports }

// NewService builds the service.
func NewService(p Ports) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Logger == nil {
		p.Logger = slog.New(slog.DiscardHandler)
	}
	if p.Max <= 0 {
		p.Max = DefaultMax
	}
	if p.MaxPerPerson <= 0 {
		p.MaxPerPerson = DefaultMaxPerPerson
	}
	return &Service{p: p}
}

// Has implements reactions.EmojiNames: whether a custom emoji has the name.
func (s *Service) Has(ctx context.Context, name string) (bool, error) {
	_, err := s.p.Store.ByName(ctx, name)
	if errors.Is(err, chat.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

var _ reactions.EmojiNames = (*Service)(nil)
