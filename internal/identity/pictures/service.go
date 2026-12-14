// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package pictures is identity's images: the avatars people upload and the
// workspace's logo, decoded from PNG, JPEG, GIF or WebP within a memory
// bound and stored as new PNGs, and the installed app's name and icons
// made from the workspace's name and logo. It is a part of identity's core on its
// Kernel; the avatar files live in the Kernel's blob store, which
// identity's erasure empties too.
package pictures

import (
	"context"
	"log/slog"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/runtime/v2/concurrency"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
)

// Store is identity's store with the people's records, the avatar
// versions and the logo. internal/identity/postgres implements it.
type Store interface {
	people.Store
	// SetAvatar records an upload, shown under version; the texts stay.
	SetAvatar(ctx context.Context, userID, version uuid.UUID, at time.Time) error
	// SetSignOnAvatar records a sign-on picture under version by the
	// digest of its address, shown unless an upload is, and reports
	// whether it is shown.
	SetSignOnAvatar(ctx context.Context, userID, version uuid.UUID, picture []byte, at time.Time) (bool, error)
	// RemoveAvatar removes the avatar shown and returns its source: the
	// upload, after which the sign-on picture, if stored, shows under its
	// version again; else the sign-on picture. identity.ErrNotFound when
	// none is shown.
	RemoveAvatar(ctx context.Context, userID uuid.UUID, at time.Time) (identity.AvatarSource, error)
	// WorkspaceLogo returns the logo; identity.ErrNotFound when there is
	// none.
	WorkspaceLogo(ctx context.Context) (Logo, error)
	// SetWorkspaceLogo stores the logo, or removes it when its PNG is nil.
	SetWorkspaceLogo(ctx context.Context, l Logo) error
}

// Service sets, reads and removes avatars and the workspace's logo.
type Service struct {
	core *identity.Service
	// people shows the profile an avatar belongs to.
	people *people.Service
	kernel identity.Kernel
	store  Store
	// The slots bound how many avatars are processed and read at once.
	maxUploads, maxDownloads int
	uploads, downloads       *concurrency.KeyedSlots[uuid.UUID]
	// fetchPicture gets sign-on pictures (WithSignOnPictures), logger
	// hears why one was not taken.
	fetchPicture FetchPicture
	logger       *slog.Logger
	// failures holds back the addresses whose fetch failed lately.
	failures failedPictures
	// squares are the sizes of the logo drawn lately (logosquare.go).
	squares logoSquares
	// mailLogo keeps the last logo encoded for a mail (MailLogo).
	mailLogo mailLogo
}

// Option changes how a Service is built.
type Option func(*Service)

// DefaultMaxAvatarUploads and DefaultMaxAvatarDownloads are how many
// avatars are decoded and read at once, unless the With options say
// otherwise. Decoding one allocates up to avatarDecodeMemory (128 MiB), so
// few are decoded at once, one per account; a read is a small PNG, and a page
// shows many, so a caller may read avatarDownloadsPerCaller at once.
const (
	DefaultMaxAvatarUploads   = 2
	DefaultMaxAvatarDownloads = 16
	avatarDownloadsPerCaller  = 8
)

// WithMaxAvatarDownloads bounds the avatar files open at once; more wait.
func WithMaxAvatarDownloads(n int) Option { return func(s *Service) { s.maxDownloads = n } }

// New keeps pictures on core's Kernel and store, the core's store with
// the part's port.
func New(core *identity.Service, store Store, opts ...Option) *Service {
	s := &Service{
		core: core, people: people.New(core, store), kernel: core.Kernel(), store: store,
		maxUploads: DefaultMaxAvatarUploads, maxDownloads: DefaultMaxAvatarDownloads,
	}
	for _, opt := range opts {
		opt(s)
	}
	s.uploads = concurrency.NewKeyedSlots[uuid.UUID](max(s.maxUploads, 1), 1)
	s.downloads = concurrency.NewKeyedSlots[uuid.UUID](max(s.maxDownloads, 1), avatarDownloadsPerCaller)
	return s
}
